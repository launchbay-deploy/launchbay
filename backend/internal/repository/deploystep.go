package repository

import (
	"context"
	"launchbay/ent"
	"launchbay/ent/deploy"
	"launchbay/ent/deploystep"
	"strings"
	"time"

	"github.com/google/uuid"
)

// DeployStepRepository defines the interface for deploy step data access
type DeployStepRepository interface {
	Create(ctx context.Context, deployID int, hookName string, stepIndex int, stepName string, stepType string, stepConfig map[string]interface{}) (*ent.DeployStep, error)
	GetByID(ctx context.Context, id int) (*ent.DeployStep, error)
	GetByPublicID(ctx context.Context, publicID uuid.UUID) (*ent.DeployStep, error)
	GetAllByDeployID(ctx context.Context, deployID int) ([]*ent.DeployStep, error)
	GetAllByDeployPublicID(ctx context.Context, deployPublicID uuid.UUID) ([]*ent.DeployStep, error)
	GetByDeployAndHook(ctx context.Context, deployID int, hookName string) ([]*ent.DeployStep, error)
	UpdateStatus(ctx context.Context, publicID uuid.UUID, status deploystep.Status) (*ent.DeployStep, error)
	UpdateOutput(ctx context.Context, publicID uuid.UUID, output string) (*ent.DeployStep, error)
	UpdateError(ctx context.Context, publicID uuid.UUID, errorMessage string) (*ent.DeployStep, error)
	MarkStarted(ctx context.Context, publicID uuid.UUID) (*ent.DeployStep, error)
	MarkCompleted(ctx context.Context, publicID uuid.UUID, status deploystep.Status, output []string, errorMessage *string) (*ent.DeployStep, error)
	MarkRemainingAsSkipped(ctx context.Context, deployID int) (int, error)
}

// deployStepRepository implements DeployStepRepository
type deployStepRepository struct {
	client *ent.Client
}

// NewDeployStepRepository creates a new deploy step repository
func NewDeployStepRepository(client *ent.Client) DeployStepRepository {
	return &deployStepRepository{
		client: client,
	}
}

// Create creates a new deploy step
func (r *deployStepRepository) Create(ctx context.Context, deployID int, hookName string, stepIndex int, stepName string, stepType string, stepConfig map[string]interface{}) (*ent.DeployStep, error) {
	create := r.client.DeployStep.Create().
		SetDeployID(deployID).
		SetHookName(hookName).
		SetStepIndex(stepIndex).
		SetStepType(stepType).
		SetStepConfig(stepConfig).
		SetStatus(deploystep.StatusPending)

	// Set step name if provided
	if stepName != "" {
		create = create.SetStepName(stepName)
	}

	return create.Save(ctx)
}

// GetByID retrieves a deploy step by its internal ID
func (r *deployStepRepository) GetByID(ctx context.Context, id int) (*ent.DeployStep, error) {
	return r.client.DeployStep.Query().
		Where(deploystep.ID(id)).
		WithDeploy().
		Only(ctx)
}

// GetByPublicID retrieves a deploy step by its public ID
func (r *deployStepRepository) GetByPublicID(ctx context.Context, publicID uuid.UUID) (*ent.DeployStep, error) {
	return r.client.DeployStep.Query().
		Where(deploystep.PublicID(publicID)).
		WithDeploy().
		Only(ctx)
}

// GetAllByDeployID retrieves all deploy steps for a specific deploy
func (r *deployStepRepository) GetAllByDeployID(ctx context.Context, deployID int) ([]*ent.DeployStep, error) {
	return r.client.DeployStep.Query().
		Where(deploystep.HasDeployWith(deploy.ID(deployID))).
		Order(ent.Asc(deploystep.FieldHookName), ent.Asc(deploystep.FieldStepIndex)).
		All(ctx)
}

// GetAllByDeployPublicID retrieves all deploy steps for a specific deploy by public ID
func (r *deployStepRepository) GetAllByDeployPublicID(ctx context.Context, deployPublicID uuid.UUID) ([]*ent.DeployStep, error) {
	return r.client.DeployStep.Query().
		Where(deploystep.HasDeployWith(deploy.PublicID(deployPublicID))).
		Order(ent.Asc(deploystep.FieldHookName), ent.Asc(deploystep.FieldStepIndex)).
		All(ctx)
}

// GetByDeployAndHook retrieves all steps for a specific deploy and hook
func (r *deployStepRepository) GetByDeployAndHook(ctx context.Context, deployID int, hookName string) ([]*ent.DeployStep, error) {
	return r.client.DeployStep.Query().
		Where(
			deploystep.HasDeployWith(deploy.ID(deployID)),
			deploystep.HookName(hookName),
		).
		Order(ent.Asc(deploystep.FieldStepIndex)).
		All(ctx)
}

// UpdateStatus updates the status of a deploy step
func (r *deployStepRepository) UpdateStatus(ctx context.Context, publicID uuid.UUID, status deploystep.Status) (*ent.DeployStep, error) {
	step, err := r.GetByPublicID(ctx, publicID)
	if err != nil {
		return nil, err
	}

	return step.Update().
		SetStatus(status).
		Save(ctx)
}

// UpdateOutput updates the output of a deploy step
func (r *deployStepRepository) UpdateOutput(ctx context.Context, publicID uuid.UUID, output string) (*ent.DeployStep, error) {
	step, err := r.GetByPublicID(ctx, publicID)
	if err != nil {
		return nil, err
	}

	return step.Update().
		SetOutput(output).
		Save(ctx)
}

// UpdateError updates the error message of a deploy step
func (r *deployStepRepository) UpdateError(ctx context.Context, publicID uuid.UUID, errorMessage string) (*ent.DeployStep, error) {
	step, err := r.GetByPublicID(ctx, publicID)
	if err != nil {
		return nil, err
	}

	return step.Update().
		SetErrorMessage(errorMessage).
		Save(ctx)
}

// MarkStarted marks a deploy step as started
func (r *deployStepRepository) MarkStarted(ctx context.Context, publicID uuid.UUID) (*ent.DeployStep, error) {
	step, err := r.GetByPublicID(ctx, publicID)
	if err != nil {
		return nil, err
	}

	now := time.Now()
	return step.Update().
		SetStatus(deploystep.StatusRunning).
		SetStartedAt(now).
		Save(ctx)
}

// MarkCompleted marks a deploy step as completed with final status
func (r *deployStepRepository) MarkCompleted(ctx context.Context, publicID uuid.UUID, status deploystep.Status, output []string, errorMessage *string) (*ent.DeployStep, error) {
	step, err := r.GetByPublicID(ctx, publicID)
	if err != nil {
		return nil, err
	}

	joinedOutput := strings.Join(output, "\n")

	now := time.Now()
	update := step.Update().
		SetStatus(status).
		SetOutput(joinedOutput).
		SetCompletedAt(now)

	if errorMessage != nil {
		update = update.SetErrorMessage(*errorMessage)
	}

	return update.Save(ctx)
}

// MarkRemainingAsSkipped marks all pending steps for a deploy as skipped
// Returns the number of steps that were marked as skipped
func (r *deployStepRepository) MarkRemainingAsSkipped(ctx context.Context, deployID int) (int, error) {
	now := time.Now()
	return r.client.DeployStep.Update().
		Where(
			deploystep.HasDeployWith(deploy.ID(deployID)),
			deploystep.StatusEQ(deploystep.StatusPending),
		).
		SetStatus(deploystep.StatusSkipped).
		SetCompletedAt(now).
		Save(ctx)
}
