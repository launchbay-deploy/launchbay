package execution

import (
	"context"
	"fmt"
	"log/slog"
)

// LogStepHandler handles stdlib.log step execution
type LogStepHandler struct{}

// Execute executes a log step
func (h *LogStepHandler) Execute(ctx context.Context, config map[string]interface{}, isRetryAfterWait bool) (*StepResult, error) {
	// Parse config into strongly-typed spec
	spec, err := ParseSpec[LogStepSpec](config)
	if err != nil {
		return &StepResult{
			Success: false,
			Output:  "",
			Error:   fmt.Errorf("failed to parse log step spec: %w", err),
		}, nil
	}

	// Validate required fields
	if spec.Message == "" {
		return &StepResult{
			Success: false,
			Output:  "",
			Error:   fmt.Errorf("message config is required and must be a string"),
		}, nil
	}

	// The message is the step's output, which the worker writes to the deploy
	// log. It is deliberately not printed here: after resolution it can carry
	// a secret value, and the process log is no place for one.
	// See adr/secrets/satellite-side-resolution.md.
	slog.Info("Deploy step log")

	// Return success with the message as output
	return &StepResult{
		Success: true,
		Output:  fmt.Sprintf("Logged: %s", spec.Message),
		Error:   nil,
	}, nil
}
