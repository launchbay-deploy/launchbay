package queue

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"launchbay/ent"
	deployent "launchbay/ent/deploy"
	"launchbay/ent/deploystep"
	"launchbay/internal/deploy_logger"
	"launchbay/internal/dto"
	"launchbay/internal/execution"
	"launchbay/internal/repository"
	"launchbay/internal/satellitemsg"
	"launchbay/internal/secretref"
	"launchbay/internal/secrets"
	"launchbay/internal/util"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/riverqueue/river"
)

// ErrNoSatellitesAvailable is returned when no satellites are available to execute a step
var ErrNoSatellitesAvailable = errors.New("no satellites available")

// ErrDeployCancelled is returned when the deploy has been cancelled or already failed
var ErrDeployCancelled = errors.New("deploy has been cancelled or already failed")

// ExecuteStepWorker processes individual step execution jobs
type ExecuteStepWorker struct {
	river.WorkerDefaults[ExecuteStepJobArgs]
	deployRepo           repository.DeployRepository
	deployStepRepo       repository.DeployStepRepository
	stepTypeRegistryRepo repository.StepTypeRegistryRepository
	satelliteRepo        repository.SatelliteRepository
	satelliteJobRepo     repository.SatelliteJobRepository
	connectionRepo       repository.ConnectionRepository
	deployLogRepo        repository.DeployLogRepository
	logLineRepo          repository.LogLineRepository
	secretRepo           repository.SecretRepository
	secretBackends       *secrets.Registry
	orgBackendRepo       repository.OrganizationBackendRepository
	deployCompletion     DeployCompletionService
	stepExecutor         *execution.StepExecutor
}

// NewExecuteStepWorker creates a new execute step worker
func NewExecuteStepWorker(
	deployRepo repository.DeployRepository,
	deployStepRepo repository.DeployStepRepository,
	stepTypeRegistryRepo repository.StepTypeRegistryRepository,
	satelliteRepo repository.SatelliteRepository,
	satelliteJobRepo repository.SatelliteJobRepository,
	connectionRepo repository.ConnectionRepository,
	deployLogRepo repository.DeployLogRepository,
	logLineRepo repository.LogLineRepository,
	secretRepo repository.SecretRepository,
	secretBackends *secrets.Registry,
	orgBackendRepo repository.OrganizationBackendRepository,
	deployCompletion DeployCompletionService,
	githubAppPrivateKeyPath string,
	githubAppID string,
) *ExecuteStepWorker {
	return &ExecuteStepWorker{
		deployRepo:           deployRepo,
		deployStepRepo:       deployStepRepo,
		stepTypeRegistryRepo: stepTypeRegistryRepo,
		satelliteRepo:        satelliteRepo,
		satelliteJobRepo:     satelliteJobRepo,
		connectionRepo:       connectionRepo,
		deployLogRepo:        deployLogRepo,
		logLineRepo:          logLineRepo,
		secretRepo:           secretRepo,
		secretBackends:       secretBackends,
		orgBackendRepo:       orgBackendRepo,
		deployCompletion:     deployCompletion,
		stepExecutor:         execution.NewStepExecutor(stepTypeRegistryRepo, connectionRepo, githubAppPrivateKeyPath, githubAppID),
	}
}

// MaxAttempts configures the maximum number of retry attempts for this worker
// TODO: Make this configurable per organization or globally via settings
func (w *ExecuteStepWorker) MaxAttempts() int {
	return 4
}

// NextRetry configures the retry schedule - fixed 10 second intervals
// This is especially important for "no satellites available" errors where we want
// to quickly retry when a new satellite comes online
func (w *ExecuteStepWorker) NextRetry(job *river.Job[ExecuteStepJobArgs]) time.Time {
	return time.Now().Add(10 * time.Second)
}

// Timeout configures the maximum execution time for a single job attempt
//func (w *ExecuteStepWorker) Timeout(job *river.Job[ExecuteStepJobArgs]) time.Duration {
//	return 5 * time.Minute // 5 minute timeout per attempt
//}

// Work processes a step execution job
func (w *ExecuteStepWorker) Work(ctx context.Context, job *river.Job[ExecuteStepJobArgs]) error {
	slog.Info(fmt.Sprintf("[ExecStep] Starting step execution: deploy=%s, step=%s, hook='%s', index=%d, attempt=%d/%d",
		job.Args.DeployID, job.Args.StepID, job.Args.HookName, job.Args.StepIndex, job.Attempt, w.MaxAttempts()))

	// Parse IDs
	deployID, err := uuid.Parse(job.Args.DeployID)
	if err != nil {
		slog.Error(fmt.Sprintf("[ExecStep] Failed to parse deploy ID '%s': %v", job.Args.DeployID, err))
		return fmt.Errorf("failed to parse deploy ID: %w", err)
	}

	stepID, err := uuid.Parse(job.Args.StepID)
	if err != nil {
		slog.Error(fmt.Sprintf("[ExecStep] Failed to parse step ID '%s': %v", job.Args.StepID, err))
		return fmt.Errorf("failed to parse step ID: %w", err)
	}

	// Load deploy with organization edges
	slog.Info(fmt.Sprintf("[ExecStep] Loading deploy %s from database", deployID))
	deploy, err := w.deployRepo.GetByPublicIDOnly(ctx, deployID)
	if err != nil {
		slog.Error(fmt.Sprintf("[ExecStep] Failed to load deploy %s: %v", deployID, err))
		return fmt.Errorf("failed to get deploy: %w", err)
	}
	slog.Info(fmt.Sprintf("[ExecStep] Loaded deploy %s with status=%s", deploy.PublicID, deploy.Status))

	// Check if deploy has already been cancelled/failed - important for snoozed jobs
	// that come back after a wait period
	if deploy.Status == deployent.StatusFailure {
		slog.Info(fmt.Sprintf("[ExecStep] Deploy %s already marked as failure - cancelling step %s execution", deployID, stepID))
		return nil // Successfully complete this job without doing any work
	}

	// Check if deploy is already cancelled - no work needed
	if deploy.Status == deployent.StatusCancelled {
		slog.Info(fmt.Sprintf("[ExecStep] Deploy %s already cancelled - skipping step %s execution", deployID, stepID))
		return nil // Successfully complete this job without doing any work
	}

	// Check if deploy is being cancelled (soft cancel) - mark remaining steps as skipped and complete cancellation
	if deploy.Status == deployent.StatusCancelling {
		slog.Info(fmt.Sprintf("[ExecStep] Deploy %s is being cancelled - marking remaining steps as skipped (step %s)", deployID, stepID))

		// Mark all remaining pending steps as skipped
		skippedCount, err := w.deployStepRepo.MarkRemainingAsSkipped(ctx, deploy.ID)
		if err != nil {
			slog.Error("Failed to mark remaining steps as skipped", "error", err)
			// Continue with cancellation anyway
		} else {
			slog.Info("Marked remaining steps as skipped", "count", skippedCount)
		}

		// Update deploy status to cancelled
		_, err = w.deployRepo.SetCancelled(ctx, deploy.ID)
		if err != nil {
			slog.Error("Failed to set deploy as cancelled", "error", err)
			return fmt.Errorf("failed to set deploy as cancelled: %w", err)
		}

		slog.Info("Deploy cancellation complete",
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

		return nil // Successfully complete this job without executing the step
	}

	// Create deploy logger and set it on the step executor.
	//
	// flushOnReturn controls whether we flush buffered log lines to a chunk when
	// this invocation returns. We suppress it on the repeated satellite-polling snoozes:
	// while a satellite job streams output, the satellite websocket handlers (handleJobLog /
	// handleJobResult) are the sole flusher for this deploy, flushing every batch
	// (~5s). If the worker also flushed on every ~10s poll, two processes would race
	// on the shared log-line buffer and produce duplicate chunks. Dispatch and
	// completion/next-step returns still flush so initial status and workflow
	// progression appear promptly.
	deployLogger := deploy_logger.NewDeployLogger(deploy.ID, deploy.PublicID, w.deployRepo, w.deployLogRepo, w.logLineRepo, Publish)
	flushOnReturn := true
	defer func() {
		if flushOnReturn {
			deployLogger.Flush(ctx)
		}
	}()
	w.stepExecutor.SetDeployLogger(deployLogger)

	// Extract organization ID from deploy (before any updates that might lose edges)
	slog.Info(fmt.Sprintf("[ExecStep] Extracting organization ID from deploy %s edges", deploy.PublicID))
	var orgID int
	if deploy.Edges.Application == nil {
		slog.Error(fmt.Sprintf("[ExecStep] deploy.Edges.Application is nil for deploy %s - missing edge loading?", deploy.PublicID))
		return fmt.Errorf("failed to load organization: deploy.Edges.Application is nil")
	}
	slog.Info(fmt.Sprintf("[ExecStep] Deploy %s has Application edge: app_id=%d, name='%s'", deploy.PublicID, deploy.Edges.Application.ID, deploy.Edges.Application.Name))

	if deploy.Edges.Application.Edges.Applicationgroup == nil {
		slog.Error(fmt.Sprintf("[ExecStep] deploy.Edges.Application.Edges.Applicationgroup is nil for deploy %s - missing edge loading?", deploy.PublicID))
		return fmt.Errorf("failed to load organization: deploy.Edges.Application.Edges.Applicationgroup is nil")
	}
	slog.Info(fmt.Sprintf("[ExecStep] Deploy %s has ApplicationGroup edge: group_id=%d", deploy.PublicID, deploy.Edges.Application.Edges.Applicationgroup.ID))

	if deploy.Edges.Application.Edges.Applicationgroup.Edges.Organization == nil {
		slog.Error(fmt.Sprintf("[ExecStep] deploy.Edges.Application.Edges.Applicationgroup.Edges.Organization is nil for deploy %s - missing edge loading?", deploy.PublicID))
		return fmt.Errorf("failed to load organization: deploy.Edges.Application.Edges.Applicationgroup.Edges.Organization is nil")
	}
	orgID = deploy.Edges.Application.Edges.Applicationgroup.Edges.Organization.ID
	slog.Info(fmt.Sprintf("[ExecStep] Deploy %s belongs to organization %d", deploy.PublicID, orgID))

	// Load step
	slog.Info(fmt.Sprintf("[ExecStep] Loading step %s from database", stepID))
	step, err := w.deployStepRepo.GetByPublicID(ctx, stepID)
	if err != nil {
		slog.Error(fmt.Sprintf("[ExecStep] Failed to load step %s: %v", stepID, err))
		return fmt.Errorf("failed to get step: %w", err)
	}
	slog.Info(fmt.Sprintf("[ExecStep] Loaded step %s: type='%s', name='%s', status=%s", step.PublicID, step.StepType, step.StepName, step.Status))

	// Everything this job writes from here on is the step's output.
	deployLogger.SetStep(step.ID)

	// Update deploy status to "running" if this is the very first step of any hook
	// This handles cases where there are no "pre" hook steps and execution starts
	// directly with "execute" or other hooks
	if job.Args.StepIndex == 0 && deploy.Status == deployent.StatusPending {
		slog.Info("First step - updating deploy status to running",
			"deploy_id", deploy.PublicID,
			"hook_name", job.Args.HookName,
		)
		d, err := deploy.Update().
			SetStatus(deployent.StatusRunning).
			SetCurrentHook(job.Args.HookName).
			SetCurrentStepIndex(job.Args.StepIndex).
			Save(ctx)
		if err != nil {
			return fmt.Errorf("failed to update deploy status: %w", err)
		}
		deploy = d
	}

	// Update hook status to "running" if this is the first step in the hook
	if job.Args.StepIndex == 0 {
		hookStatuses := deploy.HookStatuses
		if hookStatuses == nil {
			hookStatuses = make(map[string]string)
		}
		hookStatuses[job.Args.HookName] = "running"

		deploy, err = deploy.Update().
			SetHookStatuses(hookStatuses).
			SetCurrentHook(job.Args.HookName).
			SetCurrentStepIndex(job.Args.StepIndex).
			Save(ctx)
		if err != nil {
			return fmt.Errorf("failed to update hook status: %w", err)
		}

		slog.Info("Hook started",
			"deploy_id", deploy.PublicID,
			"hook_name", job.Args.HookName,
		)
	}

	// Check if this step is already running (meaning it's a retry after a wait/snooze)
	isRetryAfterWait := step.Status == deploystep.StatusRunning

	// Mark step as started if not already running
	if !isRetryAfterWait {
		step, err = w.deployStepRepo.MarkStarted(ctx, stepID)
		if err != nil {
			return fmt.Errorf("failed to mark step as started: %w", err)
		}

		slog.Info("Step marked as running",
			"step_id", step.PublicID,
			"step_type", step.StepType,
		)
	} else {
		slog.Info("Step already running - this is a retry after wait",
			"step_id", step.PublicID,
			"step_type", step.StepType,
		)
	}

	// Execute the step using the step executor with template variables
	// Pass previous external ID if this is a retry (for polling async operations like GitHub Actions)
	var previousExternalID *string
	if isRetryAfterWait && step.ExternalID != "" {
		previousExternalID = &step.ExternalID
	}

	// Get step name, use type as fallback if name is not set
	stepName := step.StepType
	if step.StepName != "" {
		stepName = step.StepName
	}

	// Neither the step config nor the deploy variables are logged: after
	// rendering they hold whatever a secret reference resolved to, and the
	// process log is not a place for that. See
	// adr/secrets/satellite-side-resolution.md.
	slog.Info(fmt.Sprintf("[ExecStep] Executing step %s with executor: type='%s', name='%s', org=%d, isRetry=%v",
		step.PublicID, step.StepType, stepName, orgID, isRetryAfterWait))

	stepConfig, err := tokenizedStepConfig(deploy, step)
	if err != nil {
		return err
	}

	// Only a step this process runs may have its secrets resolved here. An
	// satellite step keeps its placeholders: the satellite fetches the values, and
	// the worker never holds them. See adr/secrets/satellite-side-resolution.md.
	masker := secretref.NewMasker(nil)
	variables := deploy.Variables
	if w.stepExecutor.RunsInWorker(step.StepType) {
		org, err := w.deployOrganization(ctx, deploy)
		if err != nil {
			return err
		}
		stepConfig, variables, masker, err = w.resolveWorkerRunSecrets(ctx, orgID, org, deploy.SecretReferences, stepConfig, deploy.Variables)
		if err != nil {
			return err
		}
		w.stepExecutor.SetDeployLogger(&maskingDeployLogger{inner: deployLogger, masker: masker})
	}

	result, err := w.stepExecutor.Execute(ctx, step.StepType, stepName, stepConfig, variables, orgID, previousExternalID, isRetryAfterWait)
	if err != nil {
		slog.Error(fmt.Sprintf("[ExecStep] Step %s execution failed: %v", step.PublicID, err))
		return fmt.Errorf("failed to execute step: %w", err)
	}
	// The output is not logged: for a worker-run step it has just been
	// rendered with real secret values. It reaches the deploy log masked,
	// further down.
	slog.Info(fmt.Sprintf("[ExecStep] Step %s execution result: success=%v, waiting=%v, pendingSatellite=%v",
		step.PublicID, result.Success, result.Waiting, result.PendingSatellite))

	// Check if the step is waiting (e.g., stdlib.wait, stdlib.githubactions polling)
	if result.Waiting && !isRetryAfterWait {
		waitDuration := time.Duration(result.WaitDuration) * time.Second

		slog.Info("Step is waiting - using JobSnooze to reschedule",
			"step_id", step.PublicID,
			"wait_duration_secs", result.WaitDuration,
			"external_id", result.ExternalID,
		)

		// Persist ExternalID if returned (e.g., GitHub Actions run ID)
		if result.ExternalID != nil {
			step, err = step.Update().
				SetExternalID(*result.ExternalID).
				Save(ctx)
			if err != nil {
				return fmt.Errorf("failed to persist external ID: %w", err)
			}

			slog.Info("Persisted external ID for polling",
				"step_id", step.PublicID,
				"external_id", *result.ExternalID,
			)
		}

		// Use JobSnooze to reschedule this job for later execution
		// JobSnooze is appropriate here because:
		// 1. It doesn't count against MaxAttempts (we can snooze as many times as needed)
		// 2. It reschedules the same job rather than creating duplicates
		// 3. It's designed for "intentional waits" even though the name suggests errors
		//
		// Note: River's scheduler polls every 5 seconds (not configurable), so actual
		// wait time will be waitDuration + up to 5 seconds of scheduler latency
		return river.JobSnooze(waitDuration)
	}

	// If this was a retry after wait, the step is now complete
	if result.Waiting && isRetryAfterWait {
		slog.Info("Wait step completed after rescheduling",
			"step_id", step.PublicID,
		)
		result.Output = fmt.Sprintf("Waited for %.0f seconds", result.WaitDuration)
	}

	// Check if the step is pending satellite execution (external step type)
	if result.PendingSatellite {
		// Try to get existing satellite job for this step
		// If it exists, we're polling for completion; if not, we need to dispatch
		satelliteJob, err := w.satelliteJobRepo.GetByDeployStepID(ctx, step.ID)
		satelliteJobExists := err == nil && satelliteJob != nil

		// If satellite job exists, poll for its completion
		if satelliteJobExists {
			slog.Info("Polling for satellite job completion",
				"step_id", step.PublicID,
				"satellite_job_id", satelliteJob.PublicID,
				"satellite_job_status", satelliteJob.Status,
			)

			// Check if satellite is still alive by looking at last_seen timestamp
			// We need to refresh the satellite from the database to get the latest last_seen value,
			// as the edge loaded via WithSatellite() may be stale
			if satelliteJob.Edges.Satellite == nil {
				slog.Error("Satellite edge not loaded on satellite job",
					"satellite_job_id", satelliteJob.PublicID,
				)
				// Continue polling - this is a temporary error. The satellite handlers
				// own flushing while the job streams, so don't flush on re-poll.
				flushOnReturn = false
				return river.JobSnooze(10 * time.Second)
			}

			// Refresh satellite from database to get current last_seen
			// Use QuerySatellite() to do a fresh query instead of relying on the cached edge
			satellite, err := satelliteJob.QuerySatellite().Only(ctx)
			if err != nil {
				slog.Error("Failed to refresh satellite from database",
					"satellite_job_id", satelliteJob.PublicID,
					"error", err,
				)
				// Continue polling - this is a temporary error. The satellite handlers
				// own flushing while the job streams, so don't flush on re-poll.
				flushOnReturn = false
				return river.JobSnooze(10 * time.Second)
			}

			slog.Debug("Refreshed satellite from database",
				"satellite_id", satellite.ID,
				"satellite_name", satellite.Name,
				"satellite_last_seen", satellite.LastSeen,
				"now", time.Now(),
			)

			// Check if satellite has sent a heartbeat recently (within 60 seconds)
			if satellite.LastSeen != nil {
				timeSinceLastSeen := time.Since(*satellite.LastSeen)
				if timeSinceLastSeen > 60*time.Second {
					// Satellite appears to be offline - fail the step
					slog.Error("Satellite appears offline - no heartbeat in over 60 seconds",
						"step_id", step.PublicID,
						"satellite_job_id", satelliteJob.PublicID,
						"satellite_name", satellite.Name,
						"last_seen", satellite.LastSeen,
						"time_since_last_seen", timeSinceLastSeen,
					)

					deployLogger.WriteLine(ctx, fmt.Sprintf("Satellite %s appears offline (last seen %v ago) - failing step", satellite.Name, timeSinceLastSeen.Round(time.Second)))

					// Mark step as failed due to satellite offline
					errMsg := fmt.Sprintf("Satellite %s went offline during job execution (last seen %v ago)", satellite.Name, timeSinceLastSeen.Round(time.Second))
					_, updateErr := w.deployStepRepo.MarkCompleted(ctx, stepID, deploystep.StatusFailure, []string{}, &errMsg)
					if updateErr != nil {
						slog.Error("Failed to mark step as failed", "error", updateErr)
					}

					return w.handleStepFailure(ctx, deploy, job.Args.HookName)
				}

				slog.Debug("Satellite is alive",
					"satellite_name", satellite.Name,
					"last_seen", satellite.LastSeen,
					"time_since_last_seen", timeSinceLastSeen,
				)
			}

			// Check if satellite job is complete (terminal states: completed, failed, timeout)
			if satelliteJob.Status == "completed" || satelliteJob.Status == "failed" || satelliteJob.Status == "timeout" {
				// Satellite job completed - process result and continue workflow
				slog.Info("Satellite job completed - processing result",
					"step_id", step.PublicID,
					"satellite_job_id", satelliteJob.PublicID,
					"status", satelliteJob.Status,
				)
				return w.handleSatelliteJobCompletion(ctx, deploy, step, satelliteJob, job.Args.HookName)
			}

			// Still waiting - snooze again to poll later
			slog.Info("Satellite job still running - scheduling next poll",
				"step_id", step.PublicID,
				"satellite_job_id", satelliteJob.PublicID,
				"next_poll_in", "10s",
			)
			deployLogger.WriteLine(ctx, fmt.Sprintf("Waiting for satellite to complete job (status: %s)", satelliteJob.Status))
			// While the satellite job streams output, its websocket handlers are the
			// sole flusher (~5s per batch). Don't flush here on every poll, or the
			// worker and API processes would race on the shared log buffer. This
			// "waiting" line is picked up by the next batch flush.
			flushOnReturn = false
			return river.JobSnooze(10 * time.Second)
		}

		// No satellite job exists - try to dispatch to satellite
		// This handles both first attempt and retries after "no satellites available"
		slog.Info("No satellite job exists - attempting to dispatch to satellite",
			"step_id", step.PublicID,
			"step_type", step.StepType,
			"attempt", job.Attempt,
		)

		// Handle external step execution
		deployLogger.WriteLine(ctx, fmt.Sprintf("Executing step %s on satellite:", step.PublicID))
		err = w.handleExternalStepExecution(ctx, deploy, step, orgID)
		if err != nil {
			// Check if this is a "no satellites available" error - these are retriable
			if errors.Is(err, ErrNoSatellitesAvailable) {
				// Check if we've exhausted retries
				if job.Attempt < w.MaxAttempts() {
					// Not on final attempt - return error to trigger River retry
					slog.Info("No satellites available - will retry",
						"step_id", step.PublicID,
						"attempt", job.Attempt,
						"max_attempts", w.MaxAttempts(),
						"next_retry_in", "10s",
					)
					deployLogger.WriteLine(ctx, fmt.Sprintf("No satellites available - will retry (attempt %d/%d)", job.Attempt, w.MaxAttempts()))
					return fmt.Errorf("attempt %d/%d: %w", job.Attempt, w.MaxAttempts(), err)
				}

				// Final attempt exhausted - fail the step and deploy
				slog.Error("No satellites available after all retry attempts",
					"step_id", step.PublicID,
					"attempt", job.Attempt,
					"max_attempts", w.MaxAttempts(),
				)
				deployLogger.WriteLine(ctx, fmt.Sprintf("No satellites available after all retry attempts (%d attempts)", w.MaxAttempts()))
			}

			// Mark step as failed (either non-retriable error or exhausted retries)
			errMsg := err.Error()
			_, updateErr := w.deployStepRepo.MarkCompleted(ctx, stepID, deploystep.StatusFailure, []string{}, &errMsg)
			if updateErr != nil {
				slog.Error("Failed to mark step as failed", "error", updateErr)
			}
			slog.Error("failed to handle external step execution", "error", err)
			return w.handleStepFailure(ctx, deploy, job.Args.HookName)
		}

		// Satellite job dispatched successfully - start polling for completion
		slog.Info("Satellite job dispatched - scheduling completion poll",
			"step_id", step.PublicID,
			"poll_interval", "10s",
		)
		deployLogger.WriteLine(ctx, "Satellite job dispatched - waiting for completion")
		return river.JobSnooze(10 * time.Second)
	}

	// Determine success and prepare output
	var output string
	var stepError *string
	stepSuccess := result.Success

	if result.Success {
		output = masker.Mask(result.Output)
	} else {
		output = masker.Mask(result.Output)
		if result.Error != nil {
			errMsg := masker.Mask(result.Error.Error())
			stepError = &errMsg
		}
	}

	// Write step output to deploy logs if present
	if output != "" {
		if err := deployLogger.WriteLine(ctx, output); err != nil {
			slog.Warn("Failed to write step output to deploy logs", "error", err, "step_id", step.PublicID)
		}
	}

	// Write error to deploy logs if present
	if stepError != nil && *stepError != "" {
		if err := deployLogger.WriteLine(ctx, fmt.Sprintf("ERROR: %s", *stepError)); err != nil {
			slog.Warn("Failed to write step error to deploy logs", "error", err, "step_id", step.PublicID)
		}
	}

	slog.Info("Step execution complete",
		"step_id", step.PublicID,
		"success", stepSuccess,
	)

	// Update step with result
	var stepStatus deploystep.Status
	if stepSuccess {
		stepStatus = deploystep.StatusSuccess
	} else {
		stepStatus = deploystep.StatusFailure
	}

	outputs := []string{output}
	outputs = append(outputs, output)
	step, err = w.deployStepRepo.MarkCompleted(ctx, stepID, stepStatus, outputs, stepError)
	if err != nil {
		return fmt.Errorf("failed to mark step as completed: %w", err)
	}

	// Handle step failure
	if !stepSuccess {
		return w.handleStepFailure(ctx, deploy, job.Args.HookName)
	}

	// Step succeeded - determine what to do next
	return w.handleStepSuccess(ctx, deploy, job.Args.HookName, job.Args.StepIndex)
}

// checkDeployCancelled checks if the deploy has been cancelled, is cancelling, or already marked as failure
// Returns true if the deploy should be stopped, false if it should continue
func (w *ExecuteStepWorker) checkDeployCancelled(ctx context.Context, deployID uuid.UUID) (bool, error) {
	// Fetch the latest deploy status from the database
	deploy, err := w.deployRepo.GetByPublicIDOnly(ctx, deployID)
	if err != nil {
		return false, fmt.Errorf("failed to check deploy status: %w", err)
	}

	// If deploy is already marked as failure, we should stop all pending work
	if deploy.Status == deployent.StatusFailure {
		slog.Info("Deploy already marked as failure - cancelling pending work",
			"deploy_id", deployID,
		)
		return true, nil
	}

	// If deploy is cancelling or cancelled, stop all pending work
	if deploy.Status == deployent.StatusCancelling || deploy.Status == deployent.StatusCancelled {
		slog.Info("Deploy is being cancelled - stopping pending work",
			"deploy_id", deployID,
			"status", deploy.Status,
		)
		return true, nil
	}

	return false, nil
}

// handleStepFailure handles a failed step
func (w *ExecuteStepWorker) handleStepFailure(ctx context.Context, deploy *ent.Deploy, currentHook string) error {
	slog.Info("Step failed - checking for onFailure hook",
		"deploy_id", deploy.PublicID,
		"current_hook", currentHook,
	)

	// If we're already in the onFailure hook and it fails, don't re-enqueue it
	// Just mark the deploy as failed
	if currentHook == string(execution.HookOnFailure) {
		slog.Info("onFailure hook itself failed - marking deploy as failed",
			"deploy_id", deploy.PublicID,
		)

		hookStatuses := deploy.HookStatuses
		if hookStatuses == nil {
			hookStatuses = make(map[string]string)
		}
		hookStatuses[string(execution.HookOnFailure)] = "failure"

		_, err := deploy.Update().
			SetStatus("failure").
			SetHookStatuses(hookStatuses).
			SetFinished(time.Now()).
			Save(ctx)
		if err != nil {
			return fmt.Errorf("failed to mark deploy as failed after onFailure hook failure: %w", err)
		}

		return nil
	}

	// Check if deploy has already been cancelled/failed before doing more work
	cancelled, err := w.checkDeployCancelled(ctx, deploy.PublicID)
	if err != nil {
		slog.Warn("Failed to check deploy cancelled status", "error", err)
		// Continue anyway - better to try than to silently fail
	}
	if cancelled {
		slog.Info("Deploy already cancelled - skipping onFailure hook",
			"deploy_id", deploy.PublicID,
		)
		return nil
	}

	// Update hook status to failure
	hookStatuses := deploy.HookStatuses
	if hookStatuses == nil {
		hookStatuses = make(map[string]string)
	}
	hookStatuses[currentHook] = "failure"

	deploy, err = deploy.Update().
		SetHookStatuses(hookStatuses).
		Save(ctx)
	if err != nil {
		return fmt.Errorf("failed to update hook status to failure: %w", err)
	}

	// Check if onFailure hook has steps
	onFailureSteps, err := w.deployStepRepo.GetByDeployAndHook(ctx, deploy.ID, string(execution.HookOnFailure))
	if err != nil {
		return fmt.Errorf("failed to get onFailure steps: %w", err)
	}

	if len(onFailureSteps) > 0 {
		// Check again before enqueueing (in case status changed while loading steps)
		cancelled, err := w.checkDeployCancelled(ctx, deploy.PublicID)
		if err != nil {
			slog.Warn("Failed to check deploy cancelled status before enqueueing", "error", err)
		}
		if cancelled {
			slog.Info("Deploy cancelled before enqueueing onFailure hook",
				"deploy_id", deploy.PublicID,
			)
			return nil
		}

		// Enqueue first onFailure step
		firstStep := onFailureSteps[0]

		slog.Info("Enqueueing onFailure hook",
			"deploy_id", deploy.PublicID,
			"step_id", firstStep.PublicID,
		)

		// Update hook status for onFailure
		hookStatuses[string(execution.HookOnFailure)] = "running"
		deploy, err = deploy.Update().
			SetHookStatuses(hookStatuses).
			SetCurrentHook(string(execution.HookOnFailure)).
			SetCurrentStepIndex(0).
			Save(ctx)
		if err != nil {
			return fmt.Errorf("failed to update deploy for onFailure: %w", err)
		}

		err = InsertExecuteStepJob(
			ctx,
			deploy.PublicID.String(),
			firstStep.PublicID.String(),
			string(execution.HookOnFailure),
			0,
		)
		if err != nil {
			return fmt.Errorf("failed to enqueue onFailure step: %w", err)
		}

		return nil
	}

	// No onFailure hook - mark deploy as failed
	slog.Info("No onFailure hook - marking deploy as failed",
		"deploy_id", deploy.PublicID,
	)

	hookStatuses[string(execution.HookOnFailure)] = "skipped"
	_, err = deploy.Update().
		SetStatus("failure").
		SetHookStatuses(hookStatuses).
		SetFinished(time.Now()).
		Save(ctx)
	if err != nil {
		return fmt.Errorf("failed to mark deploy as failed: %w", err)
	}

	return nil
}

// handleStepSuccess handles a successful step and determines next action
func (w *ExecuteStepWorker) handleStepSuccess(ctx context.Context, deploy *ent.Deploy, currentHook string, currentStepIndex int) error {
	// Check if deploy has been cancelled before continuing
	cancelled, err := w.checkDeployCancelled(ctx, deploy.PublicID)
	if err != nil {
		slog.Warn("Failed to check deploy cancelled status", "error", err)
	}
	if cancelled {
		slog.Info("Deploy cancelled - stopping workflow",
			"deploy_id", deploy.PublicID,
			"current_hook", currentHook,
		)
		return nil
	}

	// Get all steps for current hook
	hookSteps, err := w.deployStepRepo.GetByDeployAndHook(ctx, deploy.ID, currentHook)
	if err != nil {
		return fmt.Errorf("failed to get hook steps: %w", err)
	}

	// Check if there are more steps in the current hook
	if currentStepIndex+1 < len(hookSteps) {
		// Enqueue next step in the same hook
		nextStep := hookSteps[currentStepIndex+1]

		slog.Info("Enqueueing next step in hook",
			"deploy_id", deploy.PublicID,
			"hook_name", currentHook,
			"next_step_index", currentStepIndex+1,
			"step_id", nextStep.PublicID,
		)

		// Update current step index
		_, err = deploy.Update().
			SetCurrentStepIndex(currentStepIndex + 1).
			Save(ctx)
		if err != nil {
			return fmt.Errorf("failed to update current step index: %w", err)
		}

		err = InsertExecuteStepJob(
			ctx,
			deploy.PublicID.String(),
			nextStep.PublicID.String(),
			currentHook,
			currentStepIndex+1,
		)
		if err != nil {
			return fmt.Errorf("failed to enqueue next step: %w", err)
		}

		return nil
	}

	// Current hook is complete
	slog.Info("Hook complete",
		"deploy_id", deploy.PublicID,
		"hook_name", currentHook,
	)

	// Update hook status to success (only if this hook actually ran steps)
	// When currentStepIndex is -1, this is a recursive call for a skipped hook,
	// so we should not overwrite its "skipped" status with "success"
	hookStatuses := deploy.HookStatuses
	if hookStatuses == nil {
		hookStatuses = make(map[string]string)
	}

	if currentStepIndex >= 0 {
		// Hook had steps that ran - mark as success
		hookStatuses[currentHook] = "success"

		deploy, err = deploy.Update().
			SetHookStatuses(hookStatuses).
			Save(ctx)
		if err != nil {
			return fmt.Errorf("failed to update hook status to success: %w", err)
		}
	}

	// Determine next hook
	var nextHook execution.HookName
	switch execution.HookName(currentHook) {
	case execution.HookPre:
		nextHook = execution.HookExecute
	case execution.HookExecute:
		// Execute succeeded - mark onFailure as skipped since it won't run
		hookStatuses[string(execution.HookOnFailure)] = "skipped"
		deploy, err = deploy.Update().
			SetHookStatuses(hookStatuses).
			Save(ctx)
		if err != nil {
			return fmt.Errorf("failed to mark onFailure as skipped: %w", err)
		}

		// Mark all onFailure steps as skipped since they won't be executed
		onFailureSteps, err := w.deployStepRepo.GetByDeployAndHook(ctx, deploy.ID, string(execution.HookOnFailure))
		if err != nil {
			return fmt.Errorf("failed to get onFailure steps: %w", err)
		}

		for _, step := range onFailureSteps {
			_, err := w.deployStepRepo.MarkCompleted(ctx, step.PublicID, deploystep.StatusSkipped, []string{}, nil)
			if err != nil {
				return fmt.Errorf("failed to mark onFailure step as skipped: %w", err)
			}
		}

		slog.Info("Execute hook succeeded - marked onFailure as skipped",
			"deploy_id", deploy.PublicID,
			"skipped_steps", len(onFailureSteps),
		)

		nextHook = execution.HookPost
	case execution.HookPost:
		// All main hooks complete - mark deploy as success
		return w.markDeployComplete(ctx, deploy)
	case execution.HookOnFailure:
		// OnFailure hook complete - mark deploy as failed (but onFailure succeeded)
		return w.markDeployFailedAfterOnFailure(ctx, deploy)
	default:
		return fmt.Errorf("unknown hook: %s", currentHook)
	}

	// Check if next hook has steps
	nextHookSteps, err := w.deployStepRepo.GetByDeployAndHook(ctx, deploy.ID, string(nextHook))
	if err != nil {
		return fmt.Errorf("failed to get next hook steps: %w", err)
	}

	if len(nextHookSteps) == 0 {
		// Next hook has no steps, skip it and try the one after
		slog.Info("Next hook has no steps, skipping",
			"deploy_id", deploy.PublicID,
			"skipped_hook", nextHook,
		)

		hookStatuses[string(nextHook)] = "skipped"
		deploy, err = deploy.Update().
			SetHookStatuses(hookStatuses).
			SetCurrentHook(string(nextHook)).
			Save(ctx)
		if err != nil {
			return fmt.Errorf("failed to update skipped hook: %w", err)
		}

		// Recursively handle success to move to the next hook
		return w.handleStepSuccess(ctx, deploy, string(nextHook), -1)
	}

	// Enqueue first step of next hook
	firstStep := nextHookSteps[0]

	slog.Info("Enqueueing first step of next hook",
		"deploy_id", deploy.PublicID,
		"next_hook", nextHook,
		"step_id", firstStep.PublicID,
	)

	hookStatuses[string(nextHook)] = "running"
	deploy, err = deploy.Update().
		SetHookStatuses(hookStatuses).
		SetCurrentHook(string(nextHook)).
		SetCurrentStepIndex(0).
		Save(ctx)
	if err != nil {
		return fmt.Errorf("failed to update deploy for next hook: %w", err)
	}

	err = InsertExecuteStepJob(
		ctx,
		deploy.PublicID.String(),
		firstStep.PublicID.String(),
		string(nextHook),
		0,
	)
	if err != nil {
		return fmt.Errorf("failed to enqueue next hook step: %w", err)
	}

	return nil
}

// markDeployComplete marks the deploy as successfully completed
// This delegates to the DeployCompletionService which is the single source of truth
func (w *ExecuteStepWorker) markDeployComplete(ctx context.Context, deploy *ent.Deploy) error {
	slog.Info("All hooks complete - marking deploy as success",
		"deploy_id", deploy.PublicID,
	)

	// Use the deploy completion service to mark as success and update current version
	if err := w.deployCompletion.MarkDeploySuccess(ctx, deploy.ID); err != nil {
		return fmt.Errorf("failed to mark deploy as success: %w", err)
	}

	return nil
}

// markDeployFailedAfterOnFailure marks the deploy as failed after onFailure hook completed
func (w *ExecuteStepWorker) markDeployFailedAfterOnFailure(ctx context.Context, deploy *ent.Deploy) error {
	slog.Info("OnFailure hook complete - marking deploy as failure",
		"deploy_id", deploy.PublicID,
	)

	hookStatuses := deploy.HookStatuses
	if hookStatuses == nil {
		hookStatuses = make(map[string]string)
	}
	hookStatuses[string(execution.HookOnFailure)] = "success"

	_, err := deploy.Update().
		SetStatus("failure").
		SetHookStatuses(hookStatuses).
		SetFinished(time.Now()).
		Save(ctx)
	if err != nil {
		return fmt.Errorf("failed to mark deploy as failure: %w", err)
	}

	return nil
}

func preRenderStepTypeDefinition(config map[string]interface{}, variables map[string]interface{}) (map[string]interface{}, error) {
	rendered, err := util.RenderTemplates(config, variables)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal variables for template rendering: %w", err)
	}
	return rendered, nil

}

// handleSatelliteJobCompletion processes the completion of a satellite job and continues the workflow
func (w *ExecuteStepWorker) handleSatelliteJobCompletion(ctx context.Context, deploy *ent.Deploy, step *ent.DeployStep, satelliteJob *ent.SatelliteJob, hookName string) error {
	slog.Info("Processing satellite job completion",
		"step_id", step.PublicID,
		"satellite_job_id", satelliteJob.PublicID,
		"satellite_job_status", satelliteJob.Status,
	)

	// Determine step status from satellite job status
	var stepStatus deploystep.Status
	var stepOutput []string
	var stepError *string

	if satelliteJob.Status == "completed" {
		stepStatus = deploystep.StatusSuccess
		// Parse output from satellite job
		if satelliteJob.ResultOutput != "" {
			stepOutput = strings.Split(satelliteJob.ResultOutput, "\n")
		}
	} else {
		stepStatus = deploystep.StatusFailure
		// Parse output from satellite job
		if satelliteJob.ResultOutput != "" {
			stepOutput = strings.Split(satelliteJob.ResultOutput, "\n")
		}
		if satelliteJob.ResultError != "" {
			stepError = &satelliteJob.ResultError
		}
	}

	slog.Info("Marking step as completed",
		"step_id", step.PublicID,
		"status", stepStatus,
		"output_lines", len(stepOutput),
	)

	// Mark the deploy step as completed
	_, err := w.deployStepRepo.MarkCompleted(ctx, step.PublicID, stepStatus, stepOutput, stepError)
	if err != nil {
		return fmt.Errorf("failed to mark step as completed: %w", err)
	}

	// Continue workflow based on step result
	if stepStatus == deploystep.StatusSuccess {
		slog.Info("Step succeeded - continuing to next step",
			"step_id", step.PublicID,
			"hook_name", hookName,
		)
		return w.handleStepSuccess(ctx, deploy, hookName, step.StepIndex)
	}

	// Step failed - handle failure
	slog.Error("Step failed - handling failure",
		"step_id", step.PublicID,
		"hook_name", hookName,
	)
	return w.handleStepFailure(ctx, deploy, hookName)
}

// handleExternalStepExecution handles execution of external step types via satellites
func (w *ExecuteStepWorker) handleExternalStepExecution(ctx context.Context, deploy *ent.Deploy, step *ent.DeployStep, orgID int) error {
	slog.Info("Handling external step execution",
		"step_id", step.PublicID,
		"step_type", step.StepType,
		"organization_id", orgID,
	)

	// 1. Load the step type definition from the registry (get latest version)
	stepTypeDef, err := w.stepTypeRegistryRepo.GetLatestByName(ctx, orgID, step.StepType)
	if err != nil {
		return fmt.Errorf("failed to load step type definition: %w", err)
	}

	slog.Info("Loaded step type definition",
		"step_type", stepTypeDef.Name,
		"version", stepTypeDef.Version,
		"implementation_type", stepTypeDef.Type,
	)

	// 2. Pre-render the step config to get all variables from the deploy scope.
	// Secret references are already placeholder tokens here, so the renderer
	// leaves them alone; the token map further down says what each stands
	// for. The step type's own spec gets the same treatment, so a reference
	// written by a step type author is not swallowed either.
	stepConfig, err := tokenizedStepConfig(deploy, step)
	if err != nil {
		return err
	}
	tokens := secretref.TokensByName(deploy.SecretReferences)
	stepTypeDef.Spec = secrets.TokenizeConfig(stepTypeDef.Spec, tokens)
	preRendered, err := preRenderStepTypeDefinition(stepConfig, deploy.Variables)
	if err != nil {
		return fmt.Errorf("failed to pre-render step type definition: %w", err)
	}

	// 3. Render templates in the step type definition using values from renderable inputs
	renderedStepTypeDef, err := execution.RenderStepTypeDefinition(stepTypeDef, stepConfig, preRendered)
	if err != nil {
		return fmt.Errorf("failed to render step type definition: %w", err)
	}

	// 4. Determine job type and build config based on step type implementation
	jobType, jobConfigMap, jobConfig, err := buildSatelliteJobConfig(renderedStepTypeDef, preRendered)
	if err != nil {
		return err
	}

	// The token map is computed from what the satellite will actually receive, so
	// a job learns about exactly the secrets its config carries: no more, and
	// none missed because they entered through the step type's spec.
	if left := secrets.FindReferences(jobConfigMap); len(left) > 0 {
		return fmt.Errorf("step references secrets that were not pinned when the deploy was created: %s; create a new deploy",
			strings.Join(secrets.ReferenceNames(left), ", "))
	}
	secretTokens, err := w.secretTokensFor(ctx, orgID, deploy.SecretReferences, jobConfigMap)
	if err != nil {
		return err
	}

	// 5. Find matching active satellites with the required capability
	slog.Info(fmt.Sprintf("[ExecStep] Searching for satellites: org=%d, targets=%v, required_capability=%s", orgID, deploy.Targets, jobType))

	allSatellites, err := w.satelliteRepo.GetAllActiveByOrganizationID(ctx, orgID)
	if err != nil {
		slog.Error(fmt.Sprintf("[ExecStep] Failed to get satellites from database: %v", err))
		return fmt.Errorf("failed to get satellites: %w", err)
	}

	slog.Info(fmt.Sprintf("[ExecStep] Found %d total satellites for organization %d", len(allSatellites), orgID))

	var matchingSatellites []*ent.Satellite
	for _, satellite := range allSatellites {
		// Log each satellite's evaluation
		isActiveCheck := satellite.IsActive
		targetsMatch := execution.SatelliteMatchesTargets(satellite, deploy.Targets)
		hasCapability := execution.SatelliteHasCapability(satellite, jobType)

		slog.Info(fmt.Sprintf("[ExecStep] Evaluating satellite '%s' (id=%s): isActive=%v, targetsMatch=%v, hasCapability=%v, satelliteTargets=%v, capabilities=%v",
			satellite.Name, satellite.PublicID, isActiveCheck, targetsMatch, hasCapability, satellite.Targets, satellite.Capabilities))

		if isActiveCheck && targetsMatch && hasCapability {
			slog.Info(fmt.Sprintf("[ExecStep] Satellite '%s' MATCHES all criteria", satellite.Name))
			matchingSatellites = append(matchingSatellites, satellite)
		} else {
			reasons := []string{}
			if !isActiveCheck {
				reasons = append(reasons, "not active")
			}
			if !targetsMatch {
				reasons = append(reasons, fmt.Sprintf("targets don't match (satellite has %v, deploy needs %v)", satellite.Targets, deploy.Targets))
			}
			if !hasCapability {
				reasons = append(reasons, fmt.Sprintf("missing capability %s (satellite has %v)", jobType, satellite.Capabilities))
			}
			slog.Info(fmt.Sprintf("[ExecStep] Satellite '%s' REJECTED: %v", satellite.Name, reasons))
		}
	}

	if len(matchingSatellites) == 0 {
		slog.Error(fmt.Sprintf("[ExecStep] No matching satellites found! Total satellites checked: %d, deploy targets: %v, required capability: %s",
			len(allSatellites), deploy.Targets, jobType))
		return fmt.Errorf("%w: no active satellites match the deploy targets and have %s capability: %v", ErrNoSatellitesAvailable, jobType, deploy.Targets)
	}

	slog.Info(fmt.Sprintf("[ExecStep] Found %d matching satellites for targets=%v, capability=%s", len(matchingSatellites), deploy.Targets, jobType))

	// 6. Create satellite job for the first matching satellite
	// TODO: In the future, consider load balancing or letting multiple satellites compete
	selectedSatellite := matchingSatellites[0]
	slog.Info(fmt.Sprintf("[ExecStep] Selected satellite '%s' (id=%s) for task execution", selectedSatellite.Name, selectedSatellite.PublicID))

	satelliteJob, err := w.satelliteJobRepo.CreateForExternalStep(
		ctx,
		selectedSatellite.ID,
		deploy.ID,
		step.ID,
		orgID,
		string(jobType),
		jobConfigMap,
		secretTokens,
	)
	if err != nil {
		return fmt.Errorf("failed to create satellite job: %w", err)
	}

	slog.Info("Created satellite job",
		"satellite_job_id", satelliteJob.PublicID,
		"satellite_id", selectedSatellite.PublicID,
		"satellite_name", selectedSatellite.Name,
		"job_type", jobType,
	)

	// 7. Broadcast execute job message to satellites
	executeMsg := satellitemsg.NewExecuteJobMessage(
		satelliteJob.PublicID.String(),
		deploy.PublicID.String(),
		step.PublicID.String(),
		step.StepIndex,
		orgID,
		jobType,
		jobConfig,
		deploy.Targets,
	)
	executeMsg.SecretTokens = secretTokens
	if satelliteJob.JobToken != nil {
		executeMsg.JobToken = satelliteJob.JobToken.String()
	}

	err = PublishBroadcastToSatellite(ctx, selectedSatellite.PublicID.String(), executeMsg)
	if err != nil {
		slog.Error("Failed to broadcast execute job message",
			"error", err,
			"satellite_job_id", satelliteJob.PublicID,
		)
		return fmt.Errorf("failed to broadcast to satellites: %w", err)
	}

	slog.Info("Broadcast execute job message to satellites",
		"satellite_job_id", satelliteJob.PublicID,
		"message_type", executeMsg.Type,
		"job_type", jobType,
	)

	// 7. Mark step as running, waiting for satellite to complete
	_, err = step.Update().
		SetStatus(deploystep.StatusRunning).
		SetOutput(fmt.Sprintf("Waiting for satellite %s to execute", selectedSatellite.Name)).
		Save(ctx)
	if err != nil {
		return fmt.Errorf("failed to update step status: %w", err)
	}

	return nil
}

// secretTokensFor is the token map for one job: every placeholder appearing in
// the step's rendered config, and what it stands for. Only tokens the step
// uses are included, so a job never learns about secrets it does not need.
//
// The map carries backend name, type and key, and the secret's name and scope
// for messages. It never carries a value: the satellite fetches those.
//
// A reference whose secret has been deleted since the deploy was created is an
// error here, before the job is dispatched; the deploy log names the secret.
func (w *ExecuteStepWorker) secretTokensFor(ctx context.Context, orgID int, refs []secretref.DeployReference, stepConfig map[string]interface{}) (map[string]secretref.TokenRef, error) {
	if len(refs) == 0 {
		return nil, nil
	}

	used := map[string]bool{}
	for _, ref := range refs {
		if secrets.Contains(stepConfig, ref.Token) {
			used[ref.Token] = true
		}
	}
	if len(used) == 0 {
		return nil, nil
	}

	ids := make([]uuid.UUID, 0, len(refs))
	for _, ref := range refs {
		if used[ref.Token] {
			ids = append(ids, ref.SecretID)
		}
	}
	rows, err := w.secretRepo.GetByPublicIDs(ctx, orgID, ids)
	if err != nil {
		return nil, fmt.Errorf("failed to load secrets for this step: %w", err)
	}
	byID := make(map[uuid.UUID]*ent.Secret, len(rows))
	for _, row := range rows {
		byID[row.PublicID] = row
	}

	tokens := make(map[string]secretref.TokenRef, len(used))
	for _, ref := range refs {
		if !used[ref.Token] {
			continue
		}
		row, ok := byID[ref.SecretID]
		if !ok {
			return nil, fmt.Errorf("secret %s (%s scope) was removed after this deploy was created", ref.Name, ref.Scope)
		}
		tokens[ref.Token] = secretref.TokenRef{
			Backend:     row.Backend,
			BackendType: row.BackendType,
			BackendKey:  row.BackendKey,
			SecretName:  row.Name,
			Scope:       string(row.Scope),
		}
	}
	return tokens, nil
}

// tokenizedStepConfig is the step's config with every secret reference
// replaced by the placeholder the deploy pinned for it. A reference with no
// placeholder means the step sequence changed after the deploy was created,
// or the reference is not one deploy creation could see; either way the
// renderer must not get the chance to turn it into nothing.
// See adr/secrets/satellite-side-resolution.md.
func tokenizedStepConfig(deploy *ent.Deploy, step *ent.DeployStep) (map[string]interface{}, error) {
	config := secrets.TokenizeConfig(step.StepConfig, secretref.TokensByName(deploy.SecretReferences))
	if left := secrets.FindReferences(config); len(left) > 0 {
		return nil, fmt.Errorf("step references secrets that were not pinned when the deploy was created: %s; create a new deploy",
			strings.Join(secrets.ReferenceNames(left), ", "))
	}
	if malformed := secrets.FindMalformed(config); len(malformed) > 0 {
		return nil, fmt.Errorf("step mentions secrets in a form that cannot be resolved; write {{ secrets.NAME }} exactly: %s",
			secrets.DescribeMalformed(malformed))
	}
	return config, nil
}

// deployOrganization is the organization a deploy belongs to, loaded through
// the edges the worker already walks for the organization id.
func (w *ExecuteStepWorker) deployOrganization(ctx context.Context, deploy *ent.Deploy) (*ent.Organization, error) {
	if deploy.Edges.Application != nil &&
		deploy.Edges.Application.Edges.Applicationgroup != nil &&
		deploy.Edges.Application.Edges.Applicationgroup.Edges.Organization != nil {
		return deploy.Edges.Application.Edges.Applicationgroup.Edges.Organization, nil
	}

	org, err := deploy.QueryApplication().QueryApplicationgroup().QueryOrganization().Only(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to load the deploy's organization: %w", err)
	}
	return org, nil
}

// buildSatelliteJobConfig builds what the satellite is sent for a rendered step type:
// the job type, the job config as stored on the satellite job, and the job config
// the satellite receives and acts on. The satellite reads only the last, so every
// setting the step type makes has to be carried into it.
func buildSatelliteJobConfig(renderedStepTypeDef *ent.StepTypeRegistry, preRendered map[string]interface{}) (satellitemsg.JobType, map[string]interface{}, interface{}, error) {
	switch dto.StepTypeImplementation(renderedStepTypeDef.Type) {
	case dto.StepTypeRunDockerContainerV1:
		dockerConfig, err := execution.BuildDockerJobConfig(renderedStepTypeDef, preRendered)
		if err != nil {
			return "", nil, nil, fmt.Errorf("failed to build docker job config: %w", err)
		}
		slog.Info("Built docker job configuration",
			"image", dockerConfig.Image,
			"env_count", len(dockerConfig.Environment),
		)
		return satellitemsg.JobTypeDocker, execution.JobConfigToMap(dockerConfig), satellitemsg.DockerJobConfig{
			Image:       dockerConfig.Image,
			Entrypoint:  dockerConfig.Entrypoint,
			Command:     dockerConfig.Command,
			Environment: dockerConfig.Environment,
			Timeout:     dockerConfig.Timeout,
		}, nil

	case dto.StepTypeRunKubernetesPodV1:
		k8sConfig, err := execution.BuildKubernetesPodJobConfig(renderedStepTypeDef, preRendered)
		if err != nil {
			return "", nil, nil, fmt.Errorf("failed to build kubernetes pod job config: %w", err)
		}
		slog.Info("Built kubernetes pod job configuration",
			"pod_metadata", k8sConfig.PodMetadata,
		)
		return satellitemsg.JobTypeKubernetesPod, execution.KubernetesPodJobConfigToMap(k8sConfig), satellitemsg.KubernetesPodJobConfig{
			PodSpec:         k8sConfig.PodSpec,
			PodMetadata:     k8sConfig.PodMetadata,
			Timeout:         k8sConfig.Timeout,
			SkipPodDeletion: k8sConfig.SkipPodDeletion,
		}, nil

	default:
		return "", nil, nil, fmt.Errorf("unsupported step type implementation: %s", renderedStepTypeDef.Type)
	}
}
