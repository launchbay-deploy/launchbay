package execution

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestStepExecutor_LogStep(t *testing.T) {
	executor := NewStepExecutor(nil, nil, "", "") // nil repos for tests with only stdlib
	ctx := context.Background()

	result, err := executor.Execute(ctx, "stdlib.log", "test-log", map[string]interface{}{
		"message": "Hello, world!",
	}, nil, 0, nil, false) // organizationID not needed for stdlib steps, no previousExternalID, not a retry

	require.NoError(t, err)
	assert.True(t, result.Success)
	assert.Contains(t, result.Output, "Hello, world!")
	assert.Nil(t, result.Error)
}

func TestStepExecutor_LogStep_MissingMessage(t *testing.T) {
	executor := NewStepExecutor(nil, nil, "", "")
	ctx := context.Background()

	result, err := executor.Execute(ctx, "stdlib.log", "test-log", map[string]interface{}{}, nil, 0, nil, false)

	require.NoError(t, err)
	assert.False(t, result.Success)
	assert.NotNil(t, result.Error)
	assert.Contains(t, result.Error.Error(), "message")
}

func TestStepExecutor_WaitStep(t *testing.T) {
	executor := NewStepExecutor(nil, nil, "", "")
	ctx := context.Background()

	start := time.Now()
	result, err := executor.Execute(ctx, "stdlib.wait", "test-wait", map[string]interface{}{
		"waitTimeSecs": 1.0,
	}, nil, 0, nil, false)
	elapsed := time.Since(start)

	require.NoError(t, err)
	assert.True(t, result.Success)
	assert.True(t, result.Waiting) // Should be in waiting state
	assert.Equal(t, 1.0, result.WaitDuration)
	assert.Contains(t, result.Output, "Waiting for 1 seconds")
	assert.Nil(t, result.Error)

	// Check that we returned immediately (no actual wait)
	assert.Less(t, elapsed.Seconds(), 0.1)
}

func TestStepExecutor_WaitStep_InvalidTime(t *testing.T) {
	executor := NewStepExecutor(nil, nil, "", "")
	ctx := context.Background()

	tests := []struct {
		name      string
		waitTime  interface{}
		expectErr string
	}{
		{
			name:      "zero",
			waitTime:  0,
			expectErr: "greater than 0",
		},
		{
			name:      "negative",
			waitTime:  -5,
			expectErr: "greater than 0",
		},
		{
			name:      "too large",
			waitTime:  5000,
			expectErr: "cannot exceed 3600",
		},
		{
			name:      "missing",
			waitTime:  nil,
			expectErr: "required",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			config := map[string]interface{}{}
			if tt.waitTime != nil {
				config["waitTimeSecs"] = tt.waitTime
			}

			result, err := executor.Execute(ctx, "stdlib.wait", "test-wait", config, nil, 0, nil, false)

			require.NoError(t, err)
			assert.False(t, result.Success)
			assert.NotNil(t, result.Error)
			assert.Contains(t, result.Error.Error(), tt.expectErr)
		})
	}
}

func TestStepExecutor_WaitStep_Cancellation(t *testing.T) {
	executor := NewStepExecutor(nil, nil, "", "")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// Since wait now returns immediately with Waiting state,
	// context cancellation doesn't affect it
	result, err := executor.Execute(ctx, "stdlib.wait", "test-wait", map[string]interface{}{
		"waitTimeSecs": 10.0,
	}, nil, 0, nil, false)

	require.NoError(t, err)
	assert.True(t, result.Success)
	assert.True(t, result.Waiting)
	assert.Equal(t, 10.0, result.WaitDuration)
	assert.Nil(t, result.Error)
}

func TestStepExecutor_UnknownStepType(t *testing.T) {
	executor := NewStepExecutor(nil, nil, "", "")
	ctx := context.Background()

	result, err := executor.Execute(ctx, "unknown.step", "test-unknown", map[string]interface{}{}, nil, 0, nil, false)

	require.NoError(t, err)
	assert.False(t, result.Success)
	assert.NotNil(t, result.Error)
	assert.Contains(t, result.Error.Error(), "unknown step type")
}

func TestStepExecutor_CustomStepNotImplemented(t *testing.T) {
	executor := NewStepExecutor(nil, nil, "", "")
	ctx := context.Background()

	result, err := executor.Execute(ctx, "custom.foo", "test-custom", map[string]interface{}{}, nil, 0, nil, false)

	require.NoError(t, err)
	assert.False(t, result.Success)
	assert.NotNil(t, result.Error)
	// Custom steps that don't exist are now treated as unknown steps
	assert.Contains(t, result.Error.Error(), "unknown step type")
}

func TestStepExecutor_RegisterCustomHandler(t *testing.T) {
	executor := NewStepExecutor(nil, nil, "", "")

	// Register a custom handler
	customHandler := &mockStepHandler{
		output: "Custom step executed",
	}
	executor.Register("custom.test", customHandler)

	assert.True(t, executor.IsRegistered("custom.test"))

	ctx := context.Background()
	result, err := executor.Execute(ctx, "custom.test", "test-custom", map[string]interface{}{}, nil, 0, nil, false)

	require.NoError(t, err)
	assert.True(t, result.Success)
	assert.Equal(t, "Custom step executed", result.Output)
}

func TestStepExecutor_IsRegistered(t *testing.T) {
	executor := NewStepExecutor(nil, nil, "", "")

	assert.True(t, executor.IsRegistered("stdlib.log"))
	assert.True(t, executor.IsRegistered("stdlib.wait"))
	assert.False(t, executor.IsRegistered("unknown.step"))
}

// mockStepHandler is a mock implementation of StepHandler for testing
type mockStepHandler struct {
	output  string
	success bool
	err     error
}

func (m *mockStepHandler) Execute(ctx context.Context, config map[string]interface{}, isRetryAfterWait bool) (*StepResult, error) {
	return &StepResult{
		Success: m.success || m.err == nil,
		Output:  m.output,
		Error:   m.err,
	}, nil
}

func TestStepExecutor_TemplateRendering(t *testing.T) {
	executor := NewStepExecutor(nil, nil, "", "")
	ctx := context.Background()

	// Test with simple string template
	variables := map[string]any{
		"environment": "production",
		"version":     "1.2.3",
	}

	result, err := executor.Execute(ctx, "stdlib.log", "test-log", map[string]interface{}{
		"message": "Deploying version {{ version }} to {{ environment }}",
	}, variables, 0, nil, false)

	require.NoError(t, err)
	assert.True(t, result.Success)
	assert.Contains(t, result.Output, "Deploying version 1.2.3 to production")
}

func TestStepExecutor_TemplateRendering_MultipleTypes(t *testing.T) {
	executor := NewStepExecutor(nil, nil, "", "")
	ctx := context.Background()

	// Test with different variable types
	variables := map[string]any{
		"name":    "myapp",
		"count":   42,
		"enabled": true,
		"ratio":   3.14,
	}

	result, err := executor.Execute(ctx, "stdlib.log", "test-log", map[string]interface{}{
		"message": "App: {{ name }}, Count: {{ count }}, Enabled: {{ enabled }}, Ratio: {{ ratio }}",
	}, variables, 0, nil, false)

	require.NoError(t, err)
	assert.True(t, result.Success)
	assert.Contains(t, result.Output, "App: myapp")
	assert.Contains(t, result.Output, "Count: 42")
	assert.Contains(t, result.Output, "Enabled: True") // Pongo2 capitalizes boolean values
	assert.Contains(t, result.Output, "Ratio: 3.14")
}

func TestStepExecutor_TemplateRendering_NestedConfig(t *testing.T) {
	executor := NewStepExecutor(nil, nil, "", "")
	ctx := context.Background()

	// Register a mock handler that checks nested config
	mockHandler := &mockStepHandler{
		output:  "Nested config processed",
		success: true,
	}
	executor.Register("custom.nested", mockHandler)

	variables := map[string]any{
		"host": "example.com",
		"port": "8080",
	}

	// Config with nested structure
	config := map[string]interface{}{
		"server": map[string]interface{}{
			"url": "https://{{ host }}:{{ port }}",
		},
		"message": "Connecting to {{ host }}",
	}

	result, err := executor.Execute(ctx, "custom.nested", "test-nested", config, variables, 0, nil, false)

	require.NoError(t, err)
	assert.True(t, result.Success)
}

func TestStepExecutor_TemplateRendering_NoVariables(t *testing.T) {
	executor := NewStepExecutor(nil, nil, "", "")
	ctx := context.Background()

	// Test without any variables
	result, err := executor.Execute(ctx, "stdlib.log", "test-log", map[string]interface{}{
		"message": "Static message without templates",
	}, nil, 0, nil, false)

	require.NoError(t, err)
	assert.True(t, result.Success)
	assert.Contains(t, result.Output, "Static message without templates")
}

func TestStepExecutor_TemplateRendering_InvalidTemplate(t *testing.T) {
	executor := NewStepExecutor(nil, nil, "", "")
	ctx := context.Background()

	variables := map[string]any{
		"name": "test",
	}

	// Invalid pongo2 template syntax
	result, err := executor.Execute(ctx, "stdlib.log", "test-log", map[string]interface{}{
		"message": "{{ unclosed ",
	}, variables, 0, nil, false)

	require.NoError(t, err)
	assert.False(t, result.Success)
	assert.NotNil(t, result.Error)
	assert.Contains(t, result.Error.Error(), "failed to parse template")
}

func TestStepExecutor_TemplateRendering_MissingVariable(t *testing.T) {
	executor := NewStepExecutor(nil, nil, "", "")
	ctx := context.Background()

	variables := map[string]any{
		"name": "test",
	}

	// Reference undefined variable - pongo2 will treat it as empty/nil
	result, err := executor.Execute(ctx, "stdlib.log", "test-log", map[string]interface{}{
		"message": "Hello {{ undefined_var }}",
	}, variables, 0, nil, false)

	require.NoError(t, err)
	assert.True(t, result.Success)
	// Pongo2 renders undefined variables as empty string
	assert.Contains(t, result.Output, "Hello ")
}
