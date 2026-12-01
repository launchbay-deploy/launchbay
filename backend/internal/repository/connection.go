package repository

import (
	"context"
	"launchbay/ent"
	"launchbay/ent/connection"

	"github.com/google/uuid"
)

// ConnectionRepository defines the interface for connection data access
type ConnectionRepository interface {
	GetAllByOrganizationID(ctx context.Context, organizationID int) ([]*ent.Connection, error)
	GetByPublicID(ctx context.Context, publicID uuid.UUID, organizationID int) (*ent.Connection, error)
	GetByNameAndOrganization(ctx context.Context, name string, organizationID int) (*ent.Connection, error)
	Create(ctx context.Context, name, connType, providerID string, config map[string]interface{}, organizationID int) (*ent.Connection, error)
	Update(ctx context.Context, publicID uuid.UUID, name, connType string, config map[string]interface{}, organizationID int) (*ent.Connection, error)
	Delete(ctx context.Context, publicID uuid.UUID, organizationID int) error
	GetByTypeAndOrganizationID(ctx context.Context, connType string, organizationID int) (*ent.Connection, error)
	GetAll(ctx context.Context) ([]*ent.Connection, error)
	UpdateConfig(ctx context.Context, connectionID int, config map[string]interface{}) error
	GetByTypeAndProviderID(ctx context.Context, connType, providerID string) (*ent.Connection, error)
}

// connectionRepository implements ConnectionRepository
type connectionRepository struct {
	client *ent.Client
}

// NewConnectionRepository creates a new connection repository
func NewConnectionRepository(client *ent.Client) ConnectionRepository {
	return &connectionRepository{
		client: client,
	}
}

// GetAllByOrganizationID retrieves all connections for a specific organization
func (r *connectionRepository) GetAllByOrganizationID(ctx context.Context, organizationID int) ([]*ent.Connection, error) {
	return r.client.Connection.Query().
		Where(connection.OrganizationID(organizationID)).
		All(ctx)
}

// GetByPublicID retrieves a connection by its public ID within an organization
func (r *connectionRepository) GetByPublicID(ctx context.Context, publicID uuid.UUID, organizationID int) (*ent.Connection, error) {
	return r.client.Connection.Query().
		Where(
			connection.PublicID(publicID),
			connection.OrganizationID(organizationID),
		).
		Only(ctx)
}

// GetByNameAndOrganization retrieves a connection by its name within an organization
func (r *connectionRepository) GetByNameAndOrganization(ctx context.Context, name string, organizationID int) (*ent.Connection, error) {
	return r.client.Connection.Query().
		Where(
			connection.Name(name),
			connection.OrganizationID(organizationID),
		).
		Only(ctx)
}

// Create creates a new connection
func (r *connectionRepository) Create(ctx context.Context, name, connType, providerID string, config map[string]interface{}, organizationID int) (*ent.Connection, error) {
	return r.client.Connection.Create().
		SetName(name).
		SetType(connection.Type(connType)).
		SetProviderID(providerID).
		SetConfig(config).
		SetOrganizationID(organizationID).
		Save(ctx)
}

// Update updates a connection within an organization
func (r *connectionRepository) Update(ctx context.Context, publicID uuid.UUID, name, connType string, config map[string]interface{}, organizationID int) (*ent.Connection, error) {
	conn, err := r.GetByPublicID(ctx, publicID, organizationID)
	if err != nil {
		return nil, err
	}

	updateBuilder := conn.Update()

	if name != "" {
		updateBuilder = updateBuilder.SetName(name)
	}

	if connType != "" {
		updateBuilder = updateBuilder.SetType(connection.Type(connType))
	}

	if config != nil {
		updateBuilder = updateBuilder.SetConfig(config)
	}

	return updateBuilder.Save(ctx)
}

// Delete deletes a connection within an organization
func (r *connectionRepository) Delete(ctx context.Context, publicID uuid.UUID, organizationID int) error {
	conn, err := r.GetByPublicID(ctx, publicID, organizationID)
	if err != nil {
		return err
	}

	return r.client.Connection.DeleteOne(conn).Exec(ctx)
}

// GetByTypeAndOrganizationID retrieves a connection by type within an organization
func (r *connectionRepository) GetByTypeAndOrganizationID(ctx context.Context, connType string, organizationID int) (*ent.Connection, error) {
	return r.client.Connection.Query().
		Where(
			connection.TypeEQ(connection.Type(connType)),
			connection.OrganizationID(organizationID),
		).
		Only(ctx)
}

// GetAll retrieves all connections
func (r *connectionRepository) GetAll(ctx context.Context) ([]*ent.Connection, error) {
	return r.client.Connection.Query().All(ctx)
}

// UpdateConfig updates only the config field of a connection
func (r *connectionRepository) UpdateConfig(ctx context.Context, connectionID int, config map[string]interface{}) error {
	return r.client.Connection.UpdateOneID(connectionID).
		SetConfig(config).
		Exec(ctx)
}

// GetByTypeAndProviderID retrieves a connection by type and provider ID
func (r *connectionRepository) GetByTypeAndProviderID(ctx context.Context, connType, providerID string) (*ent.Connection, error) {
	return r.client.Connection.Query().
		Where(
			connection.TypeEQ(connection.Type(connType)),
			connection.ProviderIDEQ(providerID),
		).
		Only(ctx)
}
