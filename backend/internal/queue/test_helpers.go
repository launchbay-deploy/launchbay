package queue

import (
	"context"
	"fmt"
	"launchbay/ent"
	"launchbay/internal/repository"
)

// MockDeployCompletion is a mock implementation of DeployCompletionService for tests
type MockDeployCompletion struct {
	client             *ent.Client
	deployRepo         repository.DeployRepository
	currentVersionRepo repository.ApplicationCurrentVersionRepository
}

// NewMockDeployCompletion creates a new mock deploy completion service for tests
func NewMockDeployCompletion(deployRepo repository.DeployRepository, currentVersionRepo repository.ApplicationCurrentVersionRepository) *MockDeployCompletion {
	return &MockDeployCompletion{
		deployRepo:         deployRepo,
		currentVersionRepo: currentVersionRepo,
	}
}

func (m *MockDeployCompletion) MarkDeploySuccess(ctx context.Context, deployID int) error {
	// Load the deploy
	deploy, err := m.deployRepo.GetByIDWithSteps(ctx, deployID)
	if err != nil {
		return fmt.Errorf("failed to load deploy: %w", err)
	}

	// Mark as success
	updatedDeploy, err := deploy.Update().SetStatus("success").Save(ctx)
	if err != nil {
		return fmt.Errorf("failed to mark deploy as success: %w", err)
	}

	// Load application and version
	app, err := updatedDeploy.QueryApplication().Only(ctx)
	if err != nil {
		return err
	}

	version, err := updatedDeploy.QueryVersion().Only(ctx)
	if err != nil {
		return err
	}

	// Update current version
	_, err = m.currentVersionRepo.UpsertCurrentVersion(
		ctx,
		app.ID,
		updatedDeploy.Targets,
		version.ID,
		updatedDeploy.ID,
	)
	return err
}
