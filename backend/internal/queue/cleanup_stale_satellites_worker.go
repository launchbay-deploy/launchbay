package queue

import (
	"context"
	"launchbay/internal/logger"
	"launchbay/internal/repository"
	"log/slog"
	"time"

	"github.com/riverqueue/river"
)

// CleanupStaleSatellitesWorker is a periodic job that marks satellites as inactive
// if they haven't sent a heartbeat in over 1 minute
type CleanupStaleSatellitesWorker struct {
	river.WorkerDefaults[CleanupStaleSatellitesArgs]
	satelliteRepo repository.SatelliteRepository
}

// CleanupStaleSatellitesArgs represents the arguments for the cleanup job
// This is a periodic job, so it doesn't need any arguments
type CleanupStaleSatellitesArgs struct{}

// Kind returns the unique job kind identifier
func (CleanupStaleSatellitesArgs) Kind() string {
	return "cleanup_stale_satellites"
}

// NewCleanupStaleSatellitesWorker creates a new cleanup worker
func NewCleanupStaleSatellitesWorker(satelliteRepo repository.SatelliteRepository) *CleanupStaleSatellitesWorker {
	return &CleanupStaleSatellitesWorker{
		satelliteRepo: satelliteRepo,
	}
}

// Work performs the cleanup of stale satellites
func (w *CleanupStaleSatellitesWorker) Work(ctx context.Context, job *river.Job[CleanupStaleSatellitesArgs]) error {
	slog.Debug("Running cleanup job for stale satellites")

	// Calculate cutoff time: 1 minute ago
	// Satellites should send heartbeats every 10 seconds, and the WebSocket timeout is 30 seconds
	// So 1 minute is a safe buffer to catch any satellites that slipped through
	cutoffTime := time.Now().Add(-1 * time.Minute)

	// Deactivate stale satellites
	count, err := w.satelliteRepo.DeactivateStaleSatellites(ctx, cutoffTime)
	if err != nil {
		logger.Error("Failed to cleanup stale satellites", "error", err)
		return err
	}

	if count > 0 {
		slog.Info("Cleaned up stale satellites",
			"count", count,
			"cutoff_time", cutoffTime,
		)
	}

	return nil
}
