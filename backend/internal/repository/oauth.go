package repository

import (
	"context"
	"errors"
	"fmt"
	"launchbay/ent"
	"launchbay/ent/authorizationrequest"
	"launchbay/ent/connectedapp"
	"launchbay/ent/grant"
	"launchbay/ent/predicate"
	"launchbay/ent/retiredrefreshtoken"
	"time"

	"github.com/google/uuid"
)

// ErrAuthorizationRequestNotPending is returned when a decision is made on an
// authorization request that is unknown, expired or already decided.
var ErrAuthorizationRequestNotPending = errors.New("authorization request is not pending")

// NewAuthorizationRequest is what /oauth/authorize stores for the consent
// screen to decide on.
type NewAuthorizationRequest struct {
	ConnectedAppID int
	RedirectURI    string
	Scopes         []string
	State          string
	CodeChallenge  string
	Resource       string
	ExpiresAt      time.Time
}

// Approval is a user's approval of an authorization request.
type Approval struct {
	RequestID      int
	UserID         int
	OrganizationID int
	Scopes         []string
	CodeHash       string
	CodeExpiresAt  time.Time
}

// OAuthRepository holds connected apps, authorization requests and grants:
// the state of launchbay's OAuth authorization server.
type OAuthRepository interface {
	CreateConnectedApp(ctx context.Context, name string, redirectURIs []string) (*ent.ConnectedApp, error)
	GetConnectedApp(ctx context.Context, publicID uuid.UUID) (*ent.ConnectedApp, error)

	CreateAuthorizationRequest(ctx context.Context, req NewAuthorizationRequest) (*ent.AuthorizationRequest, error)
	// GetPendingAuthorizationRequest returns an undecided, unexpired request
	// with its connected app loaded.
	GetPendingAuthorizationRequest(ctx context.Context, publicID uuid.UUID, now time.Time) (*ent.AuthorizationRequest, error)
	// Approve decides a pending request in favour, replacing the user's live
	// grant to the same connected app with a new one.
	Approve(ctx context.Context, approval Approval, now time.Time) (*ent.Grant, error)
	// Deny decides a pending request against.
	Deny(ctx context.Context, requestID, userID, organizationID int, now time.Time) error

	// GetAuthorizationRequestByCodeHash returns the request that issued a
	// code, with its connected app and grant (and the grant's user and
	// organization) loaded.
	GetAuthorizationRequestByCodeHash(ctx context.Context, codeHash string) (*ent.AuthorizationRequest, error)
	// RedeemCode marks a code used and stores the grant's refresh token hash.
	// It reports false if the code had already been used.
	RedeemCode(ctx context.Context, requestID, grantID int, refreshTokenHash string, now time.Time) (bool, error)

	// GetGrant returns a grant with its user, organization and connected app
	// loaded.
	GetGrant(ctx context.Context, publicID uuid.UUID) (*ent.Grant, error)
	RevokeGrant(ctx context.Context, grantID int, now time.Time) error
	TouchGrant(ctx context.Context, grantID int, now time.Time) error

	// GetGrantByRefreshTokenHash returns the grant whose current refresh
	// token has this hash, with its user, organization and connected app
	// loaded.
	GetGrantByRefreshTokenHash(ctx context.Context, refreshTokenHash string) (*ent.Grant, error)
	// GetGrantByRetiredRefreshTokenHash returns the grant that once had a
	// refresh token with this hash and has since rotated it away.
	GetGrantByRetiredRefreshTokenHash(ctx context.Context, refreshTokenHash string) (*ent.Grant, error)
	// RotateRefreshToken replaces a live grant's refresh token, retiring the
	// old one, and records the use. It reports false if the old token was no
	// longer current (a concurrent refresh won) or the grant was revoked.
	RotateRefreshToken(ctx context.Context, g *ent.Grant, oldHash, newHash string, now time.Time) (bool, error)

	// ListUserGrants returns a user's live grants, with their connected apps,
	// newest first. A grant last used at or before idleCutoff has expired.
	ListUserGrants(ctx context.Context, userID int, idleCutoff time.Time) ([]*ent.Grant, error)
	// GetUserGrant returns one of the user's live grants with its connected
	// app.
	GetUserGrant(ctx context.Context, userID int, publicID uuid.UUID, idleCutoff time.Time) (*ent.Grant, error)

	// DeleteUnusedConnectedApps deletes connected apps registered before
	// registeredBefore that no grant has ever referenced and that have no
	// authorization request still waiting for a decision.
	DeleteUnusedConnectedApps(ctx context.Context, registeredBefore, now time.Time) (int, error)
	// DeleteExpiredAuthorizationRequests deletes authorization requests that
	// expired undecided.
	DeleteExpiredAuthorizationRequests(ctx context.Context, now time.Time) (int, error)
	// DeleteRetiredRefreshTokens deletes retired refresh tokens retired
	// before retiredBefore.
	DeleteRetiredRefreshTokens(ctx context.Context, retiredBefore time.Time) (int, error)
}

type oauthRepository struct {
	client *ent.Client
}

// NewOAuthRepository creates a new OAuth repository
func NewOAuthRepository(client *ent.Client) OAuthRepository {
	return &oauthRepository{client: client}
}

func (r *oauthRepository) CreateConnectedApp(ctx context.Context, name string, redirectURIs []string) (*ent.ConnectedApp, error) {
	return r.client.ConnectedApp.Create().
		SetName(name).
		SetRedirectUris(redirectURIs).
		Save(ctx)
}

func (r *oauthRepository) GetConnectedApp(ctx context.Context, publicID uuid.UUID) (*ent.ConnectedApp, error) {
	return r.client.ConnectedApp.Query().
		Where(connectedapp.PublicID(publicID)).
		Only(ctx)
}

func (r *oauthRepository) CreateAuthorizationRequest(ctx context.Context, req NewAuthorizationRequest) (*ent.AuthorizationRequest, error) {
	return r.client.AuthorizationRequest.Create().
		SetConnectedAppID(req.ConnectedAppID).
		SetRedirectURI(req.RedirectURI).
		SetScopes(req.Scopes).
		SetState(req.State).
		SetCodeChallenge(req.CodeChallenge).
		SetResource(req.Resource).
		SetExpiresAt(req.ExpiresAt).
		Save(ctx)
}

func (r *oauthRepository) GetPendingAuthorizationRequest(ctx context.Context, publicID uuid.UUID, now time.Time) (*ent.AuthorizationRequest, error) {
	return r.client.AuthorizationRequest.Query().
		Where(
			authorizationrequest.PublicID(publicID),
			authorizationrequest.DecidedAtIsNil(),
			authorizationrequest.ExpiresAtGT(now),
		).
		WithConnectedApp().
		Only(ctx)
}

// decide marks a pending request decided by the user. Only one decision can
// win, so it is a conditional update rather than a read followed by a write.
func decide(client *ent.Client, requestID, userID, organizationID int, now time.Time) *ent.AuthorizationRequestUpdate {
	return client.AuthorizationRequest.Update().
		Where(
			authorizationrequest.ID(requestID),
			authorizationrequest.DecidedAtIsNil(),
			authorizationrequest.ExpiresAtGT(now),
		).
		SetDecidedAt(now).
		SetUserID(userID).
		SetOrganizationID(organizationID)
}

func (r *oauthRepository) Approve(ctx context.Context, a Approval, now time.Time) (*ent.Grant, error) {
	tx, err := r.client.Tx(ctx)
	if err != nil {
		return nil, err
	}
	g, err := approve(ctx, tx.Client(), a, now)
	if err != nil {
		_ = tx.Rollback()
		return nil, err
	}
	return g, tx.Commit()
}

func approve(ctx context.Context, client *ent.Client, a Approval, now time.Time) (*ent.Grant, error) {
	n, err := decide(client, a.RequestID, a.UserID, a.OrganizationID, now).
		SetCodeHash(a.CodeHash).SetCodeExpiresAt(a.CodeExpiresAt).Save(ctx)
	if err != nil {
		return nil, err
	}
	if n == 0 {
		return nil, ErrAuthorizationRequestNotPending
	}

	req, err := client.AuthorizationRequest.Get(ctx, a.RequestID)
	if err != nil {
		return nil, err
	}

	// One live grant per (user, connected app): approving again replaces it.
	if _, err := client.Grant.Update().
		Where(
			grant.UserID(a.UserID),
			grant.ConnectedAppID(req.ConnectedAppID),
			grant.RevokedAtIsNil(),
		).
		SetRevokedAt(now).
		Save(ctx); err != nil {
		return nil, fmt.Errorf("revoke earlier grant: %w", err)
	}

	g, err := client.Grant.Create().
		SetUserID(a.UserID).
		SetOrganizationID(a.OrganizationID).
		SetConnectedAppID(req.ConnectedAppID).
		SetScopes(a.Scopes).
		SetResource(req.Resource).
		Save(ctx)
	if err != nil {
		return nil, err
	}

	if err := client.AuthorizationRequest.UpdateOneID(a.RequestID).SetGrantID(g.ID).Exec(ctx); err != nil {
		return nil, err
	}
	return g, nil
}

func (r *oauthRepository) Deny(ctx context.Context, requestID, userID, organizationID int, now time.Time) error {
	n, err := decide(r.client, requestID, userID, organizationID, now).Save(ctx)
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrAuthorizationRequestNotPending
	}
	return nil
}

func (r *oauthRepository) GetAuthorizationRequestByCodeHash(ctx context.Context, codeHash string) (*ent.AuthorizationRequest, error) {
	return r.client.AuthorizationRequest.Query().
		Where(authorizationrequest.CodeHash(codeHash)).
		WithConnectedApp().
		WithGrant(func(q *ent.GrantQuery) {
			q.WithUser().WithOrganization()
		}).
		Only(ctx)
}

func (r *oauthRepository) RedeemCode(ctx context.Context, requestID, grantID int, refreshTokenHash string, now time.Time) (bool, error) {
	tx, err := r.client.Tx(ctx)
	if err != nil {
		return false, err
	}
	n, err := tx.AuthorizationRequest.Update().
		Where(
			authorizationrequest.ID(requestID),
			authorizationrequest.CodeUsedAtIsNil(),
		).
		SetCodeUsedAt(now).
		Save(ctx)
	if err != nil || n == 0 {
		_ = tx.Rollback()
		return false, err
	}
	if err := tx.Grant.UpdateOneID(grantID).
		SetRefreshTokenHash(refreshTokenHash).
		SetLastUsedAt(now).
		Exec(ctx); err != nil {
		_ = tx.Rollback()
		return false, err
	}
	return true, tx.Commit()
}

func (r *oauthRepository) GetGrant(ctx context.Context, publicID uuid.UUID) (*ent.Grant, error) {
	return r.client.Grant.Query().
		Where(grant.PublicID(publicID)).
		WithUser().
		WithOrganization().
		WithConnectedApp().
		Only(ctx)
}

func (r *oauthRepository) RevokeGrant(ctx context.Context, grantID int, now time.Time) error {
	return r.client.Grant.Update().
		Where(grant.ID(grantID), grant.RevokedAtIsNil()).
		SetRevokedAt(now).
		Exec(ctx)
}

func (r *oauthRepository) TouchGrant(ctx context.Context, grantID int, now time.Time) error {
	return r.client.Grant.UpdateOneID(grantID).SetLastUsedAt(now).Exec(ctx)
}

func (r *oauthRepository) GetGrantByRefreshTokenHash(ctx context.Context, refreshTokenHash string) (*ent.Grant, error) {
	return r.client.Grant.Query().
		Where(grant.RefreshTokenHash(refreshTokenHash)).
		WithUser().
		WithOrganization().
		WithConnectedApp().
		Only(ctx)
}

func (r *oauthRepository) GetGrantByRetiredRefreshTokenHash(ctx context.Context, refreshTokenHash string) (*ent.Grant, error) {
	return r.client.Grant.Query().
		Where(grant.HasRetiredRefreshTokensWith(retiredrefreshtoken.TokenHash(refreshTokenHash))).
		Only(ctx)
}

func (r *oauthRepository) RotateRefreshToken(ctx context.Context, g *ent.Grant, oldHash, newHash string, now time.Time) (bool, error) {
	tx, err := r.client.Tx(ctx)
	if err != nil {
		return false, err
	}
	// Conditional on the old token still being current, so that of two
	// refreshes presenting the same token only one can rotate it.
	n, err := tx.Grant.Update().
		Where(
			grant.ID(g.ID),
			grant.RefreshTokenHash(oldHash),
			grant.RevokedAtIsNil(),
		).
		SetRefreshTokenHash(newHash).
		SetLastUsedAt(now).
		Save(ctx)
	if err != nil || n == 0 {
		_ = tx.Rollback()
		return false, err
	}
	if err := tx.RetiredRefreshToken.Create().
		SetTokenHash(oldHash).
		SetRetiredAt(now).
		SetGrantID(g.ID).
		SetOrganizationID(g.OrganizationID).
		Exec(ctx); err != nil {
		_ = tx.Rollback()
		return false, err
	}
	return true, tx.Commit()
}

// liveGrant matches grants that are neither revoked nor idle past cutoff. A
// grant that was never used counts from when it was made.
func liveGrant(idleCutoff time.Time) []predicate.Grant {
	return []predicate.Grant{
		grant.RevokedAtIsNil(),
		grant.Or(
			grant.LastUsedAtGT(idleCutoff),
			grant.And(grant.LastUsedAtIsNil(), grant.CreatedAtGT(idleCutoff)),
		),
	}
}

func (r *oauthRepository) ListUserGrants(ctx context.Context, userID int, idleCutoff time.Time) ([]*ent.Grant, error) {
	return r.client.Grant.Query().
		Where(grant.UserID(userID)).
		Where(liveGrant(idleCutoff)...).
		WithConnectedApp().
		Order(ent.Desc(grant.FieldCreatedAt), ent.Desc(grant.FieldID)).
		All(ctx)
}

func (r *oauthRepository) GetUserGrant(ctx context.Context, userID int, publicID uuid.UUID, idleCutoff time.Time) (*ent.Grant, error) {
	return r.client.Grant.Query().
		Where(grant.UserID(userID), grant.PublicID(publicID)).
		Where(liveGrant(idleCutoff)...).
		WithConnectedApp().
		Only(ctx)
}

func (r *oauthRepository) DeleteUnusedConnectedApps(ctx context.Context, registeredBefore, now time.Time) (int, error) {
	return r.client.ConnectedApp.Delete().
		Where(
			connectedapp.CreatedAtLT(registeredBefore),
			connectedapp.Not(connectedapp.HasGrants()),
			connectedapp.Not(connectedapp.HasAuthorizationRequestsWith(
				authorizationrequest.DecidedAtIsNil(),
				authorizationrequest.ExpiresAtGT(now),
			)),
		).
		Exec(ctx)
}

func (r *oauthRepository) DeleteExpiredAuthorizationRequests(ctx context.Context, now time.Time) (int, error) {
	return r.client.AuthorizationRequest.Delete().
		Where(
			authorizationrequest.DecidedAtIsNil(),
			authorizationrequest.ExpiresAtLTE(now),
		).
		Exec(ctx)
}

func (r *oauthRepository) DeleteRetiredRefreshTokens(ctx context.Context, retiredBefore time.Time) (int, error) {
	return r.client.RetiredRefreshToken.Delete().
		Where(retiredrefreshtoken.RetiredAtLT(retiredBefore)).
		Exec(ctx)
}
