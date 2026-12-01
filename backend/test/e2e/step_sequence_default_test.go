package e2e

import (
	"context"
	"net/http"
	"testing"

	"launchbay/ent/application"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// withoutStepSequence clears an application's step sequence, as for one
// created before new applications got the example.
func (f *requirementsFixture) withoutStepSequence(t *testing.T, appID uuid.UUID) {
	t.Helper()
	f.client.Application.Update().Where(application.PublicID(appID)).ClearStepSequenceDefinition().ExecX(context.Background())
}

func TestANewApplicationGetsTheExampleStepSequence(t *testing.T) {
	f := setupRequirementsFixture(t)
	app := f.mustCreateApp(t, nil, nil)

	var got struct {
		StepSequenceDefinition map[string]any `json:"step_sequence_definition"`
	}
	f.decode(t, f.do(t, http.MethodGet, f.appsPath()+"/"+app.ID.String()+"/step-sequence-definition", nil), http.StatusOK, &got)

	assert.Equal(t, map[string]any{
		"name": "deploy",
		"type": "StepSequence/v1",
		"spec": map[string]any{"deploy": map[string]any{"hooks": map[string]any{"execute": map[string]any{
			"steps": []any{map[string]any{"name": "wait", "type": "stdlib.wait", "spec": map[string]any{"waitTimeSecs": float64(1)}}},
		}}}},
	}, got.StepSequenceDefinition)

	// It is a valid step sequence: a deploy of it is accepted.
	createdDeploy(t, f.deploy(t, app.ID, f.addVersion(t, app.ID, "1.0.0"), "dev"))
}

func TestADeployOfAnApplicationWithoutAStepSequenceIsRefused(t *testing.T) {
	f := setupRequirementsFixture(t)
	app := f.mustCreateApp(t, nil, nil)
	f.withoutStepSequence(t, app.ID)
	v := f.addVersion(t, app.ID, "1.0.0")

	w := f.deploy(t, app.ID, v, "dev")
	require.Equal(t, http.StatusBadRequest, w.Code, w.Body.String())
	assert.Equal(t, "application "+app.Name+" has no step sequence: save one before deploying it", readProblem(t, w).Detail)

	preflight := f.preflight(t, app.ID, v, "dev")
	assert.False(t, preflight.Valid)
	assert.Equal(t, "application "+app.Name+" has no step sequence: save one before deploying it", preflight.ValidationMessage)
}
