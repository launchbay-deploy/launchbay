package e2e

import (
	"bytes"
	"context"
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
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func setupDeployRouter(t *testing.T) (http.Handler, *ent.Client, func()) {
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

	return router, client, cleanup
}

func setupDeployTestRouter(t *testing.T) (http.Handler, *ent.Client) {
	// Setup test database
	client, _ := SetupTestDB(t)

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

	return router, client
}

func TestDeployEndpoints(t *testing.T) {
	router, client, cleanup := setupDeployRouter(t)
	defer cleanup()

	// Create test organization and user for authentication
	createdOrg := CreateTestOrganization(t, client)
	CreateTestUser(t, client, createdOrg)

	// Create dimension group with rules
	var createdDimGroup dto.DimensionGroupDetailResponseModel
	dimGroupReqBody := dto.CreateDimensionGroupRequestModel{
		Name: "test-dimensions",
		Config: &logic.DimensionConfig{
			Dimensions: map[string][]string{
				"environment": {"dev", "prod"},
				"region":      {"us", "eu"},
			},
			Rules: []logic.DimensionRule{
				{
					When: map[string][]string{
						"environment": {"dev"},
					},
					Then: map[string][]string{
						"region": {"us"},
					},
					RuleType: logic.RuleTypeRestrict,
					Priority: 10,
				},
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

	// Create application
	var createdApp dto.ApplicationDetailResponseModel
	appReqBody := dto.CreateApplicationRequestModel{
		Name:             "test-app",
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

	// Create version
	var createdVersion dto.VersionDetailResponseModel
	versionReqBody := dto.CreateVersionRequestModel{
		Version: "v1.0.0",
	}
	versionBody, err := json.Marshal(versionReqBody)
	require.NoError(t, err)

	versionReq := httptest.NewRequest(http.MethodPost, "/api/v1/organizations/"+createdOrg.PublicID.String()+"/application-groups/"+createdAppGroup.ID.String()+"/applications/"+createdApp.ID.String()+"/versions", bytes.NewBuffer(versionBody))
	versionReq.Header.Set("Content-Type", "application/json")
	versionW := httptest.NewRecorder()
	router.ServeHTTP(versionW, versionReq)
	require.Equal(t, http.StatusCreated, versionW.Code)
	err = json.Unmarshal(versionW.Body.Bytes(), &createdVersion)
	require.NoError(t, err)

	// Create a deploy to be used in subsequent tests
	var createdDeploy dto.DeployDetailResponseModel
	{
		reqBody := dto.CreateDeployRequestModel{
			VersionID: createdVersion.ID,
			Targets: map[string]string{
				"environment": "dev",
				"region":      "us",
			},
		}

		body, err := json.Marshal(reqBody)
		require.NoError(t, err)

		req := httptest.NewRequest(http.MethodPost, "/api/v1/organizations/"+createdOrg.PublicID.String()+"/application-groups/"+createdAppGroup.ID.String()+"/applications/"+createdApp.ID.String()+"/deploys", bytes.NewBuffer(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()

		router.ServeHTTP(w, req)

		require.Equal(t, http.StatusCreated, w.Code)

		var response struct {
			Deploy *dto.DeployDetailResponseModel `json:"deploy"`
		}
		err = json.Unmarshal(w.Body.Bytes(), &response)
		require.NoError(t, err)

		createdDeploy = *response.Deploy

		require.NotEqual(t, uuid.Nil, createdDeploy.ID)
		require.Equal(t, "dev", createdDeploy.Targets["environment"])
		require.Equal(t, "us", createdDeploy.Targets["region"])
		require.Equal(t, dto.DeployStatusPending, createdDeploy.Status)
	}

	t.Run("Create Deploy with Valid Targets", func(t *testing.T) {
		reqBody := dto.CreateDeployRequestModel{
			VersionID: createdVersion.ID,
			Targets: map[string]string{
				"environment": "prod",
				"region":      "eu",
			},
		}

		body, err := json.Marshal(reqBody)
		require.NoError(t, err)

		req := httptest.NewRequest(http.MethodPost, "/api/v1/organizations/"+createdOrg.PublicID.String()+"/application-groups/"+createdAppGroup.ID.String()+"/applications/"+createdApp.ID.String()+"/deploys", bytes.NewBuffer(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()

		router.ServeHTTP(w, req)

		assert.Equal(t, http.StatusCreated, w.Code)

		var response struct {
			Deploy *dto.DeployDetailResponseModel `json:"deploy"`
		}
		err = json.Unmarshal(w.Body.Bytes(), &response)
		require.NoError(t, err)

		assert.NotEqual(t, uuid.Nil, response.Deploy.ID)
		assert.Equal(t, "prod", response.Deploy.Targets["environment"])
		assert.Equal(t, "eu", response.Deploy.Targets["region"])
		assert.Equal(t, dto.DeployStatusPending, response.Deploy.Status)
	})

	t.Run("Create Deploy with Invalid Targets - violates rule", func(t *testing.T) {
		reqBody := dto.CreateDeployRequestModel{
			VersionID: createdVersion.ID,
			Targets: map[string]string{
				"environment": "dev",
				"region":      "eu", // Rule restricts dev to us only
			},
		}

		body, err := json.Marshal(reqBody)
		require.NoError(t, err)

		req := httptest.NewRequest(http.MethodPost, "/api/v1/organizations/"+createdOrg.PublicID.String()+"/application-groups/"+createdAppGroup.ID.String()+"/applications/"+createdApp.ID.String()+"/deploys", bytes.NewBuffer(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()

		router.ServeHTTP(w, req)

		assert.Equal(t, http.StatusBadRequest, w.Code)
	})

	t.Run("Preflight with Valid Targets", func(t *testing.T) {
		reqBody := dto.CreateDeployRequestModel{
			VersionID: createdVersion.ID,
			Targets: map[string]string{
				"environment": "prod",
				"region":      "us",
			},
		}

		body, err := json.Marshal(reqBody)
		require.NoError(t, err)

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

		assert.NotNil(t, response.Preflight)
		assert.True(t, response.Preflight.Valid)
		assert.Equal(t, "Targets match a valid dimension combination and pass all deployment requirements", response.Preflight.ValidationMessage)
		assert.NotNil(t, response.Preflight.MatchedCombination)
		assert.Equal(t, "prod", response.Preflight.MatchedCombination["environment"])
		assert.Equal(t, "us", response.Preflight.MatchedCombination["region"])
	})

	t.Run("Preflight with Invalid Targets - incompatible combination", func(t *testing.T) {
		reqBody := dto.CreateDeployRequestModel{
			VersionID: createdVersion.ID,
			Targets: map[string]string{
				"environment": "dev",
				"region":      "eu", // Rule restricts dev to us only
			},
		}

		body, err := json.Marshal(reqBody)
		require.NoError(t, err)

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

		assert.NotNil(t, response.Preflight)
		assert.False(t, response.Preflight.Valid)
		assert.Contains(t, response.Preflight.ValidationMessage, "Invalid targets")
		assert.Nil(t, response.Preflight.MatchedCombination)
		assert.NotEmpty(t, response.Preflight.Errors)

		// Check that we have a specific error about the incompatible region
		foundRegionError := false
		for _, err := range response.Preflight.Errors {
			if err.Attribute == "region" && err.ProvidedValue == "eu" {
				foundRegionError = true
				assert.Contains(t, err.Error, "incompatible")
				assert.Contains(t, err.ValidValues, "us")
				assert.NotContains(t, err.ValidValues, "eu")
			}
		}
		assert.True(t, foundRegionError, "Should have error for incompatible region value")
	})

	t.Run("Preflight with Missing Attributes", func(t *testing.T) {
		reqBody := dto.CreateDeployRequestModel{
			VersionID: createdVersion.ID,
			Targets: map[string]string{
				"environment": "dev",
				// Missing "region"
			},
		}

		body, err := json.Marshal(reqBody)
		require.NoError(t, err)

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

		assert.NotNil(t, response.Preflight)
		assert.False(t, response.Preflight.Valid)
		assert.NotEmpty(t, response.Preflight.Errors)

		// Check that we have an error about the missing region
		foundMissingError := false
		for _, err := range response.Preflight.Errors {
			if err.Attribute == "region" && err.Error == "Missing required attribute" {
				foundMissingError = true
				assert.Contains(t, err.ValidValues, "us")
				assert.Contains(t, err.ValidValues, "eu")
			}
		}
		assert.True(t, foundMissingError, "Should have error for missing region attribute")
	})

	t.Run("Preflight with Invalid Value", func(t *testing.T) {
		reqBody := dto.CreateDeployRequestModel{
			VersionID: createdVersion.ID,
			Targets: map[string]string{
				"environment": "staging", // Not a valid value
				"region":      "us",
			},
		}

		body, err := json.Marshal(reqBody)
		require.NoError(t, err)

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

		assert.NotNil(t, response.Preflight)
		assert.False(t, response.Preflight.Valid)
		assert.NotEmpty(t, response.Preflight.Errors)

		// Check that we have an error about the invalid environment value
		foundInvalidError := false
		for _, err := range response.Preflight.Errors {
			if err.Attribute == "environment" && err.ProvidedValue == "staging" {
				foundInvalidError = true
				assert.Contains(t, err.Error, "Invalid value")
				assert.Contains(t, err.ValidValues, "dev")
				assert.Contains(t, err.ValidValues, "prod")
				assert.NotContains(t, err.ValidValues, "staging")
			}
		}
		assert.True(t, foundInvalidError, "Should have error for invalid environment value")
	})

	t.Run("Get Deploy by Public ID", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/organizations/"+createdOrg.PublicID.String()+"/application-groups/"+createdAppGroup.ID.String()+"/applications/"+createdApp.ID.String()+"/deploys/"+createdDeploy.ID.String(), nil)
		w := httptest.NewRecorder()

		router.ServeHTTP(w, req)

		assert.Equal(t, http.StatusOK, w.Code)

		var deploy dto.DeployDetailResponseModel
		err := json.Unmarshal(w.Body.Bytes(), &deploy)
		require.NoError(t, err)

		assert.Equal(t, createdDeploy.ID, deploy.ID)
		assert.Equal(t, createdDeploy.Targets, deploy.Targets)
	})

	t.Run("List All Deploys", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/organizations/"+createdOrg.PublicID.String()+"/application-groups/"+createdAppGroup.ID.String()+"/applications/"+createdApp.ID.String()+"/deploys", nil)
		w := httptest.NewRecorder()

		router.ServeHTTP(w, req)

		assert.Equal(t, http.StatusOK, w.Code)

		var response struct {
			Data       []dto.DeployListResponseModel `json:"data"`
			Pagination dto.PaginationMeta            `json:"pagination"`
		}
		err := json.Unmarshal(w.Body.Bytes(), &response)
		require.NoError(t, err)

		// We now have 2 deploys: one created in setup and one in "Create Deploy with Valid Targets" test
		assert.Len(t, response.Data, 2)
		assert.Equal(t, 2, response.Pagination.Total)
		assert.Equal(t, 100, response.Pagination.Limit)
		assert.Equal(t, 0, response.Pagination.Offset)

		// Verify our setup deploy is in the list
		found := false
		for _, d := range response.Data {
			if d.ID == createdDeploy.ID {
				found = true
				break
			}
		}
		assert.True(t, found, "Created deploy should be in the list")
	})

	// Test update deploy directly (skip this if subtests haven't completed)
	t.Run("Update Deploy Status", func(t *testing.T) {
		// First verify the deploy exists with a GET request
		t.Logf("Attempting to get deploy ID: %s", createdDeploy.ID.String())
		getReq := httptest.NewRequest(http.MethodGet, "/api/v1/organizations/"+createdOrg.PublicID.String()+"/application-groups/"+createdAppGroup.ID.String()+"/applications/"+createdApp.ID.String()+"/deploys/"+createdDeploy.ID.String(), nil)
		getW := httptest.NewRecorder()
		router.ServeHTTP(getW, getReq)

		if getW.Code != http.StatusOK {
			t.Logf("GET failed with code %d: %s", getW.Code, getW.Body.String())
		}
		require.Equal(t, http.StatusOK, getW.Code, "Deploy should exist before update")

		reqBody := dto.UpdateDeployRequestModel{
			Status: "accepted",
		}

		body, err := json.Marshal(reqBody)
		require.NoError(t, err)

		req := httptest.NewRequest(http.MethodPut, "/api/v1/organizations/"+createdOrg.PublicID.String()+"/application-groups/"+createdAppGroup.ID.String()+"/applications/"+createdApp.ID.String()+"/deploys/"+createdDeploy.ID.String(), bytes.NewBuffer(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()

		router.ServeHTTP(w, req)

		require.Equal(t, http.StatusOK, w.Code, "Update should be accepted, response: %s", w.Body.String())

		var updatedDeploy dto.DeployDetailResponseModel
		err = json.Unmarshal(w.Body.Bytes(), &updatedDeploy)
		require.NoError(t, err)

		assert.Equal(t, createdDeploy.ID, updatedDeploy.ID)
		assert.Equal(t, dto.DeployStatusAccepted, updatedDeploy.Status)
	})

	t.Run("Delete Deploy", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodDelete, "/api/v1/organizations/"+createdOrg.PublicID.String()+"/application-groups/"+createdAppGroup.ID.String()+"/applications/"+createdApp.ID.String()+"/deploys/"+createdDeploy.ID.String(), nil)
		w := httptest.NewRecorder()

		router.ServeHTTP(w, req)

		assert.Equal(t, http.StatusNoContent, w.Code)

		// Verify deletion
		req = httptest.NewRequest(http.MethodGet, "/api/v1/organizations/"+createdOrg.PublicID.String()+"/application-groups/"+createdAppGroup.ID.String()+"/applications/"+createdApp.ID.String()+"/deploys/"+createdDeploy.ID.String(), nil)
		w = httptest.NewRecorder()

		router.ServeHTTP(w, req)

		assert.Equal(t, http.StatusNotFound, w.Code)
	})
}

func TestCurrentVersionTracking(t *testing.T) {
	router, client := setupDeployTestRouter(t)
	defer client.Close()

	ctx := context.Background()

	// Create organization
	org, err := client.Organization.Create().
		SetPublicID(uuid.New()).
		SetName("test-org").
		SetDisplayName("Test Org").
		Save(ctx)
	require.NoError(t, err)

	// Create user for authentication
	CreateTestUser(t, client, org)

	// Create dimension group
	dimGroup, err := client.DimensionGroup.Create().
		SetPublicID(uuid.New()).
		SetName("Test Dimensions").
		SetOrganizationID(org.ID).
		SetConfig(map[string]interface{}{}).
		Save(ctx)
	require.NoError(t, err)

	// Create application group
	appGroup, err := client.ApplicationGroup.Create().
		SetPublicID(uuid.New()).
		SetName("Test App Group").
		SetOrganizationID(org.ID).
		Save(ctx)
	require.NoError(t, err)

	// Create application
	app, err := client.Application.Create().
		SetPublicID(uuid.New()).
		SetName("Test App").
		SetApplicationgroupID(appGroup.ID).
		SetDimensiongroupID(dimGroup.ID).
		Save(ctx)
	require.NoError(t, err)

	// Create version 1.0.0
	version1, err := client.Version.Create().
		SetPublicID(uuid.New()).
		SetVersion("1.0.0").
		SetApplicationID(app.ID).
		Save(ctx)
	require.NoError(t, err)

	// Create version 2.0.0
	version2, err := client.Version.Create().
		SetPublicID(uuid.New()).
		SetVersion("2.0.0").
		SetApplicationID(app.ID).
		Save(ctx)
	require.NoError(t, err)

	// Create deploy for version 1.0.0 with env=prod, region=us
	deploy1, err := client.Deploy.Create().
		SetPublicID(uuid.New()).
		SetStatus("success").
		SetTargets(map[string]string{"env": "prod", "region": "us"}).
		SetVariables(map[string]any{"env": "prod", "region": "us"}).
		SetVersionID(version1.ID).
		SetApplicationID(app.ID).
		Save(ctx)
	require.NoError(t, err)

	// Create deploy for version 2.0.0 with env=staging, region=eu
	deploy2, err := client.Deploy.Create().
		SetPublicID(uuid.New()).
		SetStatus("success").
		SetTargets(map[string]string{"env": "staging", "region": "eu"}).
		SetVariables(map[string]any{"env": "staging", "region": "eu"}).
		SetVersionID(version2.ID).
		SetApplicationID(app.ID).
		Save(ctx)
	require.NoError(t, err)

	// Manually create current version records (simulating what the worker would do)
	currentVersionRepo := repository.NewApplicationCurrentVersionRepository(client)
	_, err = currentVersionRepo.UpsertCurrentVersion(ctx, app.ID, map[string]string{"env": "prod", "region": "us"}, version1.ID, deploy1.ID)
	require.NoError(t, err)

	_, err = currentVersionRepo.UpsertCurrentVersion(ctx, app.ID, map[string]string{"env": "staging", "region": "eu"}, version2.ID, deploy2.ID)
	require.NoError(t, err)

	t.Run("Deployments Overview includes current versions", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/organizations/"+org.PublicID.String()+"/deployments-overview", nil)
		w := httptest.NewRecorder()

		router.ServeHTTP(w, req)

		assert.Equal(t, http.StatusOK, w.Code)

		var overview dto.DeploymentsOverviewResponseModel
		err := json.Unmarshal(w.Body.Bytes(), &overview)
		require.NoError(t, err)

		// Find our application in the overview
		var appOverview *dto.DeploymentOverviewItemResponseModel
		for i := range overview.Deployments {
			if overview.Deployments[i].ID == app.PublicID {
				appOverview = &overview.Deployments[i]
				break
			}
		}

		require.NotNil(t, appOverview, "Application should be in deployments overview")

		// Verify current versions are present
		require.NotNil(t, appOverview.CurrentVersions, "Current versions should be present")
		assert.Len(t, appOverview.CurrentVersions, 2, "Should have 2 current versions for different dimension combinations")

		// Verify version 1.0.0 is current for env=prod, region=us
		foundProdUS := false
		for _, cv := range appOverview.CurrentVersions {
			if cv.Dimensions["env"] == "prod" && cv.Dimensions["region"] == "us" {
				foundProdUS = true
				assert.Equal(t, "1.0.0", cv.VersionName)
				assert.Equal(t, version1.PublicID, cv.VersionID)
				assert.Equal(t, deploy1.PublicID, cv.DeployID)
				assert.Equal(t, "success", cv.DeployStatus)
			}
		}
		assert.True(t, foundProdUS, "Should find current version for env=prod, region=us")

		// Verify version 2.0.0 is current for env=staging, region=eu
		foundStagingEU := false
		for _, cv := range appOverview.CurrentVersions {
			if cv.Dimensions["env"] == "staging" && cv.Dimensions["region"] == "eu" {
				foundStagingEU = true
				assert.Equal(t, "2.0.0", cv.VersionName)
				assert.Equal(t, version2.PublicID, cv.VersionID)
				assert.Equal(t, deploy2.PublicID, cv.DeployID)
			}
		}
		assert.True(t, foundStagingEU, "Should find current version for env=staging, region=eu")
	})
}

func TestCancelDeploy(t *testing.T) {
	router, client, cleanup := setupDeployRouter(t)
	defer cleanup()

	// Create test organization and user for authentication
	createdOrg := CreateTestOrganization(t, client)
	CreateTestUser(t, client, createdOrg)

	// Create dimension group
	var createdDimGroup dto.DimensionGroupDetailResponseModel
	dimGroupReqBody := dto.CreateDimensionGroupRequestModel{
		Name: "test-dimensions-cancel",
		Config: &logic.DimensionConfig{
			Dimensions: map[string][]string{
				"environment": {"dev", "prod"},
				"region":      {"us", "eu"},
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
		Name: "test-app-group-cancel",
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
		Name:             "test-app-cancel",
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

	// Create version
	var createdVersion dto.VersionDetailResponseModel
	versionReqBody := dto.CreateVersionRequestModel{
		Version: "v1.0.0",
	}
	versionBody, err := json.Marshal(versionReqBody)
	require.NoError(t, err)

	versionReq := httptest.NewRequest(http.MethodPost, "/api/v1/organizations/"+createdOrg.PublicID.String()+"/application-groups/"+createdAppGroup.ID.String()+"/applications/"+createdApp.ID.String()+"/versions", bytes.NewBuffer(versionBody))
	versionReq.Header.Set("Content-Type", "application/json")
	versionW := httptest.NewRecorder()
	router.ServeHTTP(versionW, versionReq)
	require.Equal(t, http.StatusCreated, versionW.Code)
	err = json.Unmarshal(versionW.Body.Bytes(), &createdVersion)
	require.NoError(t, err)

	t.Run("Cancel pending deploy with hard mode", func(t *testing.T) {
		// Create a deploy
		deployReqBody := dto.CreateDeployRequestModel{
			VersionID: createdVersion.ID,
			Targets: map[string]string{
				"environment": "dev",
				"region":      "us",
			},
		}
		deployBody, err := json.Marshal(deployReqBody)
		require.NoError(t, err)

		deployReq := httptest.NewRequest(http.MethodPost, "/api/v1/organizations/"+createdOrg.PublicID.String()+"/application-groups/"+createdAppGroup.ID.String()+"/applications/"+createdApp.ID.String()+"/deploys", bytes.NewBuffer(deployBody))
		deployReq.Header.Set("Content-Type", "application/json")
		deployW := httptest.NewRecorder()
		router.ServeHTTP(deployW, deployReq)
		require.Equal(t, http.StatusCreated, deployW.Code)

		var deployResponse struct {
			Deploy *dto.DeployDetailResponseModel `json:"deploy"`
		}
		err = json.Unmarshal(deployW.Body.Bytes(), &deployResponse)
		require.NoError(t, err)
		require.NotNil(t, deployResponse.Deploy)
		createdDeploy := deployResponse.Deploy

		// Verify deploy is pending
		assert.Equal(t, dto.DeployStatusPending, createdDeploy.Status)

		// Cancel the deploy with hard mode
		cancelReqBody := dto.CancelDeployRequestModel{
			Mode: "hard",
		}
		cancelBody, err := json.Marshal(cancelReqBody)
		require.NoError(t, err)

		cancelReq := httptest.NewRequest(http.MethodPost, "/api/v1/organizations/"+createdOrg.PublicID.String()+"/application-groups/"+createdAppGroup.ID.String()+"/applications/"+createdApp.ID.String()+"/deploys/"+createdDeploy.ID.String()+"/cancel", bytes.NewBuffer(cancelBody))
		cancelReq.Header.Set("Content-Type", "application/json")
		cancelW := httptest.NewRecorder()
		router.ServeHTTP(cancelW, cancelReq)

		require.Equal(t, http.StatusOK, cancelW.Code, "Cancel should succeed, response: %s", cancelW.Body.String())

		var cancelledDeploy dto.DeployDetailResponseModel
		err = json.Unmarshal(cancelW.Body.Bytes(), &cancelledDeploy)
		require.NoError(t, err)

		assert.Equal(t, createdDeploy.ID, cancelledDeploy.ID)
		assert.Equal(t, dto.DeployStatusCancelled, cancelledDeploy.Status)
	})

	t.Run("Cancel pending deploy with soft mode", func(t *testing.T) {
		// Create another deploy
		deployReqBody := dto.CreateDeployRequestModel{
			VersionID: createdVersion.ID,
			Targets: map[string]string{
				"environment": "prod",
				"region":      "eu",
			},
		}
		deployBody, err := json.Marshal(deployReqBody)
		require.NoError(t, err)

		deployReq := httptest.NewRequest(http.MethodPost, "/api/v1/organizations/"+createdOrg.PublicID.String()+"/application-groups/"+createdAppGroup.ID.String()+"/applications/"+createdApp.ID.String()+"/deploys", bytes.NewBuffer(deployBody))
		deployReq.Header.Set("Content-Type", "application/json")
		deployW := httptest.NewRecorder()
		router.ServeHTTP(deployW, deployReq)
		require.Equal(t, http.StatusCreated, deployW.Code)

		var deployResponse struct {
			Deploy *dto.DeployDetailResponseModel `json:"deploy"`
		}
		err = json.Unmarshal(deployW.Body.Bytes(), &deployResponse)
		require.NoError(t, err)
		require.NotNil(t, deployResponse.Deploy)
		createdDeploy := deployResponse.Deploy

		// Cancel with soft mode
		cancelReqBody := dto.CancelDeployRequestModel{
			Mode: "soft",
		}
		cancelBody, err := json.Marshal(cancelReqBody)
		require.NoError(t, err)

		cancelReq := httptest.NewRequest(http.MethodPost, "/api/v1/organizations/"+createdOrg.PublicID.String()+"/application-groups/"+createdAppGroup.ID.String()+"/applications/"+createdApp.ID.String()+"/deploys/"+createdDeploy.ID.String()+"/cancel", bytes.NewBuffer(cancelBody))
		cancelReq.Header.Set("Content-Type", "application/json")
		cancelW := httptest.NewRecorder()
		router.ServeHTTP(cancelW, cancelReq)

		require.Equal(t, http.StatusOK, cancelW.Code, "Cancel should succeed, response: %s", cancelW.Body.String())

		var cancelledDeploy dto.DeployDetailResponseModel
		err = json.Unmarshal(cancelW.Body.Bytes(), &cancelledDeploy)
		require.NoError(t, err)

		assert.Equal(t, createdDeploy.ID, cancelledDeploy.ID)
		assert.Equal(t, dto.DeployStatusCancelling, cancelledDeploy.Status, "Soft cancel should set status to cancelling")
	})

	t.Run("Cannot cancel already cancelled deploy", func(t *testing.T) {
		// Create a deploy
		deployReqBody := dto.CreateDeployRequestModel{
			VersionID: createdVersion.ID,
			Targets: map[string]string{
				"environment": "dev",
				"region":      "eu",
			},
		}
		deployBody, err := json.Marshal(deployReqBody)
		require.NoError(t, err)

		deployReq := httptest.NewRequest(http.MethodPost, "/api/v1/organizations/"+createdOrg.PublicID.String()+"/application-groups/"+createdAppGroup.ID.String()+"/applications/"+createdApp.ID.String()+"/deploys", bytes.NewBuffer(deployBody))
		deployReq.Header.Set("Content-Type", "application/json")
		deployW := httptest.NewRecorder()
		router.ServeHTTP(deployW, deployReq)
		require.Equal(t, http.StatusCreated, deployW.Code)

		var deployResponse struct {
			Deploy *dto.DeployDetailResponseModel `json:"deploy"`
		}
		err = json.Unmarshal(deployW.Body.Bytes(), &deployResponse)
		require.NoError(t, err)
		createdDeploy := deployResponse.Deploy

		// First cancel
		cancelReqBody := dto.CancelDeployRequestModel{Mode: "hard"}
		cancelBody, _ := json.Marshal(cancelReqBody)
		cancelReq := httptest.NewRequest(http.MethodPost, "/api/v1/organizations/"+createdOrg.PublicID.String()+"/application-groups/"+createdAppGroup.ID.String()+"/applications/"+createdApp.ID.String()+"/deploys/"+createdDeploy.ID.String()+"/cancel", bytes.NewBuffer(cancelBody))
		cancelReq.Header.Set("Content-Type", "application/json")
		cancelW := httptest.NewRecorder()
		router.ServeHTTP(cancelW, cancelReq)
		require.Equal(t, http.StatusOK, cancelW.Code)

		// Try to cancel again - should fail
		cancelBody2, _ := json.Marshal(cancelReqBody)
		cancelReq2 := httptest.NewRequest(http.MethodPost, "/api/v1/organizations/"+createdOrg.PublicID.String()+"/application-groups/"+createdAppGroup.ID.String()+"/applications/"+createdApp.ID.String()+"/deploys/"+createdDeploy.ID.String()+"/cancel", bytes.NewBuffer(cancelBody2))
		cancelReq2.Header.Set("Content-Type", "application/json")
		cancelW2 := httptest.NewRecorder()
		router.ServeHTTP(cancelW2, cancelReq2)

		assert.Equal(t, http.StatusBadRequest, cancelW2.Code, "Cancelling an already cancelled deploy should fail")
		assert.Contains(t, cancelW2.Body.String(), "cannot cancel")
	})
}
