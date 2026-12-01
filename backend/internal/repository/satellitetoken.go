package repository

import (
	"context"
	"launchbay/ent"
	"launchbay/ent/satellitetoken"
	"time"

	"github.com/google/uuid"
)

// SatelliteTokenRepository defines the interface for satellite token data access
type SatelliteTokenRepository interface {
	// Create creates a new satellite token with a 5-second TTL
	Create(ctx context.Context, orgID int) (*ent.SatelliteToken, error)
	// GetValidToken retrieves a token if it exists, is not expired, and has not been used
	GetValidToken(ctx context.Context, token uuid.UUID, orgID int) (*ent.SatelliteToken, error)
	// Delete removes a specific token by ID
	Delete(ctx context.Context, tokenID int) error
	// DeleteExpired removes all expired tokens (cleanup)
	DeleteExpired(ctx context.Context) (int, error)
}

// satelliteTokenRepository implements SatelliteTokenRepository
type satelliteTokenRepository struct {
	client *ent.Client
}

// NewSatelliteTokenRepository creates a new satellite token repository
func NewSatelliteTokenRepository(client *ent.Client) SatelliteTokenRepository {
	return &satelliteTokenRepository{
		client: client,
	}
}

// Create creates a new satellite token with a 5-second TTL
func (r *satelliteTokenRepository) Create(ctx context.Context, orgID int) (*ent.SatelliteToken, error) {
	expiresAt := time.Now().Add(5 * time.Second)

	return r.client.SatelliteToken.Create().
		SetOrganizationID(orgID).
		SetExpiresAt(expiresAt).
		Save(ctx)
}

// GetValidToken retrieves a token if it exists, is not expired, and has not been used
func (r *satelliteTokenRepository) GetValidToken(ctx context.Context, token uuid.UUID, orgID int) (*ent.SatelliteToken, error) {
	return r.client.SatelliteToken.Query().
		Where(
			satellitetoken.Token(token),
			satellitetoken.OrganizationID(orgID),
			satellitetoken.Used(false),
			satellitetoken.ExpiresAtGT(time.Now()),
		).
		WithOrganization().
		Only(ctx)
}

// Delete removes a specific token by ID
func (r *satelliteTokenRepository) Delete(ctx context.Context, tokenID int) error {
	return r.client.SatelliteToken.DeleteOneID(tokenID).Exec(ctx)
}

// DeleteExpired removes all expired tokens (cleanup)
func (r *satelliteTokenRepository) DeleteExpired(ctx context.Context) (int, error) {
	return r.client.SatelliteToken.Delete().
		Where(satellitetoken.ExpiresAtLT(time.Now())).
		Exec(ctx)
}
