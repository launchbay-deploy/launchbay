package queue

import (
	"context"
	"encoding/json"
	"fmt"
	deployent "launchbay/ent/deploy"
	"launchbay/internal/deploy_logger"
	"launchbay/internal/execution"
	"launchbay/internal/repository"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/riverqueue/river"
)

// StepSequenceValidator defines the interface for validating step sequence definitions
type StepSequenceValidator interface {
	ValidateStepSequenceDefinition(ctx context.Context, orgPublicID uuid.UUID, stepSeqDef map[string]interface{}) error
}

// JobInserter defines the interface for inserting jobs into the queue
type JobInserter interface {
	InsertExecuteStepJob(ctx context.Context, deployID, stepID, hookName string, stepIndex int) error
}

// InitializeDeployJobArgs represents the arguments for initializing a deploy
type InitializeDeployJobArgs struct {
	DeployID string `json:"deploy_id"`
}

// Kind returns the unique job kind identifier
func (InitializeDeployJobArgs) Kind() string {
	return "initialize_deploy"
}

// InitializeDeployWorker processes deploy initialization jobs
type InitializeDeployWorker struct {
	river.WorkerDefaults[InitializeDeployJobArgs]
	deployRepo           repository.DeployRepository
	deployStepRepo       repository.DeployStepRepository
	stepTypeRegistryRepo repository.StepTypeRegistryRepository
	deployLogRepo        repository.DeployLogRepository
	logLineRepo          repository.LogLineRepository
	deployCompletion     DeployCompletionService
	parser               *execution.Parser
	validator            StepSequenceValidator
	jobInserter          JobInserter
}

// NewInitializeDeployWorker creates a new initialize deploy worker
func NewInitializeDeployWorker(deployRepo repository.DeployRepository, deployStepRepo repository.DeployStepRepository, stepTypeRegistryRepo repository.StepTypeRegistryRepository, deployLogRepo repository.DeployLogRepository, logLineRepo repository.LogLineRepository, deployCompletion DeployCompletionService, validator StepSequenceValidator, jobInserter JobInserter) *InitializeDeployWorker {
	return &InitializeDeployWorker{
		deployRepo:           deployRepo,
		deployStepRepo:       deployStepRepo,
		stepTypeRegistryRepo: stepTypeRegistryRepo,
		deployLogRepo:        deployLogRepo,
		logLineRepo:          logLineRepo,
		deployCompletion:     deployCompletion,
		parser:               execution.NewParser(stepTypeRegistryRepo),
		validator:            validator,
		jobInserter:          jobInserter,
	}
}

// Work processes a deploy initialization job
func (w *InitializeDeployWorker) Work(ctx context.Context, job *river.Job[InitializeDeployJobArgs]) error {
	slog.Info(fmt.Sprintf("[InitDeploy] Starting initialization for deploy %s (job_id=%d, attempt=%d)", job.Args.DeployID, job.ID, job.Attempt))

	// Parse the deploy ID
	deployID, err := uuid.Parse(job.Args.DeployID)
	if err != nil {
		slog.Error(fmt.Sprintf("[InitDeploy] Failed to parse deploy ID '%s': %v", job.Args.DeployID, err))
		return fmt.Errorf("failed to parse deploy ID: %w", err)
	}

	slog.Info(fmt.Sprintf("[InitDeploy] Loading deploy %s from database", deployID))

	// Load the deploy with its application
	deploy, err := w.deployRepo.GetByPublicIDOnly(ctx, deployID)
	if err != nil {
		slog.Error(fmt.Sprintf("[InitDeploy] Failed to load deploy %s from database: %v", deployID, err))
		return fmt.Errorf("failed to get deploy: %w", err)
	}

	slog.Info(fmt.Sprintf("[InitDeploy] Loaded deploy %s with status=%s, targets=%v", deploy.PublicID, deploy.Status, deploy.Targets))

	// Check if deploy has been cancelled before initialization
	if deploy.Status == deployent.StatusCancelled {
		slog.Info(fmt.Sprintf("[InitDeploy] Deploy %s already cancelled - skipping initialization", deployID))
		return nil // Successfully complete this job without doing any work
	}

	// Check if deploy is being cancelled (soft cancel) - complete the cancellation
	if deploy.Status == deployent.StatusCancelling {
		slog.Info(fmt.Sprintf("[InitDeploy] Deploy %s is being cancelled - completing cancellation", deployID))

		// Mark all remaining pending steps as skipped (there shouldn't be any yet, but just in case)
		skippedCount, err := w.deployStepRepo.MarkRemainingAsSkipped(ctx, deploy.ID)
		if err != nil {
			slog.Error("Failed to mark remaining steps as skipped", "error", err)
		} else if skippedCount > 0 {
			slog.Info("Marked remaining steps as skipped", "count", skippedCount)
		}

		// Update deploy status to cancelled
		_, err = w.deployRepo.SetCancelled(ctx, deploy.ID)
		if err != nil {
			slog.Error("Failed to set deploy as cancelled", "error", err)
			return fmt.Errorf("failed to set deploy as cancelled: %w", err)
		}

		slog.Info("Deploy cancellation complete during initialization",
			"deploy_id", deployID,
		)

		// Publish status update for WebSocket clients
		statusMsg := map[string]interface{}{
			"type":   "deploy_cancelled",
			"deploy": deploy.PublicID.String(),
		}
		if statusBytes, err := json.Marshal(statusMsg); err == nil {
			if pubErr := Publish("deploy."+deploy.PublicID.String(), statusBytes); pubErr != nil {
				slog.Warn("Failed to publish deploy cancelled status", "error", pubErr)
			}
		}

		return nil // Successfully complete this job without initializing
	}

	// Create deploy logger
	deployLogger := deploy_logger.NewDeployLogger(deploy.ID, deploy.PublicID, w.deployRepo, w.deployLogRepo, w.logLineRepo, Publish)
	defer func() {
		if flushErr := deployLogger.Flush(ctx); flushErr != nil {
			slog.Error("Failed to flush deploy logs", "error", flushErr, "deploy_id", deploy.PublicID)
		}
	}()

	// Log initialization start
	if err := deployLogger.WriteLine(ctx, fmt.Sprintf("=== Deploy Initialization Started (Job ID: %s, Attempt: %d) ===", deployID, job.Attempt)); err != nil {
		slog.Warn("Failed to write deploy log", "error", err)
	}

	// Query the application to get step sequence definition
	slog.Info(fmt.Sprintf("[InitDeploy] Loading application for deploy %s", deploy.PublicID))
	app, err := deploy.QueryApplication().Only(ctx)
	if err != nil {
		slog.Error(fmt.Sprintf("[InitDeploy] Failed to load application for deploy %s: %v", deploy.PublicID, err))
		deployLogger.WriteLine(ctx, fmt.Sprintf("ERROR: Failed to get application: %v", err))
		return fmt.Errorf("failed to get application: %w", err)
	}

	slog.Info(fmt.Sprintf("[InitDeploy] Loaded application '%s' (id=%s) for deploy %s", app.Name, app.PublicID, deploy.PublicID))
	deployLogger.WriteLine(ctx, fmt.Sprintf("Application: %s (%s)", app.Name, app.PublicID))

	// Check if step sequence definition exists
	if app.StepSequenceDefinition == nil || len(app.StepSequenceDefinition) == 0 {
		slog.Warn(fmt.Sprintf("[InitDeploy] Application %s has no step sequence - deploy %s fails", app.PublicID, deploy.PublicID))
		deployLogger.WriteLine(ctx, "ERROR: The application has no step sequence, so there is nothing to deploy")
		// Creating a deploy refuses an application without a step sequence,
		// and the API cannot clear one, so this is only reached when the
		// database was changed underneath. End the deploy as failed: never
		// leave it pending, and never record a release that ran nothing.
		if _, err := deploy.Update().SetStatus(deployent.StatusFailure).SetFinished(time.Now()).Save(ctx); err != nil {
			return fmt.Errorf("failed to mark deploy as failure: %w", err)
		}
		return nil
	}

	slog.Info(fmt.Sprintf("[InitDeploy] Found step sequence definition for application %s with %d keys", app.PublicID, len(app.StepSequenceDefinition)))

	// Get organization ID for schema validation
	slog.Info(fmt.Sprintf("[InitDeploy] Loading application group for app %s", app.PublicID))
	appGroup, err := app.QueryApplicationgroup().Only(ctx)
	if err != nil {
		slog.Error(fmt.Sprintf("[InitDeploy] Failed to load application group for app %s: %v", app.PublicID, err))
		deployLogger.WriteLine(ctx, fmt.Sprintf("ERROR: Failed to get application group: %v", err))
		return fmt.Errorf("failed to get application group: %w", err)
	}

	slog.Info(fmt.Sprintf("[InitDeploy] Loading organization for app group %s", appGroup.PublicID))
	org, err := appGroup.QueryOrganization().Only(ctx)
	if err != nil {
		slog.Error(fmt.Sprintf("[InitDeploy] Failed to load organization for app group %s: %v", appGroup.PublicID, err))
		deployLogger.WriteLine(ctx, fmt.Sprintf("ERROR: Failed to get organization: %v", err))
		return fmt.Errorf("failed to get organization: %w", err)
	}

	slog.Info(fmt.Sprintf("[InitDeploy] Loaded organization '%s' (id=%s)", org.Name, org.PublicID))
	deployLogger.WriteLine(ctx, fmt.Sprintf("Organization: %s", org.Name))
	deployLogger.WriteLine(ctx, "Validating step sequence definition...")

	// Validate step sequence definition against schema
	slog.Info(fmt.Sprintf("[InitDeploy] Validating step sequence definition for org %s", org.PublicID))
	if err := w.validator.ValidateStepSequenceDefinition(ctx, org.PublicID, app.StepSequenceDefinition); err != nil {
		slog.Error(fmt.Sprintf("[InitDeploy] Step sequence validation failed for deploy %s: %v", deploy.PublicID, err))
		deployLogger.WriteLine(ctx, fmt.Sprintf("ERROR: Invalid step sequence definition: %v", err))
		return fmt.Errorf("invalid step sequence definition: %w", err)
	}

	slog.Info(fmt.Sprintf("[InitDeploy] Step sequence definition validated successfully for deploy %s", deploy.PublicID))
	deployLogger.WriteLine(ctx, "Step sequence definition validated successfully")

	// Parse the step sequence definition
	stepSeqJSON, err := json.Marshal(app.StepSequenceDefinition)
	if err != nil {
		slog.Error(fmt.Sprintf("[InitDeploy] Failed to marshal step sequence for deploy %s: %v", deploy.PublicID, err))
		deployLogger.WriteLine(ctx, fmt.Sprintf("ERROR: Failed to marshal step sequence: %v", err))
		return fmt.Errorf("failed to marshal step sequence definition: %w", err)
	}

	slog.Info(fmt.Sprintf("[InitDeploy] Parsing step sequence for deploy %s (json length: %d bytes)", deploy.PublicID, len(stepSeqJSON)))
	deployLogger.WriteLine(ctx, "Parsing step sequence...")
	stepSequence, err := w.parser.ParseStepSequence(ctx, org.ID, string(stepSeqJSON))
	if err != nil {
		slog.Error(fmt.Sprintf("[InitDeploy] Failed to parse step sequence for deploy %s: %v", deploy.PublicID, err))
		deployLogger.WriteLine(ctx, fmt.Sprintf("ERROR: Failed to parse step sequence: %v", err))
		return fmt.Errorf("failed to parse step sequence: %w", err)
	}

	slog.Info(fmt.Sprintf("[InitDeploy] Step sequence parsed successfully for deploy %s", deploy.PublicID))

	// Get hooks for deploy method (assuming deploy method for now)
	// TODO: Support undeploy method based on deploy type
	slog.Info(fmt.Sprintf("[InitDeploy] Getting hooks for deploy method for deploy %s", deploy.PublicID))
	hooks, err := w.parser.GetHooksForMethod(stepSequence, execution.MethodDeploy)
	if err != nil {
		slog.Error(fmt.Sprintf("[InitDeploy] Failed to get hooks for deploy method for deploy %s: %v", deploy.PublicID, err))
		deployLogger.WriteLine(ctx, fmt.Sprintf("ERROR: Failed to get hooks for deploy method: %v", err))
		return fmt.Errorf("failed to get hooks for deploy method: %w", err)
	}

	slog.Info(fmt.Sprintf("[InitDeploy] Got hooks for deploy method for deploy %s", deploy.PublicID))

	// Store the step sequence definition in the deploy record
	deploy, err = deploy.Update().
		SetStepSequenceDefinition(string(stepSeqJSON)).
		Save(ctx)
	if err != nil {
		return fmt.Errorf("failed to update deploy with step sequence: %w", err)
	}

	// Initialize hook statuses
	slog.Info(fmt.Sprintf("[InitDeploy] Initializing hook statuses for deploy %s", deploy.PublicID))
	deployLogger.WriteLine(ctx, "Initializing hook statuses...")
	hookStatuses := make(map[string]string)
	for _, hookName := range execution.AllHooks() {
		hasSteps := hooks.HasSteps(hookName)
		if hasSteps {
			hookStatuses[string(hookName)] = "pending"
			slog.Info(fmt.Sprintf("[InitDeploy] Hook '%s' has steps - status=pending", hookName))
		} else {
			hookStatuses[string(hookName)] = "skipped"
			slog.Info(fmt.Sprintf("[InitDeploy] Hook '%s' has no steps - status=skipped", hookName))
		}
	}

	// Handle onFailure hook separately since it's not in AllHooks()
	if hooks.HasSteps(execution.HookOnFailure) {
		hookStatuses[string(execution.HookOnFailure)] = "pending"
		slog.Info(fmt.Sprintf("[InitDeploy] Hook 'onFailure' has steps - status=pending"))
	} else {
		hookStatuses[string(execution.HookOnFailure)] = "skipped"
		slog.Info(fmt.Sprintf("[InitDeploy] Hook 'onFailure' has no steps - status=skipped"))
	}

	// Update deploy with hook statuses
	deploy, err = deploy.Update().
		SetHookStatuses(hookStatuses).
		Save(ctx)
	if err != nil {
		slog.Error(fmt.Sprintf("[InitDeploy] Failed to update hook statuses for deploy %s: %v", deploy.PublicID, err))
		deployLogger.WriteLine(ctx, fmt.Sprintf("ERROR: Failed to update hook statuses: %v", err))
		return fmt.Errorf("failed to update deploy with hook statuses: %w", err)
	}

	slog.Info(fmt.Sprintf("[InitDeploy] Hook statuses initialized for deploy %s: %v", deploy.PublicID, hookStatuses))

	// Log hook statuses
	for hookName, status := range hookStatuses {
		deployLogger.WriteLine(ctx, fmt.Sprintf("  Hook '%s': %s", hookName, status))
	}

	// Create DeployStep records for all steps in all hooks
	slog.Info(fmt.Sprintf("[InitDeploy] Creating deploy step records for deploy %s", deploy.PublicID))
	deployLogger.WriteLine(ctx, "Creating deploy step records...")
	totalSteps := 0
	for _, hookName := range execution.AllHooks() {
		steps := hooks.GetSteps(hookName)
		if len(steps) > 0 {
			slog.Info(fmt.Sprintf("[InitDeploy] Creating %d steps for hook '%s' in deploy %s", len(steps), hookName, deploy.PublicID))
			deployLogger.WriteLine(ctx, fmt.Sprintf("  Hook '%s': %d steps", hookName, len(steps)))
		}
		for i, step := range steps {
			slog.Info(fmt.Sprintf("[InitDeploy] Creating step %d for hook '%s': name='%s', type='%s'", i, hookName, step.Name, step.Type))
			_, err := w.deployStepRepo.Create(
				ctx,
				deploy.ID,
				string(hookName),
				i,
				step.Name,
				step.Type,
				step.Spec,
			)
			if err != nil {
				slog.Error(fmt.Sprintf("[InitDeploy] Failed to create deploy step %d for hook '%s': %v", i, hookName, err))
				deployLogger.WriteLine(ctx, fmt.Sprintf("ERROR: Failed to create deploy step: %v", err))
				return fmt.Errorf("failed to create deploy step: %w", err)
			}
			totalSteps++
		}
	}

	// Create DeployStep records for onFailure hook
	onFailureSteps := hooks.GetSteps(execution.HookOnFailure)
	if len(onFailureSteps) > 0 {
		slog.Info(fmt.Sprintf("[InitDeploy] Creating %d onFailure steps for deploy %s", len(onFailureSteps), deploy.PublicID))
		deployLogger.WriteLine(ctx, fmt.Sprintf("  Hook 'onFailure': %d steps", len(onFailureSteps)))
	}
	for i, step := range onFailureSteps {
		slog.Info(fmt.Sprintf("[InitDeploy] Creating onFailure step %d: name='%s', type='%s'", i, step.Name, step.Type))
		_, err := w.deployStepRepo.Create(
			ctx,
			deploy.ID,
			string(execution.HookOnFailure),
			i,
			step.Name,
			step.Type,
			step.Spec,
		)
		if err != nil {
			slog.Error(fmt.Sprintf("[InitDeploy] Failed to create onFailure step %d: %v", i, err))
			deployLogger.WriteLine(ctx, fmt.Sprintf("ERROR: Failed to create onFailure step: %v", err))
			return fmt.Errorf("failed to create onFailure deploy step: %w", err)
		}
	}

	slog.Info(fmt.Sprintf("[InitDeploy] Deploy steps created for deploy %s: total=%d, onFailure=%d", deploy.PublicID, totalSteps, len(onFailureSteps)))
	deployLogger.WriteLine(ctx, fmt.Sprintf("Total steps created: %d (including %d onFailure steps)", totalSteps+len(onFailureSteps), len(onFailureSteps)))

	// Find the first hook with steps and enqueue its first step
	slog.Info(fmt.Sprintf("[InitDeploy] Finding first hook with steps for deploy %s", deploy.PublicID))
	var firstHook execution.HookName
	for _, hookName := range execution.AllHooks() {
		if hooks.HasSteps(hookName) {
			firstHook = hookName
			slog.Info(fmt.Sprintf("[InitDeploy] First hook with steps is '%s' for deploy %s", hookName, deploy.PublicID))
			break
		}
	}

	if firstHook == "" {
		slog.Info(fmt.Sprintf("[InitDeploy] No executable hooks found for deploy %s - marking as success", deploy.PublicID))
		deployLogger.WriteLine(ctx, "No executable hooks found - deploy will complete immediately")
		// No steps to execute, mark deploy as success using the completion service
		return w.deployCompletion.MarkDeploySuccess(ctx, deploy.ID)
	}

	// Get the first step of the first hook
	slog.Info(fmt.Sprintf("[InitDeploy] Getting first step of hook '%s' for deploy %s", firstHook, deploy.PublicID))
	firstSteps, err := w.deployStepRepo.GetByDeployAndHook(ctx, deploy.ID, string(firstHook))
	if err != nil {
		slog.Error(fmt.Sprintf("[InitDeploy] Failed to get first steps from hook '%s' for deploy %s: %v", firstHook, deploy.PublicID, err))
		deployLogger.WriteLine(ctx, fmt.Sprintf("ERROR: Failed to get first steps: %v", err))
		return fmt.Errorf("failed to get first steps: %w", err)
	}

	if len(firstSteps) == 0 {
		slog.Error(fmt.Sprintf("[InitDeploy] No steps found for hook '%s' in deploy %s (this should not happen)", firstHook, deploy.PublicID))
		deployLogger.WriteLine(ctx, fmt.Sprintf("ERROR: No steps found for hook %s", firstHook))
		return fmt.Errorf("no steps found for hook %s", firstHook)
	}

	firstStep := firstSteps[0]
	slog.Info(fmt.Sprintf("[InitDeploy] First step for deploy %s: id=%s, type='%s', name='%s'", deploy.PublicID, firstStep.PublicID, firstStep.StepType, firstStep.StepName))

	// Enqueue ExecuteStepJob for the first step
	slog.Info(fmt.Sprintf("[InitDeploy] Enqueueing first step %s (type=%s) from hook '%s' for deploy %s", firstStep.PublicID, firstStep.StepType, firstHook, deploy.PublicID))
	deployLogger.WriteLine(ctx, fmt.Sprintf("Enqueueing first step: %s (type: %s) from hook '%s'", firstStep.PublicID, firstStep.StepType, firstHook))

	err = w.jobInserter.InsertExecuteStepJob(
		ctx,
		deploy.PublicID.String(),
		firstStep.PublicID.String(),
		string(firstHook),
		0,
	)
	if err != nil {
		slog.Error(fmt.Sprintf("[InitDeploy] Failed to enqueue first step %s for deploy %s: %v", firstStep.PublicID, deploy.PublicID, err))
		deployLogger.WriteLine(ctx, fmt.Sprintf("ERROR: Failed to enqueue first step: %v", err))
		return fmt.Errorf("failed to enqueue first step: %w", err)
	}

	slog.Info(fmt.Sprintf("[InitDeploy] Deploy initialization complete for deploy %s (job_id=%d, total_steps=%d)", deploy.PublicID, job.ID, totalSteps))
	deployLogger.WriteLine(ctx, "=== Deploy Initialization Complete ===")

	return nil
}
