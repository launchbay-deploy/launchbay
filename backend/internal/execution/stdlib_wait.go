package execution

import (
	"context"
	"fmt"
	"log/slog"
)

// WaitStepHandler handles stdlib.wait step execution
type WaitStepHandler struct {
	deployLogger DeployLogger
}

// SetDeployLogger sets the deploy logger for this handler
func (h *WaitStepHandler) SetDeployLogger(logger DeployLogger) {
	h.deployLogger = logger
}

// Execute executes a wait step
// This returns a Waiting result which tells the worker to reschedule
// the job using River's ScheduledAt feature instead of blocking
func (h *WaitStepHandler) Execute(ctx context.Context, config map[string]interface{}, isRetryAfterWait bool) (*StepResult, error) {
	// Parse config into strongly-typed spec
	spec, err := ParseSpec[WaitStepSpec](config)
	if err != nil {
		return &StepResult{
			Success: false,
			Output:  "",
			Error:   fmt.Errorf("failed to parse wait step spec: %w", err),
		}, nil
	}

	// Validation (should already be done by registry, but defensive check)
	if spec.WaitTimeSecs <= 0 {
		return &StepResult{
			Success: false,
			Output:  "",
			Error:   fmt.Errorf("waitTimeSecs is required and must be greater than 0"),
		}, nil
	}

	if spec.WaitTimeSecs > 3600 {
		return &StepResult{
			Success: false,
			Output:  "",
			Error:   fmt.Errorf("waitTimeSecs cannot exceed 3600 seconds (1 hour)"),
		}, nil
	}

	// If this is a retry after wait, the wait is complete
	if isRetryAfterWait {
		slog.Info("Wait step completed after rescheduling",
			"wait_seconds", spec.WaitTimeSecs,
		)

		return &StepResult{
			Success:      true,
			Waiting:      false,
			WaitDuration: 0,
			Output:       fmt.Sprintf("Waited for %.0f seconds", spec.WaitTimeSecs),
			Error:        nil,
		}, nil
	}

	// Initial execution - initiate the wait
	if h.deployLogger != nil {
		h.deployLogger.WriteLine(ctx, fmt.Sprintf("Waiting for %.0f seconds", spec.WaitTimeSecs))
	}
	slog.Info("Wait step initiated - returning wait state for rescheduling",
		"wait_seconds", spec.WaitTimeSecs,
	)

	// Return a Waiting result that tells the worker to reschedule the job
	// The worker will reschedule this job to run after WaitDuration seconds
	return &StepResult{
		Success:      true,
		Waiting:      true,
		WaitDuration: spec.WaitTimeSecs,
		Output:       fmt.Sprintf("Waiting for %.0f seconds", spec.WaitTimeSecs),
		Error:        nil,
	}, nil
}
