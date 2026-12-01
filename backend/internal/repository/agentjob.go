package repository

import (
	"context"
	"launchbay/ent"
	"launchbay/ent/agent"
	"launchbay/ent/agentjob"
	"launchbay/internal/secretref"
	"strings"
	"time"

	"github.com/google/uuid"
)

// AgentJobRepository defines the interface for agent job data access
type AgentJobRepository interface {
	Create(ctx context.Context, agentID, deployID, organizationID int) (*ent.AgentJob, error)
	CreateForExternalStep(ctx context.Context, agentID, deployID, deployStepID, organizationID int, jobType string, jobConfig map[string]interface{}, secretTokens map[string]secretref.TokenRef) (*ent.AgentJob, error)
	GetByPublicID(ctx context.Context, publicID uuid.UUID, organizationID int) (*ent.AgentJob, error)
	GetByDeployID(ctx context.Context, deployID, organizationID int) (*ent.AgentJob, error)
	GetByDeployStepID(ctx context.Context, deployStepID int) (*ent.AgentJob, error)
	GetAllByAgentID(ctx context.Context, agentID, organizationID int) ([]*ent.AgentJob, error)
	GetAllByAgentPublicIDWithEdges(ctx context.Context, agentPublicID uuid.UUID, organizationID int) ([]*ent.AgentJob, error)
	GetAllByOrganizationID(ctx context.Context, organizationID int) ([]*ent.AgentJob, error)
	GetRunningByDeployID(ctx context.Context, deployID int) ([]*ent.AgentJob, error)
	UpdateStatus(ctx context.Context, publicID uuid.UUID, status string, organizationID int) (*ent.AgentJob, error)
	UpdateStarted(ctx context.Context, publicID uuid.UUID, organizationID int) (*ent.AgentJob, error)
	UpdateCompleted(ctx context.Context, publicID uuid.UUID, organizationID int) (*ent.AgentJob, error)
	UpdateResult(ctx context.Context, publicID uuid.UUID, status string, output []string, errorMsg string, organizationID int) (*ent.AgentJob, error)
	MarkAsCancelled(ctx context.Context, jobID int) (*ent.AgentJob, error)
}

// agentJobRepository implements AgentJobRepository
type agentJobRepository struct {
	client *ent.Client
}

// NewAgentJobRepository creates a new agent job repository
func NewAgentJobRepository(client *ent.Client) AgentJobRepository {
	return &agentJobRepository{
		client: client,
	}
}

// Create creates a new agent job
func (r *agentJobRepository) Create(ctx context.Context, agentID, deployID, organizationID int) (*ent.AgentJob, error) {
	return r.client.AgentJob.Create().
		SetAgentID(agentID).
		SetDeployID(deployID).
		SetOrganizationID(organizationID).
		SetStatus("pending").
		Save(ctx)
}

// GetByPublicID retrieves an agent job by its public ID within an organization
func (r *agentJobRepository) GetByPublicID(ctx context.Context, publicID uuid.UUID, organizationID int) (*ent.AgentJob, error) {
	return r.client.AgentJob.Query().
		Where(
			agentjob.PublicID(publicID),
			agentjob.OrganizationID(organizationID),
		).
		Only(ctx)
}

// GetByDeployID retrieves an agent job by deploy ID within an organization
func (r *agentJobRepository) GetByDeployID(ctx context.Context, deployID, organizationID int) (*ent.AgentJob, error) {
	return r.client.AgentJob.Query().
		Where(
			agentjob.DeployID(deployID),
			agentjob.OrganizationID(organizationID),
		).
		Only(ctx)
}

// GetByDeployStepID retrieves the most recent agent job for a deploy step
func (r *agentJobRepository) GetByDeployStepID(ctx context.Context, deployStepID int) (*ent.AgentJob, error) {
	return r.client.AgentJob.Query().
		Where(agentjob.DeployStepID(deployStepID)).
		WithAgent(). // Load agent edge for liveness checking
		Order(ent.Desc(agentjob.FieldID)).
		First(ctx)
}

// GetAllByAgentID retrieves all agent jobs for a specific agent
func (r *agentJobRepository) GetAllByAgentID(ctx context.Context, agentID, organizationID int) ([]*ent.AgentJob, error) {
	return r.client.AgentJob.Query().
		Where(
			agentjob.AgentID(agentID),
			agentjob.OrganizationID(organizationID),
		).
		All(ctx)
}

// GetAllByAgentPublicIDWithEdges retrieves all agent jobs for a specific agent by public ID with deploy and deploy_step edges loaded
func (r *agentJobRepository) GetAllByAgentPublicIDWithEdges(ctx context.Context, agentPublicID uuid.UUID, organizationID int) ([]*ent.AgentJob, error) {
	return r.client.AgentJob.Query().
		Where(
			agentjob.HasAgentWith(
				agent.PublicID(agentPublicID),
			),
			agentjob.OrganizationID(organizationID),
		).
		WithDeploy().
		WithDeployStep().
		Order(ent.Desc(agentjob.FieldAssignedAt)).
		All(ctx)
}

// GetAllByOrganizationID retrieves all agent jobs for a specific organization
func (r *agentJobRepository) GetAllByOrganizationID(ctx context.Context, organizationID int) ([]*ent.AgentJob, error) {
	return r.client.AgentJob.Query().
		Where(agentjob.OrganizationID(organizationID)).
		All(ctx)
}

// UpdateStatus updates an agent job's status
func (r *agentJobRepository) UpdateStatus(ctx context.Context, publicID uuid.UUID, status string, organizationID int) (*ent.AgentJob, error) {
	job, err := r.GetByPublicID(ctx, publicID, organizationID)
	if err != nil {
		return nil, err
	}

	return job.Update().
		SetStatus(status).
		Save(ctx)
}

// UpdateStarted marks an agent job as started
func (r *agentJobRepository) UpdateStarted(ctx context.Context, publicID uuid.UUID, organizationID int) (*ent.AgentJob, error) {
	job, err := r.GetByPublicID(ctx, publicID, organizationID)
	if err != nil {
		return nil, err
	}

	return job.Update().
		SetStatus("running").
		SetStartedAt(time.Now()).
		Save(ctx)
}

// UpdateCompleted marks an agent job as completed
func (r *agentJobRepository) UpdateCompleted(ctx context.Context, publicID uuid.UUID, organizationID int) (*ent.AgentJob, error) {
	job, err := r.GetByPublicID(ctx, publicID, organizationID)
	if err != nil {
		return nil, err
	}

	return job.Update().
		SetStatus("completed").
		SetCompletedAt(time.Now()).
		Save(ctx)
}

// JobTokenLifetime bounds how long after dispatch an agent may still fetch a
// job's secret values. Agents fetch on receipt, so this only needs to cover a
// slow pickup; the job's own status closes the window earlier when it ends.
const JobTokenLifetime = 15 * time.Minute

// CreateForExternalStep creates a new agent job for external step execution
func (r *agentJobRepository) CreateForExternalStep(ctx context.Context, agentID, deployID, deployStepID, organizationID int, jobType string, jobConfig map[string]interface{}, secretTokens map[string]secretref.TokenRef) (*ent.AgentJob, error) {
	create := r.client.AgentJob.Create().
		SetAgentID(agentID).
		SetDeployID(deployID).
		SetDeployStepID(deployStepID).
		SetOrganizationID(organizationID).
		SetStatus("pending").
		SetJobType(jobType).
		SetJobConfig(jobConfig).
		SetSecretTokens(secretTokens)

	// A job token exists only for a job that has something to fetch with it.
	if len(secretTokens) > 0 {
		create = create.
			SetJobToken(uuid.New()).
			SetJobTokenExpiresAt(time.Now().Add(JobTokenLifetime))
	}
	return create.Save(ctx)
}

// UpdateResult updates an agent job with execution results
func (r *agentJobRepository) UpdateResult(ctx context.Context, publicID uuid.UUID, status string, output []string, errorMsg string, organizationID int) (*ent.AgentJob, error) {
	job, err := r.GetByPublicID(ctx, publicID, organizationID)
	if err != nil {
		return nil, err
	}

	// A finished job needs no credential. Clearing it here is belt and braces
	// over the status check the pull endpoint makes.
	update := job.Update().
		SetStatus(status).
		SetCompletedAt(time.Now()).
		ClearJobToken().
		ClearJobTokenExpiresAt()

	if len(output) > 0 {
		update = update.SetResultOutput(strings.Join(output, "\n"))
	}

	if errorMsg != "" {
		update = update.SetResultError(errorMsg)
	}

	return update.Save(ctx)
}

// GetRunningByDeployID retrieves all running or pending agent jobs for a specific deploy
func (r *agentJobRepository) GetRunningByDeployID(ctx context.Context, deployID int) ([]*ent.AgentJob, error) {
	return r.client.AgentJob.Query().
		Where(
			agentjob.DeployID(deployID),
			agentjob.StatusIn("pending", "running"),
		).
		WithAgent(). // Load agent edge for NATS targeting
		All(ctx)
}

// MarkAsCancelled marks an agent job as cancelled
func (r *agentJobRepository) MarkAsCancelled(ctx context.Context, jobID int) (*ent.AgentJob, error) {
	return r.client.AgentJob.UpdateOneID(jobID).
		SetStatus("cancelled").
		SetCompletedAt(time.Now()).
		Save(ctx)
}
