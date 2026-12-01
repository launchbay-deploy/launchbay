package e2e

import (
	"context"
	"net/http"
	"testing"
	"time"

	"launchbay/ent/satellitejob"
	"launchbay/internal/dto"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A value rendered into a step arrives exactly as it was written: rendering
// escapes nothing, for HTML or anything else.

// awkwardValue holds every character HTML-escaping used to rewrite, and the
// ones that would break the JSON document rendering once ran over.
const awkwardValue = `say "hi" & <b>it's</b> C:\path`

// awkwardDimensions is a group whose environment dimension has an awkward
// value.
func awkwardDimensions() map[string][]string {
	return map[string][]string{
		"environment": {"dev", awkwardValue},
		"region":      {"eu", "us"},
	}
}

func awkwardTarget() map[string]string {
	return map[string]string{"environment": awkwardValue, "region": "eu"}
}

// withAwkwardValues is a deploy fixture whose dimension value, version
// metadata value and target variable value are all awkwardValue.
func withAwkwardValues(t *testing.T) (*deployFixture, func()) {
	t.Helper()
	fixture, cleanup := setupSecretDeployFixtureWithDimensions(t, awkwardDimensions())
	_, err := fixture.version.Update().
		SetMetadata(map[string]interface{}{"note": awkwardValue}).
		Save(context.Background())
	require.NoError(t, err)
	fixture.replaceTargetVariables(t, map[string]any{"variables": []any{
		map[string]any{"name": "greeting", "entries": []any{map[string]any{"value": awkwardValue}}},
	}})
	return fixture, cleanup
}

func TestDeployRendering_AWorkerRunStepGetsValuesExactlyAsWritten(t *testing.T) {
	fixture, cleanup := withAwkwardValues(t)
	defer cleanup()
	message := "dimension=[{{ target.environment }}] metadata=[{{ version.metadata.note }}] variable=[{{ vars.greeting }}]"
	fixture.setStepSequence(t, message)

	recorder, created := fixture.deploy(t, awkwardTarget())
	require.Equal(t, http.StatusCreated, recorder.Code, recorder.Body.String())

	output := fixture.runLogStep(t, created.ID, message)
	assert.Contains(t, output,
		"dimension=["+awkwardValue+"] metadata=["+awkwardValue+"] variable=["+awkwardValue+"]")
	assert.NotContains(t, output, "&quot;")
}

func TestDeployRendering_ASecretValuedTargetVariableArrivesUnescapedAndIsMasked(t *testing.T) {
	message := "connecting with {{ vars.db_creds }}"
	fixture, cleanup := setupSecretDeployFixture(t)
	defer cleanup()
	require.Equal(t, http.StatusCreated, fixture.create(t,
		dto.CreateSecretRequestModel{Name: "DB_CREDS", Value: awkwardValue}).Code)
	fixture.replaceTargetVariables(t, map[string]any{"variables": []any{
		map[string]any{"name": "db_creds", "entries": []any{map[string]any{"secret": "DB_CREDS"}}},
	}})
	fixture.setStepSequence(t, message)

	recorder, created := fixture.deploy(t, prodTarget())
	require.Equal(t, http.StatusCreated, recorder.Code, recorder.Body.String())

	// Masking matches the value as it is, so a value escaped on the way in
	// would not be masked at all.
	output := fixture.runLogStepWithBackends(t, created.ID, message, fixture.backends)
	assert.Contains(t, output, "connecting with ***")
	assert.NotContains(t, output, "say")
	assert.NotContains(t, output, "&quot;")
}

func TestDeployRendering_ARegistryStepTypeGetsItsInputsExactlyAsWritten(t *testing.T) {
	fixture, cleanup := withAwkwardValues(t)
	defer cleanup()
	ctx := context.Background()
	fixture.client.Satellite.Create().
		SetPublicID(uuid.New()).SetName("satellite").SetIsActive(true).
		SetTargets(map[string][]string{}).SetLastSeen(time.Now()).
		SetOrganizationID(fixture.org.ID).
		SaveX(ctx)
	fixture.client.StepTypeRegistry.Create().
		SetPublicID(uuid.New()).
		SetName("registry.echo").
		SetVersion("v1").
		SetType("RunDockerContainerV1").
		SetInputDefinition([]map[string]interface{}{
			{"name": "greeting", "type": "string", "required": true, "renderable": true},
		}).
		SetSpec(map[string]interface{}{
			"dockerImage":   "alpine:3",
			"dockerCommand": []interface{}{"echo", "{{ greeting }}"},
		}).
		SetOrganizationID(fixture.org.ID).
		SaveX(ctx)
	fixture.setStepSequence(t, "unused")

	recorder, created := fixture.deploy(t, awkwardTarget())
	require.Equal(t, http.StatusCreated, recorder.Code, recorder.Body.String())

	// The step's own config is rendered with the deploy's values first, and
	// the result is rendered into the step type's spec: two renders, neither
	// of which may escape anything.
	fixture.runStep(t, created.ID, "registry.echo", map[string]interface{}{
		"greeting": "{{ target.environment }}|{{ version.metadata.note }}|{{ vars.greeting }}",
	}, fixture.backends)

	job := fixture.client.SatelliteJob.Query().Where(satellitejob.OrganizationID(fixture.org.ID)).OnlyX(ctx)
	want := awkwardValue + "|" + awkwardValue + "|" + awkwardValue
	assert.Equal(t, []interface{}{"echo", want}, job.JobConfig["command"])
	assert.Equal(t, want, job.JobConfig["environment"].(map[string]interface{})["GREETING"],
		"the input reaches the container's environment unchanged too")
}
