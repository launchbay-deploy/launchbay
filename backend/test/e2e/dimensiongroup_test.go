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

func setupDimensionGroupRouter(t *testing.T) (http.Handler, *ent.Client, func()) {
	// Setup test database
	client, cleanup := SetupTestDB(t)

	// Initialize dependencies
	orgRepo := repository.NewOrganizationRepository(client)
	orgService := service.NewOrganizationService(orgRepo)
	orgHandler := handler.NewOrganizationHandler(orgService)

	dimensionGroupRepo := repository.NewDimensionGroupRepository(client)
	dimensionGroupService := service.NewDimensionGroupService(dimensionGroupRepo, orgRepo)
	dimensionGroupHandler := handler.NewDimensionGroupHandler(dimensionGroupService)

	// Setup router - match production setup
	router := chi.NewMux()

	// Add mock auth middleware for testing
	router.Use(MockAuthMiddleware(t, client))

	config := huma.DefaultConfig("LaunchBay API", "0.0.1")
	api := humachi.New(router, config)
	apiV1Group := huma.NewGroup(api, "/api/v1")

	// Register all routes using handler methods
	orgHandler.RegisterRoutes(apiV1Group)
	dimensionGroupHandler.RegisterRoutes(apiV1Group)

	return router, client, cleanup
}

func TestDimensionGroupEndpoints(t *testing.T) {
	router, client, cleanup := setupDimensionGroupRouter(t)
	defer cleanup()

	// Create test organization and user for authentication
	createdOrg := CreateTestOrganization(t, client)
	CreateTestUser(t, client, createdOrg)

	var createdGroup dto.DimensionGroupDetailResponseModel

	testConfig := &logic.DimensionConfig{
		Dimensions: map[string][]string{
			"environment": {"dev", "staging", "prod"},
			"region":      {"us", "eu", "asia"},
			"tenant":      {"acme", "globex", "initech"},
		},
		Rules: []logic.DimensionRule{
			{
				When: map[string][]string{
					"environment": {"dev"},
				},
				Then: map[string][]string{
					"region": {"eu"},
				},
				RuleType: logic.RuleTypeRestrict,
				Priority: 10,
			},
			{
				When: map[string][]string{
					"environment": {"prod"},
				},
				Then: map[string][]string{
					"region": {"us", "eu"},
				},
				RuleType: logic.RuleTypeRestrict,
				Priority: 10,
			},
			{
				When: map[string][]string{
					"region": {"asia"},
				},
				Then: map[string][]string{
					"tenant": {"acme"},
				},
				RuleType: logic.RuleTypeRestrict,
				Priority: 5,
			},
		},
	}

	t.Run("Create Dimension Group", func(t *testing.T) {
		reqBody := dto.CreateDimensionGroupRequestModel{
			Name:        "Production Deployment",
			Description: "Production deployment configuration",
			Config:      testConfig,
		}

		body, err := json.Marshal(reqBody)
		require.NoError(t, err)

		req := httptest.NewRequest(http.MethodPost, "/api/v1/organizations/"+createdOrg.PublicID.String()+"/dimension-groups", bytes.NewBuffer(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()

		router.ServeHTTP(w, req)

		assert.Equal(t, http.StatusCreated, w.Code)

		err = json.Unmarshal(w.Body.Bytes(), &createdGroup)
		require.NoError(t, err)

		assert.NotEqual(t, uuid.Nil, createdGroup.ID)
		assert.Equal(t, "Production Deployment", createdGroup.Name)
		assert.Equal(t, "Production deployment configuration", createdGroup.Description)
		assert.NotNil(t, createdGroup.Config)
		assert.Equal(t, 3, len(createdGroup.Config.Dimensions))
		assert.Equal(t, 3, len(createdGroup.Config.Rules))
	})

	t.Run("Get Dimension Group by Public ID", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/organizations/"+createdOrg.PublicID.String()+"/dimension-groups/"+createdGroup.ID.String(), nil)
		w := httptest.NewRecorder()

		router.ServeHTTP(w, req)

		assert.Equal(t, http.StatusOK, w.Code)

		var group dto.DimensionGroupDetailResponseModel
		err := json.Unmarshal(w.Body.Bytes(), &group)
		require.NoError(t, err)

		assert.Equal(t, createdGroup.ID, group.ID)
		assert.Equal(t, createdGroup.Name, group.Name)
		assert.Equal(t, createdGroup.Description, group.Description)
	})

	t.Run("List All Dimension Groups", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/organizations/"+createdOrg.PublicID.String()+"/dimension-groups", nil)
		w := httptest.NewRecorder()

		router.ServeHTTP(w, req)

		assert.Equal(t, http.StatusOK, w.Code)

		var groups []dto.DimensionGroupListResponseModel
		err := json.Unmarshal(w.Body.Bytes(), &groups)
		require.NoError(t, err)

		assert.Len(t, groups, 1)
		assert.Equal(t, createdGroup.ID, groups[0].ID)
	})

	t.Run("Get All Valid Combinations", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/organizations/"+createdOrg.PublicID.String()+"/dimension-groups/"+createdGroup.ID.String()+"/all-valid-combinations", nil)
		w := httptest.NewRecorder()

		router.ServeHTTP(w, req)

		assert.Equal(t, http.StatusOK, w.Code)

		var response dto.DimensionGroupValidCombinationsResponseModel
		err := json.Unmarshal(w.Body.Bytes(), &response)
		require.NoError(t, err)

		assert.NotEmpty(t, response.Dimensions)
		assert.NotEmpty(t, response.Combinations)
		assert.Equal(t, len(response.Combinations), response.Total)

		// Verify that combinations follow the rules
		for _, combo := range response.Combinations {
			if combo["environment"] == "dev" {
				assert.Equal(t, "eu", combo["region"], "Dev environment should only have EU region")
			}
			if combo["environment"] == "prod" {
				assert.Contains(t, []string{"us", "eu"}, combo["region"], "Prod environment should only have US or EU regions")
			}
			if combo["region"] == "asia" {
				assert.Equal(t, "acme", combo["tenant"], "Asia region should only have acme tenant")
			}
		}
	})

	t.Run("Filter Valid Combinations - Environment Dev", func(t *testing.T) {
		reqBody := dto.FilterValidCombinationsRequestModel{
			Filters: map[string]string{
				"environment": "dev",
			},
		}

		body, err := json.Marshal(reqBody)
		require.NoError(t, err)

		req := httptest.NewRequest(http.MethodPost, "/api/v1/organizations/"+createdOrg.PublicID.String()+"/dimension-groups/"+createdGroup.ID.String()+"/all-valid-combinations", bytes.NewBuffer(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()

		router.ServeHTTP(w, req)

		assert.Equal(t, http.StatusOK, w.Code)

		var response dto.FilterValidCombinationsResponseModel
		err = json.Unmarshal(w.Body.Bytes(), &response)
		require.NoError(t, err)

		assert.NotEmpty(t, response.Dimensions)
		assert.Equal(t, map[string]string{"environment": "dev"}, response.AppliedFilters)

		// Environment should only show the selected value
		assert.Equal(t, []string{"dev"}, response.PossibleValues["environment"])

		// When environment is dev, region should be restricted to eu
		assert.Equal(t, []string{"eu"}, response.PossibleValues["region"])

		// Tenant should have all values since we haven't selected a region yet
		assert.Contains(t, response.PossibleValues["tenant"], "acme")
		assert.Contains(t, response.PossibleValues["tenant"], "globex")
		assert.Contains(t, response.PossibleValues["tenant"], "initech")
	})

	t.Run("Filter Valid Combinations - Region Asia", func(t *testing.T) {
		reqBody := dto.FilterValidCombinationsRequestModel{
			Filters: map[string]string{
				"region": "asia",
			},
		}

		body, err := json.Marshal(reqBody)
		require.NoError(t, err)

		req := httptest.NewRequest(http.MethodPost, "/api/v1/organizations/"+createdOrg.PublicID.String()+"/dimension-groups/"+createdGroup.ID.String()+"/all-valid-combinations", bytes.NewBuffer(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()

		router.ServeHTTP(w, req)

		assert.Equal(t, http.StatusOK, w.Code)

		var response dto.FilterValidCombinationsResponseModel
		err = json.Unmarshal(w.Body.Bytes(), &response)
		require.NoError(t, err)

		// Region should only show the selected value
		assert.Equal(t, []string{"asia"}, response.PossibleValues["region"])

		// When region is asia, tenant should be restricted to acme
		assert.Equal(t, []string{"acme"}, response.PossibleValues["tenant"])

		// The GetAllowedValues works forward: given current selections, what values are allowed
		// It doesn't work backward (if I select X, what other dimensions are valid)
		// So environment will still show all values
		assert.Len(t, response.PossibleValues["environment"], 3)
	})

	t.Run("Filter Valid Combinations - Multiple Filters", func(t *testing.T) {
		reqBody := dto.FilterValidCombinationsRequestModel{
			Filters: map[string]string{
				"environment": "prod",
				"region":      "us",
			},
		}

		body, err := json.Marshal(reqBody)
		require.NoError(t, err)

		req := httptest.NewRequest(http.MethodPost, "/api/v1/organizations/"+createdOrg.PublicID.String()+"/dimension-groups/"+createdGroup.ID.String()+"/all-valid-combinations", bytes.NewBuffer(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()

		router.ServeHTTP(w, req)

		assert.Equal(t, http.StatusOK, w.Code)

		var response dto.FilterValidCombinationsResponseModel
		err = json.Unmarshal(w.Body.Bytes(), &response)
		require.NoError(t, err)

		assert.Equal(t, map[string]string{"environment": "prod", "region": "us"}, response.AppliedFilters)

		// Selected dimensions should only show their selected values
		assert.Equal(t, []string{"prod"}, response.PossibleValues["environment"])
		assert.Equal(t, []string{"us"}, response.PossibleValues["region"])

		// Tenant should have all values (no restrictions for prod + us)
		assert.Len(t, response.PossibleValues["tenant"], 3)
	})

	t.Run("Update Dimension Group", func(t *testing.T) {
		updatedConfig := &logic.DimensionConfig{
			Dimensions: map[string][]string{
				"environment": {"dev", "prod"},
				"region":      {"us", "eu"},
			},
			Rules: []logic.DimensionRule{},
		}

		reqBody := dto.UpdateDimensionGroupRequestModel{
			Name:        "Updated Deployment",
			Description: "Updated description",
			Config:      updatedConfig,
		}

		body, err := json.Marshal(reqBody)
		require.NoError(t, err)

		req := httptest.NewRequest(http.MethodPut, "/api/v1/organizations/"+createdOrg.PublicID.String()+"/dimension-groups/"+createdGroup.ID.String(), bytes.NewBuffer(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("If-Match", currentIfMatch(t, router, http.MethodPut, req.URL.Path))
		w := httptest.NewRecorder()

		router.ServeHTTP(w, req)

		assert.Equal(t, http.StatusOK, w.Code)

		var updatedGroup dto.DimensionGroupDetailResponseModel
		err = json.Unmarshal(w.Body.Bytes(), &updatedGroup)
		require.NoError(t, err)

		assert.Equal(t, createdGroup.ID, updatedGroup.ID)
		assert.Equal(t, "Updated Deployment", updatedGroup.Name)
		assert.Equal(t, "Updated description", updatedGroup.Description)
		assert.Equal(t, 2, len(updatedGroup.Config.Dimensions))
	})

	t.Run("Delete Dimension Group", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodDelete, "/api/v1/organizations/"+createdOrg.PublicID.String()+"/dimension-groups/"+createdGroup.ID.String(), nil)
		req.Header.Set("If-Match", currentIfMatch(t, router, http.MethodDelete, req.URL.Path))
		w := httptest.NewRecorder()

		router.ServeHTTP(w, req)

		assert.Equal(t, http.StatusNoContent, w.Code)

		// Verify deletion
		req = httptest.NewRequest(http.MethodGet, "/api/v1/organizations/"+createdOrg.PublicID.String()+"/dimension-groups/"+createdGroup.ID.String(), nil)
		w = httptest.NewRecorder()

		router.ServeHTTP(w, req)

		assert.Equal(t, http.StatusNotFound, w.Code)
	})

	t.Run("Get Non-Existent Dimension Group", func(t *testing.T) {
		nonExistentID := uuid.New()
		req := httptest.NewRequest(http.MethodGet, "/api/v1/organizations/"+createdOrg.PublicID.String()+"/dimension-groups/"+nonExistentID.String(), nil)
		w := httptest.NewRecorder()

		router.ServeHTTP(w, req)

		assert.Equal(t, http.StatusNotFound, w.Code)
	})

	t.Run("List Dimension Groups for Non-Existent Organization", func(t *testing.T) {
		nonExistentOrgID := uuid.New()
		req := httptest.NewRequest(http.MethodGet, "/api/v1/organizations/"+nonExistentOrgID.String()+"/dimension-groups", nil)
		w := httptest.NewRecorder()

		router.ServeHTTP(w, req)

		assert.Equal(t, http.StatusNotFound, w.Code)
	})

	t.Run("Get Dimension Group for Non-Existent Organization", func(t *testing.T) {
		nonExistentOrgID := uuid.New()
		req := httptest.NewRequest(http.MethodGet, "/api/v1/organizations/"+nonExistentOrgID.String()+"/dimension-groups/"+createdGroup.ID.String(), nil)
		w := httptest.NewRecorder()

		router.ServeHTTP(w, req)

		assert.Equal(t, http.StatusNotFound, w.Code)
	})
}
