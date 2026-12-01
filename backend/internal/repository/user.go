package repository

import (
	"context"
	"launchbay/ent"
	"launchbay/ent/user"

	"github.com/google/uuid"
)

// UserRepository defines the interface for user data access
type UserRepository interface {
	GetByID(ctx context.Context, id int) (*ent.User, error)
	GetAllByOrganizationID(ctx context.Context, organizationID int) ([]*ent.User, error)
	GetByPublicID(ctx context.Context, publicID uuid.UUID, organizationID int) (*ent.User, error)
	GetByPublicIDOnly(ctx context.Context, publicID uuid.UUID) (*ent.User, error)
	GetByEmail(ctx context.Context, email string) (*ent.User, error)
	Create(ctx context.Context, name, username string, email *string, organizationID int) (*ent.User, error)
	Update(ctx context.Context, publicID uuid.UUID, organizationID int, update UserUpdate) (*ent.User, error)
	Delete(ctx context.Context, publicID uuid.UUID, organizationID int) error
}

// UserUpdate holds the fields to change on a user. Email is left alone when
// nil, unless ClearEmail is set.
type UserUpdate struct {
	Name       string
	Username   string
	Email      *string
	ClearEmail bool
}

// userRepository implements UserRepository
type userRepository struct {
	client *ent.Client
}

// NewUserRepository creates a new user repository
func NewUserRepository(client *ent.Client) UserRepository {
	return &userRepository{
		client: client,
	}
}

// GetByID retrieves a user by internal ID
func (r *userRepository) GetByID(ctx context.Context, id int) (*ent.User, error) {
	return r.client.User.Get(ctx, id)
}

// GetAllByOrganizationID retrieves all users for a specific organization,
// eager-loading their identities
func (r *userRepository) GetAllByOrganizationID(ctx context.Context, organizationID int) ([]*ent.User, error) {
	return r.client.User.Query().
		Where(user.OrganizationID(organizationID)).
		WithIdentities().
		All(ctx)
}

// GetByPublicID retrieves a user by its public ID within an organization,
// eager-loading their identities
func (r *userRepository) GetByPublicID(ctx context.Context, publicID uuid.UUID, organizationID int) (*ent.User, error) {
	return r.client.User.Query().
		Where(
			user.PublicID(publicID),
			user.OrganizationID(organizationID),
		).
		WithIdentities().
		Only(ctx)
}

// GetByPublicIDOnly retrieves a user by its public ID without organization
// restriction, eager-loading their organization
func (r *userRepository) GetByPublicIDOnly(ctx context.Context, publicID uuid.UUID) (*ent.User, error) {
	return r.client.User.Query().
		Where(user.PublicID(publicID)).
		WithOrganization().
		Only(ctx)
}

// GetByEmail retrieves a user by their (lowercased) email, eager-loading
// their organization
func (r *userRepository) GetByEmail(ctx context.Context, email string) (*ent.User, error) {
	return r.client.User.Query().
		Where(user.Email(email)).
		WithOrganization().
		Only(ctx)
}

// Create creates a new user
func (r *userRepository) Create(ctx context.Context, name, username string, email *string, organizationID int) (*ent.User, error) {
	return r.client.User.Create().
		SetName(name).
		SetUsername(username).
		SetNillableEmail(email).
		SetOrganizationID(organizationID).
		Save(ctx)
}

// Update updates a user within an organization
func (r *userRepository) Update(ctx context.Context, publicID uuid.UUID, organizationID int, update UserUpdate) (*ent.User, error) {
	user, err := r.GetByPublicID(ctx, publicID, organizationID)
	if err != nil {
		return nil, err
	}

	mutation := user.Update().
		SetName(update.Name).
		SetUsername(update.Username)
	if update.ClearEmail {
		mutation.ClearEmail()
	} else if update.Email != nil {
		mutation.SetEmail(*update.Email)
	}

	if _, err := mutation.Save(ctx); err != nil {
		return nil, err
	}
	return r.GetByPublicID(ctx, publicID, organizationID)
}

// Delete deletes a user within an organization
func (r *userRepository) Delete(ctx context.Context, publicID uuid.UUID, organizationID int) error {
	user, err := r.GetByPublicID(ctx, publicID, organizationID)
	if err != nil {
		return err
	}

	return r.client.User.DeleteOne(user).Exec(ctx)
}
