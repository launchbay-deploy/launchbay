package repository

import (
	"context"
	"launchbay/ent"
	"launchbay/ent/applicationgroup"

	"github.com/google/uuid"
)

// ApplicationGroupRepository defines the interface for application group data access
type ApplicationGroupRepository interface {
	GetAllByOrganizationID(ctx context.Context, organizationID int) ([]*ent.ApplicationGroup, error)
	GetByPublicID(ctx context.Context, publicID uuid.UUID, organizationID int) (*ent.ApplicationGroup, error)
	Create(ctx context.Context, name string, organizationID int) (*ent.ApplicationGroup, error)
	Update(ctx context.Context, publicID uuid.UUID, name *string, organizationID int) (*ent.ApplicationGroup, error)
	Delete(ctx context.Context, publicID uuid.UUID, organizationID int) error
}

// applicationGroupRepository implements ApplicationGroupRepository
type applicationGroupRepository struct {
	client *ent.Client
}

// NewApplicationGroupRepository creates a new application group repository
func NewApplicationGroupRepository(client *ent.Client) ApplicationGroupRepository {
	return &applicationGroupRepository{
		client: client,
	}
}

// GetAllByOrganizationID retrieves all application groups for a specific organization
func (r *applicationGroupRepository) GetAllByOrganizationID(ctx context.Context, organizationID int) ([]*ent.ApplicationGroup, error) {
	return r.client.ApplicationGroup.Query().
		Where(applicationgroup.OrganizationID(organizationID)).
		All(ctx)
}

// GetByPublicID retrieves an application group by its public ID within an organization
func (r *applicationGroupRepository) GetByPublicID(ctx context.Context, publicID uuid.UUID, organizationID int) (*ent.ApplicationGroup, error) {
	return r.client.ApplicationGroup.Query().
		Where(
			applicationgroup.PublicID(publicID),
			applicationgroup.OrganizationID(organizationID),
		).
		Only(ctx)
}

// Create creates a new application group
func (r *applicationGroupRepository) Create(ctx context.Context, name string, organizationID int) (*ent.ApplicationGroup, error) {
	return r.client.ApplicationGroup.Create().
		SetName(name).
		SetOrganizationID(organizationID).
		Save(ctx)
}

// Update updates an application group within an organization
func (r *applicationGroupRepository) Update(ctx context.Context, publicID uuid.UUID, name *string, organizationID int) (*ent.ApplicationGroup, error) {
	ag, err := r.GetByPublicID(ctx, publicID, organizationID)
	if err != nil {
		return nil, err
	}

	update := ag.Update()

	if name != nil {
		update = update.SetName(*name)
	}

	return update.Save(ctx)
}

// Delete deletes an application group within an organization
func (r *applicationGroupRepository) Delete(ctx context.Context, publicID uuid.UUID, organizationID int) error {
	ag, err := r.GetByPublicID(ctx, publicID, organizationID)
	if err != nil {
		return err
	}

	return r.client.ApplicationGroup.DeleteOne(ag).Exec(ctx)
}
