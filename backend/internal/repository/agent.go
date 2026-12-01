package repository

import (
	"context"
	"launchbay/ent"
	"launchbay/ent/agent"
	"time"

	"github.com/google/uuid"
)

// AgentRepository defines the interface for agent data access
type AgentRepository interface {
	GetAllByOrganizationID(ctx context.Context, organizationID int) ([]*ent.Agent, error)
	GetAllByOrganizationIDWithJobs(ctx context.Context, organizationID int, activeOnly bool) ([]*ent.Agent, error)
	GetAllActiveByOrganizationID(ctx context.Context, organizationID int) ([]*ent.Agent, error)
	GetByPublicID(ctx context.Context, publicID uuid.UUID, organizationID int) (*ent.Agent, error)
	GetByNameAndOrganizationID(ctx context.Context, name string, organizationID int) (*ent.Agent, error)
	Create(ctx context.Context, name string, organizationID int, targets map[string][]string, capabilities []string) (*ent.Agent, error)
	UpdateActiveStatus(ctx context.Context, publicID uuid.UUID, isActive bool, organizationID int) (*ent.Agent, error)
	UpdateActiveStatusAndInstance(ctx context.Context, publicID uuid.UUID, isActive bool, instanceID *int, organizationID int) (*ent.Agent, error)
	UpdateLastSeenAndTargets(ctx context.Context, publicID uuid.UUID, organizationID int, targets map[string][]string) (*ent.Agent, error)
	UpdateLastSeenTargetsAndCapabilities(ctx context.Context, publicID uuid.UUID, organizationID int, targets map[string][]string, capabilities []string) (*ent.Agent, error)
	DeactivateStaleAgents(ctx context.Context, cutoffTime time.Time) (int, error)
	Delete(ctx context.Context, publicID uuid.UUID, organizationID int) error
}

// agentRepository implements AgentRepository
type agentRepository struct {
	client *ent.Client
}

// NewAgentRepository creates a new agent repository
func NewAgentRepository(client *ent.Client) AgentRepository {
	return &agentRepository{
		client: client,
	}
}

// GetAllByOrganizationID retrieves all agents for a specific organization
func (r *agentRepository) GetAllByOrganizationID(ctx context.Context, organizationID int) ([]*ent.Agent, error) {
	return r.client.Agent.Query().
		Where(agent.OrganizationID(organizationID)).
		All(ctx)
}

// GetAllByOrganizationIDWithJobs retrieves all agents for a specific organization with their jobs eager-loaded
// If activeOnly is true, only returns agents with is_active = true
func (r *agentRepository) GetAllByOrganizationIDWithJobs(ctx context.Context, organizationID int, activeOnly bool) ([]*ent.Agent, error) {
	query := r.client.Agent.Query().
		Where(agent.OrganizationID(organizationID))

	// Add active filter if requested
	if activeOnly {
		query = query.Where(agent.IsActive(true))
	}

	return query.
		WithJobs(func(q *ent.AgentJobQuery) {
			q.WithDeploy().WithDeployStep()
		}).
		All(ctx)
}

// GetAllByOrganizationID retrieves all agents for a specific organization
func (r *agentRepository) GetAllActiveByOrganizationID(ctx context.Context, organizationID int) ([]*ent.Agent, error) {
	return r.client.Agent.Query().
		Where(agent.OrganizationID(organizationID)).
		Where(agent.IsActive(true)).
		All(ctx)
}

// GetByPublicID retrieves an agent by its public ID within an organization
func (r *agentRepository) GetByPublicID(ctx context.Context, publicID uuid.UUID, organizationID int) (*ent.Agent, error) {
	return r.client.Agent.Query().
		Where(
			agent.PublicID(publicID),
			agent.OrganizationID(organizationID),
		).
		Only(ctx)
}

// GetByNameAndOrganizationID retrieves an agent by name within an organization
func (r *agentRepository) GetByNameAndOrganizationID(ctx context.Context, name string, organizationID int) (*ent.Agent, error) {
	return r.client.Agent.Query().
		Where(
			agent.Name(name),
			agent.OrganizationID(organizationID),
		).
		Only(ctx)
}

// Create creates a new agent
func (r *agentRepository) Create(ctx context.Context, name string, organizationID int, targets map[string][]string, capabilities []string) (*ent.Agent, error) {
	now := time.Now()
	builder := r.client.Agent.Create().
		SetName(name).
		SetOrganizationID(organizationID).
		SetFirstSeen(now).
		SetLastSeen(now)

	if targets != nil && len(targets) > 0 {
		builder = builder.SetTargets(targets)
	}

	if capabilities != nil && len(capabilities) > 0 {
		builder = builder.SetCapabilities(capabilities)
	}

	return builder.Save(ctx)
}

// UpdateActiveStatus updates an agent's active status
func (r *agentRepository) UpdateActiveStatus(ctx context.Context, publicID uuid.UUID, isActive bool, organizationID int) (*ent.Agent, error) {
	agent, err := r.GetByPublicID(ctx, publicID, organizationID)
	if err != nil {
		return nil, err
	}

	return agent.Update().
		SetIsActive(isActive).
		Save(ctx)
}

// UpdateActiveStatusAndInstance updates an agent's active status and instance association
func (r *agentRepository) UpdateActiveStatusAndInstance(ctx context.Context, publicID uuid.UUID, isActive bool, instanceID *int, organizationID int) (*ent.Agent, error) {
	agent, err := r.GetByPublicID(ctx, publicID, organizationID)
	if err != nil {
		return nil, err
	}

	builder := agent.Update().
		SetIsActive(isActive)

	if instanceID != nil {
		builder = builder.SetInstanceID(*instanceID)
	} else {
		builder = builder.ClearInstance()
	}

	return builder.Save(ctx)
}

// UpdateLastSeenAndTargets updates an agent's last_seen timestamp and targets
func (r *agentRepository) UpdateLastSeenAndTargets(ctx context.Context, publicID uuid.UUID, organizationID int, targets map[string][]string) (*ent.Agent, error) {
	agent, err := r.GetByPublicID(ctx, publicID, organizationID)
	if err != nil {
		return nil, err
	}

	builder := agent.Update().
		SetLastSeen(time.Now())

	if targets != nil && len(targets) > 0 {
		builder = builder.SetTargets(targets)
	}

	return builder.Save(ctx)
}

// UpdateLastSeenTargetsAndCapabilities updates an agent's last_seen timestamp, targets, and capabilities
func (r *agentRepository) UpdateLastSeenTargetsAndCapabilities(ctx context.Context, publicID uuid.UUID, organizationID int, targets map[string][]string, capabilities []string) (*ent.Agent, error) {
	agent, err := r.GetByPublicID(ctx, publicID, organizationID)
	if err != nil {
		return nil, err
	}

	builder := agent.Update().
		SetLastSeen(time.Now())

	if targets != nil && len(targets) > 0 {
		builder = builder.SetTargets(targets)
	}

	if capabilities != nil && len(capabilities) > 0 {
		builder = builder.SetCapabilities(capabilities)
	}

	return builder.Save(ctx)
}

// DeactivateStaleAgents marks agents as inactive if they are active but haven't been seen since cutoffTime
// Returns the number of agents deactivated
func (r *agentRepository) DeactivateStaleAgents(ctx context.Context, cutoffTime time.Time) (int, error) {
	count, err := r.client.Agent.Update().
		Where(
			agent.IsActive(true),
			agent.LastSeenLT(cutoffTime),
		).
		SetIsActive(false).
		ClearInstance().
		Save(ctx)

	if err != nil {
		return 0, err
	}

	return count, nil
}

// Delete deletes an agent within an organization
func (r *agentRepository) Delete(ctx context.Context, publicID uuid.UUID, organizationID int) error {
	agent, err := r.GetByPublicID(ctx, publicID, organizationID)
	if err != nil {
		return err
	}

	return r.client.Agent.DeleteOne(agent).Exec(ctx)
}
