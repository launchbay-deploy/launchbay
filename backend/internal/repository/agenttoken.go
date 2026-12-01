package repository

import (
	"context"
	"launchbay/ent"
	"launchbay/ent/agenttoken"
	"time"

	"github.com/google/uuid"
)

// AgentTokenRepository defines the interface for agent token data access
type AgentTokenRepository interface {
	// Create creates a new agent token with a 5-second TTL
	Create(ctx context.Context, orgID int) (*ent.AgentToken, error)
	// GetValidToken retrieves a token if it exists, is not expired, and has not been used
	GetValidToken(ctx context.Context, token uuid.UUID, orgID int) (*ent.AgentToken, error)
	// Delete removes a specific token by ID
	Delete(ctx context.Context, tokenID int) error
	// DeleteExpired removes all expired tokens (cleanup)
	DeleteExpired(ctx context.Context) (int, error)
}

// agentTokenRepository implements AgentTokenRepository
type agentTokenRepository struct {
	client *ent.Client
}

// NewAgentTokenRepository creates a new agent token repository
func NewAgentTokenRepository(client *ent.Client) AgentTokenRepository {
	return &agentTokenRepository{
		client: client,
	}
}

// Create creates a new agent token with a 5-second TTL
func (r *agentTokenRepository) Create(ctx context.Context, orgID int) (*ent.AgentToken, error) {
	expiresAt := time.Now().Add(5 * time.Second)

	return r.client.AgentToken.Create().
		SetOrganizationID(orgID).
		SetExpiresAt(expiresAt).
		Save(ctx)
}

// GetValidToken retrieves a token if it exists, is not expired, and has not been used
func (r *agentTokenRepository) GetValidToken(ctx context.Context, token uuid.UUID, orgID int) (*ent.AgentToken, error) {
	return r.client.AgentToken.Query().
		Where(
			agenttoken.Token(token),
			agenttoken.OrganizationID(orgID),
			agenttoken.Used(false),
			agenttoken.ExpiresAtGT(time.Now()),
		).
		WithOrganization().
		Only(ctx)
}

// Delete removes a specific token by ID
func (r *agentTokenRepository) Delete(ctx context.Context, tokenID int) error {
	return r.client.AgentToken.DeleteOneID(tokenID).Exec(ctx)
}

// DeleteExpired removes all expired tokens (cleanup)
func (r *agentTokenRepository) DeleteExpired(ctx context.Context) (int, error) {
	return r.client.AgentToken.Delete().
		Where(agenttoken.ExpiresAtLT(time.Now())).
		Exec(ctx)
}
