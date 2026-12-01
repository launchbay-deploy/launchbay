package e2e

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"launchbay/ent/satellitejob"
	"launchbay/internal/dto"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A reference to a template variable nothing provides is refused instead of
// rendering as an empty string: when the step sequence is saved, for what is
// knowable then, and when a deploy is created, for what depends on the
// version. A default filter, a tag, and an {% if %} that tests the name are
// how a template says a name is optional.

func TestUndefinedVariables_SaveRefusesWhatNoDeployCouldProvide(t *testing.T) {
	cases := map[string]struct {
		template string
		says     []string
	}{
		"a name under no namespace": {"{{ git_sha }}",
			[]string{"{{ git_sha }}", `step "log"`, "git_sha is not a template variable", "target (the deploy target's dimensions)"}},
		"a flat dimension": {"{{ environment }}",
			[]string{"{{ environment }}", "did you mean target.environment?"}},
		"a dimension the group does not declare": {"{{ target.zone }}",
			[]string{"{{ target.zone }}", `step "log"`, "dimension group has no dimension zone", "environment, region"}},
		"a target variable the application does not declare": {"{{ vars.db_host }}",
			[]string{"{{ vars.db_host }}", `step "log"`, "declares no target variable db_host"}},
		"a secret no visible scope holds": {"{{ secrets.NOPE }}",
			[]string{"{{ secrets.NOPE }}", `step "log"`, "no secret NOPE is visible to this application"}},
		"a field version does not have": {"{{ version.sha }}",
			[]string{"{{ version.sha }}", "version has no field sha", "name, metadata.<key> and artifacts.<name>.url"}},
		"a field deploy does not have": {"{{ deploy.started_by }}",
			[]string{"{{ deploy.started_by }}", "deploy has no field started_by", "previous_version and deployed_by"}},
		"the reserved inputs": {"{{ inputs.replicas }}",
			[]string{"{{ inputs.replicas }}", "inputs is reserved"}},
		"an artifact the step sequence does not ask for": {"{{ version.artifacts.app.url }}",
			[]string{"{{ version.artifacts.app }}", "does not ask for artifact app", "spec.deploy.artifacts"}},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			fixture, cleanup := setupSaveFixture(t, nil, nil)
			defer cleanup()

			recorder := fixture.save(t, logStep("x="+c.template))
			require.Equal(t, http.StatusBadRequest, recorder.Code, recorder.Body.String())
			for _, says := range c.says {
				assert.Contains(t, unescaped(recorder), says)
			}
		})
	}
}

func TestUndefinedVariables_SaveAcceptsWhatADeployProvides(t *testing.T) {
	fixture, cleanup := setupSaveFixture(t, nil, nil)
	defer cleanup()
	require.Equal(t, http.StatusCreated, fixture.create(t,
		dto.CreateSecretRequestModel{Name: "DB_PASSWORD", Value: "hunter2"}).Code)
	require.Equal(t, http.StatusOK, fixture.saveVariables(t,
		map[string]any{"name": "db_host", "entries": []any{map[string]any{"value": "db"}}}).Code)

	// Metadata depends on the version, which is only known when a deploy is
	// created.
	recorder := fixture.save(t, logStep(
		"{{ target.environment }} {{ target.region }} {{ version.name }} {{ version.metadata.anything.at_all }} "+
			"{{ deploy.previous_version }} {{ deploy.deployed_by }} {{ vars.db_host }} {{ secrets.DB_PASSWORD }}"))
	assert.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
}

func TestUndefinedVariables_SaveAcceptsANameTheTemplateSaysIsOptional(t *testing.T) {
	fixture, cleanup := setupSaveFixture(t, nil, nil)
	defer cleanup()

	for _, template := range []string{
		`{{ vars.db_host|default:"localhost" }}`,
		`{{ target.zone|upper|default:"" }}`,
		"{% if vars.dry_run %}--dry-run{% endif %}",
		"{% if inputs.flag %}x{% endif %}",
		"{% if vars.db_host %}--host={{ vars.db_host }}{% endif %}",
		"{% for host in vars.hosts %}{{ host }}{% endfor %}",
	} {
		t.Run(template, func(t *testing.T) {
			recorder := fixture.save(t, logStep(template))
			assert.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
		})
	}
}

// Only the application's step sequence is checked. A registry step type's own
// spec is rendered with its renderable inputs, which the step's spec gives.
func TestUndefinedVariables_AStepTypesRenderableInputIsNotUndefined(t *testing.T) {
	fixture, cleanup := setupSaveFixture(t, nil, nil)
	defer cleanup()
	fixture.client.StepTypeRegistry.Create().
		SetPublicID(uuid.New()).SetName("registry.echo").SetVersion("v1").SetType("RunDockerContainerV1").
		SetInputDefinition([]map[string]interface{}{
			{"name": "greeting", "type": "string", "required": true, "renderable": true},
		}).
		SetSpec(map[string]interface{}{"dockerImage": "alpine:3", "dockerCommand": []interface{}{"echo", "{{ greeting }}"}}).
		SetOrganizationID(fixture.org.ID).
		SaveX(context.Background())

	recorder := fixture.save(t, map[string]interface{}{
		"name": "echo", "type": "registry.echo",
		"spec": map[string]interface{}{"greeting": "hello {{ target.environment }}"},
	})
	assert.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
}

func TestUndefinedVariables_SaveNamesEveryProblemAndItsStep(t *testing.T) {
	fixture, cleanup := setupSaveFixture(t, nil, nil)
	defer cleanup()

	recorder := fixture.save(t,
		logStep("{{ target.zone }}"),
		map[string]interface{}{"name": "second", "type": "stdlib.log", "spec": map[string]interface{}{"message": "{{ vars.db_host }}"}},
	)
	require.Equal(t, http.StatusBadRequest, recorder.Code, recorder.Body.String())
	body := unescaped(recorder)
	assert.Contains(t, body, `{{ target.zone }} in step "log" (at spec.deploy.hooks.execute.steps[0].spec.message)`)
	assert.Contains(t, body, `{{ vars.db_host }} in step "second" (at spec.deploy.hooks.execute.steps[1].spec.message)`)
}

// Removing a target variable the saved step sequence reads is refused, as the
// step sequence could not be saved without it. A step sequence that is
// already broken does not stop an unrelated edit.
func TestUndefinedVariables_SavingTargetVariablesThatWouldLeaveAReadUndefined(t *testing.T) {
	fixture, cleanup := setupSaveFixture(t, nil, nil)
	defer cleanup()
	dbHost := map[string]any{"name": "db_host", "entries": []any{map[string]any{"value": "db"}}}
	other := map[string]any{"name": "other", "entries": []any{map[string]any{"value": "o"}}}
	require.Equal(t, http.StatusOK, fixture.saveVariables(t, dbHost).Code)
	require.Equal(t, http.StatusOK, fixture.save(t, logStep("{{ vars.db_host }}")).Code)

	recorder := fixture.saveVariables(t, other)
	require.Equal(t, http.StatusUnprocessableEntity, recorder.Code, recorder.Body.String())
	assert.Contains(t, unescaped(recorder), "the step sequence would break: {{ vars.db_host }} in step \"log\"")

	// Broken some other way, the step sequence does not block an edit that
	// leaves db_host alone.
	fixture.setDefinitionDirectly(t, logStep("{{ vars.db_host }} {{ target.zone }}"))
	assert.Equal(t, http.StatusOK, fixture.saveVariables(t, dbHost, other).Code)
}

func TestUndefinedVariables_DeployCreationRefusesMetadataTheVersionDoesNotHave(t *testing.T) {
	fixture, cleanup := setupSecretDeployFixture(t)
	defer cleanup()
	fixture.setMetadata(t, map[string]interface{}{"git_sha": "abc123", "build": map[string]interface{}{"id": "7"}})
	fixture.setStepSequence(t, "{{ version.metadata.git_sha }} {{ version.metadata.provider }} {{ version.metadata.build.number }}")

	// An API-key caller gets the refusal on the create call.
	body := refusal(fixture.assertRefused(t, fixture.deployWithAPIKey(t, prodTarget())))
	assert.Contains(t, body, `{{ version.metadata.provider }} in step "log it"`)
	assert.Contains(t, body, "version 1.0.0 has no metadata key provider")
	assert.Contains(t, body, "version 1.0.0 has no metadata key build.number")
	assert.NotContains(t, body, "git_sha }}", "a key the version has is not reported")
	assert.NotContains(t, body, "abc123", "no value is repeated")
	assert.Zero(t, fixture.client.DeployStep.Query().CountX(context.Background()))
}

func TestUndefinedVariables_DeployCreationRefusesAnArtifactWithNoURL(t *testing.T) {
	fixture, cleanup := setupDeployFixture(t, envDimensions(), fakeSigner{})
	defer cleanup()
	fixture.withArtifact(t, "app")
	fixture.setStepSequenceAskingForArtifacts(t, "{{ version.artifacts.app.url }} {{ version.artifacts.docs.url }}", "app", "docs")

	body := refusal(fixture.assertRefused(t, fixture.deployWithAPIKey(t, prodTarget())))
	assert.Contains(t, body, `{{ version.artifacts.docs }} in step "log it"`)
	assert.Contains(t, body, "version 1.0.0 has no artifact docs to download: the version has no artifact of that name")
	assert.NotContains(t, body, "artifacts.app }}")
}

func TestUndefinedVariables_WithoutArtifactStorageNoArtifactCanBeRead(t *testing.T) {
	fixture, cleanup := setupDeployFixture(t, envDimensions(), nil)
	defer cleanup()
	fixture.withArtifact(t, "app")
	fixture.setStepSequenceAskingForArtifacts(t, "{{ version.artifacts.app.url }}", "app")

	body := refusal(fixture.assertRefused(t, fixture.deployWithAPIKey(t, prodTarget())))
	assert.Contains(t, body, "version 1.0.0 has no artifact app to download: artifact storage is not configured")
}

// Deploy creation checks everything the save checks too: a step sequence
// saved before this was enforced, or broken since by a change to the
// dimension group, is caught before any step runs.
func TestUndefinedVariables_DeployCreationAlsoRefusesWhatSaveWould(t *testing.T) {
	fixture, cleanup := setupSecretDeployFixture(t)
	defer cleanup()
	fixture.setStepSequence(t, "{{ target.zone }} {{ environment }} {{ inputs.x }} {{ deploy.who }}")

	body := refusal(fixture.assertRefused(t, fixture.deployWithAPIKey(t, prodTarget())))
	assert.Contains(t, body, "the deploy target has no dimension zone")
	assert.Contains(t, body, "environment is not a template variable")
	assert.Contains(t, body, "inputs is reserved")
	assert.Contains(t, body, "deploy has no field who")
}

func TestUndefinedVariables_DeployCreationAcceptsANameTheTemplateSaysIsOptional(t *testing.T) {
	fixture, cleanup := setupSecretDeployFixture(t)
	defer cleanup()
	message := `sha=[{{ version.metadata.git_sha|default:"none" }}]` +
		`{% if version.metadata.canary %} canary={{ version.metadata.canary }}{% endif %}` +
		`{% if vars.dry_run %} dry{% endif %}`
	fixture.setStepSequence(t, message)

	recorder, created := fixture.deploy(t, prodTarget())
	require.Equal(t, http.StatusCreated, recorder.Code, recorder.Body.String())
	assert.Contains(t, fixture.runLogStep(t, created.ID, message), "sha=[none]")
}

func TestUndefinedVariables_ARenderableInputReachesTheStepTypesSpec(t *testing.T) {
	fixture, cleanup := setupSecretDeployFixture(t)
	defer cleanup()
	ctx := context.Background()
	fixture.client.Satellite.Create().
		SetPublicID(uuid.New()).SetName("satellite").SetIsActive(true).
		SetTargets(map[string][]string{}).SetLastSeen(time.Now()).
		SetOrganizationID(fixture.org.ID).
		SaveX(ctx)
	fixture.client.StepTypeRegistry.Create().
		SetPublicID(uuid.New()).SetName("registry.echo").SetVersion("v1").SetType("RunDockerContainerV1").
		SetInputDefinition([]map[string]interface{}{
			{"name": "greeting", "type": "string", "required": true, "renderable": true},
		}).
		SetSpec(map[string]interface{}{"dockerImage": "alpine:3", "dockerCommand": []interface{}{"echo", "{{ greeting }}"}}).
		SetOrganizationID(fixture.org.ID).
		SaveX(ctx)
	config := map[string]interface{}{"greeting": "hello {{ target.environment }}"}
	fixture.setDefinitionDirectly(t, map[string]interface{}{"name": "echo", "type": "registry.echo", "spec": config})

	recorder, created := fixture.deploy(t, prodTarget())
	require.Equal(t, http.StatusCreated, recorder.Code, recorder.Body.String())

	fixture.runStep(t, created.ID, "registry.echo", config, fixture.backends)
	job := fixture.client.SatelliteJob.Query().Where(satellitejob.OrganizationID(fixture.org.ID)).OnlyX(ctx)
	assert.Equal(t, []interface{}{"echo", "hello prod"}, job.JobConfig["command"])
}

// unescaped is a refusal's text as a person reads it, not as JSON quotes it.
func unescaped(recorder *httptest.ResponseRecorder) string {
	return refusal(recorder.Body.String())
}

// refusal is every string in a JSON error body, joined.
func refusal(body string) string {
	var decoded any
	if err := json.Unmarshal([]byte(body), &decoded); err != nil {
		return body
	}
	var texts []string
	var collect func(any)
	collect = func(node any) {
		switch v := node.(type) {
		case string:
			texts = append(texts, v)
		case map[string]any:
			for _, child := range v {
				collect(child)
			}
		case []any:
			for _, child := range v {
				collect(child)
			}
		}
	}
	collect(decoded)
	return strings.Join(texts, "\n")
}

// setDefinitionDirectly stores a step sequence of the given steps without the
// checks a save makes, as one saved before they existed would be.
func (f *secretFixture) setDefinitionDirectly(t *testing.T, steps ...map[string]interface{}) {
	t.Helper()
	entries := make([]interface{}, len(steps))
	for i, step := range steps {
		entries[i] = step
	}
	f.client.Application.UpdateOneID(f.app.ID).
		SetStepSequenceDefinition(map[string]interface{}{
			"type": "StepSequence/v1",
			"name": "test",
			"spec": map[string]interface{}{
				"deploy": map[string]interface{}{
					"hooks": map[string]interface{}{"execute": map[string]interface{}{"steps": entries}},
				},
			},
		}).
		SaveX(context.Background())
}
