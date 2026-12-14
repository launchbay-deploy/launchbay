package e2e

import (
	"bytes"
	"encoding/json"
	"launchbay/ent"
	"launchbay/internal/dto"
	"launchbay/internal/handler"
	"launchbay/internal/logic"
	"launchbay/internal/repository"
	"launchbay/internal/service"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humachi"
	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func setupDeployRouterWithClient(t *testing.T, client *ent.Client) http.Handler {
	// Initialize dependencies
	orgRepo := repository.NewOrganizationRepository(client)
	orgService := service.NewOrganizationService(orgRepo)
	orgHandler := handler.NewOrganizationHandler(orgService)

	dimGroupRepo := repository.NewDimensionGroupRepository(client)
	dimGroupService := service.NewDimensionGroupService(dimGroupRepo, orgRepo)
	dimGroupHandler := handler.NewDimensionGroupHandler(dimGroupService)

	applicationGroupRepo := repository.NewApplicationGroupRepository(client)
	applicationGroupService := service.NewApplicationGroupService(applicationGroupRepo, orgRepo)
	applicationGroupHandler := handler.NewApplicationGroupHandler(applicationGroupService)

	stepTypeRegistryRepo := repository.NewStepTypeRegistryRepository(client)
	stepTypeRegistryService := service.NewStepTypeRegistryService(stepTypeRegistryRepo, orgRepo)

	stepSequenceSchemaService := service.NewStepSequenceSchemaService(stepTypeRegistryService)

	applicationRepo := repository.NewApplicationRepository(client)
	currentVersionRepo := repository.NewApplicationCurrentVersionRepository(client)
	versionRepo := repository.NewVersionRepository(client)
	deployRepo := repository.NewDeployRepository(client)
	applicationService := service.NewApplicationService(applicationRepo, applicationGroupRepo, dimGroupRepo, orgRepo, currentVersionRepo, versionRepo, deployRepo, nil)
	applicationHandler := handler.NewApplicationHandler(applicationService, stepSequenceSchemaService, service.NewStepSequenceService(applicationService, stepSequenceSchemaService, nil))

	versionService := service.NewVersionService(versionRepo, applicationRepo, applicationGroupRepo, orgRepo, currentVersionRepo)
	versionHandler := handler.NewVersionHandler(versionService)

	satelliteRepo := repository.NewSatelliteRepository(client)
	satelliteJobRepo := repository.NewSatelliteJobRepository(client)
	deployStepRepo := repository.NewDeployStepRepository(client)
	userRepo := repository.NewUserRepository(client)
	deployService := service.NewDeployService(deployRepo, versionRepo, applicationRepo, applicationGroupRepo, orgRepo, dimGroupRepo, satelliteRepo, satelliteJobRepo, currentVersionRepo, deployStepRepo, userRepo, stepSequenceSchemaService, nil, nil)
	deployHandler := handler.NewDeployHandler(deployService)

	// Setup router - match production setup
	router := chi.NewMux()

	// Add mock auth middleware for testing
	router.Use(MockAuthMiddleware(t, client))

	config := huma.DefaultConfig("LaunchBay API", "0.0.1")
	api := humachi.New(router, config)
	apiV1Group := huma.NewGroup(api, "/api/v1")

	// Register all routes using handler methods
	orgHandler.RegisterRoutes(apiV1Group)
	dimGroupHandler.RegisterRoutes(apiV1Group)
	applicationGroupHandler.RegisterRoutes(apiV1Group)
	applicationHandler.RegisterRoutes(apiV1Group)
	versionHandler.RegisterRoutes(apiV1Group)
	deployHandler.RegisterRoutes(apiV1Group)

	return router
}

func setupDeployRouterOnly(t *testing.T) (http.Handler, *ent.Client, func()) {
	// Setup test database
	client, cleanup := SetupTestDB(t)
	router := setupDeployRouterWithClient(t, client)
	return router, client, cleanup
}

func TestConcurrentDeployPrevention(t *testing.T) {
	router, client, cleanup := setupDeployRouterOnly(t)
	defer cleanup()

	// Create test organization and user for authentication
	createdOrg := CreateTestOrganization(t, client)
	CreateTestUser(t, client, createdOrg)

	// Create dimension group
	var createdDimGroup dto.DimensionGroupDetailResponseModel
	dimGroupReqBody := dto.CreateDimensionGroupRequestModel{
		Name: "test-dimensions-concurrent",
		Config: &logic.DimensionConfig{
			Dimensions: map[string][]string{
				"env":    {"dev", "prod"},
				"region": {"us", "eu"},
			},
		},
	}
	dimGroupBody, err := json.Marshal(dimGroupReqBody)
	require.NoError(t, err)

	dimGroupReq := httptest.NewRequest(http.MethodPost, "/api/v1/organizations/"+createdOrg.PublicID.String()+"/dimension-groups", bytes.NewBuffer(dimGroupBody))
	dimGroupReq.Header.Set("Content-Type", "application/json")
	dimGroupW := httptest.NewRecorder()
	router.ServeHTTP(dimGroupW, dimGroupReq)
	require.Equal(t, http.StatusCreated, dimGroupW.Code)
	err = json.Unmarshal(dimGroupW.Body.Bytes(), &createdDimGroup)
	require.NoError(t, err)

	// Create application group
	var createdAppGroup dto.ApplicationGroupDetailResponseModel
	appGroupReqBody := dto.CreateApplicationGroupRequestModel{
		Name: "test-app-group-concurrent",
	}
	appGroupBody, err := json.Marshal(appGroupReqBody)
	require.NoError(t, err)

	appGroupReq := httptest.NewRequest(http.MethodPost, "/api/v1/organizations/"+createdOrg.PublicID.String()+"/application-groups", bytes.NewBuffer(appGroupBody))
	appGroupReq.Header.Set("Content-Type", "application/json")
	appGroupW := httptest.NewRecorder()
	router.ServeHTTP(appGroupW, appGroupReq)
	require.Equal(t, http.StatusCreated, appGroupW.Code)
	err = json.Unmarshal(appGroupW.Body.Bytes(), &createdAppGroup)
	require.NoError(t, err)

	// Create application
	var createdApp dto.ApplicationDetailResponseModel
	appReqBody := dto.CreateApplicationRequestModel{
		Name:             "test-app-concurrent",
		DimensionGroupID: createdDimGroup.ID,
	}
	appBody, err := json.Marshal(appReqBody)
	require.NoError(t, err)

	appReq := httptest.NewRequest(http.MethodPost, "/api/v1/organizations/"+createdOrg.PublicID.String()+"/application-groups/"+createdAppGroup.ID.String()+"/applications", bytes.NewBuffer(appBody))
	appReq.Header.Set("Content-Type", "application/json")
	appW := httptest.NewRecorder()
	router.ServeHTTP(appW, appReq)
	require.Equal(t, http.StatusCreated, appW.Code)
	err = json.Unmarshal(appW.Body.Bytes(), &createdApp)
	require.NoError(t, err)

	// Create version 1.0.0
	var version1 dto.VersionDetailResponseModel
	versionReqBody := dto.CreateVersionRequestModel{
		Version: "1.0.0",
	}
	versionBody, err := json.Marshal(versionReqBody)
	require.NoError(t, err)

	versionReq := httptest.NewRequest(http.MethodPost, "/api/v1/organizations/"+createdOrg.PublicID.String()+"/application-groups/"+createdAppGroup.ID.String()+"/applications/"+createdApp.ID.String()+"/versions", bytes.NewBuffer(versionBody))
	versionReq.Header.Set("Content-Type", "application/json")
	versionW := httptest.NewRecorder()
	router.ServeHTTP(versionW, versionReq)
	require.Equal(t, http.StatusCreated, versionW.Code)
	err = json.Unmarshal(versionW.Body.Bytes(), &version1)
	require.NoError(t, err)

	// Create version 1.0.1
	var version2 dto.VersionDetailResponseModel
	version2ReqBody := dto.CreateVersionRequestModel{
		Version: "1.0.1",
	}
	version2Body, err := json.Marshal(version2ReqBody)
	require.NoError(t, err)

	version2Req := httptest.NewRequest(http.MethodPost, "/api/v1/organizations/"+createdOrg.PublicID.String()+"/application-groups/"+createdAppGroup.ID.String()+"/applications/"+createdApp.ID.String()+"/versions", bytes.NewBuffer(version2Body))
	version2Req.Header.Set("Content-Type", "application/json")
	version2W := httptest.NewRecorder()
	router.ServeHTTP(version2W, version2Req)
	require.Equal(t, http.StatusCreated, version2W.Code)
	err = json.Unmarshal(version2W.Body.Bytes(), &version2)
	require.NoError(t, err)

	t.Run("First deploy to dev/us should succeed", func(t *testing.T) {
		deployReqBody := dto.CreateDeployRequestModel{
			VersionID: version1.ID,
			Targets: map[string]string{
				"env":    "dev",
				"region": "us",
			},
		}
		deployBody, err := json.Marshal(deployReqBody)
		require.NoError(t, err)

		deployReq := httptest.NewRequest(http.MethodPost, "/api/v1/organizations/"+createdOrg.PublicID.String()+"/application-groups/"+createdAppGroup.ID.String()+"/applications/"+createdApp.ID.String()+"/deploys", bytes.NewBuffer(deployBody))
		deployReq.Header.Set("Content-Type", "application/json")
		deployW := httptest.NewRecorder()
		router.ServeHTTP(deployW, deployReq)

		assert.Equal(t, http.StatusCreated, deployW.Code, "First deploy should succeed. Response: %s", deployW.Body.String())
	})

	t.Run("Second deploy to same targets should fail", func(t *testing.T) {
		deployReqBody := dto.CreateDeployRequestModel{
			VersionID: version2.ID,
			Targets: map[string]string{
				"env":    "dev",
				"region": "us",
			},
		}
		deployBody, err := json.Marshal(deployReqBody)
		require.NoError(t, err)

		deployReq := httptest.NewRequest(http.MethodPost, "/api/v1/organizations/"+createdOrg.PublicID.String()+"/application-groups/"+createdAppGroup.ID.String()+"/applications/"+createdApp.ID.String()+"/deploys", bytes.NewBuffer(deployBody))
		deployReq.Header.Set("Content-Type", "application/json")
		deployW := httptest.NewRecorder()
		router.ServeHTTP(deployW, deployReq)

		// Should fail with 400 or similar error code
		assert.NotEqual(t, http.StatusCreated, deployW.Code, "Second deploy to same targets should fail")
		assert.Contains(t, deployW.Body.String(), "already in progress", "Error message should mention deploy already in progress")
	})

	t.Run("Deploy to different targets should succeed", func(t *testing.T) {
		deployReqBody := dto.CreateDeployRequestModel{
			VersionID: version1.ID,
			Targets: map[string]string{
				"env":    "prod",
				"region": "us",
			},
		}
		deployBody, err := json.Marshal(deployReqBody)
		require.NoError(t, err)

		deployReq := httptest.NewRequest(http.MethodPost, "/api/v1/organizations/"+createdOrg.PublicID.String()+"/application-groups/"+createdAppGroup.ID.String()+"/applications/"+createdApp.ID.String()+"/deploys", bytes.NewBuffer(deployBody))
		deployReq.Header.Set("Content-Type", "application/json")
		deployW := httptest.NewRecorder()
		router.ServeHTTP(deployW, deployReq)

		assert.Equal(t, http.StatusCreated, deployW.Code, "Deploy to different targets should succeed. Response: %s", deployW.Body.String())
	})
}
