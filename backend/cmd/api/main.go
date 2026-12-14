package main

import (
	"context"
	"errors"
	"launchbay/ent"
	"launchbay/ent/migrate"
	// Registers the schema's defaults and hooks, such as an application's
	// name key. Every program that opens an ent client needs it.
	_ "launchbay/ent/runtime"
	apiroutes "launchbay/internal/api"
	"launchbay/internal/buildinfo"
	"launchbay/internal/config"
	"launchbay/internal/dbschema"
	"launchbay/internal/handler"
	"launchbay/internal/logger"
	"launchbay/internal/mcpserver"
	authmiddleware "launchbay/internal/middleware"
	"launchbay/internal/queue"
	"launchbay/internal/repository"
	"launchbay/internal/secrets"
	"launchbay/internal/service"
	"launchbay/internal/signin"
	"launchbay/internal/storage"
	"net/http"
	"os"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humachi"
	"github.com/go-chi/chi/middleware"
	"github.com/go-chi/chi/v5"
	_ "github.com/lib/pq"
	"github.com/rs/cors"
)

func main() {
	// Load configuration
	cfg, err := config.Load()
	if err != nil {
		logger.Error("failed to load configuration", "error", err)
		panic(err)
	}

	// Initialize logger
	logger.Initialize(logger.Config{
		Level:   cfg.LogLevel,
		Format:  cfg.LogFormat,
		Service: "api",
	})

	version := buildinfo.Version(cfg.APIVersion)
	logger.Info("Starting API service", "version", version)

	signInSettings, warnings, err := signin.Resolve(cfg.SignInEnv())
	for _, warning := range warnings {
		logger.Warn(warning)
	}
	if err != nil {
		logger.Error("invalid sign-in configuration", "error", err)
		panic(err)
	}
	logger.Info("Sign-in configured", "method", signInSettings.Method, "issuer", signInSettings.Issuer,
		"code_redemption", signInSettings.CodeRedemption,
		"refresh_token_lifetime", signInSettings.RefreshTokenLifetime)

	// Initialize database
	var entOptions []ent.Option
	if cfg.EntDebug {
		entOptions = append(entOptions, ent.Debug())
		logger.Info("Ent debug mode enabled - SQL queries will be logged")
	}
	client, err := ent.Open("postgres", cfg.ConnectionString(), entOptions...)
	if err != nil {
		logger.Error("failed opening connection to postgres", "error", err)
		panic(err)
	}
	defer client.Close()

	logger.Info("Database connection established")

	// Run migrations: data migrations first, then the schema. A failing data
	// migration stops startup with the database unchanged.
	if err := dbschema.Migrate(
		context.Background(),
		client,
		migrate.WithDropIndex(true),
		migrate.WithDropColumn(true),
	); err != nil {
		logger.Error("failed migrating the database", "error", err)
		panic(err)
	}

	logger.Info("Database migrations completed")

	var idTokenVerifier signin.Verifier
	if signInSettings.Method == signin.MethodOIDC {
		// Identities the old Auth0 integration stored become identities at the
		// configured issuer, so their users sign in without being linked again.
		if err := repository.NewUserIdentityRepository(client).AdoptAuth0Identities(context.Background(), signInSettings.Issuer); err != nil {
			logger.Error("failed to adopt Auth0 identities", "error", err)
			panic(err)
		}
		if signInSettings.CodeRedemption == signin.RedeemOnAPI {
			idTokenVerifier = signin.NewOIDCCodeRedeemer(signInSettings.Issuer, signInSettings.ClientID, signInSettings.ClientSecret)
		} else {
			idTokenVerifier = signin.NewOIDCVerifier(signInSettings.Issuer, signInSettings.ClientID)
		}
	}

	// Initialize River client (client-only mode, no workers)
	ctx := context.Background()
	if err := queue.InitializeRiverClientOnly(ctx, cfg.RiverConnectionString()); err != nil {
		logger.Error("failed to initialize River client", "error", err)
		panic(err)
	}
	defer queue.CloseRiver()

	logger.Info("River client initialized for job insertion")

	// Initialize NATS
	if err := queue.Initialize(cfg.NATSURL); err != nil {
		logger.Error("failed to initialize NATS", "error", err)
		panic(err)
	}

	logger.Info("NATS initialized", "url", cfg.NATSURL)

	// Initialize dependencies
	orgRepo := repository.NewOrganizationRepository(client)
	orgService := service.NewOrganizationService(orgRepo)
	orgHandler := handler.NewOrganizationHandler(orgService)

	userRepo := repository.NewUserRepository(client)
	userService := service.NewUserService(userRepo, orgRepo)
	userHandler := handler.NewUserHandler(userService)

	// Initialize auth services
	userIdentityRepo := repository.NewUserIdentityRepository(client)
	apiKeyRepo := repository.NewAPIKeyRepository(client)
	userSettingsRepo := repository.NewUserSettingsRepository(client)
	applicationRepo := repository.NewApplicationRepository(client)
	authService := service.NewAuthService(
		userIdentityRepo,
		apiKeyRepo,
		userRepo,
		orgRepo,
		userSettingsRepo,
		applicationRepo,
		cfg.JWTSecret,
		time.Duration(cfg.JWTAccessExpiration)*time.Second,
		signInSettings,
		idTokenVerifier,
	)
	authHandler := handler.NewAuthHandler(authService)
	apiKeyService := service.NewAPIKeyService(apiKeyRepo, orgRepo)
	apiKeyHandler := handler.NewAPIKeyHandler(apiKeyService)

	dimensionGroupRepo := repository.NewDimensionGroupRepository(client)
	dimensionGroupService := service.NewDimensionGroupService(dimensionGroupRepo, orgRepo)
	dimensionGroupHandler := handler.NewDimensionGroupHandler(dimensionGroupService)

	applicationGroupRepo := repository.NewApplicationGroupRepository(client)
	applicationGroupService := service.NewApplicationGroupService(applicationGroupRepo, orgRepo)
	applicationGroupHandler := handler.NewApplicationGroupHandler(applicationGroupService)

	stepTypeRegistryRepo := repository.NewStepTypeRegistryRepository(client)
	stepTypeRegistryService := service.NewStepTypeRegistryService(stepTypeRegistryRepo, orgRepo)
	stepTypeRegistryHandler := handler.NewStepTypeRegistryHandler(stepTypeRegistryService)

	stepSequenceSchemaService := service.NewStepSequenceSchemaService(stepTypeRegistryService)

	satelliteJobRepo := repository.NewSatelliteJobRepository(client)
	// Secrets. The key ring is built before anything is served: a deployment
	// that cannot encrypt a secret value must not accept one.
	secretKeyRing, err := secrets.NewKeyRing(cfg.SecretsEncryptionKeys, cfg.SecretsEncryptionPrimaryKeyID)
	if err != nil {
		logger.Error("SECRETS_ENCRYPTION_KEYS is missing or invalid", "error", err)
		os.Exit(1)
	}
	secretValueRepo := repository.NewSecretValueRepository(client)
	secretBackends, err := secrets.NewRegistryFromConfig(
		secrets.NewDatabaseBackend(secretValueRepo, secretKeyRing), cfg.SecretsBackends)
	if err != nil {
		logger.Error("SECRETS_BACKENDS is invalid", "error", err)
		os.Exit(1)
	}
	secretRepo := repository.NewSecretRepository(client)
	orgBackendRepo := repository.NewOrganizationBackendRepository(client)
	secretService := service.NewSecretService(secretRepo, orgRepo, orgBackendRepo, applicationGroupRepo, applicationRepo, dimensionGroupRepo, satelliteJobRepo, stepTypeRegistryService, secretBackends)
	secretHandler := handler.NewSecretHandler(secretService)

	// Create current version repo early as it's needed by both application and deploy services
	currentVersionRepo := repository.NewApplicationCurrentVersionRepository(client)

	versionRepo := repository.NewVersionRepository(client)
	deployRepo := repository.NewDeployRepository(client)
	// Initialize GCS storage, which artifacts and deleting applications need
	gcsStorage, err := storage.NewGCSStorage(ctx, cfg.GCSBucketName, cfg.GCSImpersonateServiceAccount)
	if errors.Is(err, storage.ErrNotConfigured) {
		logger.Info("Artifact storage is off: GCS_BUCKET_NAME is not set")
	} else if err != nil {
		// Continue without storage: artifact endpoints say it is not
		// configured, and everything else works.
		logger.Error("Failed to initialize GCS storage; continuing without artifact storage", "error", err)
		gcsStorage = nil
	}
	// Held as an interface only when set: a nil *GCSStorage in an interface
	// is not a nil interface.
	var artifactURLs service.ArtifactURLSigner
	var artifactStore service.ArtifactStore
	if gcsStorage != nil {
		defer gcsStorage.Close()
		artifactURLs = gcsStorage
		artifactStore = gcsStorage
	}

	// A deleted application's artifact objects go with it, where there is
	// storage to delete them from.
	var artifactObjects service.ObjectDeleter
	if gcsStorage != nil {
		artifactObjects = gcsStorage
	}
	applicationService := service.NewApplicationService(applicationRepo, applicationGroupRepo, dimensionGroupRepo, orgRepo, currentVersionRepo, versionRepo, deployRepo,
		service.NewDeletedApplicationCleanup(secretService, artifactObjects))
	stepSequenceService := service.NewStepSequenceService(applicationService, stepSequenceSchemaService, secretService)
	applicationHandler := handler.NewApplicationHandler(applicationService, stepSequenceSchemaService, stepSequenceService)
	reassignService := service.NewDimensionGroupReassignService(orgRepo, applicationGroupRepo, applicationRepo, dimensionGroupRepo, deployRepo, currentVersionRepo, applicationService)
	reassignHandler := handler.NewDimensionGroupReassignHandler(reassignService)
	invalidDeploysHandler := handler.NewInvalidDeploysHandler(service.NewInvalidDeploysService(orgRepo, applicationGroupRepo, applicationRepo, deployRepo))
	openValueService := service.NewOpenValueService(orgRepo, applicationGroupRepo, applicationRepo, currentVersionRepo, repository.NewOpenValueRepository(client))
	targetVariablesService := service.NewTargetVariablesService(orgRepo, applicationGroupRepo, applicationRepo, secretService)
	targetVariablesHandler := handler.NewTargetVariablesHandler(targetVariablesService)

	versionService := service.NewVersionService(versionRepo, applicationRepo, applicationGroupRepo, orgRepo, currentVersionRepo)
	versionHandler := handler.NewVersionHandler(versionService)

	artifactRepo := repository.NewArtifactRepository(client)
	artifactService := service.NewArtifactService(artifactRepo, versionRepo, applicationRepo, applicationGroupRepo, orgRepo, artifactStore)
	artifactHandler := handler.NewArtifactHandler(artifactService)

	satelliteRepo := repository.NewSatelliteRepository(client)
	satelliteTokenRepo := repository.NewSatelliteTokenRepository(client)
	deployLogRepo := repository.NewDeployLogRepository(client)
	logLineRepo := repository.NewLogLineRepository(client)
	deployStepRepo := repository.NewDeployStepRepository(client)
	deployService := service.NewDeployService(deployRepo, versionRepo, applicationRepo, applicationGroupRepo, orgRepo, dimensionGroupRepo, satelliteRepo, satelliteJobRepo, currentVersionRepo, deployStepRepo, userRepo, stepSequenceSchemaService, artifactURLs, secretService)
	deployHandler := handler.NewDeployHandler(deployService)
	rolloutService := service.NewRolloutService(repository.NewRolloutRepository(client), orgRepo, applicationGroupRepo, applicationRepo, versionRepo, userRepo, deployService)
	rolloutHandler := handler.NewRolloutHandler(rolloutService)
	deployLogService := service.NewDeployLogService(orgRepo, applicationGroupRepo, applicationRepo, deployRepo, deployLogRepo)
	deployLogHandler := handler.NewDeployLogHandler(deployLogService)
	deployLogWebSocketHandler := handler.NewDeployLogWebSocketHandler(deployRepo, deployLogRepo, authService)

	instanceRepo := repository.NewInstanceRepository(client)

	connectionsRepo := repository.NewConnectionRepository(client)
	connectionsService := service.NewConnectionService(connectionsRepo, orgRepo, cfg)
	connectionsHandler := handler.NewConnectionHandler(connectionsService, cfg)

	if cfg.GitHubWebhookSecret == "" {
		logger.Warn("GITHUB_WEBHOOK_SECRET is not set - GitHub webhook deliveries will be rejected. " +
			"GitHub App installations and removals will not be reflected in connections until it is configured.")
	}

	healthHandler := handler.NewHealthHandler()

	// The MCP server and its OAuth authorization server exist only when the
	// installation opts in. Without it the consent operations answer 404.
	var oauthService service.OAuthService
	if oauthSettings, enabled := mcpserver.SettingsFromConfig(cfg); enabled {
		oauthService = service.NewOAuthService(repository.NewOAuthRepository(client), userRepo, orgRepo, oauthSettings)
		logger.Info("MCP enabled", "mcp_url", oauthService.Settings().ResourceURL())
	}
	oauthConsentHandler := handler.NewOAuthConsentHandler(oauthService)

	// Register this API instance
	logger.Info("Registering API instance", "instance_id", cfg.APIID)
	instance, err := instanceRepo.Register(context.Background(), cfg.APIID)
	if err != nil {
		logger.Error("failed to register API instance", "error", err)
		panic(err)
	}

	// Create satellite handler with instance information
	satelliteHandler := handler.NewSatelliteHandler(satelliteRepo, satelliteJobRepo, satelliteTokenRepo, orgRepo, instanceRepo, deployRepo, deployLogRepo, logLineRepo, instance.ID)

	// Start NATS broadcast listener for satellite messages
	// This allows all API instances to receive messages from workers
	ctx, cancel := context.WithCancel(context.Background())
	defer func() {
		cancel()
		// Clean up instance registration on shutdown
		logger.Info("Cleaning up instance registration", "instance_id", cfg.APIID)
		if err := instanceRepo.Delete(context.Background(), cfg.APIID); err != nil {
			logger.Error("Failed to delete instance registration", "error", err)
		}
	}()

	// Start heartbeat goroutine to update last_seen every 5 seconds
	go func() {
		ticker := time.NewTicker(5 * time.Second)
		defer ticker.Stop()

		for {
			select {
			case <-ticker.C:
				if err := instanceRepo.UpdateHeartbeat(context.Background(), cfg.APIID); err != nil {
					logger.Error("Failed to update instance heartbeat", "error", err)
				}
			case <-ctx.Done():
				logger.Info("Stopping heartbeat goroutine")
				return
			}
		}
	}()

	go func() {
		logger.Info("Starting NATS broadcast listener for satellite messages")
		if err := queue.SubscribeBroadcast(ctx, "satellite.broadcast", satelliteHandler.HandleBroadcastMessage); err != nil {
			logger.Error("NATS broadcast listener error", "error", err)
		}
	}()

	router := chi.NewMux()
	router.Use(middleware.Logger)
	router.Use(authmiddleware.AuthMiddleware(authService))

	satelliteHandler.RegisterRoutes(router)
	deployLogWebSocketHandler.RegisterRoutes(router)
	mcpserver.Mount(router, mcpserver.Dependencies{
		OAuth:            oauthService,
		Applications:     applicationService,
		StepSequences:    stepSequenceService,
		StepTypes:        stepTypeRegistryService,
		TargetVariables:  targetVariablesService,
		ApplicationGroup: applicationGroupService,
		DimensionGroups:  dimensionGroupService,
		Reassign:         reassignService,
		Versions:         versionService,
		Deploys:          deployService,
		Rollouts:         rolloutService,
		DeployLogs:       deployLogService,
		DeployTargets:    service.NewDeployTargetService(orgRepo, applicationRepo),
		OpenValues:       openValueService,
		Version:          version,
	})

	humaConfig := apiroutes.NewHumaConfig(cfg.APITitle, version)

	// Log every 4xx/5xx response body so error replies are never silent.
	// Runtime behaviour only, so it is not part of the shared spec config.
	humaConfig.Transformers = append(humaConfig.Transformers, authmiddleware.ResponseLoggingTransformer)

	api := humachi.New(router, humaConfig)

	apiV1Group := huma.NewGroup(api, apiroutes.V1Prefix)

	// Enforce organization isolation on every route whose path names an
	// organization. Handlers on org-scoped routes do not need to re-check it.
	apiV1Group.UseMiddleware(authmiddleware.OrgScopeMiddleware(api))

	apiroutes.Register(api, apiV1Group, apiroutes.Handlers{
		Health:           healthHandler,
		Auth:             authHandler,
		Installation:     handler.NewInstallationHandler(version, oauthService),
		Organization:     orgHandler,
		User:             userHandler,
		APIKey:           apiKeyHandler,
		DimensionGroup:   dimensionGroupHandler,
		ApplicationGroup: applicationGroupHandler,
		Application:      applicationHandler,
		Reassign:         reassignHandler,
		InvalidDeploys:   invalidDeploysHandler,
		OpenValues:       handler.NewOpenValueHandler(openValueService),
		TargetVariables:  targetVariablesHandler,
		Version:          versionHandler,
		Artifact:         artifactHandler,
		Deploy:           deployHandler,
		Rollout:          rolloutHandler,
		DeployLog:        deployLogHandler,
		Secret:           secretHandler,
		StepTypeRegistry: stepTypeRegistryHandler,
		Connection:       connectionsHandler,
		SatelliteAPI:     satelliteHandler,
		OAuthConsent:     oauthConsentHandler,
	})

	// Start server
	logger.Info("Server starting", "address", cfg.Address())
	if err := chi.Walk(router, func(method string, route string, handler http.Handler, middlewares ...func(http.Handler) http.Handler) error {
		//logger.Debug("Registered route", "method", method, "route", route)
		return nil
	}); err != nil {
		logger.Error("Error walking routes", "error", err)
	}
	corsOrigins := cfg.CORSOrigins()
	logger.Info("CORS configuration", "allowed_origins", corsOrigins)
	// The frontend reads a resource's ETag to send it back as If-Match.
	c := cors.New(cors.Options{
		AllowedOrigins:   corsOrigins,
		AllowedMethods:   []string{"GET", "POST", "PUT", "PATCH", "DELETE", "OPTIONS"},
		AllowedHeaders:   []string{"Authorization", "Content-Type", "If-Match"},
		ExposedHeaders:   []string{"ETag"},
		AllowCredentials: true,
	})
	// The OAuth metadata, registration and token endpoints answer any origin;
	// everything else follows CORS_ALLOWED_ORIGINS.
	corsEnabledRouter := mcpserver.WithOpenCORS(c.Handler(router), router)
	if err := http.ListenAndServe(cfg.Address(), corsEnabledRouter); err != nil {
		logger.Error("failed to start server", "error", err)
		panic(err)
	}
}
