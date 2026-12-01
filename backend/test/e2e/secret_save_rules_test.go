package e2e

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"launchbay/internal/dto"
	"launchbay/internal/handler"
	"launchbay/internal/repository"
	"launchbay/internal/secrets"
	"launchbay/internal/service"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humachi"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// saveFixture serves the step-sequence save endpoint with the secret rules
// wired in, plus a registry step type that declares a secret input.
type saveFixture struct {
	*secretFixture
	savePath string
}

func setupSaveFixture(t *testing.T, extraTypes map[string]secrets.TypeDefinition, extraBackends []secrets.InstanceConfig) (*saveFixture, func()) {
	t.Helper()
	fixture, cleanup := setupSecretFixtureWithBackends(t, envDimensions(), extraTypes, extraBackends)
	client := fixture.client
	ctx := context.Background()

	// A satellite-run step type with one ordinary input and one that holds a
	// secret, as a step type author would declare it.
	_, err := client.StepTypeRegistry.Create().
		SetPublicID(uuid.New()).
		SetName("registry.docker").
		SetVersion("v1").
		SetType("RunDockerContainerV1").
		SetInputDefinition([]map[string]interface{}{
			{"name": "url", "type": "string", "required": true},
			{"name": "password", "type": "string", "required": false, "kind": "secret"},
		}).
		SetSpec(map[string]interface{}{"dockerImage": "alpine:3"}).
		SetOrganizationID(fixture.org.ID).
		Save(ctx)
	require.NoError(t, err)

	orgRepo := repository.NewOrganizationRepository(client)
	stepTypeRegistryService := service.NewStepTypeRegistryService(repository.NewStepTypeRegistryRepository(client), orgRepo)
	applicationService := service.NewApplicationService(
		repository.NewApplicationRepository(client),
		repository.NewApplicationGroupRepository(client),
		repository.NewDimensionGroupRepository(client),
		orgRepo,
		repository.NewApplicationCurrentVersionRepository(client),
		repository.NewVersionRepository(client),
		repository.NewDeployRepository(client),
		nil,
	)

	router := chi.NewMux()
	router.Use(MockAuthMiddleware(t, client))
	api := humachi.New(router, huma.DefaultConfig("LaunchBay API", "0.0.1"))
	group := huma.NewGroup(api, "/api/v1")
	handler.NewSecretHandler(fixture.svc).RegisterRoutes(group)
	schemaService := service.NewStepSequenceSchemaService(stepTypeRegistryService)
	handler.NewApplicationHandler(applicationService, schemaService, service.NewStepSequenceService(applicationService, schemaService, fixture.svc)).RegisterRoutes(group)
	handler.NewTargetVariablesHandler(service.NewTargetVariablesService(
		orgRepo, repository.NewApplicationGroupRepository(client), repository.NewApplicationRepository(client), fixture.svc,
	)).RegisterRoutes(group)
	fixture.router = router

	return &saveFixture{
		secretFixture: fixture,
		savePath: fmt.Sprintf("/api/v1/organizations/%s/application-groups/%s/applications/%s/step-sequence-definition",
			fixture.org.PublicID, fixture.appGroup.PublicID, fixture.app.PublicID),
	}, cleanup
}

// variablesPath is the application's target variables.
func (f *saveFixture) variablesPath() string {
	return strings.TrimSuffix(f.savePath, "/step-sequence-definition") + "/target-variables"
}

// saveVariables replaces the application's target variables.
func (f *saveFixture) saveVariables(t *testing.T, variables ...any) *httptest.ResponseRecorder {
	t.Helper()
	return f.do(t, http.MethodPut, f.variablesPath(), map[string]any{"variables": variables})
}

// save saves a step sequence built around the given steps, over whatever is
// stored now.
func (f *saveFixture) save(t *testing.T, steps ...map[string]interface{}) *httptest.ResponseRecorder {
	t.Helper()
	entries := make([]interface{}, len(steps))
	for i, step := range steps {
		entries[i] = step
	}
	return f.put(t, f.read(t).Header().Get("ETag"), "", dto.UpdateStepSequenceDefinitionRequestModel{
		StepSequenceDefinition: map[string]interface{}{
			"type": "StepSequence/v1",
			"name": "test",
			"spec": map[string]interface{}{
				"deploy": map[string]interface{}{
					"hooks": map[string]interface{}{
						"execute": map[string]interface{}{"steps": entries},
					},
				},
			},
		},
	})
}

func dockerStep(spec map[string]interface{}) map[string]interface{} {
	return map[string]interface{}{"name": "run", "type": "registry.docker", "spec": spec}
}

func logStep(message string) map[string]interface{} {
	return map[string]interface{}{"name": "log", "type": "stdlib.log", "spec": map[string]interface{}{"message": message}}
}

func TestSaveRules_AcceptsAValidSequence(t *testing.T) {
	fixture, cleanup := setupSaveFixture(t, nil, nil)
	defer cleanup()

	require.Equal(t, http.StatusCreated, fixture.create(t,
		dto.CreateSecretRequestModel{Name: "DB_PASSWORD", Value: "hunter2"}).Code)

	recorder := fixture.save(t, dockerStep(map[string]interface{}{
		"url":      "postgres://app:{{ secrets.DB_PASSWORD }}@db",
		"password": "{{ secrets.DB_PASSWORD }}",
	}))
	assert.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
}

func TestSaveRules_RejectsAReferenceInAnIfCondition(t *testing.T) {
	fixture, cleanup := setupSaveFixture(t, nil, nil)
	defer cleanup()

	step := dockerStep(map[string]interface{}{"url": "x"})
	step["if"] = "{{ secrets.FLAG }} == 'on'"

	recorder := fixture.save(t, step)
	require.Equal(t, http.StatusBadRequest, recorder.Code, recorder.Body.String())
	assert.Contains(t, recorder.Body.String(), "FLAG")
	assert.Contains(t, recorder.Body.String(), "condition")
}

func TestSaveRules_RejectsAReferenceInAnInputDefault(t *testing.T) {
	fixture, cleanup := setupSaveFixture(t, nil, nil)
	defer cleanup()

	recorder := fixture.put(t, fixture.read(t).Header().Get("ETag"), "", dto.UpdateStepSequenceDefinitionRequestModel{
		StepSequenceDefinition: map[string]interface{}{
			"type": "StepSequence/v1",
			"name": "test",
			"spec": map[string]interface{}{
				"deploy": map[string]interface{}{
					"inputs": []interface{}{
						map[string]interface{}{"name": "token", "type": "string", "default": "{{ secrets.API_TOKEN }}"},
					},
					"hooks": map[string]interface{}{
						"execute": map[string]interface{}{"steps": []interface{}{logStep("hi")}},
					},
				},
			},
		},
	})

	require.Equal(t, http.StatusBadRequest, recorder.Code, recorder.Body.String())
	assert.Contains(t, recorder.Body.String(), "API_TOKEN")
	assert.Contains(t, recorder.Body.String(), "default")
}

// TestSaveRules_RejectsALiteralInASecretInput is the structural stop on
// pasting a credential into a step sequence.
func TestSaveRules_RejectsALiteralInASecretInput(t *testing.T) {
	fixture, cleanup := setupSaveFixture(t, nil, nil)
	defer cleanup()

	recorder := fixture.save(t, dockerStep(map[string]interface{}{"url": "x", "password": "hunter2"}))

	require.Equal(t, http.StatusBadRequest, recorder.Code, recorder.Body.String())
	assert.Contains(t, recorder.Body.String(), "password")
	assert.Contains(t, recorder.Body.String(), "{{ secrets.NAME }}")
	assert.NotContains(t, recorder.Body.String(), "hunter2", "the refusal must not echo what was typed")
}

func TestSaveRules_RejectsAMalformedMention(t *testing.T) {
	fixture, cleanup := setupSaveFixture(t, nil, nil)
	defer cleanup()

	recorder := fixture.save(t, dockerStep(map[string]interface{}{"url": `{{ secrets["DB_PASSWORD"] }}`}))

	require.Equal(t, http.StatusBadRequest, recorder.Code, recorder.Body.String())
	assert.Contains(t, recorder.Body.String(), "{{ secrets.NAME }}")
}

// TestSaveRules_WorkerRunStepsNeedACentralizedBackend: a stdlib step runs
// inside Launchbay, which cannot read a backend only a satellite can reach.
func TestSaveRules_WorkerRunStepsNeedACentralizedBackend(t *testing.T) {
	store := newRecordingBackend()
	fixture, cleanup := setupSaveFixture(t, backendCatalogue(store), []secrets.InstanceConfig{{Name: "tenant", Type: "satellite-only"}})
	defer cleanup()

	require.Equal(t, http.StatusCreated, fixture.create(t, dto.CreateSecretRequestModel{
		Name: "CLUSTER_KEY", Backend: "tenant", BackendKey: "ns/name/key",
	}).Code)

	t.Run("in a stdlib step it is refused", func(t *testing.T) {
		recorder := fixture.save(t, logStep("key is {{ secrets.CLUSTER_KEY }}"))
		require.Equal(t, http.StatusBadRequest, recorder.Code, recorder.Body.String())
		assert.Contains(t, recorder.Body.String(), "CLUSTER_KEY")
		assert.Contains(t, recorder.Body.String(), "runs in Launchbay")
	})

	t.Run("in a satellite step it is fine", func(t *testing.T) {
		recorder := fixture.save(t, dockerStep(map[string]interface{}{"url": "{{ secrets.CLUSTER_KEY }}"}))
		assert.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	})

	t.Run("a centralized secret is fine in a stdlib step", func(t *testing.T) {
		require.Equal(t, http.StatusCreated, fixture.create(t,
			dto.CreateSecretRequestModel{Name: "DB_PASSWORD", Value: "hunter2"}).Code)

		recorder := fixture.save(t, logStep("pw is {{ secrets.DB_PASSWORD }}"))
		assert.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	})
}

// TestSaveRules_TheSchemaMarksSecretInputs: the published schema is what an
// editor reads, so a secret input has to be visible there too.
func TestSaveRules_TheSchemaMarksSecretInputs(t *testing.T) {
	fixture, cleanup := setupSaveFixture(t, nil, nil)
	defer cleanup()

	path := fmt.Sprintf("/api/v1/organizations/%s/step-sequence-schema", fixture.org.PublicID)
	recorder := fixture.do(t, http.MethodGet, path, nil)
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())

	body := recorder.Body.String()
	assert.Contains(t, body, "x-launchbay-kind")
	assert.Contains(t, body, "Holds a secret; write {{ secrets.NAME }}")
}

// Secret-valued target variables: {{ vars.X }} where X's entries name
// secrets is a secret reference to these rules, and a literal-valued one is a
// plain value. See adr/target-variables/one-variable-model.md.

// secretVariable is a target variable whose entries name the given secrets,
// the first as the default and the second, if any, for prod.
func secretVariable(name string, secretNames ...string) map[string]any {
	entries := []any{map[string]any{"secret": secretNames[0]}}
	for _, secretName := range secretNames[1:] {
		entries = append(entries, map[string]any{"secret": secretName, "dimensions": map[string]any{"environment": []string{"prod"}}})
	}
	return map[string]any{"name": name, "entries": entries}
}

// literalVariable is a target variable with one literal entry.
func literalVariable(name, value string) map[string]any {
	return map[string]any{"name": name, "entries": []any{map[string]any{"value": value}}}
}

func TestSaveRules_ASecretInputTakesASecretValuedTargetVariable(t *testing.T) {
	fixture, cleanup := setupSaveFixture(t, nil, nil)
	defer cleanup()
	require.Equal(t, http.StatusCreated, fixture.create(t,
		dto.CreateSecretRequestModel{Name: "DB_PASSWORD", Value: "hunter2"}).Code)
	require.Equal(t, http.StatusOK, fixture.saveVariables(t,
		secretVariable("db_password", "DB_PASSWORD"), literalVariable("db_host", "db.internal")).Code)

	t.Run("a secret-valued target variable is accepted", func(t *testing.T) {
		recorder := fixture.save(t, dockerStep(map[string]interface{}{"url": "x", "password": "{{ vars.db_password }}"}))
		assert.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	})

	t.Run("a literal-valued target variable is refused as a literal is", func(t *testing.T) {
		recorder := fixture.save(t, dockerStep(map[string]interface{}{"url": "x", "password": "{{ vars.db_host }}"}))
		require.Equal(t, http.StatusBadRequest, recorder.Code, recorder.Body.String())
		body := recorder.Body.String()
		assert.Contains(t, body, `input \"password\" of step type \"registry.docker\" holds a secret and must reference one`)
		assert.Contains(t, body, `target variable db_host holds literal values`)
		assert.Contains(t, body, `step \"run\"`)
	})
}

func TestSaveRules_ASecretValuedTargetVariableIsRefusedWhereASecretIs(t *testing.T) {
	fixture, cleanup := setupSaveFixture(t, nil, nil)
	defer cleanup()
	require.Equal(t, http.StatusCreated, fixture.create(t,
		dto.CreateSecretRequestModel{Name: "FLAG", Value: "on"}).Code)
	require.Equal(t, http.StatusOK, fixture.saveVariables(t,
		secretVariable("flag", "FLAG"), literalVariable("mode", "fast")).Code)

	t.Run("in a step condition", func(t *testing.T) {
		step := dockerStep(map[string]interface{}{"url": "x"})
		step["if"] = "{{ vars.flag }} == 'on'"
		recorder := fixture.save(t, step)
		require.Equal(t, http.StatusBadRequest, recorder.Code, recorder.Body.String())
		assert.Contains(t, recorder.Body.String(),
			`target variable flag names secrets and is used in the condition of step \"run\"`)
	})

	t.Run("in an input default", func(t *testing.T) {
		recorder := fixture.put(t, fixture.read(t).Header().Get("ETag"), "", dto.UpdateStepSequenceDefinitionRequestModel{
			StepSequenceDefinition: map[string]interface{}{
				"type": "StepSequence/v1",
				"name": "test",
				"spec": map[string]interface{}{
					"deploy": map[string]interface{}{
						"inputs": []interface{}{
							map[string]interface{}{"name": "token", "type": "string", "default": "{{ vars.flag }}"},
						},
						"hooks": map[string]interface{}{
							"execute": map[string]interface{}{"steps": []interface{}{logStep("hi")}},
						},
					},
				},
			},
		})
		require.Equal(t, http.StatusBadRequest, recorder.Code, recorder.Body.String())
		assert.Contains(t, recorder.Body.String(),
			"target variable flag names secrets and is used in an input default at spec.deploy.inputs[0].default")
	})

	t.Run("a literal-valued one is a plain value in either", func(t *testing.T) {
		step := dockerStep(map[string]interface{}{"url": "x"})
		step["if"] = "{{ vars.mode }} == 'fast'"
		recorder := fixture.save(t, step)
		assert.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	})

	t.Run("in an ordinary input it is allowed", func(t *testing.T) {
		recorder := fixture.save(t, dockerStep(map[string]interface{}{"url": "https://user:{{ vars.flag }}@host"}))
		assert.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	})
}

// TestSaveRules_AWorkerRunStepNeedsEveryEntrysSecretCentralized: which entry
// applies depends on the deploy target, unknown at save time, so every secret
// the entries name must be one the worker can read.
func TestSaveRules_AWorkerRunStepNeedsEveryEntrysSecretCentralized(t *testing.T) {
	store := newRecordingBackend()
	fixture, cleanup := setupSaveFixture(t, backendCatalogue(store), []secrets.InstanceConfig{{Name: "tenant", Type: "satellite-only"}})
	defer cleanup()

	require.Equal(t, http.StatusCreated, fixture.create(t,
		dto.CreateSecretRequestModel{Name: "DB_CREDS_1", Value: "creds-one"}).Code)
	require.Equal(t, http.StatusCreated, fixture.create(t, dto.CreateSecretRequestModel{
		Name: "DB_CREDS_2", Backend: "tenant", BackendKey: "ns/name/key",
	}).Code)

	t.Run("every entry centralized is accepted", func(t *testing.T) {
		require.Equal(t, http.StatusOK, fixture.saveVariables(t, secretVariable("db_creds", "DB_CREDS_1")).Code)
		recorder := fixture.save(t, logStep("creds are {{ vars.db_creds }}"))
		assert.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	})

	// Clear the step sequence so the target variables can change.
	require.Equal(t, http.StatusOK, fixture.save(t, logStep("hi")).Code)

	t.Run("an entry in a decentralized backend is refused, naming the entry", func(t *testing.T) {
		require.Equal(t, http.StatusOK, fixture.saveVariables(t, secretVariable("db_creds", "DB_CREDS_1", "DB_CREDS_2")).Code)
		recorder := fixture.save(t, logStep("creds are {{ vars.db_creds }}"))
		require.Equal(t, http.StatusBadRequest, recorder.Code, recorder.Body.String())
		body := recorder.Body.String()
		assert.Contains(t, body, `target variable db_creds, entry 2: names DB_CREDS_2, which comes from a backend only a satellite can read`)
		assert.Contains(t, body, `step \"log\"`)
		assert.Contains(t, body, "runs in Launchbay itself")
		assert.NotContains(t, body, "entry 1:", "the centralized entry is fine")
	})

	t.Run("in a satellite step it is fine", func(t *testing.T) {
		recorder := fixture.save(t, dockerStep(map[string]interface{}{"url": "{{ vars.db_creds }}"}))
		assert.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	})
}

// TestSaveRules_TargetVariablesCannotBreakTheSavedStepSequence: editing a
// target variable after the step sequence is not a way around the rules.
func TestSaveRules_TargetVariablesCannotBreakTheSavedStepSequence(t *testing.T) {
	store := newRecordingBackend()
	fixture, cleanup := setupSaveFixture(t, backendCatalogue(store), []secrets.InstanceConfig{{Name: "tenant", Type: "satellite-only"}})
	defer cleanup()
	require.Equal(t, http.StatusCreated, fixture.create(t,
		dto.CreateSecretRequestModel{Name: "DB_PASSWORD", Value: "hunter2"}).Code)
	require.Equal(t, http.StatusCreated, fixture.create(t, dto.CreateSecretRequestModel{
		Name: "CLUSTER_KEY", Backend: "tenant", BackendKey: "ns/name/key",
	}).Code)

	password := secretVariable("password", "DB_PASSWORD")
	flag := literalVariable("flag", "on")
	message := literalVariable("message", "hello")
	require.Equal(t, http.StatusOK, fixture.saveVariables(t, password, flag, message).Code)

	conditional := dockerStep(map[string]interface{}{"url": "x", "password": "{{ vars.password }}"})
	conditional["if"] = "{{ vars.flag }} == 'on'"
	require.Equal(t, http.StatusOK, fixture.save(t, conditional, logStep("{{ vars.message }}")).Code)

	refused := func(t *testing.T, variables ...any) string {
		t.Helper()
		recorder := fixture.saveVariables(t, variables...)
		require.Equal(t, http.StatusUnprocessableEntity, recorder.Code, recorder.Body.String())
		read := fixture.do(t, http.MethodGet, fixture.variablesPath(), nil)
		assert.Contains(t, read.Body.String(), `"name":"password","entries":[{"dimensions":{},"secret":"DB_PASSWORD"`, "nothing is saved")
		return recorder.Body.String()
	}

	t.Run("a secret input's variable turning literal is refused", func(t *testing.T) {
		body := refused(t, literalVariable("password", "hunter2"), flag, message)
		assert.Contains(t, body, `input \"password\" of step type \"registry.docker\" holds a secret and must reference one, but target variable password holds literal values`)
		assert.Contains(t, body, `step \"run\"`)
		assert.NotContains(t, body, "hunter2", "the refusal must not echo what was typed")
	})

	t.Run("the preview reports what saving would refuse", func(t *testing.T) {
		recorder := fixture.do(t, http.MethodPost, fixture.variablesPath()+"/preview",
			map[string]any{"variables": []any{literalVariable("password", "hunter2"), flag, message}})
		require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
		assert.Contains(t, recorder.Body.String(), `the step sequence would break: input \"password\"`)
	})

	t.Run("a condition's variable naming a secret is refused", func(t *testing.T) {
		body := refused(t, password, secretVariable("flag", "DB_PASSWORD"), message)
		assert.Contains(t, body, `target variable flag names secrets and is used in the condition of step \"run\"`)
	})

	t.Run("a worker-run step's variable naming a decentralized secret is refused", func(t *testing.T) {
		body := refused(t, password, flag, secretVariable("message", "DB_PASSWORD", "CLUSTER_KEY"))
		assert.Contains(t, body, `target variable message, entry 2: names CLUSTER_KEY`)
		assert.Contains(t, body, `step \"log\"`)
	})

	t.Run("a change that breaks nothing is saved", func(t *testing.T) {
		recorder := fixture.saveVariables(t, password, literalVariable("flag", "off"), secretVariable("message", "DB_PASSWORD"))
		assert.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	})
}

// TestSaveRules_AProblemTheStepSequenceAlreadyHasDoesNotStopAnEdit: only a
// problem the edit introduces refuses it, however the edit renumbers entries.
func TestSaveRules_AProblemTheStepSequenceAlreadyHasDoesNotStopAnEdit(t *testing.T) {
	store := newRecordingBackend()
	fixture, cleanup := setupSaveFixture(t, backendCatalogue(store), []secrets.InstanceConfig{{Name: "tenant", Type: "satellite-only"}})
	defer cleanup()
	require.Equal(t, http.StatusCreated, fixture.create(t,
		dto.CreateSecretRequestModel{Name: "DB_PASSWORD", Value: "hunter2"}).Code)
	require.Equal(t, http.StatusCreated, fixture.create(t, dto.CreateSecretRequestModel{
		Name: "CLUSTER_KEY", Backend: "tenant", BackendKey: "ns/name/key",
	}).Code)
	require.Equal(t, http.StatusOK, fixture.saveVariables(t,
		secretVariable("message", "DB_PASSWORD", "CLUSTER_KEY"), literalVariable("user", "app")).Code)

	// Saved before these rules existed: a log step reading a variable with an
	// entry in a decentralized backend, and a secret input reading literals.
	_, err := fixture.client.Application.UpdateOneID(fixture.app.ID).SetStepSequenceDefinition(map[string]interface{}{
		"type": "StepSequence/v1",
		"name": "test",
		"spec": map[string]interface{}{"deploy": map[string]interface{}{"hooks": map[string]interface{}{
			"execute": map[string]interface{}{"steps": []interface{}{
				logStep("{{ vars.message }}"),
				dockerStep(map[string]interface{}{"url": "x", "password": "{{ vars.user }}-{{ vars.other }}"}),
			}},
		}}},
	}).Save(context.Background())
	require.NoError(t, err)

	reordered := map[string]any{"name": "message", "entries": []any{
		map[string]any{"secret": "CLUSTER_KEY", "dimensions": map[string]any{"environment": []string{"prod"}}},
		map[string]any{"secret": "DB_PASSWORD"},
	}}
	recorder := fixture.saveVariables(t, reordered, literalVariable("user", "admin"), literalVariable("other", "x"))
	assert.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
}
