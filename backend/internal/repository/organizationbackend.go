package repository

import (
	"context"

	"launchbay/ent"
	"launchbay/ent/organizationbackend"
	"launchbay/internal/secrets"

	"github.com/google/uuid"
)

// OrganizationBackendRepository is the secret backends an organization declared
// for itself.
type OrganizationBackendRepository interface {
	ListByOrganizationID(ctx context.Context, organizationID int) ([]*ent.OrganizationBackend, error)
	GetByPublicID(ctx context.Context, publicID uuid.UUID, organizationID int) (*ent.OrganizationBackend, error)
	Create(ctx context.Context, organizationID int, name, backendType, description, createdBy string) (*ent.OrganizationBackend, error)
	Delete(ctx context.Context, id int) error
}

// DeclaredInstances projects stored rows onto what the secrets registry merges:
// a name and a type each, because an organization's own backend has nothing
// else to it. Everything that builds an organization's view of the backends
// goes through here, in both the API and the worker.
func DeclaredInstances(rows []*ent.OrganizationBackend) []secrets.OrganizationInstance {
	declared := make([]secrets.OrganizationInstance, len(rows))
	for i, row := range rows {
		declared[i] = secrets.OrganizationInstance{Name: row.Name, Type: row.Type}
	}
	return declared
}

type organizationBackendRepository struct {
	client *ent.Client
}

// NewOrganizationBackendRepository creates a new repository.
func NewOrganizationBackendRepository(client *ent.Client) OrganizationBackendRepository {
	return &organizationBackendRepository{client: client}
}

func (r *organizationBackendRepository) ListByOrganizationID(ctx context.Context, organizationID int) ([]*ent.OrganizationBackend, error) {
	return r.client.OrganizationBackend.Query().
		Where(organizationbackend.OrganizationID(organizationID)).
		Order(ent.Asc(organizationbackend.FieldName)).
		All(ctx)
}

// GetByPublicID scopes the read to one organization, so an id from elsewhere
// reads as missing rather than as someone else's backend.
func (r *organizationBackendRepository) GetByPublicID(ctx context.Context, publicID uuid.UUID, organizationID int) (*ent.OrganizationBackend, error) {
	return r.client.OrganizationBackend.Query().
		Where(
			organizationbackend.PublicID(publicID),
			organizationbackend.OrganizationID(organizationID),
		).
		Only(ctx)
}

func (r *organizationBackendRepository) Create(ctx context.Context, organizationID int, name, backendType, description, createdBy string) (*ent.OrganizationBackend, error) {
	return r.client.OrganizationBackend.Create().
		SetOrganizationID(organizationID).
		SetName(name).
		SetType(backendType).
		SetDescription(description).
		SetCreatedBy(createdBy).
		Save(ctx)
}

func (r *organizationBackendRepository) Delete(ctx context.Context, id int) error {
	return r.client.OrganizationBackend.DeleteOneID(id).Exec(ctx)
}
