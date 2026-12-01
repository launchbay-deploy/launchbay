package repository

import (
	"context"
	"launchbay/ent"
	"launchbay/ent/apikey"
	"time"

	"github.com/google/uuid"
)

// APIKeyRepository defines the interface for API key data access
type APIKeyRepository interface {
	Create(ctx context.Context, orgID int, name, keyHash, keyPrefix string, expiresAt *time.Time, createdByUserID *int) (*ent.APIKey, error)
	GetByPublicID(ctx context.Context, publicID uuid.UUID, orgID int) (*ent.APIKey, error)
	GetByPrefix(ctx context.Context, prefix string) (*ent.APIKey, error)
	ListByOrganizationID(ctx context.Context, orgID int) ([]*ent.APIKey, error)
	UpdateLastUsed(ctx context.Context, keyID int) error
	Deactivate(ctx context.Context, publicID uuid.UUID, orgID int) error
	Delete(ctx context.Context, publicID uuid.UUID, orgID int) error
}

// apiKeyRepository implements APIKeyRepository
type apiKeyRepository struct {
	client *ent.Client
}

// NewAPIKeyRepository creates a new API key repository
func NewAPIKeyRepository(client *ent.Client) APIKeyRepository {
	return &apiKeyRepository{
		client: client,
	}
}

// Create creates a new API key
func (r *apiKeyRepository) Create(ctx context.Context, orgID int, name, keyHash, keyPrefix string, expiresAt *time.Time, createdByUserID *int) (*ent.APIKey, error) {
	builder := r.client.APIKey.Create().
		SetOrganizationID(orgID).
		SetName(name).
		SetKeyHash(keyHash).
		SetKeyPrefix(keyPrefix)

	if expiresAt != nil {
		builder.SetExpiresAt(*expiresAt)
	}

	if createdByUserID != nil {
		builder.SetCreatedByUserID(*createdByUserID)
	}

	return builder.Save(ctx)
}

// GetByPublicID retrieves an API key by its public ID within an organization
func (r *apiKeyRepository) GetByPublicID(ctx context.Context, publicID uuid.UUID, orgID int) (*ent.APIKey, error) {
	return r.client.APIKey.Query().
		Where(
			apikey.PublicID(publicID),
			apikey.OrganizationID(orgID),
		).
		Only(ctx)
}

// GetByPrefix retrieves an active API key by its prefix
// Returns the key with organization loaded for validation
func (r *apiKeyRepository) GetByPrefix(ctx context.Context, prefix string) (*ent.APIKey, error) {
	return r.client.APIKey.Query().
		Where(
			apikey.KeyPrefix(prefix),
			apikey.IsActive(true),
		).
		WithOrganization().
		Only(ctx)
}

// ListByOrganizationID retrieves all API keys for an organization
func (r *apiKeyRepository) ListByOrganizationID(ctx context.Context, orgID int) ([]*ent.APIKey, error) {
	return r.client.APIKey.Query().
		Where(apikey.OrganizationID(orgID)).
		WithCreatedBy().
		Order(ent.Desc(apikey.FieldCreatedAt)).
		All(ctx)
}

// UpdateLastUsed updates the last_used_at timestamp for an API key
func (r *apiKeyRepository) UpdateLastUsed(ctx context.Context, keyID int) error {
	return r.client.APIKey.UpdateOneID(keyID).
		SetLastUsedAt(time.Now()).
		Exec(ctx)
}

// Deactivate marks an API key as inactive
func (r *apiKeyRepository) Deactivate(ctx context.Context, publicID uuid.UUID, orgID int) error {
	_, err := r.client.APIKey.Update().
		Where(
			apikey.PublicID(publicID),
			apikey.OrganizationID(orgID),
		).
		SetIsActive(false).
		Save(ctx)
	return err
}

// Delete deletes an API key
func (r *apiKeyRepository) Delete(ctx context.Context, publicID uuid.UUID, orgID int) error {
	_, err := r.client.APIKey.Delete().
		Where(
			apikey.PublicID(publicID),
			apikey.OrganizationID(orgID),
		).
		Exec(ctx)
	return err
}
