package secrets

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// testRules describes a small world: one worker-run step type with a secret
// input, one satellite-run type with a secret input, and one secret name that
// lives in a backend only a satellite can reach.
func testRules() Rules {
	return Rules{
		StepType: func(name string) (StepTypeInfo, bool) {
			switch name {
			case "stdlib.githubactions":
				return StepTypeInfo{WorkerRun: true, SecretInputs: map[string]bool{"token": true}}, true
			case "stdlib.log":
				return StepTypeInfo{WorkerRun: true}, true
			case "registry.docker":
				return StepTypeInfo{SecretInputs: map[string]bool{"password": true}}, true
			default:
				return StepTypeInfo{}, false
			}
		},
		Decentralized: func(name string) bool { return name == "CLUSTER_KEY" },
	}
}

// sequence builds a step sequence around one step.
func sequence(step map[string]interface{}) map[string]interface{} {
	return map[string]interface{}{
		"type": "StepSequence/v1",
		"name": "test",
		"spec": map[string]interface{}{
			"deploy": map[string]interface{}{
				"hooks": map[string]interface{}{
					"execute": map[string]interface{}{"steps": []interface{}{step}},
				},
			},
		},
	}
}

func TestValidateStepSequence_AcceptsWhatItShould(t *testing.T) {
	cases := []struct {
		name string
		def  map[string]interface{}
	}{
		{
			name: "a reference in an ordinary step input",
			def: sequence(map[string]interface{}{
				"name": "run", "type": "registry.docker",
				"spec": map[string]interface{}{"url": "postgres://app:{{ secrets.DB_PASSWORD }}@db"},
			}),
		},
		{
			name: "a reference in a secret-kind input",
			def: sequence(map[string]interface{}{
				"name": "run", "type": "registry.docker",
				"spec": map[string]interface{}{"password": "{{ secrets.DB_PASSWORD }}"},
			}),
		},
		{
			name: "a centralized secret in a worker-run step",
			def: sequence(map[string]interface{}{
				"name": "gha", "type": "stdlib.githubactions",
				"spec": map[string]interface{}{"token": "{{ secrets.DB_PASSWORD }}"},
			}),
		},
		{
			name: "an if condition with no secret in it",
			def: sequence(map[string]interface{}{
				"name": "run", "type": "registry.docker", "if": "{{ environment }} == 'prod'",
				"spec": map[string]interface{}{"url": "x"},
			}),
		},
		{
			name: "no secrets at all",
			def:  sequence(map[string]interface{}{"name": "run", "type": "stdlib.log", "spec": map[string]interface{}{"message": "hi"}}),
		},
		{name: "an empty definition", def: map[string]interface{}{}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assert.NoError(t, ValidateStepSequence(tc.def, testRules()))
		})
	}
}

// TestValidateStepSequence_RejectsAReferenceInAnIfCondition: conditions are
// evaluated in the control plane, which never holds a value.
func TestValidateStepSequence_RejectsAReferenceInAnIfCondition(t *testing.T) {
	err := ValidateStepSequence(sequence(map[string]interface{}{
		"name": "run", "type": "registry.docker",
		"if":   "{{ secrets.FLAG }} == 'on'",
		"spec": map[string]interface{}{"url": "x"},
	}), testRules())

	require.Error(t, err)
	assert.Contains(t, err.Error(), "FLAG")
	assert.Contains(t, err.Error(), "condition")
}

// TestValidateStepSequence_RejectsAReferenceInAnInputDefault: a default is
// stored on the application, and a secret must not be.
func TestValidateStepSequence_RejectsAReferenceInAnInputDefault(t *testing.T) {
	def := map[string]interface{}{
		"spec": map[string]interface{}{
			"deploy": map[string]interface{}{
				"inputs": []interface{}{
					map[string]interface{}{"name": "token", "type": "string", "default": "{{ secrets.API_TOKEN }}"},
				},
				"hooks": map[string]interface{}{},
			},
		},
	}

	err := ValidateStepSequence(def, testRules())
	require.Error(t, err)
	assert.Contains(t, err.Error(), "API_TOKEN")
	assert.Contains(t, err.Error(), "default")
}

// TestValidateStepSequence_RejectsALiteralInASecretInput is the structural
// stop on inlining a credential.
func TestValidateStepSequence_RejectsALiteralInASecretInput(t *testing.T) {
	err := ValidateStepSequence(sequence(map[string]interface{}{
		"name": "run", "type": "registry.docker",
		"spec": map[string]interface{}{"password": "hunter2"},
	}), testRules())

	require.Error(t, err)
	assert.Contains(t, err.Error(), "password")
	assert.Contains(t, err.Error(), "{{ secrets.NAME }}")
	assert.NotContains(t, err.Error(), "hunter2", "the message must not quote what was typed")
}

func TestValidateStepSequence_ASecretInputMayBeComposed(t *testing.T) {
	// The rule stops a credential being typed in, not a reference being used
	// as part of a longer value.
	assert.NoError(t, ValidateStepSequence(sequence(map[string]interface{}{
		"name": "run", "type": "registry.docker",
		"spec": map[string]interface{}{"password": "prefix-{{ secrets.DB_PASSWORD }}"},
	}), testRules()))
}

func TestValidateStepSequence_AnAbsentSecretInputIsFine(t *testing.T) {
	// Whether a required input is present is the schema's business.
	assert.NoError(t, ValidateStepSequence(sequence(map[string]interface{}{
		"name": "run", "type": "registry.docker",
		"spec": map[string]interface{}{"url": "x"},
	}), testRules()))
}

// TestValidateStepSequence_RejectsADecentralizedSecretInAWorkerRunStep: the
// worker cannot reach a backend only the satellite can.
func TestValidateStepSequence_RejectsADecentralizedSecretInAWorkerRunStep(t *testing.T) {
	err := ValidateStepSequence(sequence(map[string]interface{}{
		"name": "gha", "type": "stdlib.githubactions",
		"spec": map[string]interface{}{"token": "{{ secrets.CLUSTER_KEY }}"},
	}), testRules())

	require.Error(t, err)
	assert.Contains(t, err.Error(), "CLUSTER_KEY")
	assert.Contains(t, err.Error(), "runs in Launchbay")
}

func TestValidateStepSequence_ADecentralizedSecretIsFineInAnSatelliteStep(t *testing.T) {
	assert.NoError(t, ValidateStepSequence(sequence(map[string]interface{}{
		"name": "run", "type": "registry.docker",
		"spec": map[string]interface{}{"password": "{{ secrets.CLUSTER_KEY }}"},
	}), testRules()))
}

func TestValidateStepSequence_RejectsAMalformedMention(t *testing.T) {
	err := ValidateStepSequence(sequence(map[string]interface{}{
		"name": "run", "type": "registry.docker",
		"spec": map[string]interface{}{"url": `{{ secrets["DB_PASSWORD"] }}`},
	}), testRules())

	require.Error(t, err)
	assert.Contains(t, err.Error(), "{{ secrets.NAME }}")
}

// TestValidateStepSequence_ReportsEveryProblem: a user fixing one mistake
// should not have to save again to discover the next.
func TestValidateStepSequence_ReportsEveryProblem(t *testing.T) {
	err := ValidateStepSequence(sequence(map[string]interface{}{
		"name": "gha", "type": "stdlib.githubactions",
		"if":   "{{ secrets.FLAG }}",
		"spec": map[string]interface{}{"token": "typed-in-by-hand"},
	}), testRules())

	require.Error(t, err)
	assert.Contains(t, err.Error(), "FLAG")
	assert.Contains(t, err.Error(), "token")
}

func TestValidateStepSequence_AnUnknownStepTypeIsNotThisRulesProblem(t *testing.T) {
	// The schema rejects an unknown type; this pass must not double up on it
	// or, worse, silently skip the checks it can still make.
	err := ValidateStepSequence(sequence(map[string]interface{}{
		"name": "run", "type": "registry.unknown",
		"if":   "{{ secrets.FLAG }}",
		"spec": map[string]interface{}{"x": "{{ secrets.DB_PASSWORD }}"},
	}), testRules())

	require.Error(t, err)
	assert.Contains(t, err.Error(), "FLAG", "positional rules still apply")
	assert.NotContains(t, err.Error(), "unknown", "but the type itself is the schema's to complain about")
}
