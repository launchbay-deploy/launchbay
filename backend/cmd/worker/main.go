package main

import (
	"context"
	"errors"
	"launchbay/ent"
	// Registers the schema's defaults and hooks, such as an application's
	// name key. Every program that opens an ent client needs it.
	_ "launchbay/ent/runtime"
	"launchbay/internal/config"
	"launchbay/internal/logger"
	"launchbay/internal/queue"
	"launchbay/internal/repository"
	"launchbay/internal/secrets"
	"launchbay/internal/service"
	"launchbay/internal/storage"
	"os"
	"os/signal"
	"syscall"
	"time"

	_ "github.com/lib/pq"
)

func main() {
	// Load configuration
	cfg, err := config.Load()
	if err != nil {
		logger.Error("failed to load configuration", "error", err)
		panic(err)
	}

	logger.Initialize(logger.Config{
		Level:   cfg.LogLevel,
		Format:  cfg.LogFormat,
		Service: "worker",
	})

	logger.Info("Starting worker service")

	// Initialize database
	client, err := ent.Open("postgres", cfg.ConnectionString())
	if err != nil {
		logger.Error("failed opening connection to postgres", "error", err)
		panic(err)
	}
	defer client.Close()

	logger.Info("Database connection established")

	// Initialize repositories
	deployRepo := repository.NewDeployRepository(client)
	deployStepRepo := repository.NewDeployStepRepository(client)
	satelliteRepo := repository.NewSatelliteRepository(client)
	satelliteJobRepo := repository.NewSatelliteJobRepository(client)
	orgRepo := repository.NewOrganizationRepository(client)
	stepTypeRegistryRepo := repository.NewStepTypeRegistryRepository(client)
	connectionRepo := repository.NewConnectionRepository(client)
	currentVersionRepo := repository.NewApplicationCurrentVersionRepository(client)
	deployLogRepo := repository.NewDeployLogRepository(client)
	logLineRepo := repository.NewLogLineRepository(client)

	// Initialize services
	stepTypeRegistryService := service.NewStepTypeRegistryService(stepTypeRegistryRepo, orgRepo)
	stepSequenceSchemaService := service.NewStepSequenceSchemaService(stepTypeRegistryService)

	// Initialize additional repos needed for deploy service
	versionRepo := repository.NewVersionRepository(client)
	applicationRepo := repository.NewApplicationRepository(client)
	applicationGroupRepo := repository.NewApplicationGroupRepository(client)
	dimensionGroupRepo := repository.NewDimensionGroupRepository(client)

	userRepo := repository.NewUserRepository(client)

	// Initialize GCS storage for artifact access
	ctx := context.Background()
	gcsStorage, err := storage.NewGCSStorage(ctx, cfg.GCSBucketName, cfg.GCSImpersonateServiceAccount)
	if errors.Is(err, storage.ErrNotConfigured) {
		logger.Info("Artifact storage is off: GCS_BUCKET_NAME is not set")
	} else if err != nil {
		// Continue without storage: deploys then get no artifact URLs, and
		// everything else works.
		logger.Error("Failed to initialize GCS storage; continuing without artifact storage", "error", err)
		gcsStorage = nil
	}
	// Held as an interface only when set: a nil *GCSStorage in an interface
	// is not a nil interface.
	var artifactURLs service.ArtifactURLSigner
	if gcsStorage != nil {
		artifactURLs = gcsStorage
	}

	// Initialize NATS connection (for satellite broadcasts only)
	if err := queue.Initialize(cfg.NATSURL); err != nil {
		logger.Error("failed to initialize NATS", "error", err)
		panic(err)
	}
	logger.Info("NATS initialized for satellite broadcasts", "url", cfg.NATSURL)

	// Secrets. A stdlib step runs in this process, so the worker resolves
	// centralized values itself and needs the same key ring the API holds.
	secretKeyRing, err := secrets.NewKeyRing(cfg.SecretsEncryptionKeys, cfg.SecretsEncryptionPrimaryKeyID)
	if err != nil {
		logger.Error("SECRETS_ENCRYPTION_KEYS is missing or invalid", "error", err)
		panic(err)
	}
	secretBackends, err := secrets.NewRegistryFromConfig(
		secrets.NewDatabaseBackend(repository.NewSecretValueRepository(client), secretKeyRing), cfg.SecretsBackends)
	if err != nil {
		logger.Error("SECRETS_BACKENDS is invalid", "error", err)
		panic(err)
	}

	// Create deploy service (which implements DeployCompletionService)
	deployService := service.NewDeployService(
		deployRepo,
		versionRepo,
		applicationRepo,
		applicationGroupRepo,
		orgRepo,
		dimensionGroupRepo,
		satelliteRepo,
		satelliteJobRepo,
		currentVersionRepo,
		deployStepRepo,
		userRepo,
		stepSequenceSchemaService,
		artifactURLs,
		// The worker creates the deploys of a rollout as their turn comes, so
		// it pins secret references as the API does.
		service.NewSecretService(repository.NewSecretRepository(client), orgRepo, repository.NewOrganizationBackendRepository(client),
			applicationGroupRepo, applicationRepo, dimensionGroupRepo, satelliteJobRepo, stepTypeRegistryService, secretBackends),
	)

	rolloutService := service.NewRolloutService(repository.NewRolloutRepository(client), orgRepo, applicationGroupRepo, applicationRepo, versionRepo, userRepo, deployService)

	// Initialize River queue with all workers
	deployWorker := queue.NewDeployWorker(deployRepo, satelliteRepo)
	initDeployWorker := queue.NewInitializeDeployWorker(deployRepo, deployStepRepo, stepTypeRegistryRepo, deployLogRepo, logLineRepo, deployService, stepSequenceSchemaService, &queue.RiverJobInserter{})
	executeStepWorker := queue.NewExecuteStepWorker(
		deployRepo,
		deployStepRepo,
		stepTypeRegistryRepo,
		satelliteRepo,
		satelliteJobRepo,
		connectionRepo,
		deployLogRepo,
		logLineRepo,
		repository.NewSecretRepository(client),
		secretBackends,
		repository.NewOrganizationBackendRepository(client),
		deployService,
		cfg.GitHubAppPrivateKeyPath,
		cfg.GitHubAppID,
	)
	cleanupStaleSatellitesWorker := queue.NewCleanupStaleSatellitesWorker(satelliteRepo)

	cleanupOAuthWorker := queue.NewCleanupOAuthWorker(repository.NewOAuthRepository(client),
		service.ConnectedAppRetention, service.GrantIdleTimeout)

	if err := queue.InitializeRiver(ctx, cfg.RiverConnectionString(), deployRepo, deployWorker, initDeployWorker, executeStepWorker, cleanupStaleSatellitesWorker,
		queue.WithOAuthCleanup(cleanupOAuthWorker)); err != nil {
		logger.Error("failed to initialize River queue", "error", err)
		panic(err)
	}
	logger.Info("River queue initialized with all workers")

	// Start River workers
	if err := queue.StartRiverWorkers(ctx); err != nil {
		logger.Error("failed to start River workers", "error", err)
		panic(err)
	}
	logger.Info("River workers started successfully")

	// Rollouts are moved on from here: a rollout's progress is all in the
	// database, so whichever worker is running picks up where the last left
	// off. It starts after River, which the deploys it creates are queued on.
	rolloutCtx, stopRollouts := context.WithCancel(ctx)
	defer stopRollouts()
	go service.RunRolloutAdvancer(rolloutCtx, rolloutService, service.RolloutAdvanceInterval)

	// Set up signal handling for graceful shutdown
	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, os.Interrupt, syscall.SIGTERM)

	logger.Info("Worker started successfully. Waiting for jobs")

	// Wait for interrupt signal
	<-sigChan
	logger.Info("Shutdown signal received, stopping worker")

	// Create shutdown context with timeout
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	// Stop River workers gracefully
	if err := queue.StopRiverWorkers(shutdownCtx); err != nil {
		logger.Error("error stopping River workers", "error", err)
	}

	// Close River database connection
	queue.CloseRiver()

	// Close NATS connection
	queue.Close()

	logger.Info("Worker stopped")
}
