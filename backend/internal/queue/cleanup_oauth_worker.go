package queue

import (
	"context"
	"launchbay/internal/logger"
	"launchbay/internal/repository"
	"time"

	"github.com/riverqueue/river"
)

// CleanupOAuthInterval is how often the OAuth cleanup job runs.
const CleanupOAuthInterval = time.Hour

// CleanupOAuthWorker is a periodic job that removes OAuth state nobody will
// use again:
//   - connected apps registered more than appRetention ago
//     that no grant ever referenced (registration is open, so apps nobody
//     approves would otherwise pile up). Approved apps are kept, even once
//     every grant to them has ended.
//   - authorization requests that expired without a decision.
//   - retired refresh tokens older than the grant idle timeout. Presenting
//     one after that is refused like any unknown token, but no longer revokes
//     the grant as reuse.
type CleanupOAuthWorker struct {
	river.WorkerDefaults[CleanupOAuthArgs]
	repo repository.OAuthRepository
	// appRetention is service.ConnectedAppRetention and idleTimeout is
	// service.GrantIdleTimeout; passed in because service imports queue.
	appRetention time.Duration
	idleTimeout  time.Duration
}

// CleanupOAuthArgs are the (empty) arguments of the periodic OAuth cleanup.
type CleanupOAuthArgs struct{}

// Kind returns the unique job kind identifier
func (CleanupOAuthArgs) Kind() string {
	return "cleanup_oauth"
}

// NewCleanupOAuthWorker creates the OAuth cleanup worker.
func NewCleanupOAuthWorker(repo repository.OAuthRepository, appRetention, idleTimeout time.Duration) *CleanupOAuthWorker {
	return &CleanupOAuthWorker{repo: repo, appRetention: appRetention, idleTimeout: idleTimeout}
}

// Work runs the cleanup.
func (w *CleanupOAuthWorker) Work(ctx context.Context, _ *river.Job[CleanupOAuthArgs]) error {
	return w.Cleanup(ctx, time.Now())
}

// Cleanup removes what is stale as of now.
func (w *CleanupOAuthWorker) Cleanup(ctx context.Context, now time.Time) error {
	apps, err := w.repo.DeleteUnusedConnectedApps(ctx, now.Add(-w.appRetention), now)
	if err != nil {
		logger.Error("Failed to clean up unused connected apps", "error", err)
		return err
	}
	requests, err := w.repo.DeleteExpiredAuthorizationRequests(ctx, now)
	if err != nil {
		logger.Error("Failed to clean up expired authorization requests", "error", err)
		return err
	}
	tokens, err := w.repo.DeleteRetiredRefreshTokens(ctx, now.Add(-w.idleTimeout))
	if err != nil {
		logger.Error("Failed to clean up retired refresh tokens", "error", err)
		return err
	}
	if apps+requests+tokens > 0 {
		logger.Info("Cleaned up OAuth state",
			"connected_apps", apps, "authorization_requests", requests, "retired_refresh_tokens", tokens)
	}
	return nil
}
