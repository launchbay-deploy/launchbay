package service

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"launchbay/ent"
	"launchbay/internal/auth"
	"launchbay/internal/dto"
	apperrors "launchbay/internal/errors"
	"launchbay/internal/logger"
	"launchbay/internal/repository"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
)

// Scopes a grant can carry.
const (
	ScopeRead      = "read"
	ScopeDeploy    = "deploy"
	ScopeConfigure = "configure"
)

// SupportedScopes are the scopes launchbay's authorization server knows.
var SupportedScopes = []string{ScopeRead, ScopeDeploy, ScopeConfigure}

const (
	// How long a user has to decide on the consent screen.
	authorizationRequestLifetime = 10 * time.Minute
	// How long an authorization code can be exchanged for.
	authorizationCodeLifetime = time.Minute
	// How long a grant access token lives.
	grantAccessTokenLifetime = time.Hour
	// How often last_used_at is written for a grant in steady use.
	grantTouchInterval = time.Minute
)

const (
	// GrantIdleTimeout is how long a grant lives without use. Use is a token
	// refresh or an MCP request; a grant that was never used counts from when
	// it was made.
	GrantIdleTimeout = 30 * 24 * time.Hour
	// ConnectedAppRetention is how long a connected app that no grant has ever
	// referenced is kept after registering. Registration is open, so apps
	// nobody approves are cleaned up rather than kept forever.
	ConnectedAppRetention = 7 * 24 * time.Hour
)

// ConsentPath is the SPA route, under FRONTEND_BASE_URL, that shows the
// consent screen. It receives the authorization request's ID as ?request=.
const ConsentPath = "/oauth/consent"

// OAuthSettings is the installation's configuration of the authorization
// server.
type OAuthSettings struct {
	// PublicURL is API_PUBLIC_URL: the issuer, and the base of every
	// advertised endpoint.
	PublicURL string
	// FrontendBaseURL is where the SPA's consent route lives.
	FrontendBaseURL string
	// JWTSecret signs grant access tokens.
	JWTSecret string
}

// ResourceURL is the MCP server's URL: the resource every grant is for and
// the audience of every grant access token.
func (s OAuthSettings) ResourceURL() string {
	return s.PublicURL + "/mcp"
}

// OAuthError is an OAuth protocol error (RFC 6749 section 4.1.2.1 and 5.2).
type OAuthError struct {
	Code        string
	Description string
}

func (e *OAuthError) Error() string {
	return e.Code + ": " + e.Description
}

func oauthErr(code, format string, args ...any) *OAuthError {
	return &OAuthError{Code: code, Description: fmt.Sprintf(format, args...)}
}

// AuthorizeError is a failed authorization request. When RedirectURI is empty
// the client or redirect URI could not be trusted, so the error must be shown
// to the browser and never redirected.
type AuthorizeError struct {
	OAuthError
	RedirectURI string
	State       string
}

// Redirect returns the redirect URI carrying the error, or "" if there is
// nowhere safe to redirect.
func (e *AuthorizeError) Redirect() string {
	if e.RedirectURI == "" {
		return ""
	}
	params := url.Values{"error": {e.Code}, "error_description": {e.Description}}
	if e.State != "" {
		params.Set("state", e.State)
	}
	return withQuery(e.RedirectURI, params)
}

// ClientRegistration is a Dynamic Client Registration request (RFC 7591).
type ClientRegistration struct {
	ClientName   string
	RedirectURIs []string
}

// AuthorizeParams are the parameters of an authorization request.
type AuthorizeParams struct {
	ResponseType        string
	ClientID            string
	RedirectURI         string
	Scope               string
	State               string
	CodeChallenge       string
	CodeChallengeMethod string
	Resource            string
}

// CodeExchange is an authorization_code token request.
type CodeExchange struct {
	Code         string
	ClientID     string
	RedirectURI  string
	CodeVerifier string
	Resource     string
}

// RefreshExchange is a refresh_token token request.
type RefreshExchange struct {
	RefreshToken string
	ClientID     string
	Scope        string
	Resource     string
}

// TokenResponse is a successful token response (RFC 6749 section 5.1).
type TokenResponse struct {
	AccessToken  string `json:"access_token"`
	TokenType    string `json:"token_type"`
	ExpiresIn    int    `json:"expires_in"`
	RefreshToken string `json:"refresh_token,omitempty"`
	Scope        string `json:"scope"`
}

// GrantPrincipal is who is acting when a grant access token is used: the
// grant's user, in their organization, through the grant.
type GrantPrincipal struct {
	GrantID        uuid.UUID
	UserID         uuid.UUID
	Username       string
	OrganizationID uuid.UUID
	// ConnectedAppID is the connected app the grant was made to, which
	// anything the grant does is recorded as coming through.
	ConnectedAppID uuid.UUID
	Scopes         []string
	ExpiresAt      time.Time
}

// HasScope reports whether the grant permits scope.
func (p *GrantPrincipal) HasScope(scope string) bool {
	return slices.Contains(p.Scopes, scope)
}

// OAuthService is launchbay's OAuth authorization server for the MCP server:
// client registration, the authorization-code flow with its consent step,
// token issuance and grant access token verification.
type OAuthService interface {
	Settings() OAuthSettings

	RegisterClient(ctx context.Context, reg ClientRegistration) (*ent.ConnectedApp, error)
	// Authorize validates an authorization request, stores it and returns the
	// consent screen URL to send the browser to.
	Authorize(ctx context.Context, p AuthorizeParams) (string, error)

	// The consent operations, made by the signed-in user.
	GetAuthorizationRequest(ctx context.Context, requestID uuid.UUID) (*dto.AuthorizationRequestDetailResponseModel, error)
	ApproveAuthorizationRequest(ctx context.Context, requestID uuid.UUID, req dto.ApproveAuthorizationRequestRequestModel) (*dto.AuthorizationDecisionResponseModel, error)
	DenyAuthorizationRequest(ctx context.Context, requestID uuid.UUID) (*dto.AuthorizationDecisionResponseModel, error)

	ExchangeCode(ctx context.Context, x CodeExchange) (*TokenResponse, error)
	// Refresh rotates a grant's refresh token and issues a new access token.
	// Presenting a refresh token that was already rotated away revokes the
	// grant.
	Refresh(ctx context.Context, x RefreshExchange) (*TokenResponse, error)

	// The signed-in user's own grants.
	ListGrants(ctx context.Context) ([]dto.GrantListResponseModel, error)
	GetGrant(ctx context.Context, grantID uuid.UUID) (*dto.GrantDetailResponseModel, error)
	RevokeGrant(ctx context.Context, grantID uuid.UUID) error

	// VerifyAccessToken checks a grant access token and that its grant is
	// still alive.
	VerifyAccessToken(ctx context.Context, token string) (*GrantPrincipal, error)
}

type oauthService struct {
	repo     repository.OAuthRepository
	userRepo repository.UserRepository
	orgRepo  repository.OrganizationRepository
	settings OAuthSettings
	now      func() time.Time
}

// NewOAuthService creates the OAuth authorization server.
func NewOAuthService(repo repository.OAuthRepository, userRepo repository.UserRepository, orgRepo repository.OrganizationRepository, settings OAuthSettings) OAuthService {
	return &oauthService{
		repo:     repo,
		userRepo: userRepo,
		orgRepo:  orgRepo,
		settings: settings,
		now:      time.Now,
	}
}

func (s *oauthService) Settings() OAuthSettings {
	return s.settings
}

// RegisterClient creates a connected app. Registration is open: a connected
// app vouches for nothing until a user grants it something.
func (s *oauthService) RegisterClient(ctx context.Context, reg ClientRegistration) (*ent.ConnectedApp, error) {
	if len(reg.RedirectURIs) == 0 {
		return nil, oauthErr("invalid_redirect_uri", "at least one redirect_uri is required")
	}
	if len(reg.RedirectURIs) > 10 {
		return nil, oauthErr("invalid_redirect_uri", "at most 10 redirect_uris are allowed")
	}
	for _, raw := range reg.RedirectURIs {
		if err := validateRedirectURI(raw); err != nil {
			return nil, oauthErr("invalid_redirect_uri", "redirect_uri %q: %v", raw, err)
		}
	}

	name := strings.TrimSpace(reg.ClientName)
	if name == "" {
		name = "Unnamed app"
	}
	if len(name) > 200 {
		return nil, oauthErr("invalid_client_metadata", "client_name is too long")
	}

	return s.repo.CreateConnectedApp(ctx, name, reg.RedirectURIs)
}

func validateRedirectURI(raw string) error {
	u, err := url.Parse(raw)
	if err != nil {
		return errors.New("not a URL")
	}
	if !u.IsAbs() {
		return errors.New("must be absolute")
	}
	if u.Fragment != "" {
		return errors.New("must not have a fragment")
	}
	switch strings.ToLower(u.Scheme) {
	case "javascript", "data", "vbscript", "file":
		return fmt.Errorf("scheme %q is not allowed", u.Scheme)
	case "http", "https":
		if u.Host == "" {
			return errors.New("must have a host")
		}
	}
	return nil
}

func (s *oauthService) Authorize(ctx context.Context, p AuthorizeParams) (string, error) {
	// Until the client and redirect URI are known good, errors are shown to
	// the browser, never redirected: redirecting to an unverified URI would
	// make launchbay an open redirector.
	clientID, err := uuid.Parse(p.ClientID)
	if err != nil {
		return "", &AuthorizeError{OAuthError: *oauthErr("invalid_client", "unknown client_id")}
	}
	app, err := s.repo.GetConnectedApp(ctx, clientID)
	if err != nil {
		if ent.IsNotFound(err) {
			return "", &AuthorizeError{OAuthError: *oauthErr("invalid_client", "unknown client_id")}
		}
		return "", err
	}

	redirectURI := p.RedirectURI
	if redirectURI == "" && len(app.RedirectUris) == 1 {
		redirectURI = app.RedirectUris[0]
	}
	if !slices.Contains(app.RedirectUris, redirectURI) {
		return "", &AuthorizeError{OAuthError: *oauthErr("invalid_request", "redirect_uri is not registered for this client")}
	}

	fail := func(code, format string, args ...any) error {
		return &AuthorizeError{OAuthError: *oauthErr(code, format, args...), RedirectURI: redirectURI, State: p.State}
	}

	if p.ResponseType != "code" {
		return "", fail("unsupported_response_type", "response_type must be code")
	}
	if p.CodeChallenge == "" {
		return "", fail("invalid_request", "a PKCE code_challenge is required")
	}
	if p.CodeChallengeMethod != "S256" {
		return "", fail("invalid_request", "code_challenge_method must be S256")
	}
	if len(p.CodeChallenge) < 43 || len(p.CodeChallenge) > 128 {
		return "", fail("invalid_request", "code_challenge is malformed")
	}
	if p.Resource != s.settings.ResourceURL() {
		return "", fail("invalid_target", "resource must be %s", s.settings.ResourceURL())
	}

	scopes, err := parseScopes(p.Scope)
	if err != nil {
		return "", fail("invalid_scope", "%v", err)
	}

	req, err := s.repo.CreateAuthorizationRequest(ctx, repository.NewAuthorizationRequest{
		ConnectedAppID: app.ID,
		RedirectURI:    redirectURI,
		Scopes:         scopes,
		State:          p.State,
		CodeChallenge:  p.CodeChallenge,
		Resource:       p.Resource,
		ExpiresAt:      s.now().Add(authorizationRequestLifetime),
	})
	if err != nil {
		return "", err
	}

	return withQuery(strings.TrimRight(s.settings.FrontendBaseURL, "/")+ConsentPath,
		url.Values{"request": {req.PublicID.String()}}), nil
}

// parseScopes parses a space-separated scope parameter. No scope means read.
// read is always part of what is requested, because every grant carries it.
func parseScopes(scope string) ([]string, error) {
	scopes := []string{ScopeRead}
	for _, sc := range strings.Fields(scope) {
		if !slices.Contains(SupportedScopes, sc) {
			return nil, fmt.Errorf("unknown scope %q", sc)
		}
		if !slices.Contains(scopes, sc) {
			scopes = append(scopes, sc)
		}
	}
	return scopes, nil
}

// consentingUser is the signed-in user making a consent decision.
func (s *oauthService) consentingUser(ctx context.Context) (*ent.User, *ent.Organization, error) {
	return s.signedInUser(ctx, "sign in to decide on an authorization request")
}

// signedInUser is the user whose session made the request. API keys and
// grant tokens have no user to act for here.
func (s *oauthService) signedInUser(ctx context.Context, unauthorized string) (*ent.User, *ent.Organization, error) {
	authCtx, err := auth.RequireAuthContext(ctx)
	if err != nil || authCtx.AuthType != auth.AuthTypeUser {
		return nil, nil, apperrors.NewUnauthorizedError(unauthorized)
	}
	org, err := s.orgRepo.GetByPublicID(ctx, authCtx.OrganizationID)
	if err != nil {
		return nil, nil, apperrors.NewUnauthorizedError("organization not found")
	}
	user, err := s.userRepo.GetByPublicID(ctx, authCtx.UserID, org.ID)
	if err != nil {
		return nil, nil, apperrors.NewUnauthorizedError("user not found")
	}
	return user, org, nil
}

func (s *oauthService) pendingRequest(ctx context.Context, requestID uuid.UUID) (*ent.AuthorizationRequest, error) {
	req, err := s.repo.GetPendingAuthorizationRequest(ctx, requestID, s.now())
	if err != nil {
		if ent.IsNotFound(err) {
			return nil, apperrors.NewNotFoundError("authorization request not found, expired or already decided")
		}
		return nil, err
	}
	return req, nil
}

func (s *oauthService) GetAuthorizationRequest(ctx context.Context, requestID uuid.UUID) (*dto.AuthorizationRequestDetailResponseModel, error) {
	_, org, err := s.consentingUser(ctx)
	if err != nil {
		return nil, err
	}
	req, err := s.pendingRequest(ctx, requestID)
	if err != nil {
		return nil, err
	}

	return &dto.AuthorizationRequestDetailResponseModel{
		ID: req.PublicID,
		ConnectedApp: dto.ConnectedAppReferenceResponseModel{
			ID:   req.Edges.ConnectedApp.PublicID,
			Name: req.Edges.ConnectedApp.Name,
		},
		Organization: dto.OrganizationReferenceResponseModel{
			ID:          org.PublicID,
			Name:        org.Name,
			DisplayName: org.DisplayName,
		},
		RequestedScopes: req.Scopes,
		ExpiresAt:       req.ExpiresAt,
	}, nil
}

func (s *oauthService) ApproveAuthorizationRequest(ctx context.Context, requestID uuid.UUID, body dto.ApproveAuthorizationRequestRequestModel) (*dto.AuthorizationDecisionResponseModel, error) {
	user, org, err := s.consentingUser(ctx)
	if err != nil {
		return nil, err
	}
	req, err := s.pendingRequest(ctx, requestID)
	if err != nil {
		return nil, err
	}

	scopes := []string{ScopeRead}
	for _, sc := range body.Scopes {
		if !slices.Contains(req.Scopes, sc) {
			return nil, apperrors.NewValidationErrorf("scope %q was not requested", sc)
		}
		if !slices.Contains(scopes, sc) {
			scopes = append(scopes, sc)
		}
	}

	code, codeHash, err := newOpaqueToken()
	if err != nil {
		return nil, err
	}
	now := s.now()
	if _, err := s.repo.Approve(ctx, repository.Approval{
		RequestID:      req.ID,
		UserID:         user.ID,
		OrganizationID: org.ID,
		Scopes:         scopes,
		CodeHash:       codeHash,
		CodeExpiresAt:  now.Add(authorizationCodeLifetime),
	}, now); err != nil {
		if errors.Is(err, repository.ErrAuthorizationRequestNotPending) {
			return nil, apperrors.NewNotFoundError("authorization request not found, expired or already decided")
		}
		return nil, err
	}

	logger.Info("Connected app granted access",
		"connected_app_id", req.Edges.ConnectedApp.PublicID, "user_id", user.PublicID, "scopes", scopes)

	params := url.Values{"code": {code}}
	if req.State != "" {
		params.Set("state", req.State)
	}
	return &dto.AuthorizationDecisionResponseModel{RedirectTo: withQuery(req.RedirectURI, params)}, nil
}

func (s *oauthService) DenyAuthorizationRequest(ctx context.Context, requestID uuid.UUID) (*dto.AuthorizationDecisionResponseModel, error) {
	user, org, err := s.consentingUser(ctx)
	if err != nil {
		return nil, err
	}
	req, err := s.pendingRequest(ctx, requestID)
	if err != nil {
		return nil, err
	}
	if err := s.repo.Deny(ctx, req.ID, user.ID, org.ID, s.now()); err != nil {
		if errors.Is(err, repository.ErrAuthorizationRequestNotPending) {
			return nil, apperrors.NewNotFoundError("authorization request not found, expired or already decided")
		}
		return nil, err
	}

	denied := &AuthorizeError{
		OAuthError:  *oauthErr("access_denied", "the user denied the request"),
		RedirectURI: req.RedirectURI,
		State:       req.State,
	}
	return &dto.AuthorizationDecisionResponseModel{RedirectTo: denied.Redirect()}, nil
}

func (s *oauthService) ExchangeCode(ctx context.Context, x CodeExchange) (*TokenResponse, error) {
	invalidGrant := oauthErr("invalid_grant", "the authorization code is invalid, expired or already used")
	if x.Code == "" || x.CodeVerifier == "" {
		return nil, oauthErr("invalid_request", "code and code_verifier are required")
	}

	req, err := s.repo.GetAuthorizationRequestByCodeHash(ctx, hashToken(x.Code))
	if err != nil {
		if ent.IsNotFound(err) {
			return nil, invalidGrant
		}
		return nil, err
	}
	now := s.now()
	g := req.Edges.Grant

	if req.CodeUsedAt != nil {
		// A code presented twice may have been stolen: end what it granted.
		if g != nil {
			if err := s.repo.RevokeGrant(ctx, g.ID, now); err != nil {
				return nil, err
			}
			logger.Warn("Authorization code reused; grant revoked", "grant_id", g.PublicID)
		}
		return nil, invalidGrant
	}
	if g == nil || g.RevokedAt != nil || req.CodeExpiresAt == nil || !now.Before(*req.CodeExpiresAt) {
		return nil, invalidGrant
	}
	if x.ClientID != req.Edges.ConnectedApp.PublicID.String() {
		return nil, invalidGrant
	}
	if x.RedirectURI != req.RedirectURI {
		return nil, invalidGrant
	}
	if x.Resource != "" && x.Resource != req.Resource {
		return nil, oauthErr("invalid_target", "resource does not match the authorization request")
	}
	if !verifyPKCE(x.CodeVerifier, req.CodeChallenge) {
		return nil, oauthErr("invalid_grant", "code_verifier does not match the code_challenge")
	}

	refreshToken, refreshHash, err := newOpaqueToken()
	if err != nil {
		return nil, err
	}
	ok, err := s.repo.RedeemCode(ctx, req.ID, g.ID, refreshHash, now)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, invalidGrant
	}

	return s.tokenResponse(g, g.Scopes, refreshToken)
}

// tokenResponse issues an access token for g with scopes, alongside its new
// refresh token.
func (s *oauthService) tokenResponse(g *ent.Grant, scopes []string, refreshToken string) (*TokenResponse, error) {
	accessToken, _, err := auth.GenerateGrantAccessToken([]byte(s.settings.JWTSecret),
		g.Edges.User.PublicID, g.Edges.Organization.PublicID, g.PublicID, scopes, g.Resource, grantAccessTokenLifetime)
	if err != nil {
		return nil, err
	}

	return &TokenResponse{
		AccessToken:  accessToken,
		TokenType:    "Bearer",
		ExpiresIn:    int(grantAccessTokenLifetime.Seconds()),
		RefreshToken: refreshToken,
		Scope:        strings.Join(scopes, " "),
	}, nil
}

// grantLastUse is when a grant was last used, or made if it never was.
func grantLastUse(g *ent.Grant) time.Time {
	if g.LastUsedAt != nil {
		return *g.LastUsedAt
	}
	return g.CreatedAt
}

// grantAlive reports whether g can still be used: not revoked, not idle for
// GrantIdleTimeout, and its user and organization still exist.
func grantAlive(g *ent.Grant, now time.Time) bool {
	return g.RevokedAt == nil && g.Edges.User != nil && g.Edges.Organization != nil &&
		now.Sub(grantLastUse(g)) < GrantIdleTimeout
}

func (s *oauthService) Refresh(ctx context.Context, x RefreshExchange) (*TokenResponse, error) {
	invalidGrant := oauthErr("invalid_grant", "the refresh token is invalid, expired or revoked")
	if x.RefreshToken == "" {
		return nil, oauthErr("invalid_request", "refresh_token is required")
	}
	now := s.now()
	oldHash := hashToken(x.RefreshToken)

	g, err := s.repo.GetGrantByRefreshTokenHash(ctx, oldHash)
	if err != nil {
		if !ent.IsNotFound(err) {
			return nil, err
		}
		// Not current. If it is one the grant already rotated away, two
		// parties hold the grant's refresh tokens: it leaked, so end it.
		retired, err := s.repo.GetGrantByRetiredRefreshTokenHash(ctx, oldHash)
		if err != nil {
			if ent.IsNotFound(err) {
				return nil, invalidGrant
			}
			return nil, err
		}
		if err := s.repo.RevokeGrant(ctx, retired.ID, now); err != nil {
			return nil, err
		}
		logger.Warn("Rotated refresh token reused; grant revoked", "grant_id", retired.PublicID)
		return nil, invalidGrant
	}

	if !grantAlive(g, now) {
		return nil, invalidGrant
	}
	if g.Edges.ConnectedApp == nil || x.ClientID != g.Edges.ConnectedApp.PublicID.String() {
		return nil, invalidGrant
	}
	if x.Resource != "" && x.Resource != g.Resource {
		return nil, oauthErr("invalid_target", "resource does not match the grant")
	}

	// A refresh may narrow the access token's scopes, never widen them.
	scopes := g.Scopes
	if strings.TrimSpace(x.Scope) != "" {
		scopes = nil
		for _, sc := range strings.Fields(x.Scope) {
			if !slices.Contains(g.Scopes, sc) {
				return nil, oauthErr("invalid_scope", "scope %q was not granted", sc)
			}
			if !slices.Contains(scopes, sc) {
				scopes = append(scopes, sc)
			}
		}
	}

	refreshToken, refreshHash, err := newOpaqueToken()
	if err != nil {
		return nil, err
	}
	ok, err := s.repo.RotateRefreshToken(ctx, g, oldHash, refreshHash, now)
	if err != nil {
		return nil, err
	}
	if !ok {
		// Another refresh with the same token got there first, or the grant
		// was revoked in the meantime.
		return nil, invalidGrant
	}

	return s.tokenResponse(g, scopes, refreshToken)
}

func (s *oauthService) myGrantsUser(ctx context.Context) (*ent.User, error) {
	user, _, err := s.signedInUser(ctx, "sign in to manage your connected apps")
	return user, err
}

func (s *oauthService) ListGrants(ctx context.Context) ([]dto.GrantListResponseModel, error) {
	user, err := s.myGrantsUser(ctx)
	if err != nil {
		return nil, err
	}
	grants, err := s.repo.ListUserGrants(ctx, user.ID, s.now().Add(-GrantIdleTimeout))
	if err != nil {
		return nil, err
	}
	out := make([]dto.GrantListResponseModel, 0, len(grants))
	for _, g := range grants {
		out = append(out, dto.GrantListResponseModel{
			ID:           g.PublicID,
			ConnectedApp: connectedAppReference(g.Edges.ConnectedApp),
			Scopes:       g.Scopes,
			CreatedAt:    g.CreatedAt,
			LastUsedAt:   g.LastUsedAt,
			ExpiresAt:    grantLastUse(g).Add(GrantIdleTimeout),
		})
	}
	return out, nil
}

func (s *oauthService) GetGrant(ctx context.Context, grantID uuid.UUID) (*dto.GrantDetailResponseModel, error) {
	user, err := s.myGrantsUser(ctx)
	if err != nil {
		return nil, err
	}
	g, err := s.repo.GetUserGrant(ctx, user.ID, grantID, s.now().Add(-GrantIdleTimeout))
	if err != nil {
		if ent.IsNotFound(err) {
			return nil, apperrors.NewNotFoundError("grant not found")
		}
		return nil, err
	}
	return &dto.GrantDetailResponseModel{
		ID:           g.PublicID,
		ConnectedApp: connectedAppReference(g.Edges.ConnectedApp),
		Scopes:       g.Scopes,
		Resource:     g.Resource,
		CreatedAt:    g.CreatedAt,
		LastUsedAt:   g.LastUsedAt,
		ExpiresAt:    grantLastUse(g).Add(GrantIdleTimeout),
	}, nil
}

func (s *oauthService) RevokeGrant(ctx context.Context, grantID uuid.UUID) error {
	user, err := s.myGrantsUser(ctx)
	if err != nil {
		return err
	}
	// Only the caller's own live grants are found; anyone else's is a 404,
	// the same as one that doesn't exist.
	now := s.now()
	g, err := s.repo.GetUserGrant(ctx, user.ID, grantID, now.Add(-GrantIdleTimeout))
	if err != nil {
		if ent.IsNotFound(err) {
			return apperrors.NewNotFoundError("grant not found")
		}
		return err
	}
	if err := s.repo.RevokeGrant(ctx, g.ID, now); err != nil {
		return err
	}
	logger.Info("Connected app revoked", "grant_id", g.PublicID, "user_id", user.PublicID)
	return nil
}

func connectedAppReference(app *ent.ConnectedApp) dto.ConnectedAppReferenceResponseModel {
	if app == nil {
		return dto.ConnectedAppReferenceResponseModel{}
	}
	return dto.ConnectedAppReferenceResponseModel{ID: app.PublicID, Name: app.Name}
}

func (s *oauthService) VerifyAccessToken(ctx context.Context, token string) (*GrantPrincipal, error) {
	claims, err := auth.ValidateGrantAccessToken([]byte(s.settings.JWTSecret), token, s.settings.ResourceURL())
	if err != nil {
		return nil, apperrors.NewInvalidTokenError("invalid access token")
	}

	// The token is only as good as its grant: a revoked, replaced or idle
	// grant, or one whose user was deleted, ends every token issued under it
	// at once.
	g, err := s.repo.GetGrant(ctx, claims.GrantID)
	if err != nil {
		if ent.IsNotFound(err) {
			return nil, apperrors.NewInvalidTokenError("the grant has ended")
		}
		return nil, err
	}
	now := s.now()
	if !grantAlive(g, now) ||
		g.Edges.User.PublicID != claims.UserID || g.Edges.Organization.PublicID != claims.OrganizationID {
		return nil, apperrors.NewInvalidTokenError("the grant has ended")
	}

	if g.LastUsedAt == nil || now.Sub(*g.LastUsedAt) >= grantTouchInterval {
		if err := s.repo.TouchGrant(ctx, g.ID, now); err != nil {
			logger.Warn("Failed to record grant use", "grant_id", g.PublicID, "error", err)
		}
	}

	return &GrantPrincipal{
		GrantID:        g.PublicID,
		UserID:         g.Edges.User.PublicID,
		Username:       g.Edges.User.Username,
		OrganizationID: g.Edges.Organization.PublicID,
		ConnectedAppID: g.Edges.ConnectedApp.PublicID,
		Scopes:         tokenScopes(claims.Scopes(), g.Scopes),
		ExpiresAt:      claims.ExpiresAt.Time,
	}, nil
}

// tokenScopes are the scopes an access token may use: those it was issued
// with (a refresh can narrow them) that its grant still permits.
func tokenScopes(issued, granted []string) []string {
	scopes := make([]string, 0, len(issued))
	for _, sc := range issued {
		if slices.Contains(granted, sc) {
			scopes = append(scopes, sc)
		}
	}
	return scopes
}

// newOpaqueToken returns a random token and the hash it is stored as.
func newOpaqueToken() (token, hash string, err error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", "", err
	}
	token = base64.RawURLEncoding.EncodeToString(b)
	return token, hashToken(token), nil
}

// hashToken hashes a high-entropy opaque token for storage. A fast hash is
// enough: the token is random, so there is nothing to brute-force.
func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// verifyPKCE checks an S256 code verifier against its challenge (RFC 7636).
func verifyPKCE(verifier, challenge string) bool {
	sum := sha256.Sum256([]byte(verifier))
	computed := base64.RawURLEncoding.EncodeToString(sum[:])
	return subtle.ConstantTimeCompare([]byte(computed), []byte(challenge)) == 1
}

// withQuery adds params to a URL's query, keeping any it already has.
func withQuery(raw string, params url.Values) string {
	u, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	q := u.Query()
	for k, vs := range params {
		for _, v := range vs {
			q.Set(k, v)
		}
	}
	u.RawQuery = q.Encode()
	return u.String()
}
