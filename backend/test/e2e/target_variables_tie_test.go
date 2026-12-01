package e2e

import (
	"context"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Two entries tie on a deploy target when both match it with the same
// priority and as many dimensions named, so neither applies over the other.
// With different values that is a conflict, and saving it is refused.

func TestTargetVariableTies_DifferentValuesAreRefused(t *testing.T) {
	f := setupReassignFixture(t)

	code, body := f.replaceTargetVariables(t, targetServer(
		map[string]any{"dimensions": map[string]any{"env": []string{"prod"}}, "value": "prod-server"},
		map[string]any{"dimensions": map[string]any{"provider": []string{"aws"}}, "value": "aws-server"},
	))
	require.Equal(t, http.StatusUnprocessableEntity, code, body)
	assert.Contains(t, body, "target_server", "the message names the variable")
	assert.Contains(t, body, "entries 1 and 2", "the entries that tie")
	assert.Contains(t, body, "env=prod, provider=aws", "and the combination they tie on")
	assert.Empty(t, f.getTargetVariables(t).Variables, "nothing is saved")

	// Raising one entry's priority settles it.
	code, body = f.replaceTargetVariables(t, targetServer(
		map[string]any{"dimensions": map[string]any{"env": []string{"prod"}}, "value": "prod-server", "priority": 60},
		map[string]any{"dimensions": map[string]any{"provider": []string{"aws"}}, "value": "aws-server"},
	))
	assert.Equal(t, http.StatusOK, code, body)
}

func TestTargetVariableTies_EqualValuesAreNoConflict(t *testing.T) {
	f := setupReassignFixture(t)

	code, body := f.replaceTargetVariables(t, targetServer(
		map[string]any{"dimensions": map[string]any{"env": []string{"prod"}}, "value": "same-server"},
		map[string]any{"dimensions": map[string]any{"provider": []string{"aws"}}, "value": "same-server"},
	))
	assert.Equal(t, http.StatusOK, code, body)
}

// A combination the group's rules do not permit cannot be deployed to, so a
// tie only there is no conflict.
func TestTargetVariableTies_OnlyOnACombinationTheRulesForbidIsNoConflict(t *testing.T) {
	f := setupReassignFixture(t)
	f.client.DimensionGroup.UpdateOneID(f.withProv.ID).
		SetConfig(map[string]interface{}{
			"dimensions": map[string][]string{"env": {"dev", "prod"}, "provider": {"aws", "azure"}},
			"rules": []map[string]interface{}{{
				"when":      map[string][]string{"env": {"prod"}},
				"then":      map[string][]string{"provider": {"aws"}},
				"rule_type": "forbid",
			}},
		}).
		ExecX(context.Background())

	code, body := f.replaceTargetVariables(t, targetServer(
		map[string]any{"dimensions": map[string]any{"env": []string{"prod"}}, "value": "prod-server"},
		map[string]any{"dimensions": map[string]any{"provider": []string{"aws"}}, "value": "aws-server"},
	))
	assert.Equal(t, http.StatusOK, code, body)
}
