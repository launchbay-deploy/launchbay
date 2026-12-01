package repository

import (
	"context"
	"fmt"
	"launchbay/ent"
	"launchbay/ent/predicate"
	"launchbay/ent/useridentity"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
)

// UserIdentityRepository defines the interface for user identity data access
type UserIdentityRepository interface {
	Create(ctx context.Context, userID int, provider, providerUserID, passwordHash string, metadata map[string]interface{}) (*ent.UserIdentity, error)
	GetPasswordIdentity(ctx context.Context, username string) (*ent.UserIdentity, error)
	GetOIDCIdentity(ctx context.Context, issuer, subject string) (*ent.UserIdentity, error)
	CreateOIDCIdentity(ctx context.Context, userID int, issuer, subject string, metadata map[string]interface{}) (*ent.UserIdentity, error)
	AdoptAuth0Identities(ctx context.Context, issuer string) error
	GetByUserID(ctx context.Context, userID int) ([]*ent.UserIdentity, error)
	GetByPublicID(ctx context.Context, publicID uuid.UUID) (*ent.UserIdentity, error)
	UpdateLastUsed(ctx context.Context, identityID int) error
	UpdatePasswordHash(ctx context.Context, identityID int, passwordHash string) error
	Delete(ctx context.Context, identityID int) error
}

// Kinds of identity, as stored in user_identities.provider. Not the same
// thing as a sign-in method, though the values overlap.
const (
	ProviderPassword = "password"
	ProviderOIDC     = "oidc"
	// providerAuth0 is how identities were stored when Auth0 was the only
	// identity provider; AdoptAuth0Identities turns them into OIDC identities.
	providerAuth0 = "auth0"
)

// userIdentityRepository implements UserIdentityRepository
type userIdentityRepository struct {
	client *ent.Client
}

// NewUserIdentityRepository creates a new user identity repository
func NewUserIdentityRepository(client *ent.Client) UserIdentityRepository {
	return &userIdentityRepository{
		client: client,
	}
}

// Create creates a new user identity
func (r *userIdentityRepository) Create(ctx context.Context, userID int, provider, providerUserID, passwordHash string, metadata map[string]interface{}) (*ent.UserIdentity, error) {
	builder := r.client.UserIdentity.Create().
		SetUserID(userID).
		SetProvider(provider).
		SetProviderUserID(providerUserID)

	if passwordHash != "" {
		builder.SetPasswordHash(passwordHash)
	}

	if metadata != nil {
		builder.SetMetadata(metadata)
	}

	return builder.Save(ctx)
}

// GetPasswordIdentity retrieves the password identity for a username, with
// its user and the user's organization
func (r *userIdentityRepository) GetPasswordIdentity(ctx context.Context, username string) (*ent.UserIdentity, error) {
	return r.getWithUser(ctx,
		useridentity.Provider(ProviderPassword),
		useridentity.ProviderUserID(username),
	)
}

// GetOIDCIdentity retrieves the identity for a subject at an issuer, with its
// user and the user's organization
func (r *userIdentityRepository) GetOIDCIdentity(ctx context.Context, issuer, subject string) (*ent.UserIdentity, error) {
	return r.getWithUser(ctx,
		useridentity.Provider(ProviderOIDC),
		useridentity.Issuer(issuer),
		useridentity.ProviderUserID(subject),
	)
}

func (r *userIdentityRepository) getWithUser(ctx context.Context, where ...predicate.UserIdentity) (*ent.UserIdentity, error) {
	return r.client.UserIdentity.Query().
		Where(where...).
		WithUser(func(uq *ent.UserQuery) {
			uq.WithOrganization()
		}).
		Only(ctx)
}

// CreateOIDCIdentity links a subject at an issuer to a user
func (r *userIdentityRepository) CreateOIDCIdentity(ctx context.Context, userID int, issuer, subject string, metadata map[string]interface{}) (*ent.UserIdentity, error) {
	return r.client.UserIdentity.Create().
		SetUserID(userID).
		SetProvider(ProviderOIDC).
		SetIssuer(issuer).
		SetProviderUserID(subject).
		SetMetadata(metadata).
		// Linking happens at the user's first sign-in, so it counts as one
		// straight away rather than once the later, asynchronous update lands.
		SetLastUsedAt(time.Now()).
		Save(ctx)
}

// AdoptAuth0Identities rewrites identities stored by the old Auth0 integration
// as OIDC identities at issuer, so their users keep signing in without being
// linked again. Auth0 identities were keyed "<sub>:<auth0 org id>" when the
// token carried an organization; the subject alone is the new key.
//
// The issuer is configuration, not data, so this runs at API startup. It is
// idempotent, and all-or-nothing: if two identities would end up with the
// same key, nothing is rewritten and the error names them.
func (r *userIdentityRepository) AdoptAuth0Identities(ctx context.Context, issuer string) error {
	tx, err := r.client.Tx(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	legacy, err := tx.UserIdentity.Query().
		Where(useridentity.Provider(providerAuth0)).
		WithUser().
		All(ctx)
	if err != nil {
		return err
	}
	if len(legacy) == 0 {
		return nil
	}

	bySubject := map[string][]*ent.UserIdentity{}
	for _, identity := range legacy {
		subject := auth0Subject(identity)
		bySubject[subject] = append(bySubject[subject], identity)
	}

	subjects := make([]string, 0, len(bySubject))
	for subject := range bySubject {
		subjects = append(subjects, subject)
	}
	sort.Strings(subjects)

	existing, err := tx.UserIdentity.Query().
		Where(
			useridentity.Provider(ProviderOIDC),
			useridentity.Issuer(issuer),
			useridentity.ProviderUserIDIn(subjects...),
		).
		WithUser().
		All(ctx)
	if err != nil {
		return err
	}
	for _, identity := range existing {
		bySubject[identity.ProviderUserID] = append(bySubject[identity.ProviderUserID], identity)
	}

	var collisions []string
	for _, subject := range subjects {
		if clashing := bySubject[subject]; len(clashing) > 1 {
			collisions = append(collisions, describeCollision(subject, clashing))
		}
	}
	if len(collisions) > 0 {
		return fmt.Errorf("cannot adopt Auth0 identities as identities at %s: several identities would have the same subject. "+
			"Delete all but one of each and restart:\n%s", issuer, strings.Join(collisions, "\n"))
	}

	for _, identity := range legacy {
		err := tx.UserIdentity.UpdateOne(identity).
			SetProvider(ProviderOIDC).
			SetIssuer(issuer).
			SetProviderUserID(auth0Subject(identity)).
			Exec(ctx)
		if err != nil {
			return fmt.Errorf("adopting Auth0 identity %s: %w", identity.PublicID, err)
		}
	}

	return tx.Commit()
}

// auth0Subject is the subject an old Auth0 identity was stored for.
func auth0Subject(identity *ent.UserIdentity) string {
	if orgID, _ := identity.Metadata["auth0_org_id"].(string); orgID != "" {
		return strings.TrimSuffix(identity.ProviderUserID, ":"+orgID)
	}
	return identity.ProviderUserID
}

func describeCollision(subject string, identities []*ent.UserIdentity) string {
	parts := make([]string, len(identities))
	for i, identity := range identities {
		user := "unknown user"
		if identity.Edges.User != nil {
			user = fmt.Sprintf("user %s (%s)", identity.Edges.User.PublicID, identity.Edges.User.Username)
		}
		parts[i] = fmt.Sprintf("identity %s of %s", identity.PublicID, user)
	}
	return fmt.Sprintf("  subject %s: %s", subject, strings.Join(parts, ", "))
}

// GetByUserID retrieves all identities for a user
func (r *userIdentityRepository) GetByUserID(ctx context.Context, userID int) ([]*ent.UserIdentity, error) {
	return r.client.UserIdentity.Query().
		Where(useridentity.UserID(userID)).
		All(ctx)
}

// GetByPublicID retrieves a user identity by its public ID
func (r *userIdentityRepository) GetByPublicID(ctx context.Context, publicID uuid.UUID) (*ent.UserIdentity, error) {
	return r.client.UserIdentity.Query().
		Where(useridentity.PublicID(publicID)).
		WithUser().
		Only(ctx)
}

// UpdateLastUsed updates the last_used_at timestamp for an identity
func (r *userIdentityRepository) UpdateLastUsed(ctx context.Context, identityID int) error {
	return r.client.UserIdentity.UpdateOneID(identityID).
		SetLastUsedAt(time.Now()).
		Exec(ctx)
}

// UpdatePasswordHash updates the password hash for a password identity
func (r *userIdentityRepository) UpdatePasswordHash(ctx context.Context, identityID int, passwordHash string) error {
	return r.client.UserIdentity.UpdateOneID(identityID).
		SetPasswordHash(passwordHash).
		Exec(ctx)
}

// Delete deletes a user identity
func (r *userIdentityRepository) Delete(ctx context.Context, identityID int) error {
	return r.client.UserIdentity.DeleteOneID(identityID).
		Exec(ctx)
}
