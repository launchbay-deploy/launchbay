package execution

import (
	"context"
	"fmt"
	"launchbay/internal/repository"
	"launchbay/internal/util"
	"log/slog"
)

// StepResult represents the result of executing a step
type StepResult struct {
	Success          bool
	Output           string
	Error            error
	Waiting          bool    // True if step is waiting (e.g., stdlib.wait, stdlib.githubactions polling)
	WaitDuration     float64 // Duration to wait in seconds (only used if Waiting=true)
	ExternalID       *string // External tracking ID (e.g., GitHub Actions run ID)
	SatelliteJobID   *int    // ID of SatelliteJob when step is executed by satellite (external steps)
	PendingSatellite bool    // True if step is pending satellite execution
}

// DeployLogger defines the interface for logging deploy output
// This avoids circular dependencies with the logging package
type DeployLogger interface {
	WriteLine(ctx context.Context, line string) error
	WriteLines(ctx context.Context, lines []string) error
	Flush(ctx context.Context) error
}

// StepHandler defines the interface for step execution handlers
type StepHandler interface {
	Execute(ctx context.Context, config map[string]interface{}, isRetryAfterWait bool) (*StepResult, error)
}

// DeployLoggerAware is an optional interface that handlers can implement
// to receive the deploy logger
type DeployLoggerAware interface {
	SetDeployLogger(logger DeployLogger)
}

// StepExecutor manages the execution of steps
type StepExecutor struct {
	handlers                map[string]StepHandler
	stdlibTypes             map[string]bool // Track which types are stdlib
	stepTypeRegistry        repository.StepTypeRegistryRepository
	connectionRepo          repository.ConnectionRepository
	githubAppPrivateKeyPath string
	githubAppID             string
	deployLogger            DeployLogger // Optional deploy logger for step output
}

// NewStepExecutor creates a new step executor with registered handlers
// stepTypeRegistry can be nil for tests or when only stdlib steps are used
func NewStepExecutor(
	stepTypeRegistry repository.StepTypeRegistryRepository,
	connectionRepo repository.ConnectionRepository,
	githubAppPrivateKeyPath string,
	githubAppID string,
) *StepExecutor {
	e := &StepExecutor{
		handlers:                make(map[string]StepHandler),
		stdlibTypes:             make(map[string]bool),
		stepTypeRegistry:        stepTypeRegistry,
		connectionRepo:          connectionRepo,
		githubAppPrivateKeyPath: githubAppPrivateKeyPath,
		githubAppID:             githubAppID,
	}

	// Register standard library handlers and track them as stdlib types
	e.registerStdlib("stdlib.wait", &WaitStepHandler{})
	e.registerStdlib("stdlib.log", &LogStepHandler{})
	e.registerStdlib("stdlib.githubactions", nil) // Dynamic handler, created per execution

	return e
}

// registerStdlib registers a stdlib handler and marks it as a stdlib type
func (e *StepExecutor) registerStdlib(stepType string, handler StepHandler) {
	e.handlers[stepType] = handler
	e.stdlibTypes[stepType] = true
}

// Register registers a step handler for a specific step type
func (e *StepExecutor) Register(stepType string, handler StepHandler) {
	e.handlers[stepType] = handler
}

// RunsInWorker reports whether this executor runs a step type itself rather
// than dispatching it to a satellite. Only such a step may have its secrets
// resolved in this process. See adr/secrets/satellite-side-resolution.md.
func (e *StepExecutor) RunsInWorker(stepType string) bool {
	return e.stdlibTypes[stepType]
}

// SetDeployLogger sets the deploy logger for this executor
// The logger will be passed to handlers that implement DeployLoggerAware
func (e *StepExecutor) SetDeployLogger(logger DeployLogger) {
	e.deployLogger = logger
}

// Execute executes a step based on its type
// variables are template variables that will be used to render any string values in the config
// organizationID is the internal organization ID for looking up external step types in the database
// previousExternalID is the external tracking ID from a previous execution (for polling async operations)
func (e *StepExecutor) Execute(ctx context.Context, stepType string, stepName string, config map[string]interface{}, variables map[string]any, organizationID int, previousExternalID *string, isRetryAfterWait bool) (*StepResult, error) {
	handler, ok := e.handlers[stepType]

	// Special handling for stdlib.githubactions - create handler dynamically
	// Check if handler is nil OR if it's the github actions type (since we register it with nil handler)
	if stepType == "stdlib.githubactions" && (handler == nil || !ok) {
		githubHandler, err := NewGitHubActionsStepHandler(
			e.connectionRepo,
			e.githubAppPrivateKeyPath,
			e.githubAppID,
			organizationID,
			previousExternalID,
		)
		if err != nil {
			return &StepResult{
				Success: false,
				Output:  "",
				Error:   fmt.Errorf("failed to create GitHub Actions handler: %w", err),
			}, nil
		}
		// Pass deploy logger if available
		if e.deployLogger != nil {
			githubHandler.SetDeployLogger(e.deployLogger)
		}
		handler = githubHandler
		ok = true // Mark as found
	}

	// Pass deploy logger to handler if it implements DeployLoggerAware
	if e.deployLogger != nil && handler != nil {
		if aware, ok := handler.(DeployLoggerAware); ok {
			aware.SetDeployLogger(e.deployLogger)
		}
	}

	if !ok || handler == nil {
		// Not a registered handler - check if it's stdlib or external
		if e.isStdlibType(stepType) {
			// This is a stdlib type but handler wasn't registered (shouldn't happen)
			return &StepResult{
				Success: false,
				Output:  "",
				Error:   fmt.Errorf("stdlib step type %s is not registered", stepType),
			}, nil
		}

		// Not stdlib - check if it exists in the database as an external step type
		if e.stepTypeRegistry != nil {
			exists, err := e.externalStepTypeExists(ctx, stepType, organizationID)
			if err != nil {
				return &StepResult{
					Success: false,
					Output:  "",
					Error:   fmt.Errorf("failed to check external step type: %w", err),
				}, nil
			}

			if exists {
				// External step type exists - indicate it needs satellite execution
				return &StepResult{
					Success:          true, // Not an error - this is expected for external steps
					Output:           "",
					PendingSatellite: true, // Indicates this step needs to be executed by a satellite
				}, nil
			}
		}

		// Step type doesn't exist anywhere
		return &StepResult{
			Success: false,
			Output:  "",
			Error:   fmt.Errorf("unknown step type: %s (not found in stdlib or external registry)", stepType),
		}, nil
	}

	// Render templates in config before passing to handler
	renderedConfig, err := util.RenderTemplates(config, variables)
	if err != nil {
		return &StepResult{
			Success: false,
			Output:  "",
			Error:   fmt.Errorf("failed to render template in config: %w", err),
		}, nil
	}

	// Log step execution if deploy logger is available
	if e.deployLogger != nil {
		if !isRetryAfterWait {
			e.deployLogger.WriteLine(ctx, fmt.Sprintf("Executing step '%s' (type: %s)...", stepName, stepType))
		}
	}

	return handler.Execute(ctx, renderedConfig, isRetryAfterWait)
}

// isStdlibType checks if a step type is a stdlib type
func (e *StepExecutor) isStdlibType(stepType string) bool {
	return e.stdlibTypes[stepType]
}

// externalStepTypeExists checks if an external step type exists in the database
func (e *StepExecutor) externalStepTypeExists(ctx context.Context, stepType string, organizationID int) (bool, error) {
	slog.Info(fmt.Sprintf("[Executor] Checking if external step type '%s' exists for org %d", stepType, organizationID))
	// Check if any version of this step type exists in the database
	exists, err := e.stepTypeRegistry.ExistsByName(ctx, organizationID, stepType)
	if err != nil {
		slog.Error(fmt.Sprintf("[Executor] Error checking external step type '%s' for org %d: %v", stepType, organizationID, err))
		return false, err
	}
	if exists {
		slog.Info(fmt.Sprintf("[Executor] External step type '%s' FOUND for org %d", stepType, organizationID))
	} else {
		slog.Warn(fmt.Sprintf("[Executor] External step type '%s' NOT FOUND for org %d", stepType, organizationID))
	}
	return exists, nil
}

// IsRegistered checks if a step type has a registered handler
func (e *StepExecutor) IsRegistered(stepType string) bool {
	_, ok := e.handlers[stepType]
	return ok
}
