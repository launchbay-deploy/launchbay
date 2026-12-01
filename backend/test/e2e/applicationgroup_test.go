package e2e

import (
	"bytes"
	"encoding/json"
	"launchbay/ent"
	"launchbay/internal/dto"
	"launchbay/internal/handler"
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

func setupApplicationGroupRouter(t *testing.T) (http.Handler, *ent.Client, func()) {
	// Setup test database
	client, cleanup := SetupTestDB(t)

	// Initialize dependencies
	orgRepo := repository.NewOrganizationRepository(client)
	orgService := service.NewOrganizationService(orgRepo)
	orgHandler := handler.NewOrganizationHandler(orgService)

	applicationGroupRepo := repository.NewApplicationGroupRepository(client)
	applicationGroupService := service.NewApplicationGroupService(applicationGroupRepo, orgRepo)
	applicationGroupHandler := handler.NewApplicationGroupHandler(applicationGroupService)

	// Setup router - match production setup
	router := chi.NewMux()

	// Add mock auth middleware for testing
	router.Use(MockAuthMiddleware(t, client))

	config := huma.DefaultConfig("LaunchBay API", "0.0.1")
	api := humachi.New(router, config)
	apiV1Group := huma.NewGroup(api, "/api/v1")

	// Register all routes using handler methods
	orgHandler.RegisterRoutes(apiV1Group)
	applicationGroupHandler.RegisterRoutes(apiV1Group)

	return router, client, cleanup
}

func TestApplicationGroupEndpoints(t *testing.T) {
	router, client, cleanup := setupApplicationGroupRouter(t)
	defer cleanup()

	// Create test organization and user for authentication
	createdOrg := CreateTestOrganization(t, client)
	CreateTestUser(t, client, createdOrg)

	var createdGroup dto.ApplicationGroupDetailResponseModel

	t.Run("Create Application Group", func(t *testing.T) {
		reqBody := dto.CreateApplicationGroupRequestModel{
			Name: "Production Apps",
		}

		body, err := json.Marshal(reqBody)
		require.NoError(t, err)

		req := httptest.NewRequest(http.MethodPost, "/api/v1/organizations/"+createdOrg.PublicID.String()+"/application-groups", bytes.NewBuffer(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()

		router.ServeHTTP(w, req)

		assert.Equal(t, http.StatusCreated, w.Code)

		err = json.Unmarshal(w.Body.Bytes(), &createdGroup)
		require.NoError(t, err)

		assert.NotEqual(t, uuid.Nil, createdGroup.ID)
		assert.Equal(t, "Production Apps", createdGroup.Name)
	})

	t.Run("Get Application Group by Public ID", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/organizations/"+createdOrg.PublicID.String()+"/application-groups/"+createdGroup.ID.String(), nil)
		w := httptest.NewRecorder()

		router.ServeHTTP(w, req)

		assert.Equal(t, http.StatusOK, w.Code)

		var group dto.ApplicationGroupDetailResponseModel
		err := json.Unmarshal(w.Body.Bytes(), &group)
		require.NoError(t, err)

		assert.Equal(t, createdGroup.ID, group.ID)
		assert.Equal(t, createdGroup.Name, group.Name)
	})

	t.Run("List All Application Groups", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/organizations/"+createdOrg.PublicID.String()+"/application-groups", nil)
		w := httptest.NewRecorder()

		router.ServeHTTP(w, req)

		assert.Equal(t, http.StatusOK, w.Code)

		var groups []dto.ApplicationGroupListResponseModel
		err := json.Unmarshal(w.Body.Bytes(), &groups)
		require.NoError(t, err)

		assert.Len(t, groups, 1)
		assert.Equal(t, createdGroup.ID, groups[0].ID)
	})

	t.Run("Update Application Group", func(t *testing.T) {
		reqBody := dto.UpdateApplicationGroupRequestModel{
			Name: "Updated Production Apps",
		}

		body, err := json.Marshal(reqBody)
		require.NoError(t, err)

		req := httptest.NewRequest(http.MethodPut, "/api/v1/organizations/"+createdOrg.PublicID.String()+"/application-groups/"+createdGroup.ID.String(), bytes.NewBuffer(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()

		router.ServeHTTP(w, req)

		assert.Equal(t, http.StatusOK, w.Code)

		var updatedGroup dto.ApplicationGroupDetailResponseModel
		err = json.Unmarshal(w.Body.Bytes(), &updatedGroup)
		require.NoError(t, err)

		assert.Equal(t, createdGroup.ID, updatedGroup.ID)
		assert.Equal(t, "Updated Production Apps", updatedGroup.Name)
	})

	t.Run("Delete Application Group", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodDelete, "/api/v1/organizations/"+createdOrg.PublicID.String()+"/application-groups/"+createdGroup.ID.String(), nil)
		w := httptest.NewRecorder()

		router.ServeHTTP(w, req)

		assert.Equal(t, http.StatusNoContent, w.Code)

		// Verify deletion
		req = httptest.NewRequest(http.MethodGet, "/api/v1/organizations/"+createdOrg.PublicID.String()+"/application-groups/"+createdGroup.ID.String(), nil)
		w = httptest.NewRecorder()

		router.ServeHTTP(w, req)

		assert.Equal(t, http.StatusNotFound, w.Code)
	})

	t.Run("Get Non-Existent Application Group", func(t *testing.T) {
		nonExistentID := uuid.New()
		req := httptest.NewRequest(http.MethodGet, "/api/v1/organizations/"+createdOrg.PublicID.String()+"/application-groups/"+nonExistentID.String(), nil)
		w := httptest.NewRecorder()

		router.ServeHTTP(w, req)

		assert.Equal(t, http.StatusNotFound, w.Code)
	})

	t.Run("List Application Groups for Non-Existent Organization", func(t *testing.T) {
		nonExistentOrgID := uuid.New()
		req := httptest.NewRequest(http.MethodGet, "/api/v1/organizations/"+nonExistentOrgID.String()+"/application-groups", nil)
		w := httptest.NewRecorder()

		router.ServeHTTP(w, req)

		assert.Equal(t, http.StatusNotFound, w.Code)
	})

	t.Run("Get Application Group for Non-Existent Organization", func(t *testing.T) {
		nonExistentOrgID := uuid.New()
		req := httptest.NewRequest(http.MethodGet, "/api/v1/organizations/"+nonExistentOrgID.String()+"/application-groups/"+createdGroup.ID.String(), nil)
		w := httptest.NewRecorder()

		router.ServeHTTP(w, req)

		assert.Equal(t, http.StatusNotFound, w.Code)
	})

	t.Run("Create Multiple Application Groups and List", func(t *testing.T) {
		// Create second application group
		reqBody := dto.CreateApplicationGroupRequestModel{
			Name: "Development Apps",
		}

		body, err := json.Marshal(reqBody)
		require.NoError(t, err)

		req := httptest.NewRequest(http.MethodPost, "/api/v1/organizations/"+createdOrg.PublicID.String()+"/application-groups", bytes.NewBuffer(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()

		router.ServeHTTP(w, req)
		assert.Equal(t, http.StatusCreated, w.Code)

		// Create third application group
		reqBody2 := dto.CreateApplicationGroupRequestModel{
			Name: "Staging Apps",
		}

		body2, err := json.Marshal(reqBody2)
		require.NoError(t, err)

		req2 := httptest.NewRequest(http.MethodPost, "/api/v1/organizations/"+createdOrg.PublicID.String()+"/application-groups", bytes.NewBuffer(body2))
		req2.Header.Set("Content-Type", "application/json")
		w2 := httptest.NewRecorder()

		router.ServeHTTP(w2, req2)
		assert.Equal(t, http.StatusCreated, w2.Code)

		// List all groups
		req = httptest.NewRequest(http.MethodGet, "/api/v1/organizations/"+createdOrg.PublicID.String()+"/application-groups", nil)
		w = httptest.NewRecorder()

		router.ServeHTTP(w, req)

		assert.Equal(t, http.StatusOK, w.Code)

		var groups []dto.ApplicationGroupListResponseModel
		err = json.Unmarshal(w.Body.Bytes(), &groups)
		require.NoError(t, err)

		assert.Len(t, groups, 2) // Two groups since we deleted the first one earlier

		// Verify the names
		names := make(map[string]bool)
		for _, group := range groups {
			names[group.Name] = true
		}
		assert.True(t, names["Development Apps"])
		assert.True(t, names["Staging Apps"])
	})
}
