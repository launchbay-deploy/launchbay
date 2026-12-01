package queue

import (
	"context"
	"encoding/json"
	"fmt"
	"launchbay/internal/repository"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/riverqueue/river/rivermigrate"
	"github.com/riverqueue/river/rivertype"
)

var (
	riverClient *river.Client[pgx.Tx]
	riverPool   *pgxpool.Pool
)

// DeployErrorHandler handles errors for deploy-related jobs
// It marks validation errors as non-retryable to fail fast
type DeployErrorHandler struct {
	deployRepo repository.DeployRepository
}

// NewDeployErrorHandler creates a new deploy error handler
func NewDeployErrorHandler(deployRepo repository.DeployRepository) *DeployErrorHandler {
	return &DeployErrorHandler{
		deployRepo: deployRepo,
	}
}

// HandleError implements river.ErrorHandler
func (h *DeployErrorHandler) HandleError(ctx context.Context, job *rivertype.JobRow, err error) *river.ErrorHandlerResult {
	// Check if this is a validation error (non-retryable)
	errMsg := err.Error()
	isValidationError := strings.Contains(errMsg, "validation failed") ||
		strings.Contains(errMsg, "unknown step type") ||
		strings.Contains(errMsg, "failed to parse step sequence")

	if isValidationError {
		slog.Warn("Deploy job failed with validation error - marking as cancelled",
			"job_id", job.ID,
			"job_kind", job.Kind,
			"error", errMsg,
		)

		// For initialize_deploy jobs, mark the deploy as failed
		if job.Kind == "initialize_deploy" {
			// Try to parse the deploy ID from the job args
			// This is a best-effort attempt to mark the deploy as failed
			var jobArgs InitializeDeployJobArgs
			if err := json.Unmarshal(job.EncodedArgs, &jobArgs); err == nil {
				if deployID, err := uuid.Parse(jobArgs.DeployID); err == nil {
					if deploy, err := h.deployRepo.GetByPublicIDOnly(ctx, deployID); err == nil {
						if _, err := deploy.Update().SetStatus("failure").SetFinished(time.Now()).Save(ctx); err != nil {
							slog.Error("failed to mark deploy as failed after its initialization job failed", "deploy_id", deployID, "error", err)
						}
					}
				}
			}
		}

		// Cancel the job (don't retry)
		return &river.ErrorHandlerResult{
			SetCancelled: true,
		}
	}

	// For other errors, use default retry behavior
	return nil
}

// HandlePanic implements river.ErrorHandler
func (h *DeployErrorHandler) HandlePanic(ctx context.Context, job *rivertype.JobRow, panicVal any, trace string) *river.ErrorHandlerResult {
	slog.Error("Deploy job panicked",
		"job_id", job.ID,
		"job_kind", job.Kind,
		"panic", panicVal,
		"trace", trace,
	)
	return nil
}

// InitializeRiverClientOnly initializes the River client for job insertion only (no workers)
// This is used by the API service which only needs to insert jobs, not process them
func InitializeRiverClientOnly(ctx context.Context, connString string) error {
	var err error

	// Create a connection pool for River
	riverPool, err = pgxpool.New(ctx, connString)
	if err != nil {
		return fmt.Errorf("failed to create river connection pool: %w", err)
	}

	// Test the connection
	if err := riverPool.Ping(ctx); err != nil {
		return fmt.Errorf("failed to ping river database: %w", err)
	}

	// Create workers bundle and register "stub" workers for job types
	// This allows the client to insert jobs even though it won't process them
	workers := river.NewWorkers()

	// Register stub workers - these won't be called since we never call Start()
	// but River needs to know about the job kinds to allow insertion
	river.AddWorker(workers, &stubDeployWorker{})
	river.AddWorker(workers, &stubInitializeDeployWorker{})
	river.AddWorker(workers, &stubExecuteStepWorker{})

	// Create the River client with stub workers registered
	riverClient, err = river.NewClient(riverpgxv5.New(riverPool), &river.Config{
		Workers: workers,
		Logger:  slog.Default(),
	})
	if err != nil {
		return fmt.Errorf("failed to create river client: %w", err)
	}

	slog.Info("River client initialized (client-only mode for job insertion)")
	return nil
}

// Stub workers for client-only mode - these register the job kinds but are never executed
// They implement the river.Worker interface for each job args type

type stubDeployWorker struct {
	river.WorkerDefaults[DeployJobArgs]
}

func (w *stubDeployWorker) Work(ctx context.Context, job *river.Job[DeployJobArgs]) error {
	panic("stub worker should never be called in client-only mode")
}

type stubInitializeDeployWorker struct {
	river.WorkerDefaults[InitializeDeployJobArgs]
}

func (w *stubInitializeDeployWorker) Work(ctx context.Context, job *river.Job[InitializeDeployJobArgs]) error {
	panic("stub worker should never be called in client-only mode")
}

type stubExecuteStepWorker struct {
	river.WorkerDefaults[ExecuteStepJobArgs]
}

func (w *stubExecuteStepWorker) Work(ctx context.Context, job *river.Job[ExecuteStepJobArgs]) error {
	panic("stub worker should never be called in client-only mode")
}

// RiverOption registers an additional worker, and its periodic schedule, with
// the River client.
type RiverOption func(workers *river.Workers, periodicJobs *[]*river.PeriodicJob)

// WithOAuthCleanup runs the OAuth cleanup every CleanupOAuthInterval.
func WithOAuthCleanup(w *CleanupOAuthWorker) RiverOption {
	return func(workers *river.Workers, periodicJobs *[]*river.PeriodicJob) {
		river.AddWorker(workers, w)
		*periodicJobs = append(*periodicJobs, river.NewPeriodicJob(
			river.PeriodicInterval(CleanupOAuthInterval),
			func() (river.JobArgs, *river.InsertOpts) {
				return CleanupOAuthArgs{}, nil
			},
			&river.PeriodicJobOpts{RunOnStart: true},
		))
		slog.Info("Registered periodic OAuth cleanup job", "interval", CleanupOAuthInterval)
	}
}

// InitializeRiver initializes the River job queue client with workers
// Workers should be passed in from the caller that has repository dependencies
func InitializeRiver(ctx context.Context, connString string, deployRepo repository.DeployRepository, deployWorker *DeployWorker, initDeployWorker *InitializeDeployWorker, executeStepWorker *ExecuteStepWorker, cleanupStaleSatellitesWorker *CleanupStaleSatellitesWorker, opts ...RiverOption) error {
	var err error

	// Create a connection pool for River
	riverPool, err = pgxpool.New(ctx, connString)
	if err != nil {
		return fmt.Errorf("failed to create river connection pool: %w", err)
	}

	// Test the connection
	if err := riverPool.Ping(ctx); err != nil {
		return fmt.Errorf("failed to ping river database: %w", err)
	}

	// Create River workers configuration
	workers := river.NewWorkers()

	// Register workers
	if deployWorker != nil {
		river.AddWorker(workers, deployWorker)
		slog.Info("Registered DeployWorker with River")
	}
	if initDeployWorker != nil {
		river.AddWorker(workers, initDeployWorker)
		slog.Info("Registered InitializeDeployWorker with River")
	}
	if executeStepWorker != nil {
		river.AddWorker(workers, executeStepWorker)
		slog.Info("Registered ExecuteStepWorker with River")
	}
	if cleanupStaleSatellitesWorker != nil {
		river.AddWorker(workers, cleanupStaleSatellitesWorker)
		slog.Info("Registered CleanupStaleSatellitesWorker with River")
	}

	// Create error handler for deploy jobs
	errorHandler := NewDeployErrorHandler(deployRepo)

	// Set up periodic jobs
	periodicJobs := []*river.PeriodicJob{}
	if cleanupStaleSatellitesWorker != nil {
		// Run cleanup every minute
		periodicJobs = append(periodicJobs, river.NewPeriodicJob(
			river.PeriodicInterval(1*time.Minute),
			func() (river.JobArgs, *river.InsertOpts) {
				return CleanupStaleSatellitesArgs{}, nil
			},
			&river.PeriodicJobOpts{RunOnStart: false},
		))
		slog.Info("Registered periodic cleanup job for stale satellites (runs every 1 minute)")
	}

	for _, opt := range opts {
		opt(workers, &periodicJobs)
	}

	// Create the River client
	riverClient, err = river.NewClient(riverpgxv5.New(riverPool), &river.Config{
		Queues: map[string]river.QueueConfig{
			river.QueueDefault: {MaxWorkers: 10},
			"deploy":           {MaxWorkers: 5},
		},
		Workers:      workers,
		Logger:       slog.Default(),
		ErrorHandler: errorHandler,
		PeriodicJobs: periodicJobs,
	})
	if err != nil {
		return fmt.Errorf("failed to create river client: %w", err)
	}

	slog.Info("River queue initialized successfully")
	return nil
}

// StartRiverWorkers starts the River client to begin processing jobs
func StartRiverWorkers(ctx context.Context) error {
	if riverClient == nil {
		return fmt.Errorf("river client not initialized")
	}

	if err := riverClient.Start(ctx); err != nil {
		return fmt.Errorf("failed to start river client: %w", err)
	}

	slog.Info("River workers started")
	return nil
}

// StopRiverWorkers gracefully stops the River client
func StopRiverWorkers(ctx context.Context) error {
	if riverClient == nil {
		return nil
	}

	slog.Info("Stopping River workers...")
	if err := riverClient.Stop(ctx); err != nil {
		return fmt.Errorf("failed to stop river client: %w", err)
	}

	slog.Info("River workers stopped")
	return nil
}

// CloseRiver closes the River database connection pool
func CloseRiver() {
	if riverPool != nil {
		riverPool.Close()
		slog.Info("River database connection closed")
	}
}

// InitializeRiverWithWorkers initializes River with workers (for testing)
// Assumes River client-only was already initialized with the correct connection string
func InitializeRiverWithWorkers(ctx context.Context, deployRepo repository.DeployRepository, deployWorker *DeployWorker, initDeployWorker *InitializeDeployWorker, executeStepWorker *ExecuteStepWorker, cleanupStaleSatellitesWorker *CleanupStaleSatellitesWorker) error {
	if riverPool == nil {
		return fmt.Errorf("river pool not initialized - call InitializeRiverClientOnly first")
	}

	// Get connection string from existing pool
	connConfig := riverPool.Config().ConnConfig
	connStr := fmt.Sprintf("host=%s port=%d user=%s password=%s dbname=%s sslmode=disable",
		connConfig.Host, connConfig.Port, connConfig.User, connConfig.Password, connConfig.Database)

	// Close existing client (but keep pool for connection string)
	if riverClient != nil {
		StopRiverWorkers(ctx)
		riverClient = nil
	}

	// Close pool so InitializeRiver can create a new one
	if riverPool != nil {
		riverPool.Close()
		riverPool = nil
	}

	// Initialize with workers
	return InitializeRiver(ctx, connStr, deployRepo, deployWorker, initDeployWorker, executeStepWorker, cleanupStaleSatellitesWorker)
}

// RunRiverMigrations runs River database migrations
func RunRiverMigrations(ctx context.Context) error {
	if riverPool == nil {
		return fmt.Errorf("river pool not initialized")
	}

	// Use rivermigrate to run migrations programmatically
	migrator, err := rivermigrate.New(riverpgxv5.New(riverPool), nil)
	if err != nil {
		return fmt.Errorf("failed to create migrator: %w", err)
	}

	// Migrate to latest version
	_, err = migrator.Migrate(ctx, rivermigrate.DirectionUp, &rivermigrate.MigrateOpts{})
	if err != nil {
		return fmt.Errorf("failed to run river migrations: %w", err)
	}

	slog.Info("River migrations completed successfully")
	return nil
}

// GetRiverClient returns the River client instance
func GetRiverClient() *river.Client[pgx.Tx] {
	return riverClient
}

// DeployJobArgs represents the arguments for a deploy job
type DeployJobArgs struct {
	OrganizationID string `json:"organization_id"`
	DeployID       string `json:"deploy_id"`
}

// Kind returns the unique job kind identifier
func (DeployJobArgs) Kind() string {
	return "deploy"
}

// NOTE: These methods are commented out as they appear to be unused in the current codebase.
// The deploy flow uses InsertInitializeDeployJob instead, which directly transitions from
// "pending" to "running" status without using the "processing" status or DeployWorker.
// If needed in the future, these can be uncommented.

// InsertDeployJob inserts a deploy job into the River queue
// func InsertDeployJob(ctx context.Context, organizationID, deployID string) error {
// 	if riverClient == nil {
// 		return fmt.Errorf("river client not initialized")
// 	}
//
// 	args := DeployJobArgs{
// 		OrganizationID: organizationID,
// 		DeployID:       deployID,
// 	}
//
// 	result, err := riverClient.Insert(ctx, args, &river.InsertOpts{
// 		Queue:       "deploy",
// 		MaxAttempts: 5,
// 		Priority:    1,
// 	})
// 	if err != nil {
// 		return fmt.Errorf("failed to insert deploy job: %w", err)
// 	}
//
// 	slog.Info("Deploy job inserted",
// 		"job_id", result.Job.ID,
// 		"organization_id", organizationID,
// 		"deploy_id", deployID,
// 	)
//
// 	return nil
// }

// InsertDeployJobTx inserts a deploy job within a transaction
// This ensures the job is only created if the transaction commits
// func InsertDeployJobTx(ctx context.Context, tx pgx.Tx, organizationID, deployID string) error {
// 	if riverClient == nil {
// 		return fmt.Errorf("river client not initialized")
// 	}
//
// 	args := DeployJobArgs{
// 		OrganizationID: organizationID,
// 		DeployID:       deployID,
// 	}
//
// 	result, err := riverClient.InsertTx(ctx, tx, args, &river.InsertOpts{
// 		Queue:       "deploy",
// 		MaxAttempts: 5,
// 		Priority:    1,
// 	})
// 	if err != nil {
// 		return fmt.Errorf("failed to insert deploy job in transaction: %w", err)
// 	}
//
// 	slog.Info("Deploy job inserted in transaction",
// 		"job_id", result.Job.ID,
// 		"organization_id", organizationID,
// 		"deploy_id", deployID,
// 	)
//
// 	return nil
// }

// DeployJobStats represents statistics for deploy jobs
type DeployJobStats struct {
	Pending   int64
	Running   int64
	Completed int64
	Failed    int64
}

// GetDeployJobStats returns statistics about deploy jobs
func GetDeployJobStats(ctx context.Context) (*DeployJobStats, error) {
	if riverPool == nil {
		return nil, fmt.Errorf("river pool not initialized")
	}

	stats := &DeployJobStats{}

	// Query job counts by state
	// Note: This is a simplified version. River has its own stats API
	// that should be used in production
	query := `
		SELECT
			state,
			COUNT(*) as count
		FROM river_job
		WHERE kind IN ('initialize_deploy', 'execute_step')
		GROUP BY state
	`

	rows, err := riverPool.Query(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("failed to query job stats: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var state string
		var count int64
		if err := rows.Scan(&state, &count); err != nil {
			return nil, fmt.Errorf("failed to scan job stats: %w", err)
		}

		switch state {
		case "available", "scheduled":
			stats.Pending += count
		case "running":
			stats.Running += count
		case "completed":
			stats.Completed += count
		case "retryable", "discarded":
			stats.Failed += count
		}
	}

	return stats, nil
}

// InsertInitializeDeployJob inserts an initialize deploy job into the River queue
func InsertInitializeDeployJob(ctx context.Context, deployID string) error {
	if riverClient == nil {
		return fmt.Errorf("river client not initialized")
	}

	args := InitializeDeployJobArgs{
		DeployID: deployID,
	}

	result, err := riverClient.Insert(ctx, args, &river.InsertOpts{
		Queue:       "deploy",
		MaxAttempts: 5,
		Priority:    1,
	})
	if err != nil {
		return fmt.Errorf("failed to insert initialize deploy job: %w", err)
	}

	slog.Info("Initialize deploy job inserted",
		"job_id", result.Job.ID,
		"deploy_id", deployID,
	)

	return nil
}

// ExecuteStepJobArgs represents the arguments for executing a step
type ExecuteStepJobArgs struct {
	DeployID  string `json:"deploy_id"`
	StepID    string `json:"step_id"`
	HookName  string `json:"hook_name"`
	StepIndex int    `json:"step_index"`
}

// Kind returns the unique job kind identifier
func (ExecuteStepJobArgs) Kind() string {
	return "execute_step"
}

// InsertExecuteStepJob inserts an execute step job into the River queue
func InsertExecuteStepJob(ctx context.Context, deployID, stepID, hookName string, stepIndex int) error {
	if riverClient == nil {
		return fmt.Errorf("river client not initialized")
	}

	args := ExecuteStepJobArgs{
		DeployID:  deployID,
		StepID:    stepID,
		HookName:  hookName,
		StepIndex: stepIndex,
	}

	result, err := riverClient.Insert(ctx, args, &river.InsertOpts{
		Queue:       "deploy",
		MaxAttempts: 4, // Allow retries for external steps waiting for satellites (4 attempts × 10s = 40s)
		Priority:    2, // Higher priority than initialization
	})
	if err != nil {
		return fmt.Errorf("failed to insert execute step job: %w", err)
	}

	slog.Info("Execute step job inserted",
		"job_id", result.Job.ID,
		"deploy_id", deployID,
		"step_id", stepID,
		"hook_name", hookName,
		"step_index", stepIndex,
	)

	return nil
}

// RiverJobInserter is an implementation of JobInserter that uses the global river client
type RiverJobInserter struct{}

// InsertExecuteStepJob inserts an execute step job using the global river client
func (r *RiverJobInserter) InsertExecuteStepJob(ctx context.Context, deployID, stepID, hookName string, stepIndex int) error {
	return InsertExecuteStepJob(ctx, deployID, stepID, hookName, stepIndex)
}

// CancelDeployJobs cancels all pending River jobs for a specific deploy
// Returns the number of jobs that were cancelled
func CancelDeployJobs(ctx context.Context, deployID string) (int, error) {
	if riverClient == nil {
		return 0, fmt.Errorf("river client not initialized")
	}
	if riverPool == nil {
		return 0, fmt.Errorf("river pool not initialized")
	}

	// Query river_job table for pending jobs matching this deploy
	// River stores job state as: available, scheduled, retryable, running, pending, cancelled, completed, discarded
	query := `
		SELECT id FROM river_job
		WHERE state IN ('available', 'scheduled', 'retryable')
		AND (
			(kind = 'initialize_deploy' AND args->>'deploy_id' = $1)
			OR (kind = 'execute_step' AND args->>'deploy_id' = $1)
		)
	`

	rows, err := riverPool.Query(ctx, query, deployID)
	if err != nil {
		return 0, fmt.Errorf("failed to query river jobs: %w", err)
	}
	defer rows.Close()

	var jobIDs []int64
	for rows.Next() {
		var jobID int64
		if err := rows.Scan(&jobID); err != nil {
			return 0, fmt.Errorf("failed to scan job ID: %w", err)
		}
		jobIDs = append(jobIDs, jobID)
	}

	if err := rows.Err(); err != nil {
		return 0, fmt.Errorf("error iterating job rows: %w", err)
	}

	// Cancel each job
	cancelledCount := 0
	for _, jobID := range jobIDs {
		_, err := riverClient.JobCancel(ctx, jobID)
		if err != nil {
			slog.Warn("Failed to cancel River job",
				"job_id", jobID,
				"deploy_id", deployID,
				"error", err,
			)
			// Continue cancelling other jobs even if one fails
			continue
		}
		cancelledCount++
		slog.Info("Cancelled River job",
			"job_id", jobID,
			"deploy_id", deployID,
		)
	}

	return cancelledCount, nil
}
