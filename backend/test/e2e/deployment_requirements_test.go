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

func setupDeploymentRequirementsRouter(t *testing.T) (http.Handler, *ent.Client, func()) {
	// Setup test database
	client, cleanup := SetupTestDB(t)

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

	// Setup router
	router := chi.NewMux()

	// Add mock auth middleware for testing
	router.Use(MockAuthMiddleware(t, client))

	config := huma.DefaultConfig("LaunchBay API", "0.0.1")
	api := humachi.New(router, config)
	apiV1Group := huma.NewGroup(api, "/api/v1")

	// Register all routes
	orgHandler.RegisterRoutes(apiV1Group)
	dimGroupHandler.RegisterRoutes(apiV1Group)
	applicationGroupHandler.RegisterRoutes(apiV1Group)
	applicationHandler.RegisterRoutes(apiV1Group)
	versionHandler.RegisterRoutes(apiV1Group)
	deployHandler.RegisterRoutes(apiV1Group)

	return router, client, cleanup
}

func TestDeploymentRequirementsSemverReleaseOnly(t *testing.T) {
	router, client, cleanup := setupDeploymentRequirementsRouter(t)
	defer cleanup()

	// Create test organization and user
	createdOrg := CreateTestOrganization(t, client)
	CreateTestUser(t, client, createdOrg)

	// Create dimension group with prod and dev environments
	var createdDimGroup dto.DimensionGroupDetailResponseModel
	dimGroupReqBody := dto.CreateDimensionGroupRequestModel{
		Name: "test-dimensions",
		Config: &logic.DimensionConfig{
			Dimensions: map[string][]string{
				"env": {"dev", "staging", "prod"},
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
		Name: "test-app-group",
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

	// Create application with deployment requirements
	// Production requires semver release versions only
	var createdApp dto.ApplicationDetailResponseModel
	appReqBody := dto.CreateApplicationRequestModel{
		Name:                "test-app",
		DimensionGroupID:    createdDimGroup.ID,
		VersionRequirements: &dto.VersionRequirements{VersionType: &dto.VersionType{Type: "semver"}},
		DeploymentRequirements: &dto.DeploymentRequirements{
			Rules: []dto.DeploymentRule{
				{
					Name: "Production requires stable releases",
					Match: dto.DeploymentRuleMatch{
						Dimensions: map[string][]string{
							"env": {"prod"},
						},
					},
					Requirements: []dto.DeploymentRequirement{
						{Type: dto.DeploymentRequirementSemverReleaseOnly},
					},
				},
			},
		},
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

	// Verify deployment requirements are saved
	require.NotNil(t, createdApp.DeploymentRequirements)
	require.Len(t, createdApp.DeploymentRequirements.Rules, 1)
	assert.Equal(t, "Production requires stable releases", createdApp.DeploymentRequirements.Rules[0].Name)

	// Create a release version (should work everywhere)
	var releaseVersion dto.VersionDetailResponseModel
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
	err = json.Unmarshal(versionW.Body.Bytes(), &releaseVersion)
	require.NoError(t, err)

	// Create a pre-release version
	var prereleaseVersion dto.VersionDetailResponseModel
	prereleaseReqBody := dto.CreateVersionRequestModel{
		Version: "2.0.0-beta1",
	}
	prereleaseBody, err := json.Marshal(prereleaseReqBody)
	require.NoError(t, err)

	prereleaseReq := httptest.NewRequest(http.MethodPost, "/api/v1/organizations/"+createdOrg.PublicID.String()+"/application-groups/"+createdAppGroup.ID.String()+"/applications/"+createdApp.ID.String()+"/versions", bytes.NewBuffer(prereleaseBody))
	prereleaseReq.Header.Set("Content-Type", "application/json")
	prereleaseW := httptest.NewRecorder()
	router.ServeHTTP(prereleaseW, prereleaseReq)
	require.Equal(t, http.StatusCreated, prereleaseW.Code)
	err = json.Unmarshal(prereleaseW.Body.Bytes(), &prereleaseVersion)
	require.NoError(t, err)

	t.Run("Release version can deploy to prod", func(t *testing.T) {
		reqBody := dto.CreateDeployRequestModel{
			VersionID: releaseVersion.ID,
			Targets: map[string]string{
				"env": "prod",
			},
		}

		body, err := json.Marshal(reqBody)
		require.NoError(t, err)

		req := httptest.NewRequest(http.MethodPost, "/api/v1/organizations/"+createdOrg.PublicID.String()+"/application-groups/"+createdAppGroup.ID.String()+"/applications/"+createdApp.ID.String()+"/deploys", bytes.NewBuffer(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()

		router.ServeHTTP(w, req)

		assert.Equal(t, http.StatusCreated, w.Code)
	})

	t.Run("Pre-release version cannot deploy to prod", func(t *testing.T) {
		reqBody := dto.CreateDeployRequestModel{
			VersionID: prereleaseVersion.ID,
			Targets: map[string]string{
				"env": "prod",
			},
		}

		body, err := json.Marshal(reqBody)
		require.NoError(t, err)

		req := httptest.NewRequest(http.MethodPost, "/api/v1/organizations/"+createdOrg.PublicID.String()+"/application-groups/"+createdAppGroup.ID.String()+"/applications/"+createdApp.ID.String()+"/deploys", bytes.NewBuffer(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()

		router.ServeHTTP(w, req)

		// Should fail with bad request
		assert.Equal(t, http.StatusBadRequest, w.Code)

		// Verify error message mentions pre-release
		var errorResponse map[string]interface{}
		err = json.Unmarshal(w.Body.Bytes(), &errorResponse)
		require.NoError(t, err)
		assert.Contains(t, errorResponse["detail"].(string), "not a release version")
	})

	t.Run("Pre-release version can deploy to dev", func(t *testing.T) {
		reqBody := dto.CreateDeployRequestModel{
			VersionID: prereleaseVersion.ID,
			Targets: map[string]string{
				"env": "dev",
			},
		}

		body, err := json.Marshal(reqBody)
		require.NoError(t, err)

		req := httptest.NewRequest(http.MethodPost, "/api/v1/organizations/"+createdOrg.PublicID.String()+"/application-groups/"+createdAppGroup.ID.String()+"/applications/"+createdApp.ID.String()+"/deploys", bytes.NewBuffer(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()

		router.ServeHTTP(w, req)

		// Should succeed - dev has no restrictions
		assert.Equal(t, http.StatusCreated, w.Code)
	})

	t.Run("Pre-release version can deploy to staging", func(t *testing.T) {
		reqBody := dto.CreateDeployRequestModel{
			VersionID: prereleaseVersion.ID,
			Targets: map[string]string{
				"env": "staging",
			},
		}

		body, err := json.Marshal(reqBody)
		require.NoError(t, err)

		req := httptest.NewRequest(http.MethodPost, "/api/v1/organizations/"+createdOrg.PublicID.String()+"/application-groups/"+createdAppGroup.ID.String()+"/applications/"+createdApp.ID.String()+"/deploys", bytes.NewBuffer(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()

		router.ServeHTTP(w, req)

		// Should succeed - staging has no restrictions
		assert.Equal(t, http.StatusCreated, w.Code)
	})

	t.Run("Preflight shows pre-release blocked for prod", func(t *testing.T) {
		reqBody := dto.CreateDeployRequestModel{
			VersionID: prereleaseVersion.ID,
			Targets: map[string]string{
				"env": "prod",
			},
		}

		body, err := json.Marshal(reqBody)
		require.NoError(t, err)

		// Preflight is a query parameter on the POST endpoint
		req := httptest.NewRequest(http.MethodPost, "/api/v1/organizations/"+createdOrg.PublicID.String()+"/application-groups/"+createdAppGroup.ID.String()+"/applications/"+createdApp.ID.String()+"/deploys?preflight=true", bytes.NewBuffer(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()

		router.ServeHTTP(w, req)

		assert.Equal(t, http.StatusOK, w.Code)

		var response struct {
			Preflight *dto.DeployPreflightResponseModel `json:"preflight"`
		}
		err = json.Unmarshal(w.Body.Bytes(), &response)
		require.NoError(t, err)
		require.NotNil(t, response.Preflight)

		assert.False(t, response.Preflight.Valid)
		assert.Contains(t, response.Preflight.ValidationMessage, "not a release version")
	})
}

func TestDeploymentRequirementsMultipleRules(t *testing.T) {
	router, client, cleanup := setupDeploymentRequirementsRouter(t)
	defer cleanup()

	// Create test organization and user
	createdOrg := CreateTestOrganization(t, client)
	CreateTestUser(t, client, createdOrg)

	// Create dimension group with environments and regions
	var createdDimGroup dto.DimensionGroupDetailResponseModel
	dimGroupReqBody := dto.CreateDimensionGroupRequestModel{
		Name: "test-dimensions",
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
		Name: "test-app-group",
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

	// Create application with multiple deployment requirement rules
	// Both prod environments require release versions
	var createdApp dto.ApplicationDetailResponseModel
	appReqBody := dto.CreateApplicationRequestModel{
		Name:                "test-app",
		DimensionGroupID:    createdDimGroup.ID,
		VersionRequirements: &dto.VersionRequirements{VersionType: &dto.VersionType{Type: "semver"}},
		DeploymentRequirements: &dto.DeploymentRequirements{
			Rules: []dto.DeploymentRule{
				{
					Name: "All prod environments require stable releases",
					Match: dto.DeploymentRuleMatch{
						Dimensions: map[string][]string{
							"env": {"prod"},
						},
					},
					Requirements: []dto.DeploymentRequirement{
						{Type: dto.DeploymentRequirementSemverReleaseOnly},
					},
				},
			},
		},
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

	// Create versions
	var releaseVersion dto.VersionDetailResponseModel
	versionReqBody := dto.CreateVersionRequestModel{Version: "1.0.0"}
	versionBody, _ := json.Marshal(versionReqBody)
	versionReq := httptest.NewRequest(http.MethodPost, "/api/v1/organizations/"+createdOrg.PublicID.String()+"/application-groups/"+createdAppGroup.ID.String()+"/applications/"+createdApp.ID.String()+"/versions", bytes.NewBuffer(versionBody))
	versionReq.Header.Set("Content-Type", "application/json")
	versionW := httptest.NewRecorder()
	router.ServeHTTP(versionW, versionReq)
	require.Equal(t, http.StatusCreated, versionW.Code)
	json.Unmarshal(versionW.Body.Bytes(), &releaseVersion)

	var prereleaseVersion dto.VersionDetailResponseModel
	prereleaseReqBody := dto.CreateVersionRequestModel{Version: "2.0.0-rc1"}
	prereleaseBody, _ := json.Marshal(prereleaseReqBody)
	prereleaseReq := httptest.NewRequest(http.MethodPost, "/api/v1/organizations/"+createdOrg.PublicID.String()+"/application-groups/"+createdAppGroup.ID.String()+"/applications/"+createdApp.ID.String()+"/versions", bytes.NewBuffer(prereleaseBody))
	prereleaseReq.Header.Set("Content-Type", "application/json")
	prereleaseW := httptest.NewRecorder()
	router.ServeHTTP(prereleaseW, prereleaseReq)
	require.Equal(t, http.StatusCreated, prereleaseW.Code)
	json.Unmarshal(prereleaseW.Body.Bytes(), &prereleaseVersion)

	t.Run("Pre-release blocked for prod-us", func(t *testing.T) {
		reqBody := dto.CreateDeployRequestModel{
			VersionID: prereleaseVersion.ID,
			Targets:   map[string]string{"env": "prod", "region": "us"},
		}
		body, _ := json.Marshal(reqBody)
		req := httptest.NewRequest(http.MethodPost, "/api/v1/organizations/"+createdOrg.PublicID.String()+"/application-groups/"+createdAppGroup.ID.String()+"/applications/"+createdApp.ID.String()+"/deploys", bytes.NewBuffer(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		assert.Equal(t, http.StatusBadRequest, w.Code)
	})

	t.Run("Pre-release blocked for prod-eu", func(t *testing.T) {
		reqBody := dto.CreateDeployRequestModel{
			VersionID: prereleaseVersion.ID,
			Targets:   map[string]string{"env": "prod", "region": "eu"},
		}
		body, _ := json.Marshal(reqBody)
		req := httptest.NewRequest(http.MethodPost, "/api/v1/organizations/"+createdOrg.PublicID.String()+"/application-groups/"+createdAppGroup.ID.String()+"/applications/"+createdApp.ID.String()+"/deploys", bytes.NewBuffer(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		assert.Equal(t, http.StatusBadRequest, w.Code)
	})

	t.Run("Pre-release allowed for dev-us", func(t *testing.T) {
		reqBody := dto.CreateDeployRequestModel{
			VersionID: prereleaseVersion.ID,
			Targets:   map[string]string{"env": "dev", "region": "us"},
		}
		body, _ := json.Marshal(reqBody)
		req := httptest.NewRequest(http.MethodPost, "/api/v1/organizations/"+createdOrg.PublicID.String()+"/application-groups/"+createdAppGroup.ID.String()+"/applications/"+createdApp.ID.String()+"/deploys", bytes.NewBuffer(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		assert.Equal(t, http.StatusCreated, w.Code)
	})

	t.Run("Release allowed for prod-us", func(t *testing.T) {
		reqBody := dto.CreateDeployRequestModel{
			VersionID: releaseVersion.ID,
			Targets:   map[string]string{"env": "prod", "region": "us"},
		}
		body, _ := json.Marshal(reqBody)
		req := httptest.NewRequest(http.MethodPost, "/api/v1/organizations/"+createdOrg.PublicID.String()+"/application-groups/"+createdAppGroup.ID.String()+"/applications/"+createdApp.ID.String()+"/deploys", bytes.NewBuffer(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		assert.Equal(t, http.StatusCreated, w.Code)
	})
}
