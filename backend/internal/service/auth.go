package service

import (
	"context"
	"errors"
	"fmt"
	"launchbay/ent"
	"launchbay/ent/usersettings"
	"launchbay/internal/auth"
	"launchbay/internal/dto"
	apperrors "launchbay/internal/errors"
	"launchbay/internal/logger"
	"launchbay/internal/repository"
	"launchbay/internal/signin"
	"strings"
	"time"

	"github.com/google/uuid"
)

// AuthService defines the interface for authentication business logic
type AuthService interface {
	Config(ctx context.Context) dto.AuthConfigResponseModel
	Login(ctx context.Context, req dto.LoginRequestModel) (*dto.LoginResponseModel, error)
	Exchange(ctx context.Context, req dto.ExchangeIDTokenRequestModel) (*dto.LoginResponseModel, error)
	ExchangeCode(ctx context.Context, req dto.ExchangeCodeRequestModel) (*dto.LoginResponseModel, error)
	RefreshToken(ctx context.Context, req dto.RefreshTokenRequestModel) (*dto.LoginResponseModel, error)
	ValidateToken(ctx context.Context, token string) (*auth.AuthContext, error)
	ValidateAPIKey(ctx context.Context, key string) (*auth.AuthContext, error)
	GetMe(ctx context.Context) (*dto.AuthMeResponseModel, error)
	UpdateMySettings(ctx context.Context, req dto.UpdateUserSettingsRequestModel) (*dto.UserSettingsResponseModel, error)
}

// authService implements AuthService
type authService struct {
	userIdentityRepo repository.UserIdentityRepository
	apiKeyRepo       repository.APIKeyRepository
	userRepo         repository.UserRepository
	orgRepo          repository.OrganizationRepository
	userSettingsRepo repository.UserSettingsRepository
	appRepo          repository.ApplicationRepository
	jwtConfig        auth.JWTConfig
	signIn           signin.Settings
	verifier         signin.Verifier
	redeemer         signin.CodeRedeemer
}

// NewAuthService creates a new auth service. verifier checks ID tokens from
// the identity provider and is only used when the sign-in method is OIDC.
// When codes are redeemed on the API, verifier must also be a
// signin.CodeRedeemer.
func NewAuthService(
	userIdentityRepo repository.UserIdentityRepository,
	apiKeyRepo repository.APIKeyRepository,
	userRepo repository.UserRepository,
	orgRepo repository.OrganizationRepository,
	userSettingsRepo repository.UserSettingsRepository,
	appRepo repository.ApplicationRepository,
	jwtSecret string,
	accessTokenDuration time.Duration,
	signIn signin.Settings,
	verifier signin.Verifier,
) AuthService {
	redeemer, _ := verifier.(signin.CodeRedeemer)
	return &authService{
		userIdentityRepo: userIdentityRepo,
		apiKeyRepo:       apiKeyRepo,
		userRepo:         userRepo,
		orgRepo:          orgRepo,
		userSettingsRepo: userSettingsRepo,
		appRepo:          appRepo,
		jwtConfig: auth.JWTConfig{
			Secret:               []byte(jwtSecret),
			AccessTokenDuration:  accessTokenDuration,
			RefreshTokenDuration: signIn.RefreshTokenLifetime,
		},
		signIn:   signIn,
		verifier: verifier,
		redeemer: redeemer,
	}
}

// Config tells the frontend how people sign in to this installation
func (s *authService) Config(ctx context.Context) dto.AuthConfigResponseModel {
	config := dto.AuthConfigResponseModel{SignInMethod: string(s.signIn.Method)}
	if s.signIn.Method == signin.MethodOIDC {
		config.Issuer = s.signIn.Issuer
		config.ClientID = s.signIn.ClientID
		config.Scopes = signin.Scopes
		config.CodeRedemption = string(s.signIn.CodeRedemption)
	}
	return config
}

// Login authenticates a user by password and returns JWT tokens
func (s *authService) Login(ctx context.Context, req dto.LoginRequestModel) (*dto.LoginResponseModel, error) {
	if s.signIn.Method != signin.MethodPassword {
		return nil, apperrors.NewPermissionDeniedError("password sign-in is disabled; sign in through the identity provider")
	}

	identity, err := s.userIdentityRepo.GetPasswordIdentity(ctx, req.Username)
	if err != nil {
		return nil, apperrors.NewUnauthorizedError("invalid username or password")
	}

	if err := auth.VerifyPassword(identity.PasswordHash, req.Password); err != nil {
		return nil, apperrors.NewUnauthorizedError("invalid username or password")
	}

	return s.signInWith(identity)
}

// Exchange signs a person in with an ID token from the identity provider.
// A known identity signs in its user; otherwise the identity is linked to the
// user with the email the provider vouches for. Nobody gets in without a user
// having been created for them first.
func (s *authService) Exchange(ctx context.Context, req dto.ExchangeIDTokenRequestModel) (*dto.LoginResponseModel, error) {
	if s.signIn.Method != signin.MethodOIDC {
		return nil, apperrors.NewPermissionDeniedError("this installation signs in with passwords, not an identity provider")
	}

	return s.signInWithIDToken(ctx, req.IDToken)
}

// ExchangeCode signs a person in with an authorization code, which the API
// redeems at the identity provider with the client secret. Only for
// installations with a secret: public clients' codes must be redeemed by the
// browser. After redemption it is the same as Exchange.
func (s *authService) ExchangeCode(ctx context.Context, req dto.ExchangeCodeRequestModel) (*dto.LoginResponseModel, error) {
	if s.signIn.Method != signin.MethodOIDC {
		return nil, apperrors.NewPermissionDeniedError("this installation signs in with passwords, not an identity provider")
	}
	if s.signIn.CodeRedemption != signin.RedeemOnAPI || s.redeemer == nil {
		return nil, apperrors.NewPermissionDeniedError("this installation has no client secret, so the browser redeems authorization codes; exchange the ID token instead")
	}
	// Only codes issued to the frontend: otherwise anyone could have the API
	// redeem, with its secret, a code issued for some other redirect URI.
	if req.RedirectURI != s.signIn.RedirectURI {
		return nil, apperrors.NewValidationErrorf("redirect_uri must be this installation's frontend origin, %s", s.signIn.RedirectURI)
	}

	rawIDToken, err := s.redeemer.Redeem(ctx, req.Code, req.CodeVerifier, req.RedirectURI)
	if err != nil {
		logger.Warn("Identity provider did not redeem the authorization code", "issuer", s.signIn.Issuer, "error", err)
		return nil, apperrors.NewInvalidTokenError("the identity provider did not redeem the authorization code; sign in again")
	}
	return s.signInWithIDToken(ctx, rawIDToken)
}

// signInWithIDToken verifies an ID token from the identity provider and signs
// in the user its identity belongs to, linking the identity first if it is
// new.
func (s *authService) signInWithIDToken(ctx context.Context, rawIDToken string) (*dto.LoginResponseModel, error) {
	claims, err := s.verifier.Verify(ctx, rawIDToken)
	if err != nil {
		logger.Warn("Rejected ID token", "issuer", s.signIn.Issuer, "error", err)
		return nil, apperrors.NewInvalidTokenError("the ID token is not valid for this installation")
	}

	identity, err := s.userIdentityRepo.GetOIDCIdentity(ctx, s.signIn.Issuer, claims.Subject)
	if ent.IsNotFound(err) {
		identity, err = s.link(ctx, claims)
	}
	if err != nil {
		return nil, err
	}

	return s.signInWith(identity)
}

// link attaches a new identity to the user whose email matches the one the
// identity provider vouches for.
func (s *authService) link(ctx context.Context, claims *signin.IDClaims) (*ent.UserIdentity, error) {
	if claims.Email == "" {
		return nil, apperrors.NewPermissionDeniedError(
			"the identity provider did not share your email address, so you cannot be matched to an invited user")
	}
	email := canonicalEmail(claims.Email)

	switch {
	case claims.EmailVerified != nil && !*claims.EmailVerified:
		return nil, apperrors.NewPermissionDeniedError(fmt.Sprintf(
			"the identity provider says %s is not verified", email))
	case claims.EmailVerified == nil && !s.signIn.TrustUnverifiedEmail:
		return nil, apperrors.NewPermissionDeniedError(fmt.Sprintf(
			"the identity provider does not say whether %s is verified, so it cannot be used to sign you in "+
				"(an administrator can set OIDC_TRUST_UNVERIFIED_EMAIL if the provider only issues verified emails)", email))
	}

	user, err := s.userRepo.GetByEmail(ctx, email)
	if ent.IsNotFound(err) {
		logger.Info("Refused sign-in for an email no user has", "issuer", s.signIn.Issuer, "subject", claims.Subject)
		return nil, apperrors.NewPermissionDeniedError(fmt.Sprintf(
			"no launchbay user has the email %s; ask an administrator to invite you", email))
	}
	if err != nil {
		return nil, err
	}

	_, err = s.userIdentityRepo.CreateOIDCIdentity(ctx, user.ID, s.signIn.Issuer, claims.Subject,
		map[string]interface{}{"email": email})
	if err != nil && !ent.IsConstraintError(err) {
		return nil, fmt.Errorf("failed to link identity: %w", err)
	}
	// On a constraint error a concurrent first sign-in linked it already.
	logger.Info("Linked identity", "issuer", s.signIn.Issuer, "subject", claims.Subject, "user", user.PublicID)

	return s.userIdentityRepo.GetOIDCIdentity(ctx, s.signIn.Issuer, claims.Subject)
}

// signInWith issues tokens for the identity's user
func (s *authService) signInWith(identity *ent.UserIdentity) (*dto.LoginResponseModel, error) {
	user := identity.Edges.User
	if user == nil {
		return nil, fmt.Errorf("user not found")
	}

	// Update last used timestamp (async, don't block on errors)
	go func() {
		_ = s.userIdentityRepo.UpdateLastUsed(context.Background(), identity.ID)
	}()

	return s.issueTokens(user)
}

// issueTokens issues launchbay tokens for a user loaded with its organization
func (s *authService) issueTokens(user *ent.User) (*dto.LoginResponseModel, error) {
	org := user.Edges.Organization
	if org == nil {
		return nil, fmt.Errorf("organization not found")
	}

	accessToken, refreshToken, err := auth.GenerateTokenPair(s.jwtConfig, user.PublicID, org.PublicID, user.Username)
	if err != nil {
		return nil, fmt.Errorf("failed to generate tokens: %w", err)
	}

	return &dto.LoginResponseModel{
		AccessToken:  accessToken,
		RefreshToken: refreshToken,
		ExpiresIn:    int(s.jwtConfig.AccessTokenDuration.Seconds()),
		TokenType:    "Bearer",
	}, nil
}

// RefreshToken generates a new token pair from a refresh token, as long as
// its user still exists: deleting a user ends their sessions at once
func (s *authService) RefreshToken(ctx context.Context, req dto.RefreshTokenRequestModel) (*dto.LoginResponseModel, error) {
	claims, err := auth.ValidateToken(s.jwtConfig, req.RefreshToken, auth.RefreshToken)
	if err != nil {
		return nil, fmt.Errorf("invalid refresh token: %w", err)
	}

	user, err := s.userRepo.GetByPublicIDOnly(ctx, claims.UserID)
	if ent.IsNotFound(err) {
		return nil, errors.New("invalid refresh token: the user no longer exists")
	}
	if err != nil {
		return nil, err
	}

	return s.issueTokens(user)
}

// ValidateToken validates a launchbay access token and returns auth context.
// Tokens from the identity provider are never accepted here; they are
// exchanged for launchbay tokens once, at sign-in.
func (s *authService) ValidateToken(ctx context.Context, tokenString string) (*auth.AuthContext, error) {
	claims, err := auth.ValidateToken(s.jwtConfig, tokenString, auth.AccessToken)
	if err != nil {
		return nil, err
	}

	return &auth.AuthContext{
		AuthType:        auth.AuthTypeUser,
		UserID:          claims.UserID,
		Username:        claims.Username,
		OrganizationID:  claims.OrganizationID,
		IsAuthenticated: true,
	}, nil
}

// ValidateAPIKey validates an API key and returns auth context
func (s *authService) ValidateAPIKey(ctx context.Context, key string) (*auth.AuthContext, error) {
	// Extract prefix from key
	prefix, err := auth.ExtractKeyPrefix(key)
	if err != nil {
		return nil, fmt.Errorf("invalid API key format")
	}

	// Get API key by prefix
	apiKey, err := s.apiKeyRepo.GetByPrefix(ctx, prefix)
	if err != nil {
		return nil, fmt.Errorf("invalid API key")
	}

	// Check if expired
	if !apiKey.ExpiresAt.IsZero() && apiKey.ExpiresAt.Before(time.Now()) {
		return nil, fmt.Errorf("API key has expired")
	}

	// Verify the key hash
	if err := auth.VerifyAPIKey(apiKey.KeyHash, key); err != nil {
		return nil, fmt.Errorf("invalid API key")
	}

	// Update last used timestamp (async, don't block on errors)
	go func() {
		_ = s.apiKeyRepo.UpdateLastUsed(context.Background(), apiKey.ID)
	}()

	// Get organization info
	org := apiKey.Edges.Organization
	if org == nil {
		return nil, fmt.Errorf("organization not found")
	}

	return &auth.AuthContext{
		AuthType:        auth.AuthTypeAPIKey,
		APIKeyID:        apiKey.PublicID,
		APIKeyPrefix:    apiKey.KeyPrefix,
		OrganizationID:  org.PublicID,
		IsAuthenticated: true,
	}, nil
}

// GetMe returns the current user information from context
func (s *authService) GetMe(ctx context.Context) (*dto.AuthMeResponseModel, error) {
	authCtx, err := auth.RequireAuthContext(ctx)
	if err != nil {
		return nil, err
	}

	if authCtx.AuthType != auth.AuthTypeUser {
		return nil, fmt.Errorf("endpoint only available for user authentication")
	}

	// Look up the user to get internal ID for identity query
	user, err := s.userRepo.GetByPublicIDOnly(ctx, authCtx.UserID)
	if err != nil {
		return nil, fmt.Errorf("user not found")
	}

	identities, err := s.userIdentityRepo.GetByUserID(ctx, user.ID)
	if err != nil {
		return nil, fmt.Errorf("failed to load identities: %w", err)
	}

	identityModels := make([]dto.UserIdentityResponseModel, len(identities))
	for i, id := range identities {
		identityModels[i] = dto.UserIdentityResponseModel{
			ID:             id.PublicID,
			Provider:       id.Provider,
			ProviderUserID: id.ProviderUserID,
		}
	}

	// Load user settings (return defaults if none exist)
	settingsModel := dto.UserSettingsResponseModel{
		DateFormat:          "browser",
		ClockFormat:         "browser",
		Timezone:            "browser",
		TimezoneOffsetHours: 0,
		Theme:               "system",
	}
	settings, err := s.userSettingsRepo.GetByUserID(ctx, user.ID)
	if err == nil {
		settingsModel.DateFormat = string(settings.DateFormat)
		settingsModel.ClockFormat = string(settings.ClockFormat)
		settingsModel.Timezone = string(settings.Timezone)
		settingsModel.TimezoneOffsetHours = settings.TimezoneOffsetHours
		settingsModel.Theme = string(settings.Theme)
		settingsModel.DefaultLocation = settings.DefaultLocation
		if settings.DefaultLocation != nil {
			org, orgErr := s.orgRepo.GetByPublicID(ctx, authCtx.OrganizationID)
			if orgErr == nil {
				settingsModel.DefaultLocationMeta = s.resolveDefaultLocationMeta(ctx, settings.DefaultLocation, org.ID)
			}
		}
	}

	return &dto.AuthMeResponseModel{
		UserID:         authCtx.UserID,
		Username:       authCtx.Username,
		Name:           authCtx.Name,
		OrganizationID: authCtx.OrganizationID,
		Identities:     identityModels,
		Settings:       settingsModel,
	}, nil
}

// UpdateMySettings updates the current user's settings
func (s *authService) UpdateMySettings(ctx context.Context, req dto.UpdateUserSettingsRequestModel) (*dto.UserSettingsResponseModel, error) {
	authCtx, err := auth.RequireAuthContext(ctx)
	if err != nil {
		return nil, err
	}

	if authCtx.AuthType != auth.AuthTypeUser {
		return nil, fmt.Errorf("endpoint only available for user authentication")
	}

	user, err := s.userRepo.GetByPublicIDOnly(ctx, authCtx.UserID)
	if err != nil {
		return nil, fmt.Errorf("user not found")
	}

	org, err := s.orgRepo.GetByPublicID(ctx, authCtx.OrganizationID)
	if err != nil {
		return nil, fmt.Errorf("organization not found")
	}

	var update repository.UserSettingsUpdate

	if req.DateFormat != nil {
		df := usersettings.DateFormat(*req.DateFormat)
		if err := usersettings.DateFormatValidator(df); err != nil {
			return nil, fmt.Errorf("invalid date_format: %s", *req.DateFormat)
		}
		update.DateFormat = &df
	}
	if req.ClockFormat != nil {
		cf := usersettings.ClockFormat(*req.ClockFormat)
		if err := usersettings.ClockFormatValidator(cf); err != nil {
			return nil, fmt.Errorf("invalid clock_format: %s", *req.ClockFormat)
		}
		update.ClockFormat = &cf
	}
	if req.Timezone != nil {
		tz := usersettings.Timezone(*req.Timezone)
		if err := usersettings.TimezoneValidator(tz); err != nil {
			return nil, fmt.Errorf("invalid timezone: %s", *req.Timezone)
		}
		update.Timezone = &tz
	}
	if req.TimezoneOffsetHours != nil {
		update.TimezoneOffsetHours = req.TimezoneOffsetHours
	}
	if req.Theme != nil {
		theme := usersettings.Theme(*req.Theme)
		if err := usersettings.ThemeValidator(theme); err != nil {
			return nil, fmt.Errorf("invalid theme: %s", *req.Theme)
		}
		update.Theme = &theme
	}
	if req.DefaultLocation != nil {
		loc := *req.DefaultLocation
		if loc == "" {
			update.ClearDefaultLocation = true
		} else {
			if err := validateDefaultLocation(loc); err != nil {
				return nil, err
			}
			update.DefaultLocation = &loc
		}
	}

	settings, err := s.userSettingsRepo.Upsert(ctx, user.ID, org.ID, update)
	if err != nil {
		return nil, fmt.Errorf("failed to update settings: %w", err)
	}

	return &dto.UserSettingsResponseModel{
		DateFormat:          string(settings.DateFormat),
		ClockFormat:         string(settings.ClockFormat),
		Timezone:            string(settings.Timezone),
		TimezoneOffsetHours: settings.TimezoneOffsetHours,
		Theme:               string(settings.Theme),
		DefaultLocation:     settings.DefaultLocation,
	}, nil
}

func (s *authService) resolveDefaultLocationMeta(ctx context.Context, loc *string, orgInternalID int) *dto.DefaultLocationMetaResponse {
	if loc == nil {
		return nil
	}
	if !strings.HasPrefix(*loc, "app:") {
		return nil
	}
	appIDStr := strings.TrimPrefix(*loc, "app:")
	appID, err := uuid.Parse(appIDStr)
	if err != nil {
		return nil
	}
	app, err := s.appRepo.GetByPublicIDWithGroup(ctx, appID, orgInternalID)
	if err != nil {
		return nil
	}
	group := app.Edges.Applicationgroup
	if group == nil {
		return nil
	}
	return &dto.DefaultLocationMetaResponse{
		ApplicationGroupID: group.PublicID.String(),
	}
}

func validateDefaultLocation(loc string) error {
	validPrefixes := []string{"app-group:", "app:"}
	for _, prefix := range validPrefixes {
		if strings.HasPrefix(loc, prefix) {
			idPart := strings.TrimPrefix(loc, prefix)
			if _, err := uuid.Parse(idPart); err != nil {
				return fmt.Errorf("invalid default_location: invalid id in '%s'", loc)
			}
			return nil
		}
	}
	return fmt.Errorf("invalid default_location: must start with 'app-group:' or 'app:'")
}
