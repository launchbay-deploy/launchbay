package queue

import "context"

// DeployCompletionService defines the interface for marking deploys as complete
// This allows workers to mark deploys as successful without creating circular dependencies
type DeployCompletionService interface {
	MarkDeploySuccess(ctx context.Context, deployID int) error
}
