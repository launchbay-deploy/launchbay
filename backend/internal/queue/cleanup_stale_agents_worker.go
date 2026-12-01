package queue

import (
	"context"
	"launchbay/internal/logger"
	"launchbay/internal/repository"
	"log/slog"
	"time"

	"github.com/riverqueue/river"
)

// CleanupStaleAgentsWorker is a periodic job that marks agents as inactive
// if they haven't sent a heartbeat in over 1 minute
type CleanupStaleAgentsWorker struct {
	river.WorkerDefaults[CleanupStaleAgentsArgs]
	agentRepo repository.AgentRepository
}

// CleanupStaleAgentsArgs represents the arguments for the cleanup job
// This is a periodic job, so it doesn't need any arguments
type CleanupStaleAgentsArgs struct{}

// Kind returns the unique job kind identifier
func (CleanupStaleAgentsArgs) Kind() string {
	return "cleanup_stale_agents"
}

// NewCleanupStaleAgentsWorker creates a new cleanup worker
func NewCleanupStaleAgentsWorker(agentRepo repository.AgentRepository) *CleanupStaleAgentsWorker {
	return &CleanupStaleAgentsWorker{
		agentRepo: agentRepo,
	}
}

// Work performs the cleanup of stale agents
func (w *CleanupStaleAgentsWorker) Work(ctx context.Context, job *river.Job[CleanupStaleAgentsArgs]) error {
	slog.Debug("Running cleanup job for stale agents")

	// Calculate cutoff time: 1 minute ago
	// Agents should send heartbeats every 10 seconds, and the WebSocket timeout is 30 seconds
	// So 1 minute is a safe buffer to catch any agents that slipped through
	cutoffTime := time.Now().Add(-1 * time.Minute)

	// Deactivate stale agents
	count, err := w.agentRepo.DeactivateStaleAgents(ctx, cutoffTime)
	if err != nil {
		logger.Error("Failed to cleanup stale agents", "error", err)
		return err
	}

	if count > 0 {
		slog.Info("Cleaned up stale agents",
			"count", count,
			"cutoff_time", cutoffTime,
		)
	}

	return nil
}
