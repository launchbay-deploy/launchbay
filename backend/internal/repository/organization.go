package repository

import (
	"context"
	"launchbay/ent"
	"launchbay/ent/organization"

	"github.com/google/uuid"
)

// OrganizationRepository defines the interface for organization data access
type OrganizationRepository interface {
	GetAll(ctx context.Context) ([]*ent.Organization, error)
	GetByPublicID(ctx context.Context, publicID uuid.UUID) (*ent.Organization, error)
	Create(ctx context.Context, name, displayName string) (*ent.Organization, error)
	Update(ctx context.Context, publicID uuid.UUID, displayName string) (*ent.Organization, error)
	Delete(ctx context.Context, publicID uuid.UUID) error
}

// organizationRepository implements OrganizationRepository
type organizationRepository struct {
	client *ent.Client
}

// NewOrganizationRepository creates a new organization repository
func NewOrganizationRepository(client *ent.Client) OrganizationRepository {
	return &organizationRepository{
		client: client,
	}
}

// GetAll retrieves all organizations
func (r *organizationRepository) GetAll(ctx context.Context) ([]*ent.Organization, error) {
	return r.client.Organization.
		Query().
		All(ctx)
}

// GetByPublicID retrieves an organization by its public ID
func (r *organizationRepository) GetByPublicID(ctx context.Context, publicID uuid.UUID) (*ent.Organization, error) {
	return r.client.Organization.
		Query().
		Where(organization.PublicIDEQ(publicID)).
		Only(ctx)
}

// Create creates a new organization
func (r *organizationRepository) Create(ctx context.Context, name, displayName string) (*ent.Organization, error) {
	return r.client.Organization.
		Create().
		SetName(name).
		SetDisplayName(displayName).
		Save(ctx)
}

// Update updates an organization
func (r *organizationRepository) Update(ctx context.Context, publicID uuid.UUID, displayName string) (*ent.Organization, error) {
	org, err := r.GetByPublicID(ctx, publicID)
	if err != nil {
		return nil, err
	}

	// name is immutable - it is the organization's slug and appears in URLs.
	return org.Update().
		SetDisplayName(displayName).
		Save(ctx)
}

// Delete deletes an organization
func (r *organizationRepository) Delete(ctx context.Context, publicID uuid.UUID) error {
	org, err := r.GetByPublicID(ctx, publicID)
	if err != nil {
		return err
	}

	return r.client.Organization.DeleteOne(org).Exec(ctx)
}
