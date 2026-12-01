package repository

import (
	"context"

	"launchbay/ent"
	"launchbay/ent/predicate"
	"launchbay/ent/secret"
	entsecretvalue "launchbay/ent/secretvalue"
	"launchbay/internal/secrets"

	"github.com/google/uuid"
)

// SecretOwner identifies the scope a secret belongs to. Exactly one of the
// optional ids is set, matching Scope; an organization-scoped secret has
// neither.
type SecretOwner struct {
	Scope              secrets.Scope
	OrganizationID     int
	ApplicationGroupID *int
	ApplicationID      *int
}

// OrganizationOwner is the organization scope.
func OrganizationOwner(orgID int) SecretOwner {
	return SecretOwner{Scope: secrets.ScopeOrganization, OrganizationID: orgID}
}

// ApplicationGroupOwner is the application group scope.
func ApplicationGroupOwner(orgID, groupID int) SecretOwner {
	return SecretOwner{Scope: secrets.ScopeApplicationGroup, OrganizationID: orgID, ApplicationGroupID: &groupID}
}

// ApplicationOwner is the application scope.
func ApplicationOwner(orgID, applicationID int) SecretOwner {
	return SecretOwner{Scope: secrets.ScopeApplication, OrganizationID: orgID, ApplicationID: &applicationID}
}

// predicate matches exactly the secrets this owner owns. The scope is part of
// the match so an organization-scoped query cannot sweep up the narrower
// secrets that share its organization id.
func (o SecretOwner) predicate() predicate.Secret {
	switch o.Scope {
	case secrets.ScopeApplication:
		return secret.And(secret.ScopeEQ(secret.ScopeApplication), secret.ApplicationID(*o.ApplicationID))
	case secrets.ScopeApplicationGroup:
		return secret.And(secret.ScopeEQ(secret.ScopeApplicationGroup), secret.ApplicationGroupID(*o.ApplicationGroupID))
	default:
		return secret.And(secret.ScopeEQ(secret.ScopeOrganization), secret.OrganizationID(o.OrganizationID))
	}
}

// SecretRepository defines the interface for secret metadata access.
//
// A secret row never holds a value; the built-in database backend's storage is
// the separate SecretValue table.
type SecretRepository interface {
	GetAllForOwner(ctx context.Context, owner SecretOwner) ([]*ent.Secret, error)
	GetByPublicIDForOwner(ctx context.Context, publicID uuid.UUID, owner SecretOwner) (*ent.Secret, error)
	// ExistsByNameForOwner reports whether the owner already holds a secret
	// of this name. A name is unique within a scope; the database enforces
	// it, and this is only for saying so in words.
	ExistsByNameForOwner(ctx context.Context, name string, owner SecretOwner) (bool, error)
	// GetVisibleToApplication returns every secret in an application's scope
	// chain: its own, its group's and its organization's. Resolution and the
	// effective-secrets view both work from this one read.
	GetVisibleToApplication(ctx context.Context, orgID, groupID, applicationID int) ([]*ent.Secret, error)
	// GetByPublicIDs loads the named secrets within an organization. Missing
	// ids are simply absent from the result.
	GetByPublicIDs(ctx context.Context, orgID int, publicIDs []uuid.UUID) ([]*ent.Secret, error)
	// GetAllInBackend is every secret in an organization recorded as living in
	// one backend, at any scope. It answers what a backend's deletion affects.
	GetAllInBackend(ctx context.Context, orgID int, backend string) ([]*ent.Secret, error)
	Create(ctx context.Context, owner SecretOwner, params CreateSecretParams) (*ent.Secret, error)
	Update(ctx context.Context, id int, params UpdateSecretParams) (*ent.Secret, error)
	Delete(ctx context.Context, id int) error
}

// CreateSecretParams carries what a secret needs at creation. PublicID is
// supplied by the caller because the secret path is derived from it, so the
// row and its value agree on where the value lives.
type CreateSecretParams struct {
	PublicID    uuid.UUID
	Name        string
	Description string
	Backend     string
	BackendType string
	BackendKey  string
	Managed     bool
	Verified    bool
	CreatedBy   string
}

type secretRepository struct {
	client *ent.Client
}

// NewSecretRepository creates a new secret repository.
func NewSecretRepository(client *ent.Client) SecretRepository {
	return &secretRepository{client: client}
}

func (r *secretRepository) GetAllForOwner(ctx context.Context, owner SecretOwner) ([]*ent.Secret, error) {
	return r.client.Secret.Query().
		Where(owner.predicate()).
		Order(ent.Asc(secret.FieldName), ent.Asc(secret.FieldID)).
		All(ctx)
}

func (r *secretRepository) GetByPublicIDForOwner(ctx context.Context, publicID uuid.UUID, owner SecretOwner) (*ent.Secret, error) {
	return r.client.Secret.Query().
		Where(secret.PublicID(publicID), owner.predicate()).
		Only(ctx)
}

func (r *secretRepository) ExistsByNameForOwner(ctx context.Context, name string, owner SecretOwner) (bool, error) {
	return r.client.Secret.Query().
		Where(secret.Name(name), owner.predicate()).
		Exist(ctx)
}

func (r *secretRepository) GetAllInBackend(ctx context.Context, orgID int, backend string) ([]*ent.Secret, error) {
	return r.client.Secret.Query().
		Where(
			secret.OrganizationID(orgID),
			secret.Backend(backend),
		).
		Order(ent.Asc(secret.FieldName)).
		All(ctx)
}

func (r *secretRepository) GetVisibleToApplication(ctx context.Context, orgID, groupID, applicationID int) ([]*ent.Secret, error) {
	return r.client.Secret.Query().
		Where(
			secret.OrganizationID(orgID),
			secret.Or(
				ApplicationOwner(orgID, applicationID).predicate(),
				ApplicationGroupOwner(orgID, groupID).predicate(),
				OrganizationOwner(orgID).predicate(),
			),
		).
		Order(ent.Asc(secret.FieldName), ent.Asc(secret.FieldID)).
		All(ctx)
}

func (r *secretRepository) GetByPublicIDs(ctx context.Context, orgID int, publicIDs []uuid.UUID) ([]*ent.Secret, error) {
	if len(publicIDs) == 0 {
		return nil, nil
	}
	return r.client.Secret.Query().
		Where(secret.OrganizationID(orgID), secret.PublicIDIn(publicIDs...)).
		All(ctx)
}

func (r *secretRepository) Create(ctx context.Context, owner SecretOwner, params CreateSecretParams) (*ent.Secret, error) {
	create := r.client.Secret.Create().
		SetPublicID(params.PublicID).
		SetName(params.Name).
		SetDescription(params.Description).
		SetScope(secret.Scope(owner.Scope)).
		SetBackend(params.Backend).
		SetBackendType(params.BackendType).
		SetBackendKey(params.BackendKey).
		SetManaged(params.Managed).
		SetVerified(params.Verified).
		SetCreatedBy(params.CreatedBy).
		SetUpdatedBy(params.CreatedBy).
		SetOrganizationID(owner.OrganizationID)

	if owner.ApplicationGroupID != nil {
		create = create.SetApplicationGroupID(*owner.ApplicationGroupID)
	}
	if owner.ApplicationID != nil {
		create = create.SetApplicationID(*owner.ApplicationID)
	}
	return create.Save(ctx)
}

// Repoint moves a secret to a different path in its backend. The path and
// what is known about it are one value, because a path nothing has checked is
// not the same thing as a path that was checked and found: they are only ever
// written together.
type Repoint struct {
	Path     string
	Verified bool
}

// UpdateSecretParams is what may change about a secret after it exists. A nil
// field is one the request did not mention, which is different from one it
// asked to empty.
type UpdateSecretParams struct {
	Description *string
	Repoint     *Repoint
	UpdatedBy   string
}

func (r *secretRepository) Update(ctx context.Context, id int, params UpdateSecretParams) (*ent.Secret, error) {
	update := r.client.Secret.UpdateOneID(id).SetUpdatedBy(params.UpdatedBy)
	if params.Description != nil {
		update = update.SetDescription(*params.Description)
	}
	if params.Repoint != nil {
		update = update.SetBackendKey(params.Repoint.Path).SetVerified(params.Repoint.Verified)
	}
	return update.Save(ctx)
}

func (r *secretRepository) Delete(ctx context.Context, id int) error {
	return r.client.Secret.DeleteOneID(id).Exec(ctx)
}

type secretValueRepository struct {
	client *ent.Client
}

// NewSecretValueRepository creates the storage behind the built-in database
// secret backend.
func NewSecretValueRepository(client *ent.Client) secrets.ValueStore {
	return &secretValueRepository{client: client}
}

func (r *secretValueRepository) Put(ctx context.Context, orgID int, key string, ciphertext []byte, keyID string) error {
	existing, err := r.client.SecretValue.Query().
		Where(
			entsecretvalue.OrganizationID(orgID),
			entsecretvalue.BackendKey(key),
		).
		Only(ctx)
	if err != nil && !ent.IsNotFound(err) {
		return err
	}

	if existing != nil {
		return r.client.SecretValue.UpdateOneID(existing.ID).
			SetCiphertext(ciphertext).
			SetKeyID(keyID).
			Exec(ctx)
	}

	return r.client.SecretValue.Create().
		SetOrganizationID(orgID).
		SetBackendKey(key).
		SetCiphertext(ciphertext).
		SetKeyID(keyID).
		Exec(ctx)
}

func (r *secretValueRepository) Get(ctx context.Context, orgID int, key string) (secrets.StoredValue, error) {
	row, err := r.client.SecretValue.Query().
		Where(
			entsecretvalue.OrganizationID(orgID),
			entsecretvalue.BackendKey(key),
		).
		Only(ctx)
	if ent.IsNotFound(err) {
		return secrets.StoredValue{}, secrets.ErrValueNotFound
	}
	if err != nil {
		return secrets.StoredValue{}, err
	}
	return toStoredValue(row), nil
}

func (r *secretValueRepository) Delete(ctx context.Context, orgID int, key string) error {
	_, err := r.client.SecretValue.Delete().
		Where(
			entsecretvalue.OrganizationID(orgID),
			entsecretvalue.BackendKey(key),
		).
		Exec(ctx)
	return err
}

func (r *secretValueRepository) ListNotWrittenUnder(ctx context.Context, keyID string) ([]secrets.StoredValue, error) {
	rows, err := r.client.SecretValue.Query().
		Where(entsecretvalue.KeyIDNEQ(keyID)).
		All(ctx)
	if err != nil {
		return nil, err
	}

	stale := make([]secrets.StoredValue, len(rows))
	for i, row := range rows {
		stale[i] = toStoredValue(row)
	}
	return stale, nil
}

func toStoredValue(row *ent.SecretValue) secrets.StoredValue {
	return secrets.StoredValue{
		OrganizationID: row.OrganizationID,
		Key:            row.BackendKey,
		Ciphertext:     row.Ciphertext,
		KeyID:          row.KeyID,
	}
}
