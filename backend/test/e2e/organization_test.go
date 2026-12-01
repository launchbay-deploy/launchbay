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

func setupRouter(t *testing.T) (http.Handler, *ent.Client, func()) {
	// Setup test database
	client, cleanup := SetupTestDB(t)

	// Initialize dependencies
	orgRepo := repository.NewOrganizationRepository(client)
	orgService := service.NewOrganizationService(orgRepo)
	orgHandler := handler.NewOrganizationHandler(orgService)

	// Setup router - match production setup
	router := chi.NewMux()

	// Add mock auth middleware for testing
	// It will use the first user it finds, or skip auth if no user exists yet
	router.Use(MockAuthMiddleware(t, client))

	config := huma.DefaultConfig("LaunchBay API", "0.0.1")
	api := humachi.New(router, config)
	apiV1Group := huma.NewGroup(api, "/api/v1")
	// Register all routes using handler methods
	orgHandler.RegisterRoutes(apiV1Group)

	return router, client, cleanup
}

func TestOrganizationEndpoints(t *testing.T) {
	router, client, cleanup := setupRouter(t)
	defer cleanup()

	createdOrg := CreateTestOrganization(t, client)
	CreateTestUser(t, client, createdOrg)
	//var createdOrg dto.OrganizationDetailResponseModel
	//
	//t.Run("Create Organization", func(t *testing.T) {
	//	reqBody := dto.CreateOrganizationRequestModel{
	//		Name:        "acme",
	//		DisplayName: "ACME Corporation",
	//	}
	//
	//	body, err := json.Marshal(reqBody)
	//	require.NoError(t, err)
	//
	//	req := httptest.NewRequest(http.MethodPost, "/api/v1/organizations", bytes.NewBuffer(body))
	//	req.Header.Set("Content-Type", "application/json")
	//	w := httptest.NewRecorder()
	//
	//	router.ServeHTTP(w, req)
	//
	//	assert.Equal(t, http.StatusCreated, w.Code)
	//
	//	err = json.Unmarshal(w.Body.Bytes(), &createdOrg)
	//	require.NoError(t, err)
	//
	//	assert.NotEqual(t, uuid.Nil, createdOrg.ID)
	//	assert.Equal(t, "acme", createdOrg.Name)
	//	assert.Equal(t, "ACME Corporation", createdOrg.DisplayName)
	//})

	// Create a test user in the organization for authentication in subsequent tests
	// This needs to be done after creating the organization
	// Note: In a real app, users would be created through a user endpoint
	//t.Run("Setup Test User", func(t *testing.T) {
	//	// Find the organization by public ID
	//	createdOrg, err := client.Organization.Query().
	//		Where(organization.PublicID(createdOrg.ID)).
	//		Only(context.Background())
	//	require.NoError(t, err)
	//
	//	// Create a test user
	//	CreateTestUser(t, client, createdOrg)
	//})

	t.Run("Get Organization by Public ID", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/organizations/"+createdOrg.PublicID.String(), nil)
		w := httptest.NewRecorder()

		router.ServeHTTP(w, req)

		assert.Equal(t, http.StatusOK, w.Code)

		var org dto.OrganizationDetailResponseModel
		err := json.Unmarshal(w.Body.Bytes(), &org)
		require.NoError(t, err)

		assert.Equal(t, createdOrg.PublicID, org.ID)
		assert.Equal(t, createdOrg.Name, org.Name)
		assert.Equal(t, createdOrg.DisplayName, org.DisplayName)
	})

	t.Run("List All Organizations", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/organizations", nil)
		w := httptest.NewRecorder()

		router.ServeHTTP(w, req)

		assert.Equal(t, http.StatusOK, w.Code)

		var orgs []dto.OrganizationListResponseModel
		err := json.Unmarshal(w.Body.Bytes(), &orgs)
		require.NoError(t, err)

		assert.Len(t, orgs, 1)
		assert.Equal(t, createdOrg.PublicID, orgs[0].ID)
	})

	// The name is the organization's URL slug and is immutable; only the
	// display name changes. See organization_slug_test.go for the rejection path.
	t.Run("Update Organization", func(t *testing.T) {
		reqBody := dto.UpdateOrganizationRequestModel{
			DisplayName: "ACME Corp Updated",
		}

		body, err := json.Marshal(reqBody)
		require.NoError(t, err)

		req := httptest.NewRequest(http.MethodPut, "/api/v1/organizations/"+createdOrg.PublicID.String(), bytes.NewBuffer(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()

		router.ServeHTTP(w, req)

		assert.Equal(t, http.StatusOK, w.Code)

		var updatedOrg dto.OrganizationDetailResponseModel
		err = json.Unmarshal(w.Body.Bytes(), &updatedOrg)
		require.NoError(t, err)

		assert.Equal(t, createdOrg.PublicID, updatedOrg.ID)
		assert.Equal(t, createdOrg.Name, updatedOrg.Name, "the slug is immutable")
		assert.Equal(t, "ACME Corp Updated", updatedOrg.DisplayName)
	})

	//t.Run("Delete Organization", func(t *testing.T) {
	//	req := httptest.NewRequest(http.MethodDelete, "/api/v1/organizations/"+createdOrg.PublicID.String(), nil)
	//	w := httptest.NewRecorder()
	//
	//	router.ServeHTTP(w, req)
	//
	//	assert.Equal(t, http.StatusNoContent, w.Code)
	//
	//	// Verify deletion
	//	req = httptest.NewRequest(http.MethodGet, "/api/v1/organizations/"+createdOrg.PublicID.String(), nil)
	//	w = httptest.NewRecorder()
	//
	//	router.ServeHTTP(w, req)
	//
	//	assert.Equal(t, http.StatusNotFound, w.Code)
	//})

	t.Run("Get Non-Existent Organization", func(t *testing.T) {
		nonExistentID := uuid.New()
		req := httptest.NewRequest(http.MethodGet, "/api/v1/organizations/"+nonExistentID.String(), nil)
		w := httptest.NewRecorder()

		router.ServeHTTP(w, req)

		assert.Equal(t, http.StatusNotFound, w.Code)
	})

	// Organizations can no longer be created over the API: creating one never
	// associated the caller with it, and a user belongs to exactly one
	// organization through a required relation, so there was nowhere to put the
	// creator. Name validation is covered in organization_slug_test.go.

	t.Run("Get Organization with Invalid UUID", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/organizations/invalid-uuid", nil)
		w := httptest.NewRecorder()

		router.ServeHTTP(w, req)

		assert.Equal(t, http.StatusUnprocessableEntity, w.Code)
	})
}
