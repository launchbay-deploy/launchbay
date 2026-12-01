package e2e

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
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

func setupStepTypeRegistryRouter(t *testing.T) (http.Handler, uuid.UUID, func()) {
	// Setup test database
	client, cleanup := SetupTestDB(t)

	// Initialize dependencies
	orgRepo := repository.NewOrganizationRepository(client)

	stepTypeRegistryRepo := repository.NewStepTypeRegistryRepository(client)
	stepTypeRegistryService := service.NewStepTypeRegistryService(stepTypeRegistryRepo, orgRepo)
	stepTypeRegistryHandler := handler.NewStepTypeRegistryHandler(stepTypeRegistryService)

	// Create a test organization
	ctx := context.Background()
	org, err := orgRepo.Create(ctx, "test-org", "Test Org")
	require.NoError(t, err)

	// Create a test user
	CreateTestUser(t, client, org)

	// Setup router
	router := chi.NewMux()

	// Add mock auth middleware for testing
	router.Use(MockAuthMiddleware(t, client))

	config := huma.DefaultConfig("LaunchBay API", "0.0.1")
	api := humachi.New(router, config)
	apiV1Group := huma.NewGroup(api, "/api/v1")
	stepTypeRegistryHandler.RegisterRoutes(apiV1Group)

	return router, org.PublicID, cleanup
}

// currentETag reads the resource at path and returns its ETag, as a client
// does before editing or deleting it.
func currentETag(t *testing.T, router http.Handler, path string) string {
	t.Helper()
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, path, nil))
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	return recorder.Header().Get("ETag")
}

func TestStepTypeRegistryE2E(t *testing.T) {
	router, orgID, cleanup := setupStepTypeRegistryRouter(t)
	defer cleanup()

	var createdID uuid.UUID

	t.Run("Create step type registry", func(t *testing.T) {
		payload := dto.CreateStepTypeRegistryRequestModel{
			Name:    "custom.hello-world",
			Version: "v1",
			Type:    "RunDockerContainerV1",
			EntrySpec: dto.StepTypeEntrySpec{
				InputDefinition: []dto.StepInputDefinition{
					{
						Name:     "message",
						Type:     "string",
						Required: true,
					},
					{
						Name:         "repeat",
						Type:         "number",
						Required:     false,
						DefaultValue: 1.0,
					},
				},
				Spec: dto.NewStepSpec(dto.RunDockerContainerV1Spec{
					Type:             "RunDockerContainerV1",
					DockerImage:      "alpine:latest",
					DockerEntrypoint: []string{"/bin/sh"},
					DockerCommand:    []string{"-c", "echo $MESSAGE"},
				}),
			},
		}

		body, _ := json.Marshal(payload)
		url := fmt.Sprintf("/api/v1/organizations/%s/step-type-registry", orgID)
		req := httptest.NewRequest(http.MethodPost, url, bytes.NewBuffer(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		assert.Equal(t, http.StatusCreated, w.Code)

		var result dto.StepTypeRegistryDetailResponseModel
		err := json.NewDecoder(w.Body).Decode(&result)
		require.NoError(t, err)

		createdID = result.ID

		assert.NotEqual(t, uuid.Nil, result.ID)
		assert.Equal(t, "custom.hello-world", result.Name)
		assert.Equal(t, "v1", result.Version)
		assert.Equal(t, dto.StepTypeRunDockerContainerV1, result.Type)
		assert.Len(t, result.EntrySpec.InputDefinition, 2)
		assert.Equal(t, "message", result.EntrySpec.InputDefinition[0].Name)
		assert.Equal(t, "string", result.EntrySpec.InputDefinition[0].Type)
		assert.True(t, result.EntrySpec.InputDefinition[0].Required)
		assert.Equal(t, "repeat", result.EntrySpec.InputDefinition[1].Name)
		assert.Equal(t, "number", result.EntrySpec.InputDefinition[1].Type)
		assert.False(t, result.EntrySpec.InputDefinition[1].Required)
		assert.Equal(t, 1.0, result.EntrySpec.InputDefinition[1].DefaultValue)

		// Verify spec
		spec, ok := result.EntrySpec.Spec.Value().(map[string]interface{})
		require.True(t, ok, "spec should be a map")
		assert.Equal(t, "alpine:latest", spec["dockerImage"])
	})

	t.Run("Create duplicate step type registry should fail", func(t *testing.T) {
		payload := dto.CreateStepTypeRegistryRequestModel{
			Name:    "custom.hello-world",
			Version: "v1",
			Type:    "RunDockerContainerV1",
			EntrySpec: dto.StepTypeEntrySpec{
				InputDefinition: []dto.StepInputDefinition{
					{
						Name:     "message",
						Type:     "string",
						Required: true,
					},
				},
				Spec: dto.NewStepSpec(dto.RunDockerContainerV1Spec{
					Type:        "RunDockerContainerV1",
					DockerImage: "alpine:latest",
				}),
			},
		}

		body, _ := json.Marshal(payload)
		url := fmt.Sprintf("/api/v1/organizations/%s/step-type-registry", orgID)
		req := httptest.NewRequest(http.MethodPost, url, bytes.NewBuffer(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		assert.Equal(t, http.StatusBadRequest, w.Code)
	})

	t.Run("Create step type with different version should succeed", func(t *testing.T) {
		payload := dto.CreateStepTypeRegistryRequestModel{
			Name:    "custom.hello-world",
			Version: "v2",
			Type:    "RunDockerContainerV1",
			EntrySpec: dto.StepTypeEntrySpec{
				InputDefinition: []dto.StepInputDefinition{
					{
						Name:     "message",
						Type:     "string",
						Required: true,
					},
				},
				Spec: dto.NewStepSpec(dto.RunDockerContainerV1Spec{
					Type:        "RunDockerContainerV1",
					DockerImage: "alpine:3.18",
				}),
			},
		}

		body, _ := json.Marshal(payload)
		url := fmt.Sprintf("/api/v1/organizations/%s/step-type-registry", orgID)
		req := httptest.NewRequest(http.MethodPost, url, bytes.NewBuffer(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		assert.Equal(t, http.StatusCreated, w.Code)
	})

	t.Run("List step type registries", func(t *testing.T) {
		url := fmt.Sprintf("/api/v1/organizations/%s/step-type-registry", orgID)
		req := httptest.NewRequest(http.MethodGet, url, nil)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		assert.Equal(t, http.StatusOK, w.Code)

		var result []dto.StepTypeRegistryListResponseModel
		err := json.NewDecoder(w.Body).Decode(&result)
		require.NoError(t, err)

		assert.Len(t, result, 2, "should have 2 step type registries (v1 and v2)")
		assert.Equal(t, "custom.hello-world", result[0].Name)
		assert.Equal(t, "v1", result[0].Version)
		assert.Equal(t, "custom.hello-world", result[1].Name)
		assert.Equal(t, "v2", result[1].Version)
	})

	t.Run("Get step type registry by ID", func(t *testing.T) {
		url := fmt.Sprintf("/api/v1/organizations/%s/step-type-registry/%s", orgID, createdID)
		req := httptest.NewRequest(http.MethodGet, url, nil)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		assert.Equal(t, http.StatusOK, w.Code)

		var result dto.StepTypeRegistryDetailResponseModel
		err := json.NewDecoder(w.Body).Decode(&result)
		require.NoError(t, err)

		assert.Equal(t, createdID, result.ID)
		assert.Equal(t, "custom.hello-world", result.Name)
		assert.Len(t, result.EntrySpec.InputDefinition, 2)
	})

	t.Run("Update step type registry", func(t *testing.T) {
		payload := dto.UpdateStepTypeRegistryRequestModel{
			EntrySpec: dto.StepTypeEntrySpec{
				Spec: dto.NewStepSpec(dto.RunDockerContainerV1Spec{
					Type:        "RunDockerContainerV1",
					DockerImage: "alpine:3.19",
				}),
				InputDefinition: []dto.StepInputDefinition{
					{
						Name:     "message",
						Type:     "string",
						Required: true,
					},
					{
						Name:         "repeat",
						Type:         "number",
						Required:     false,
						DefaultValue: 5.0,
					},
					{
						Name:         "uppercase",
						Type:         "bool",
						Required:     false,
						DefaultValue: false,
					},
				},
			},
		}

		body, _ := json.Marshal(payload)
		url := fmt.Sprintf("/api/v1/organizations/%s/step-type-registry/%s", orgID, createdID)
		req := httptest.NewRequest(http.MethodPut, url, bytes.NewBuffer(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("If-Match", currentETag(t, router, url))
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		assert.Equal(t, http.StatusOK, w.Code)

		var result dto.StepTypeRegistryDetailResponseModel
		err := json.NewDecoder(w.Body).Decode(&result)
		require.NoError(t, err)

		assert.Equal(t, createdID, result.ID)
		assert.Len(t, result.EntrySpec.InputDefinition, 3)
		assert.Equal(t, 5.0, result.EntrySpec.InputDefinition[1].DefaultValue)
		assert.Equal(t, "uppercase", result.EntrySpec.InputDefinition[2].Name)

		// Verify spec
		spec, ok := result.EntrySpec.Spec.Value().(map[string]interface{})
		require.True(t, ok, "spec should be a map")
		assert.Equal(t, "alpine:3.19", spec["dockerImage"])
	})

	t.Run("Delete step type registry", func(t *testing.T) {
		url := fmt.Sprintf("/api/v1/organizations/%s/step-type-registry/%s", orgID, createdID)
		req := httptest.NewRequest(http.MethodDelete, url, nil)
		req.Header.Set("If-Match", currentETag(t, router, url))
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		assert.Equal(t, http.StatusNoContent, w.Code)

		// Verify it's deleted
		req2 := httptest.NewRequest(http.MethodGet, url, nil)
		w2 := httptest.NewRecorder()
		router.ServeHTTP(w2, req2)

		assert.Equal(t, http.StatusNotFound, w2.Code)
	})

	t.Run("Invalid input definition should fail", func(t *testing.T) {
		payload := dto.CreateStepTypeRegistryRequestModel{
			Name:    "custom.invalid",
			Version: "v1",
			Type:    "RunDockerContainerV1",
			EntrySpec: dto.StepTypeEntrySpec{
				InputDefinition: []dto.StepInputDefinition{
					{
						Name:     "bad",
						Type:     "invalidtype",
						Required: true,
					},
				},
				Spec: dto.NewStepSpec(dto.RunDockerContainerV1Spec{
					Type:        "RunDockerContainerV1",
					DockerImage: "alpine:latest",
				}),
			},
		}

		body, _ := json.Marshal(payload)
		url := fmt.Sprintf("/api/v1/organizations/%s/step-type-registry", orgID)
		req := httptest.NewRequest(http.MethodPost, url, bytes.NewBuffer(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		// Huma returns 422 for enum validation failures
		assert.Equal(t, http.StatusUnprocessableEntity, w.Code)
	})

	t.Run("Non-required input without default should fail", func(t *testing.T) {
		payload := dto.CreateStepTypeRegistryRequestModel{
			Name:    "custom.bad-default",
			Version: "v1",
			Type:    "RunDockerContainerV1",
			EntrySpec: dto.StepTypeEntrySpec{
				InputDefinition: []dto.StepInputDefinition{
					{
						Name:     "optional",
						Type:     "string",
						Required: false,
						// No default!
					},
				},
				Spec: dto.NewStepSpec(dto.RunDockerContainerV1Spec{
					Type:        "RunDockerContainerV1",
					DockerImage: "alpine:latest",
				}),
			},
		}

		body, _ := json.Marshal(payload)
		url := fmt.Sprintf("/api/v1/organizations/%s/step-type-registry", orgID)
		req := httptest.NewRequest(http.MethodPost, url, bytes.NewBuffer(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		assert.Equal(t, http.StatusBadRequest, w.Code)
	})

	t.Run("Create and retrieve step type with renderable fields", func(t *testing.T) {
		// Create a step type with renderable fields
		payload := dto.CreateStepTypeRegistryRequestModel{
			Name:    "custom.with-renderable",
			Version: "v1",
			Type:    "RunDockerContainerV1",
			EntrySpec: dto.StepTypeEntrySpec{
				InputDefinition: []dto.StepInputDefinition{
					{
						Name:       "tag",
						Type:       "string",
						Required:   true,
						Renderable: true, // This should be used for rendering
					},
					{
						Name:       "api_key",
						Type:       "string",
						Required:   true,
						Renderable: false, // This should NOT be used for rendering
					},
				},
				Spec: dto.NewStepSpec(dto.RunDockerContainerV1Spec{
					Type:        "RunDockerContainerV1",
					DockerImage: "ubuntu:{{tag}}",
				}),
			},
		}

		body, _ := json.Marshal(payload)
		url := fmt.Sprintf("/api/v1/organizations/%s/step-type-registry", orgID)
		req := httptest.NewRequest(http.MethodPost, url, bytes.NewBuffer(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		assert.Equal(t, http.StatusCreated, w.Code)

		var result dto.StepTypeRegistryDetailResponseModel
		err := json.NewDecoder(w.Body).Decode(&result)
		require.NoError(t, err)

		// Verify renderable fields are stored and retrieved correctly
		assert.Len(t, result.EntrySpec.InputDefinition, 2)
		assert.Equal(t, "tag", result.EntrySpec.InputDefinition[0].Name)
		assert.True(t, result.EntrySpec.InputDefinition[0].Renderable, "tag should be renderable")
		assert.Equal(t, "api_key", result.EntrySpec.InputDefinition[1].Name)
		assert.False(t, result.EntrySpec.InputDefinition[1].Renderable, "api_key should not be renderable")

		// Verify we can retrieve it again and still have the renderable field
		getURL := fmt.Sprintf("/api/v1/organizations/%s/step-type-registry/%s", orgID, result.ID)
		getReq := httptest.NewRequest(http.MethodGet, getURL, nil)
		getW := httptest.NewRecorder()
		router.ServeHTTP(getW, getReq)

		assert.Equal(t, http.StatusOK, getW.Code)

		var getResult dto.StepTypeRegistryDetailResponseModel
		err = json.NewDecoder(getW.Body).Decode(&getResult)
		require.NoError(t, err)

		assert.True(t, getResult.EntrySpec.InputDefinition[0].Renderable, "tag should still be renderable after retrieval")
		assert.False(t, getResult.EntrySpec.InputDefinition[1].Renderable, "api_key should still not be renderable after retrieval")
	})

	t.Run("Update step type and preserve renderable fields", func(t *testing.T) {
		// First create a step type
		createPayload := dto.CreateStepTypeRegistryRequestModel{
			Name:    "custom.update-renderable",
			Version: "v1",
			Type:    "RunDockerContainerV1",
			EntrySpec: dto.StepTypeEntrySpec{
				InputDefinition: []dto.StepInputDefinition{
					{
						Name:       "version",
						Type:       "string",
						Required:   true,
						Renderable: true,
					},
				},
				Spec: dto.NewStepSpec(dto.RunDockerContainerV1Spec{
					Type:        "RunDockerContainerV1",
					DockerImage: "node:{{version}}",
				}),
			},
		}

		body, _ := json.Marshal(createPayload)
		url := fmt.Sprintf("/api/v1/organizations/%s/step-type-registry", orgID)
		req := httptest.NewRequest(http.MethodPost, url, bytes.NewBuffer(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		assert.Equal(t, http.StatusCreated, w.Code)

		var createResult dto.StepTypeRegistryDetailResponseModel
		err := json.NewDecoder(w.Body).Decode(&createResult)
		require.NoError(t, err)

		// Now update it with new input definitions
		updatePayload := dto.UpdateStepTypeRegistryRequestModel{
			EntrySpec: dto.StepTypeEntrySpec{
				InputDefinition: []dto.StepInputDefinition{
					{
						Name:       "version",
						Type:       "string",
						Required:   true,
						Renderable: true,
					},
					{
						Name:         "port",
						Type:         "number",
						Required:     false,
						DefaultValue: 8080.0,
						Renderable:   false,
					},
				},
				Spec: dto.NewStepSpec(dto.RunDockerContainerV1Spec{
					Type:        "RunDockerContainerV1",
					DockerImage: "node:{{version}}",
				}),
			},
		}

		updateBody, _ := json.Marshal(updatePayload)
		updateURL := fmt.Sprintf("/api/v1/organizations/%s/step-type-registry/%s", orgID, createResult.ID)
		updateReq := httptest.NewRequest(http.MethodPut, updateURL, bytes.NewBuffer(updateBody))
		updateReq.Header.Set("Content-Type", "application/json")
		updateReq.Header.Set("If-Match", currentETag(t, router, updateURL))
		updateW := httptest.NewRecorder()
		router.ServeHTTP(updateW, updateReq)

		assert.Equal(t, http.StatusOK, updateW.Code)

		var updateResult dto.StepTypeRegistryDetailResponseModel
		err = json.NewDecoder(updateW.Body).Decode(&updateResult)
		require.NoError(t, err)

		// Verify renderable fields are preserved after update
		assert.Len(t, updateResult.EntrySpec.InputDefinition, 2)
		assert.True(t, updateResult.EntrySpec.InputDefinition[0].Renderable, "version should be renderable")
		assert.False(t, updateResult.EntrySpec.InputDefinition[1].Renderable, "port should not be renderable")
	})
}

func TestStepTypeRegistryRunArgoWorkflowV1E2E(t *testing.T) {
	router, orgID, cleanup := setupStepTypeRegistryRouter(t)
	defer cleanup()

	var createdID uuid.UUID

	t.Run("Create RunArgoWorkflowV1 step type", func(t *testing.T) {
		// Using the Argo Workflows hello-world example structure
		workflowMetadata := map[string]interface{}{
			"generateName": "hello-world-",
			"labels": map[string]interface{}{
				"workflows.argoproj.io/archive-strategy": "false",
			},
			"annotations": map[string]interface{}{
				"workflows.argoproj.io/description": "This is a simple hello world example.",
			},
		}

		workflowSpec := map[string]interface{}{
			"entrypoint": "hello-world",
			"templates": []interface{}{
				map[string]interface{}{
					"name": "hello-world",
					"container": map[string]interface{}{
						"image":   "busybox",
						"command": []interface{}{"echo"},
						"args":    []interface{}{"hello world"},
					},
				},
			},
		}

		payload := dto.CreateStepTypeRegistryRequestModel{
			Name:    "custom.argo-hello-world",
			Version: "v1",
			Type:    "RunArgoWorkflowV1",
			EntrySpec: dto.StepTypeEntrySpec{
				InputDefinition: []dto.StepInputDefinition{
					{
						Name:     "message",
						Type:     "string",
						Required: true,
					},
					{
						Name:         "namespace",
						Type:         "string",
						Required:     false,
						DefaultValue: "default",
						Renderable:   true,
					},
				},
				Spec: dto.NewStepSpec(dto.RunArgoWorkflowV1Spec{
					Type:             "RunArgoWorkflowV1",
					WorkflowMetadata: workflowMetadata,
					WorkflowSpec:     workflowSpec,
				}),
			},
		}

		body, _ := json.Marshal(payload)
		url := fmt.Sprintf("/api/v1/organizations/%s/step-type-registry", orgID)
		req := httptest.NewRequest(http.MethodPost, url, bytes.NewBuffer(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		assert.Equal(t, http.StatusCreated, w.Code)

		var result dto.StepTypeRegistryDetailResponseModel
		err := json.NewDecoder(w.Body).Decode(&result)
		require.NoError(t, err)

		createdID = result.ID

		assert.NotEqual(t, uuid.Nil, result.ID)
		assert.Equal(t, "custom.argo-hello-world", result.Name)
		assert.Equal(t, "v1", result.Version)
		assert.Equal(t, dto.StepTypeRunArgoWorkflowV1, result.Type)
		assert.Len(t, result.EntrySpec.InputDefinition, 2)
		assert.Equal(t, "message", result.EntrySpec.InputDefinition[0].Name)
		assert.Equal(t, "string", result.EntrySpec.InputDefinition[0].Type)
		assert.True(t, result.EntrySpec.InputDefinition[0].Required)
		assert.Equal(t, "namespace", result.EntrySpec.InputDefinition[1].Name)
		assert.Equal(t, "string", result.EntrySpec.InputDefinition[1].Type)
		assert.False(t, result.EntrySpec.InputDefinition[1].Required)
		assert.Equal(t, "default", result.EntrySpec.InputDefinition[1].DefaultValue)
		assert.True(t, result.EntrySpec.InputDefinition[1].Renderable)

		// Verify spec structure
		spec, ok := result.EntrySpec.Spec.Value().(map[string]interface{})
		require.True(t, ok, "spec should be a map")

		// Verify workflowMetadata
		workflowMetadataResult, ok := spec["workflowMetadata"].(map[string]interface{})
		require.True(t, ok, "workflowMetadata should be a map")
		assert.Equal(t, "hello-world-", workflowMetadataResult["generateName"])

		// Verify workflowSpec
		workflowSpecResult, ok := spec["workflowSpec"].(map[string]interface{})
		require.True(t, ok, "workflowSpec should be a map")
		assert.Equal(t, "hello-world", workflowSpecResult["entrypoint"])

		// Verify templates array exists
		templates, ok := workflowSpecResult["templates"].([]interface{})
		require.True(t, ok, "templates should be an array")
		assert.Len(t, templates, 1)

		// Verify first template structure
		template, ok := templates[0].(map[string]interface{})
		require.True(t, ok, "template should be a map")
		assert.Equal(t, "hello-world", template["name"])

		// Verify container in template
		container, ok := template["container"].(map[string]interface{})
		require.True(t, ok, "container should be a map")
		assert.Equal(t, "busybox", container["image"])
	})

	t.Run("Get RunArgoWorkflowV1 step type by ID", func(t *testing.T) {
		url := fmt.Sprintf("/api/v1/organizations/%s/step-type-registry/%s", orgID, createdID)
		req := httptest.NewRequest(http.MethodGet, url, nil)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		assert.Equal(t, http.StatusOK, w.Code)

		var result dto.StepTypeRegistryDetailResponseModel
		err := json.NewDecoder(w.Body).Decode(&result)
		require.NoError(t, err)

		assert.Equal(t, createdID, result.ID)
		assert.Equal(t, "custom.argo-hello-world", result.Name)
		assert.Equal(t, dto.StepTypeRunArgoWorkflowV1, result.Type)
		assert.Len(t, result.EntrySpec.InputDefinition, 2)

		// Verify spec is still correct after retrieval
		spec, ok := result.EntrySpec.Spec.Value().(map[string]interface{})
		require.True(t, ok, "spec should be a map")
		assert.NotNil(t, spec["workflowMetadata"])
		assert.NotNil(t, spec["workflowSpec"])
	})

	t.Run("List includes RunArgoWorkflowV1 step type", func(t *testing.T) {
		url := fmt.Sprintf("/api/v1/organizations/%s/step-type-registry", orgID)
		req := httptest.NewRequest(http.MethodGet, url, nil)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		assert.Equal(t, http.StatusOK, w.Code)

		var result []dto.StepTypeRegistryListResponseModel
		err := json.NewDecoder(w.Body).Decode(&result)
		require.NoError(t, err)

		// Find our RunArgoWorkflowV1 step type in the list
		var found bool
		for _, item := range result {
			if item.ID == createdID {
				found = true
				assert.Equal(t, "custom.argo-hello-world", item.Name)
				assert.Equal(t, dto.StepTypeRunArgoWorkflowV1, item.Type)
				break
			}
		}
		assert.True(t, found, "should find the RunArgoWorkflowV1 step type in the list")
	})

	t.Run("Update RunArgoWorkflowV1 spec", func(t *testing.T) {
		// Update with a modified workflow spec
		updatedWorkflowSpec := map[string]interface{}{
			"entrypoint": "hello-world-updated",
			"templates": []interface{}{
				map[string]interface{}{
					"name": "hello-world-updated",
					"container": map[string]interface{}{
						"image":   "alpine:latest",
						"command": []interface{}{"echo"},
						"args":    []interface{}{"hello updated world"},
					},
				},
			},
		}

		payload := dto.UpdateStepTypeRegistryRequestModel{
			EntrySpec: dto.StepTypeEntrySpec{
				InputDefinition: []dto.StepInputDefinition{
					{
						Name:     "message",
						Type:     "string",
						Required: true,
					},
					{
						Name:         "namespace",
						Type:         "string",
						Required:     false,
						DefaultValue: "default",
						Renderable:   true,
					},
				},
				Spec: dto.NewStepSpec(dto.RunArgoWorkflowV1Spec{
					Type: "RunArgoWorkflowV1",
					WorkflowMetadata: map[string]interface{}{
						"generateName": "hello-world-updated-",
					},
					WorkflowSpec: updatedWorkflowSpec,
				}),
			},
		}

		body, _ := json.Marshal(payload)
		url := fmt.Sprintf("/api/v1/organizations/%s/step-type-registry/%s", orgID, createdID)
		req := httptest.NewRequest(http.MethodPut, url, bytes.NewBuffer(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("If-Match", currentETag(t, router, url))
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		assert.Equal(t, http.StatusOK, w.Code)

		var result dto.StepTypeRegistryDetailResponseModel
		err := json.NewDecoder(w.Body).Decode(&result)
		require.NoError(t, err)

		// Verify the spec was updated
		spec, ok := result.EntrySpec.Spec.Value().(map[string]interface{})
		require.True(t, ok, "spec should be a map")

		workflowMetadata, ok := spec["workflowMetadata"].(map[string]interface{})
		require.True(t, ok, "workflowMetadata should be a map")
		assert.Equal(t, "hello-world-updated-", workflowMetadata["generateName"])

		workflowSpec, ok := spec["workflowSpec"].(map[string]interface{})
		require.True(t, ok, "workflowSpec should be a map")
		assert.Equal(t, "hello-world-updated", workflowSpec["entrypoint"])
	})

	t.Run("Create RunArgoWorkflowV1 with complex workflow", func(t *testing.T) {
		// Create a more complex workflow with parameters and multiple steps
		complexWorkflowSpec := map[string]interface{}{
			"entrypoint": "main",
			"arguments": map[string]interface{}{
				"parameters": []interface{}{
					map[string]interface{}{
						"name":  "message",
						"value": "{{inputs.message}}",
					},
				},
			},
			"templates": []interface{}{
				map[string]interface{}{
					"name": "main",
					"steps": []interface{}{
						[]interface{}{
							map[string]interface{}{
								"name":     "step1",
								"template": "print-message",
							},
						},
						[]interface{}{
							map[string]interface{}{
								"name":     "step2",
								"template": "print-message",
							},
						},
					},
				},
				map[string]interface{}{
					"name": "print-message",
					"container": map[string]interface{}{
						"image":   "busybox",
						"command": []interface{}{"echo"},
						"args":    []interface{}{"{{workflow.parameters.message}}"},
					},
				},
			},
		}

		payload := dto.CreateStepTypeRegistryRequestModel{
			Name:    "custom.argo-complex",
			Version: "v1",
			Type:    "RunArgoWorkflowV1",
			EntrySpec: dto.StepTypeEntrySpec{
				InputDefinition: []dto.StepInputDefinition{
					{
						Name:       "message",
						Type:       "string",
						Required:   true,
						Renderable: true,
					},
				},
				Spec: dto.NewStepSpec(dto.RunArgoWorkflowV1Spec{
					Type: "RunArgoWorkflowV1",
					WorkflowMetadata: map[string]interface{}{
						"generateName": "complex-workflow-",
					},
					WorkflowSpec: complexWorkflowSpec,
				}),
			},
		}

		body, _ := json.Marshal(payload)
		url := fmt.Sprintf("/api/v1/organizations/%s/step-type-registry", orgID)
		req := httptest.NewRequest(http.MethodPost, url, bytes.NewBuffer(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		assert.Equal(t, http.StatusCreated, w.Code)

		var result dto.StepTypeRegistryDetailResponseModel
		err := json.NewDecoder(w.Body).Decode(&result)
		require.NoError(t, err)

		assert.Equal(t, "custom.argo-complex", result.Name)
		assert.Equal(t, dto.StepTypeRunArgoWorkflowV1, result.Type)

		// Verify the complex spec structure
		spec, ok := result.EntrySpec.Spec.Value().(map[string]interface{})
		require.True(t, ok, "spec should be a map")

		workflowSpec, ok := spec["workflowSpec"].(map[string]interface{})
		require.True(t, ok, "workflowSpec should be a map")

		templates, ok := workflowSpec["templates"].([]interface{})
		require.True(t, ok, "templates should be an array")
		assert.Len(t, templates, 2, "should have 2 templates")
	})
}

// TestStepTypeRegistryTimeoutE2E covers the timeout a step type sets for its
// own steps: it survives a round trip through the API, and a negative one is
// refused.
func TestStepTypeRegistryTimeoutE2E(t *testing.T) {
	router, orgID, cleanup := setupStepTypeRegistryRouter(t)
	defer cleanup()

	url := fmt.Sprintf("/api/v1/organizations/%s/step-type-registry", orgID)
	post := func(t *testing.T, name string, spec dto.StepSpec) *httptest.ResponseRecorder {
		t.Helper()
		payload := dto.CreateStepTypeRegistryRequestModel{
			Name:      name,
			Version:   "v1",
			Type:      "RunKubernetesPodV1",
			EntrySpec: dto.StepTypeEntrySpec{InputDefinition: []dto.StepInputDefinition{}, Spec: spec},
		}
		body, _ := json.Marshal(payload)
		req := httptest.NewRequest(http.MethodPost, url, bytes.NewBuffer(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		return w
	}

	podSpec := map[string]interface{}{
		"containers": []interface{}{map[string]interface{}{"name": "main", "image": "alpine"}},
	}

	t.Run("a timeout is kept", func(t *testing.T) {
		w := post(t, "custom.slow-pod", dto.NewStepSpec(dto.RunKubernetesPodV1Spec{
			Type:    "RunKubernetesPodV1",
			PodSpec: podSpec,
			Timeout: 1800,
		}))
		require.Equal(t, http.StatusCreated, w.Code, "body: %s", w.Body.String())

		var result dto.StepTypeRegistryDetailResponseModel
		require.NoError(t, json.NewDecoder(w.Body).Decode(&result))

		spec, ok := result.EntrySpec.Spec.Value().(map[string]interface{})
		require.True(t, ok, "spec should be a map")
		assert.Equal(t, float64(1800), spec["timeout"])
	})

	t.Run("a step type without a timeout leaves it to the satellite", func(t *testing.T) {
		w := post(t, "custom.default-pod", dto.NewStepSpec(dto.RunKubernetesPodV1Spec{
			Type:    "RunKubernetesPodV1",
			PodSpec: podSpec,
		}))
		require.Equal(t, http.StatusCreated, w.Code, "body: %s", w.Body.String())

		var result dto.StepTypeRegistryDetailResponseModel
		require.NoError(t, json.NewDecoder(w.Body).Decode(&result))

		spec, ok := result.EntrySpec.Spec.Value().(map[string]interface{})
		require.True(t, ok, "spec should be a map")
		assert.NotContains(t, spec, "timeout")
	})

	t.Run("a negative timeout is refused", func(t *testing.T) {
		w := post(t, "custom.negative-pod", dto.NewStepSpec(dto.RunKubernetesPodV1Spec{
			Type:    "RunKubernetesPodV1",
			PodSpec: podSpec,
			Timeout: -1,
		}))
		assert.Equal(t, http.StatusUnprocessableEntity, w.Code, "body: %s", w.Body.String())
	})

	t.Run("a docker step type sets its timeout the same way", func(t *testing.T) {
		docker := func(t *testing.T, name string, timeout int) *httptest.ResponseRecorder {
			t.Helper()
			payload := dto.CreateStepTypeRegistryRequestModel{
				Name:    name,
				Version: "v1",
				Type:    "RunDockerContainerV1",
				EntrySpec: dto.StepTypeEntrySpec{
					InputDefinition: []dto.StepInputDefinition{},
					Spec: dto.NewStepSpec(dto.RunDockerContainerV1Spec{
						Type:        "RunDockerContainerV1",
						DockerImage: "alpine",
						Timeout:     timeout,
					}),
				},
			}
			body, _ := json.Marshal(payload)
			req := httptest.NewRequest(http.MethodPost, url, bytes.NewBuffer(body))
			req.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()
			router.ServeHTTP(w, req)
			return w
		}

		w := docker(t, "custom.slow-container", 1800)
		require.Equal(t, http.StatusCreated, w.Code, "body: %s", w.Body.String())

		var result dto.StepTypeRegistryDetailResponseModel
		require.NoError(t, json.NewDecoder(w.Body).Decode(&result))
		spec, ok := result.EntrySpec.Spec.Value().(map[string]interface{})
		require.True(t, ok, "spec should be a map")
		assert.Equal(t, float64(1800), spec["timeout"])

		assert.Equal(t, http.StatusUnprocessableEntity, docker(t, "custom.negative-container", -1).Code)
	})
}
