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

func setupApplicationRouterWithClient(t *testing.T, client *ent.Client) http.Handler {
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

	return router
}

func setupApplicationRouter(t *testing.T) (http.Handler, *ent.Client, func()) {
	// Setup test database
	client, cleanup := SetupTestDB(t)
	router := setupApplicationRouterWithClient(t, client)
	return router, client, cleanup
}

func TestApplicationStepSequenceDefinition(t *testing.T) {
	router, client, cleanup := setupApplicationRouter(t)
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

	// A new application starts with the example step sequence
	assert.Equal(t, "test-app", createdApp.Name)
	assert.Equal(t, "deploy", createdApp.StepSequenceDefinition["name"])

	// Update step sequence definition
	stepSequenceDef := map[string]interface{}{
		"type": "StepSequence/v1",
		"name": "example-deploy",
		"spec": map[string]interface{}{
			"deploy": map[string]interface{}{
				"inputs": []map[string]interface{}{
					{
						"name":     "environment",
						"type":     "string",
						"required": true,
					},
					{
						"name":     "region",
						"type":     "string",
						"required": true,
					},
				},
				"hooks": map[string]interface{}{
					"execute": map[string]interface{}{
						"steps": []map[string]interface{}{
							{
								"name": "log deployment",
								"type": "stdlib.log",
								"spec": map[string]interface{}{
									"message": "Deploying application",
								},
							},
							{
								"name": "wait for deployment",
								"type": "stdlib.wait",
								"spec": map[string]interface{}{
									"waitTimeSecs": 5,
								},
							},
						},
					},
				},
			},
		},
	}

	stepSeqReqBody := dto.UpdateStepSequenceDefinitionRequestModel{
		StepSequenceDefinition: stepSequenceDef,
	}
	stepSeqBody, err := json.Marshal(stepSeqReqBody)
	require.NoError(t, err)

	stepSeqPath := "/api/v1/organizations/" + createdOrg.PublicID.String() + "/application-groups/" + createdAppGroup.ID.String() + "/applications/" + createdApp.ID.String() + "/step-sequence-definition"
	readW := httptest.NewRecorder()
	router.ServeHTTP(readW, httptest.NewRequest(http.MethodGet, stepSeqPath, nil))
	require.Equal(t, http.StatusOK, readW.Code)

	stepSeqReq := httptest.NewRequest(http.MethodPut, stepSeqPath, bytes.NewBuffer(stepSeqBody))
	stepSeqReq.Header.Set("Content-Type", "application/json")
	stepSeqReq.Header.Set("If-Match", readW.Header().Get("ETag"))
	stepSeqW := httptest.NewRecorder()
	router.ServeHTTP(stepSeqW, stepSeqReq)
	if stepSeqW.Code != http.StatusOK {
		t.Logf("Step sequence update failed with status %d: %s", stepSeqW.Code, stepSeqW.Body.String())
	}
	require.Equal(t, http.StatusOK, stepSeqW.Code)

	var updatedApp dto.StepSequenceDefinitionDetailResponseModel
	err = json.Unmarshal(stepSeqW.Body.Bytes(), &updatedApp)
	require.NoError(t, err)

	// Verify step sequence definition was updated
	assert.NotNil(t, updatedApp.StepSequenceDefinition)
	assert.Equal(t, "StepSequence/v1", updatedApp.StepSequenceDefinition["type"])
	assert.Equal(t, "example-deploy", updatedApp.StepSequenceDefinition["name"])

	// Get application and verify step sequence definition persisted
	getReq := httptest.NewRequest(http.MethodGet, "/api/v1/organizations/"+createdOrg.PublicID.String()+"/application-groups/"+createdAppGroup.ID.String()+"/applications/"+createdApp.ID.String(), nil)
	getW := httptest.NewRecorder()
	router.ServeHTTP(getW, getReq)
	require.Equal(t, http.StatusOK, getW.Code)

	var fetchedApp dto.ApplicationDetailResponseModel
	err = json.Unmarshal(getW.Body.Bytes(), &fetchedApp)
	require.NoError(t, err)

	assert.NotNil(t, fetchedApp.StepSequenceDefinition)
	assert.Equal(t, "StepSequence/v1", fetchedApp.StepSequenceDefinition["type"])
}

func TestGetStepSequenceSchema(t *testing.T) {
	router, client, cleanup := setupApplicationRouter(t)
	defer cleanup()

	// Create test organization and user for authentication
	createdOrg := CreateTestOrganization(t, client)
	CreateTestUser(t, client, createdOrg)

	// Get step sequence schema
	schemaURL := "/api/v1/organizations/" + createdOrg.PublicID.String() + "/step-sequence-schema"
	req := httptest.NewRequest(http.MethodGet, schemaURL, nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	require.Equal(t, http.StatusOK, w.Code)

	var schema map[string]interface{}
	err := json.Unmarshal(w.Body.Bytes(), &schema)
	require.NoError(t, err)

	// Verify schema structure
	assert.Equal(t, "http://json-schema.org/draft-07/schema#", schema["$schema"])
	assert.Equal(t, "object", schema["type"])
	assert.NotNil(t, schema["properties"])
	assert.NotNil(t, schema["required"])
}

func TestApplicationCurrentVersionsInDetailEndpoint(t *testing.T) {
	router, client, cleanup := setupApplicationRouter(t)
	defer cleanup()

	// Create test organization and user for authentication
	createdOrg := CreateTestOrganization(t, client)
	CreateTestUser(t, client, createdOrg)

	// Create dimension group
	var createdDimGroup dto.DimensionGroupDetailResponseModel
	dimGroupReqBody := dto.CreateDimensionGroupRequestModel{
		Name: "test-dimensions-versions",
		Config: &logic.DimensionConfig{
			Dimensions: map[string][]string{
				"env":    {"dev", "prod"},
				"region": {"us", "eu"},
			},
		},
	}
	dimGroupBody, _ := json.Marshal(dimGroupReqBody)
	dimGroupReq := httptest.NewRequest(http.MethodPost, "/api/v1/organizations/"+createdOrg.PublicID.String()+"/dimension-groups", bytes.NewBuffer(dimGroupBody))
	dimGroupReq.Header.Set("Content-Type", "application/json")
	dimGroupW := httptest.NewRecorder()
	router.ServeHTTP(dimGroupW, dimGroupReq)
	require.Equal(t, http.StatusCreated, dimGroupW.Code)
	_ = json.Unmarshal(dimGroupW.Body.Bytes(), &createdDimGroup)

	// Create application group
	var createdAppGroup dto.ApplicationGroupDetailResponseModel
	appGroupReqBody := dto.CreateApplicationGroupRequestModel{
		Name: "test-app-group-versions",
	}
	appGroupBody, _ := json.Marshal(appGroupReqBody)
	appGroupReq := httptest.NewRequest(http.MethodPost, "/api/v1/organizations/"+createdOrg.PublicID.String()+"/application-groups", bytes.NewBuffer(appGroupBody))
	appGroupReq.Header.Set("Content-Type", "application/json")
	appGroupW := httptest.NewRecorder()
	router.ServeHTTP(appGroupW, appGroupReq)
	require.Equal(t, http.StatusCreated, appGroupW.Code)
	_ = json.Unmarshal(appGroupW.Body.Bytes(), &createdAppGroup)

	// Create application
	var createdApp dto.ApplicationDetailResponseModel
	appReqBody := dto.CreateApplicationRequestModel{
		Name:             "test-app-versions",
		DimensionGroupID: createdDimGroup.ID,
	}
	appBody, _ := json.Marshal(appReqBody)
	appReq := httptest.NewRequest(http.MethodPost, "/api/v1/organizations/"+createdOrg.PublicID.String()+"/application-groups/"+createdAppGroup.ID.String()+"/applications", bytes.NewBuffer(appBody))
	appReq.Header.Set("Content-Type", "application/json")
	appW := httptest.NewRecorder()
	router.ServeHTTP(appW, appReq)
	require.Equal(t, http.StatusCreated, appW.Code)
	_ = json.Unmarshal(appW.Body.Bytes(), &createdApp)

	// Initially, current_deployed_versions should be empty (may be nil due to omitempty or empty slice)
	assert.Len(t, createdApp.CurrentDeployedVersions, 0, "New application should have no current deployed versions")

	// Get application and verify it still has no current versions
	getReq := httptest.NewRequest(http.MethodGet, "/api/v1/organizations/"+createdOrg.PublicID.String()+"/application-groups/"+createdAppGroup.ID.String()+"/applications/"+createdApp.ID.String(), nil)
	getW := httptest.NewRecorder()
	router.ServeHTTP(getW, getReq)
	require.Equal(t, http.StatusOK, getW.Code)

	var fetchedApp dto.ApplicationDetailResponseModel
	err := json.Unmarshal(getW.Body.Bytes(), &fetchedApp)
	require.NoError(t, err)

	assert.Len(t, fetchedApp.CurrentDeployedVersions, 0, "Application should still have no current deployed versions")
}

func TestApplicationVersionRequirementsClearVersionType(t *testing.T) {
	router, client, cleanup := setupApplicationRouter(t)
	defer cleanup()

	// Create test organization and user
	createdOrg := CreateTestOrganization(t, client)
	CreateTestUser(t, client, createdOrg)

	// Create dimension group
	var createdDimGroup dto.DimensionGroupDetailResponseModel
	dimGroupReqBody := dto.CreateDimensionGroupRequestModel{
		Name: "test-dimensions-vr",
		Config: &logic.DimensionConfig{
			Dimensions: map[string][]string{
				"env": {"dev", "prod"},
			},
		},
	}
	dimGroupBody, _ := json.Marshal(dimGroupReqBody)
	dimGroupReq := httptest.NewRequest(http.MethodPost, "/api/v1/organizations/"+createdOrg.PublicID.String()+"/dimension-groups", bytes.NewBuffer(dimGroupBody))
	dimGroupReq.Header.Set("Content-Type", "application/json")
	dimGroupW := httptest.NewRecorder()
	router.ServeHTTP(dimGroupW, dimGroupReq)
	require.Equal(t, http.StatusCreated, dimGroupW.Code)
	_ = json.Unmarshal(dimGroupW.Body.Bytes(), &createdDimGroup)

	// Create application group
	var createdAppGroup dto.ApplicationGroupDetailResponseModel
	appGroupReqBody := dto.CreateApplicationGroupRequestModel{
		Name: "test-app-group-vr",
	}
	appGroupBody, _ := json.Marshal(appGroupReqBody)
	appGroupReq := httptest.NewRequest(http.MethodPost, "/api/v1/organizations/"+createdOrg.PublicID.String()+"/application-groups", bytes.NewBuffer(appGroupBody))
	appGroupReq.Header.Set("Content-Type", "application/json")
	appGroupW := httptest.NewRecorder()
	router.ServeHTTP(appGroupW, appGroupReq)
	require.Equal(t, http.StatusCreated, appGroupW.Code)
	_ = json.Unmarshal(appGroupW.Body.Bytes(), &createdAppGroup)

	prefix := "v"
	// Create application WITH version_type set
	var createdApp dto.ApplicationDetailResponseModel
	appReqBody := dto.CreateApplicationRequestModel{
		Name:             "test-app-vr",
		DimensionGroupID: createdDimGroup.ID,
		VersionRequirements: &dto.VersionRequirements{
			VersionType: &dto.VersionType{
				Type:   "semver",
				Prefix: &prefix,
			},
		},
	}
	appBody, _ := json.Marshal(appReqBody)
	appReq := httptest.NewRequest(http.MethodPost, "/api/v1/organizations/"+createdOrg.PublicID.String()+"/application-groups/"+createdAppGroup.ID.String()+"/applications", bytes.NewBuffer(appBody))
	appReq.Header.Set("Content-Type", "application/json")
	appW := httptest.NewRecorder()
	router.ServeHTTP(appW, appReq)
	require.Equal(t, http.StatusCreated, appW.Code)
	_ = json.Unmarshal(appW.Body.Bytes(), &createdApp)

	// Verify version_type was set
	require.NotNil(t, createdApp.VersionRequirements)
	require.NotNil(t, createdApp.VersionRequirements.VersionType)
	assert.Equal(t, "semver", createdApp.VersionRequirements.VersionType.Type)
	assert.Equal(t, "v", *createdApp.VersionRequirements.VersionType.Prefix)

	// Now update with version_type explicitly set to null using raw JSON
	updatePayload := `{"version_requirements": {"version_type": null}}`
	updateReq := httptest.NewRequest(http.MethodPut, "/api/v1/organizations/"+createdOrg.PublicID.String()+"/application-groups/"+createdAppGroup.ID.String()+"/applications/"+createdApp.ID.String(), bytes.NewBufferString(updatePayload))
	updateReq.Header.Set("Content-Type", "application/json")
	updateReq.Header.Set("If-Match", currentIfMatch(t, router, http.MethodPut, updateReq.URL.Path))
	updateW := httptest.NewRecorder()
	router.ServeHTTP(updateW, updateReq)
	if updateW.Code != http.StatusOK {
		t.Logf("Update failed with status %d: %s", updateW.Code, updateW.Body.String())
	}
	require.Equal(t, http.StatusOK, updateW.Code)

	var updatedApp dto.ApplicationDetailResponseModel
	err := json.Unmarshal(updateW.Body.Bytes(), &updatedApp)
	require.NoError(t, err)

	// Verify version_type is now cleared
	if updatedApp.VersionRequirements != nil {
		assert.Nil(t, updatedApp.VersionRequirements.VersionType, "version_type should be cleared after setting to null")
	}

	// Verify persisted state
	getReq := httptest.NewRequest(http.MethodGet, "/api/v1/organizations/"+createdOrg.PublicID.String()+"/application-groups/"+createdAppGroup.ID.String()+"/applications/"+createdApp.ID.String(), nil)
	getW := httptest.NewRecorder()
	router.ServeHTTP(getW, getReq)
	require.Equal(t, http.StatusOK, getW.Code)

	var fetchedApp dto.ApplicationDetailResponseModel
	err = json.Unmarshal(getW.Body.Bytes(), &fetchedApp)
	require.NoError(t, err)

	if fetchedApp.VersionRequirements != nil {
		assert.Nil(t, fetchedApp.VersionRequirements.VersionType, "version_type should remain cleared after fetch")
	}
}
