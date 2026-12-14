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
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func setupVersionRouter(t *testing.T) (http.Handler, *ent.Client, func()) {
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

	return router, client, cleanup
}

func TestVersionEndpoints(t *testing.T) {
	router, client, cleanup := setupVersionRouter(t)
	defer cleanup()

	// Create test organization and user for authentication
	createdOrg := CreateTestOrganization(t, client)
	CreateTestUser(t, client, createdOrg)

	// Create dimension group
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

	var createdVersion dto.VersionDetailResponseModel

	t.Run("Create Version", func(t *testing.T) {
		reqBody := dto.CreateVersionRequestModel{
			Version: "v1.0.0",
			Metadata: map[string]interface{}{
				"author": "test-user",
			},
		}

		body, err := json.Marshal(reqBody)
		require.NoError(t, err)

		req := httptest.NewRequest(http.MethodPost, "/api/v1/organizations/"+createdOrg.PublicID.String()+"/application-groups/"+createdAppGroup.ID.String()+"/applications/"+createdApp.ID.String()+"/versions", bytes.NewBuffer(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()

		router.ServeHTTP(w, req)

		assert.Equal(t, http.StatusCreated, w.Code)

		err = json.Unmarshal(w.Body.Bytes(), &createdVersion)
		require.NoError(t, err)

		assert.NotEqual(t, uuid.Nil, createdVersion.ID)
		assert.Equal(t, "v1.0.0", createdVersion.Version)
		assert.Equal(t, "test-user", createdVersion.Metadata["author"])
	})

	t.Run("Get Version by Public ID", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/organizations/"+createdOrg.PublicID.String()+"/application-groups/"+createdAppGroup.ID.String()+"/applications/"+createdApp.ID.String()+"/versions/"+createdVersion.ID.String(), nil)
		w := httptest.NewRecorder()

		router.ServeHTTP(w, req)

		assert.Equal(t, http.StatusOK, w.Code)

		var version dto.VersionDetailResponseModel
		err := json.Unmarshal(w.Body.Bytes(), &version)
		require.NoError(t, err)

		assert.Equal(t, createdVersion.ID, version.ID)
		assert.Equal(t, createdVersion.Version, version.Version)
	})

	t.Run("List All Versions", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/organizations/"+createdOrg.PublicID.String()+"/application-groups/"+createdAppGroup.ID.String()+"/applications/"+createdApp.ID.String()+"/versions", nil)
		w := httptest.NewRecorder()

		router.ServeHTTP(w, req)

		assert.Equal(t, http.StatusOK, w.Code)

		var response struct {
			Data       []dto.VersionListResponseModel `json:"data"`
			Pagination dto.PaginationMeta             `json:"pagination"`
		}
		err := json.Unmarshal(w.Body.Bytes(), &response)
		require.NoError(t, err)

		assert.Len(t, response.Data, 1)
		assert.Equal(t, createdVersion.ID, response.Data[0].ID)
		assert.Equal(t, 1, response.Pagination.Total)
		assert.Equal(t, 100, response.Pagination.Limit)
		assert.Equal(t, 0, response.Pagination.Offset)
	})

	t.Run("Update Version", func(t *testing.T) {
		reqBody := dto.UpdateVersionRequestModel{
			Metadata: map[string]interface{}{
				"author":      "test-user",
				"deployed_by": "admin",
			},
		}

		body, err := json.Marshal(reqBody)
		require.NoError(t, err)

		req := httptest.NewRequest(http.MethodPut, "/api/v1/organizations/"+createdOrg.PublicID.String()+"/application-groups/"+createdAppGroup.ID.String()+"/applications/"+createdApp.ID.String()+"/versions/"+createdVersion.ID.String(), bytes.NewBuffer(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()

		router.ServeHTTP(w, req)

		assert.Equal(t, http.StatusOK, w.Code)

		var updatedVersion dto.VersionDetailResponseModel
		err = json.Unmarshal(w.Body.Bytes(), &updatedVersion)
		require.NoError(t, err)

		assert.Equal(t, createdVersion.ID, updatedVersion.ID)
		assert.Equal(t, "admin", updatedVersion.Metadata["deployed_by"])
	})

	t.Run("Delete Version", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodDelete, "/api/v1/organizations/"+createdOrg.PublicID.String()+"/application-groups/"+createdAppGroup.ID.String()+"/applications/"+createdApp.ID.String()+"/versions/"+createdVersion.ID.String(), nil)
		w := httptest.NewRecorder()

		router.ServeHTTP(w, req)

		assert.Equal(t, http.StatusNoContent, w.Code)

		// Verify deletion
		req = httptest.NewRequest(http.MethodGet, "/api/v1/organizations/"+createdOrg.PublicID.String()+"/application-groups/"+createdAppGroup.ID.String()+"/applications/"+createdApp.ID.String()+"/versions/"+createdVersion.ID.String(), nil)
		w = httptest.NewRecorder()

		router.ServeHTTP(w, req)

		assert.Equal(t, http.StatusNotFound, w.Code)
	})

	t.Run("Get Non-Existent Version", func(t *testing.T) {
		nonExistentID := uuid.New()
		req := httptest.NewRequest(http.MethodGet, "/api/v1/organizations/"+createdOrg.PublicID.String()+"/application-groups/"+createdAppGroup.ID.String()+"/applications/"+createdApp.ID.String()+"/versions/"+nonExistentID.String(), nil)
		w := httptest.NewRecorder()

		router.ServeHTTP(w, req)

		assert.Equal(t, http.StatusNotFound, w.Code)
	})
}
