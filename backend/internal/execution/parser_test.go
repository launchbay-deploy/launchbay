package execution

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParser_ParseStepSequence_Valid(t *testing.T) {
	parser := NewParser(nil)

	validJSON := `{
		"type": "StepSequence/v1",
		"name": "test",
		"spec": {
			"deploy": {
				"hooks": {
					"pre": {
						"steps": [
							{
								"name": "log-start",
								"type": "stdlib.log",
								"spec": {
									"message": "Starting deployment"
								}
							},
							{
								"name": "wait-step",
								"type": "stdlib.wait",
								"spec": {
									"waitTimeSecs": 5
								}
							}
						]
					},
					"execute": {
						"steps": [
							{
								"name": "log-deploy",
								"type": "stdlib.log",
								"spec": {
									"message": "Deploying application"
								}
							}
						]
					},
					"post": {
						"steps": [
							{
								"name": "log-complete",
								"type": "stdlib.log",
								"spec": {
									"message": "Deployment complete"
								}
							}
						]
					},
					"onFailure": {
						"steps": [
							{
								"name": "log-failure",
								"type": "stdlib.log",
								"spec": {
									"message": "Deployment failed"
								}
							}
						]
					}
				}
			}
		}
	}`

	seq, err := parser.ParseStepSequence(context.Background(), 0, validJSON)
	require.NoError(t, err)
	require.NotNil(t, seq)
	require.NotNil(t, seq.Spec.Deploy)

	assert.Len(t, seq.Spec.Deploy.Hooks.Pre.Steps, 2)
	assert.Len(t, seq.Spec.Deploy.Hooks.Execute.Steps, 1)
	assert.Len(t, seq.Spec.Deploy.Hooks.Post.Steps, 1)
	assert.Len(t, seq.Spec.Deploy.Hooks.OnFailure.Steps, 1)

	// Verify first pre step
	assert.Equal(t, "stdlib.log", seq.Spec.Deploy.Hooks.Pre.Steps[0].Type)
	assert.Equal(t, "Starting deployment", seq.Spec.Deploy.Hooks.Pre.Steps[0].Spec["message"])

	// Verify second pre step
	assert.Equal(t, "stdlib.wait", seq.Spec.Deploy.Hooks.Pre.Steps[1].Type)
	assert.Equal(t, float64(5), seq.Spec.Deploy.Hooks.Pre.Steps[1].Spec["waitTimeSecs"])
}

func TestParser_ParseStepSequence_EmptyString(t *testing.T) {
	parser := NewParser(nil)

	_, err := parser.ParseStepSequence(context.Background(), 0, "")
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "empty")
}

func TestParser_ParseStepSequence_InvalidJSON(t *testing.T) {
	parser := NewParser(nil)

	_, err := parser.ParseStepSequence(context.Background(), 0, "not valid json")
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "failed to parse")
}

func TestParser_ParseStepSequence_NoMethods(t *testing.T) {
	parser := NewParser(nil)

	emptyJSON := `{
		"type": "StepSequence/v1",
		"name": "test",
		"spec": {}
	}`

	_, err := parser.ParseStepSequence(context.Background(), 0, emptyJSON)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "at least one method")
}

func TestParser_ValidateStep_UnknownType(t *testing.T) {
	parser := NewParser(nil)

	step := Step{
		Type: "unknown.step",
		Spec: map[string]interface{}{},
	}

	err := parser.ValidateStep(context.Background(), 0, step)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "unknown step type")
}

func TestParser_ValidateStep_CustomType(t *testing.T) {
	parser := NewParser(nil)

	step := Step{
		Type: "custom.myStep",
		Spec: map[string]interface{}{
			"foo": "bar",
		},
	}

	err := parser.ValidateStep(context.Background(), 0, step)
	assert.NoError(t, err)
}

func TestParser_ValidateWaitStep_Valid(t *testing.T) {
	parser := NewParser(nil)

	tests := []struct {
		name       string
		waitTime   interface{}
		shouldFail bool
	}{
		{"valid float", float64(10), false},
		{"valid int", 10, false},
		{"zero", 0, false},
		{"negative", -5, true},
		{"too large", 5000, true},
		{"max valid", 3600, false},
		{"string", "10", true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			step := Step{
				Type: "stdlib.wait",
				Spec: map[string]interface{}{
					"waitTimeSecs": tt.waitTime,
				},
			}

			err := parser.ValidateStep(context.Background(), 0, step)
			if tt.shouldFail {
				assert.Error(t, err)
			} else {
				assert.NoError(t, err)
			}
		})
	}
}

func TestParser_ValidateWaitStep_MissingConfig(t *testing.T) {
	parser := NewParser(nil)

	step := Step{
		Type: "stdlib.wait",
		Spec: map[string]interface{}{},
	}

	err := parser.ValidateStep(context.Background(), 0, step)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "waitTimeSecs")
}

func TestParser_ValidateLogStep_Valid(t *testing.T) {
	parser := NewParser(nil)

	step := Step{
		Type: "stdlib.log",
		Spec: map[string]interface{}{
			"message": "Hello, world!",
		},
	}

	err := parser.ValidateStep(context.Background(), 0, step)
	assert.NoError(t, err)
}

func TestParser_ValidateLogStep_MissingMessage(t *testing.T) {
	parser := NewParser(nil)

	step := Step{
		Type: "stdlib.log",
		Spec: map[string]interface{}{},
	}

	err := parser.ValidateStep(context.Background(), 0, step)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "message")
}

func TestParser_ValidateLogStep_InvalidMessageType(t *testing.T) {
	parser := NewParser(nil)

	step := Step{
		Type: "stdlib.log",
		Spec: map[string]interface{}{
			"message": 123,
		},
	}

	err := parser.ValidateStep(context.Background(), 0, step)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "must be a string")
}

func TestParser_GetHooksForMethod(t *testing.T) {
	parser := NewParser(nil)

	seq := &StepSequence{
		Spec: StepSequenceSpec{
			Deploy: &DeployOperation{
				Hooks: HookDefinition{
					Pre: &HookSteps{
						Steps: []Step{
							{Type: "stdlib.log", Spec: map[string]interface{}{"message": "deploy"}},
						},
					},
				},
			},
			Undeploy: &UndeployOperation{
				Hooks: UndeployHookDefinition{
					Execute: &HookSteps{
						Steps: []Step{
							{Type: "stdlib.log", Spec: map[string]interface{}{"message": "undeploy"}},
						},
					},
				},
			},
		},
	}

	// Test deploy
	hooks, err := parser.GetHooksForMethod(seq, MethodDeploy)
	require.NoError(t, err)
	assert.Equal(t, "deploy", hooks.Pre.Steps[0].Spec["message"])

	// Test undeploy
	hooks, err = parser.GetHooksForMethod(seq, MethodUndeploy)
	require.NoError(t, err)
	assert.Equal(t, "undeploy", hooks.Execute.Steps[0].Spec["message"])

	// Test missing method
	seqNoUndeploy := &StepSequence{
		Spec: StepSequenceSpec{
			Deploy: &DeployOperation{
				Hooks: HookDefinition{},
			},
		},
	}
	_, err = parser.GetHooksForMethod(seqNoUndeploy, MethodUndeploy)
	assert.Error(t, err)
}

func TestParser_RegisterStepType(t *testing.T) {
	parser := NewParser(nil)

	// Initially unknown
	assert.False(t, parser.IsKnownStepType("custom.registered"))

	// Register it
	parser.RegisterStepType(StepTypeDefinition{
		Name:        "custom.registered",
		Description: "A custom registered step type",
		SpecSchema:  map[string]FieldDefinition{},
		Validate:    nil,
	})

	// Now known
	assert.True(t, parser.IsKnownStepType("custom.registered"))

	// Should validate without error
	step := Step{
		Type: "custom.registered",
		Spec: map[string]interface{}{},
	}
	err := parser.ValidateStep(context.Background(), 0, step)
	assert.NoError(t, err)
}

func TestHookDefinition_GetSteps(t *testing.T) {
	hooks := &HookDefinition{
		Pre: &HookSteps{
			Steps: []Step{{Type: "pre1"}, {Type: "pre2"}},
		},
		Execute: &HookSteps{
			Steps: []Step{{Type: "exec1"}},
		},
		Post: &HookSteps{
			Steps: []Step{{Type: "post1"}},
		},
		OnFailure: &HookSteps{
			Steps: []Step{{Type: "fail1"}},
		},
	}

	assert.Len(t, hooks.GetSteps(HookPre), 2)
	assert.Len(t, hooks.GetSteps(HookExecute), 1)
	assert.Len(t, hooks.GetSteps(HookPost), 1)
	assert.Len(t, hooks.GetSteps(HookOnFailure), 1)
	assert.Nil(t, hooks.GetSteps("invalid"))
}

func TestHookDefinition_HasSteps(t *testing.T) {
	hooks := &HookDefinition{
		Pre: &HookSteps{
			Steps: []Step{{Type: "pre1"}},
		},
		Execute: &HookSteps{
			Steps: []Step{},
		},
	}

	assert.True(t, hooks.HasSteps(HookPre))
	assert.False(t, hooks.HasSteps(HookExecute))
	assert.False(t, hooks.HasSteps(HookPost))
}

func TestHookDefinition_TotalSteps(t *testing.T) {
	hooks := &HookDefinition{
		Pre: &HookSteps{
			Steps: []Step{{Type: "pre1"}, {Type: "pre2"}},
		},
		Execute: &HookSteps{
			Steps: []Step{{Type: "exec1"}},
		},
		Post: &HookSteps{
			Steps: []Step{{Type: "post1"}, {Type: "post2"}, {Type: "post3"}},
		},
		OnFailure: &HookSteps{
			Steps: []Step{{Type: "fail1"}},
		}, // Should not be counted
	}

	// Should be 2 + 1 + 3 = 6 (excludes onFailure)
	assert.Equal(t, 6, hooks.TotalSteps())
}

func TestParser_ComplexScenario(t *testing.T) {
	parser := NewParser(nil)

	complexJSON := `{
		"type": "StepSequence/v1",
		"name": "complex",
		"spec": {
			"deploy": {
				"hooks": {
					"pre": {
						"steps": [
							{"name": "check-pre", "type": "stdlib.log", "spec": {"message": "Checking prerequisites"}},
							{"name": "health-check", "type": "custom.healthcheck", "spec": {"url": "http://example.com/health"}}
						]
					},
					"execute": {
						"steps": [
							{"name": "log-deploy", "type": "stdlib.log", "spec": {"message": "Starting deploy"}},
							{"name": "wait-deploy", "type": "stdlib.wait", "spec": {"waitTimeSecs": 30}},
							{"name": "k8s-apply", "type": "custom.k8s.apply", "spec": {"manifest": "deployment.yaml"}}
						]
					},
					"post": {
						"steps": [
							{"name": "wait-post", "type": "stdlib.wait", "spec": {"waitTimeSecs": 10}},
							{"name": "health-ready", "type": "custom.healthcheck", "spec": {"url": "http://example.com/ready"}},
							{"name": "log-complete", "type": "stdlib.log", "spec": {"message": "Deploy complete"}}
						]
					},
					"onFailure": {
						"steps": [
							{"name": "log-fail", "type": "stdlib.log", "spec": {"message": "Deploy failed - rolling back"}},
							{"name": "rollback", "type": "custom.rollback", "spec": {}}
						]
					}
				}
			},
			"undeploy": {
				"hooks": {
					"execute": {
						"steps": [
							{"name": "log-undeploy", "type": "stdlib.log", "spec": {"message": "Removing deployment"}},
							{"name": "k8s-delete", "type": "custom.k8s.delete", "spec": {"resource": "deployment"}}
						]
					}
				}
			}
		}
	}`

	seq, err := parser.ParseStepSequence(context.Background(), 0, complexJSON)
	require.NoError(t, err)
	require.NotNil(t, seq)

	// Verify deploy hooks
	assert.Len(t, seq.Spec.Deploy.Hooks.Pre.Steps, 2)
	assert.Len(t, seq.Spec.Deploy.Hooks.Execute.Steps, 3)
	assert.Len(t, seq.Spec.Deploy.Hooks.Post.Steps, 3)
	assert.Len(t, seq.Spec.Deploy.Hooks.OnFailure.Steps, 2)
	assert.Equal(t, 8, seq.Spec.Deploy.Hooks.TotalSteps()) // 2+3+3 = 8

	// Verify undeploy hooks
	assert.Len(t, seq.Spec.Undeploy.Hooks.Execute.Steps, 2)

	// Verify custom steps are accepted
	assert.Equal(t, "custom.healthcheck", seq.Spec.Deploy.Hooks.Pre.Steps[1].Type)
	assert.Equal(t, "custom.k8s.apply", seq.Spec.Deploy.Hooks.Execute.Steps[2].Type)
}
