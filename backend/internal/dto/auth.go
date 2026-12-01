package dto

import "github.com/google/uuid"

// AuthConfigResponseModel tells the frontend how people sign in
type AuthConfigResponseModel struct {
	SignInMethod string   `json:"sign_in_method" enum:"password,oidc" doc:"How people sign in to this installation"`
	Issuer       string   `json:"issuer,omitempty" doc:"The identity provider's issuer, when the sign-in method is oidc"`
	ClientID     string   `json:"client_id,omitempty" doc:"The client ID to sign in with at the identity provider, when the sign-in method is oidc"`
	Scopes       []string `json:"scopes,omitempty" doc:"The scopes to request from the identity provider, when the sign-in method is oidc"`
	// CodeRedemption never carries the client secret, only whether there is one.
	CodeRedemption string `json:"code_redemption,omitempty" enum:"browser,api" doc:"Who redeems the authorization code, when the sign-in method is oidc: browser, which then exchanges the ID token, or api, which the browser hands the code and PKCE verifier to"`
}

// ExchangeIDTokenRequestModel carries an ID token from the identity provider
type ExchangeIDTokenRequestModel struct {
	IDToken string `json:"id_token" minLength:"1" doc:"ID token from the identity provider's authorization code flow"`
}

// ExchangeCodeRequestModel carries an authorization code for the API to
// redeem at the identity provider
type ExchangeCodeRequestModel struct {
	Code         string `json:"code" minLength:"1" doc:"Authorization code the identity provider redirected back with"`
	CodeVerifier string `json:"code_verifier" minLength:"1" doc:"The PKCE code verifier the authorization request was made with"`
	RedirectURI  string `json:"redirect_uri" minLength:"1" doc:"The redirect URI the authorization request was made with; must be the installation's frontend origin"`
}

// LoginRequestModel represents the request body for user login
type LoginRequestModel struct {
	Username string `json:"username" minLength:"1" doc:"Username for authentication"`
	Password string `json:"password" minLength:"1" doc:"Password for authentication"`
}

// LoginResponseModel represents the response for successful login
type LoginResponseModel struct {
	AccessToken  string `json:"access_token" doc:"JWT access token for API requests"`
	RefreshToken string `json:"refresh_token" doc:"JWT refresh token for obtaining new access tokens"`
	ExpiresIn    int    `json:"expires_in" doc:"Access token expiration time in seconds"`
	TokenType    string `json:"token_type" doc:"Token type, always 'Bearer'"`
}

// RefreshTokenRequestModel represents the request body for token refresh
type RefreshTokenRequestModel struct {
	RefreshToken string `json:"refresh_token" minLength:"1" doc:"Refresh token obtained from login"`
}

// UserIdentityResponseModel represents a linked authentication identity
type UserIdentityResponseModel struct {
	ID             uuid.UUID `json:"id" doc:"Identity public ID"`
	Provider       string    `json:"provider" doc:"How this identity proves who the user is: password, or oidc for an identity at the identity provider"`
	ProviderUserID string    `json:"provider_user_id" doc:"User ID at the provider"`
}

// AuthMeResponseModel represents the current user information
type AuthMeResponseModel struct {
	UserID         uuid.UUID                   `json:"user_id" doc:"User's public ID"`
	Username       string                      `json:"username" doc:"Username"`
	Name           string                      `json:"name" doc:"Display name"`
	OrganizationID uuid.UUID                   `json:"organization_id" doc:"Organization public ID"`
	Identities     []UserIdentityResponseModel `json:"identities" doc:"Linked authentication identities"`
	Settings       UserSettingsResponseModel   `json:"settings" doc:"User settings"`
}

// CreateAPIKeyRequestModel represents the request to create a new API key
type CreateAPIKeyRequestModel struct {
	Name      string  `json:"name" minLength:"1" doc:"User-friendly name for the API key"`
	ExpiresAt *string `json:"expires_at,omitempty" doc:"Optional expiration time in ISO8601 format"`
}

// CreateAPIKeyResponseModel represents the response when creating an API key
// The full key is only returned once upon creation
type CreateAPIKeyResponseModel struct {
	ID        uuid.UUID `json:"id" doc:"API key public ID"`
	Name      string    `json:"name" doc:"User-friendly name"`
	Key       string    `json:"key" doc:"Full API key - ONLY shown on creation, store securely"`
	KeyPrefix string    `json:"key_prefix" doc:"First 8 characters for identification"`
	CreatedAt string    `json:"created_at" doc:"Creation timestamp in ISO8601 format"`
	ExpiresAt *string   `json:"expires_at,omitempty" doc:"Expiration timestamp in ISO8601 format"`
}

// APIKeyDetailResponseModel represents a single API key (without the actual key)
type APIKeyDetailResponseModel struct {
	ID         uuid.UUID `json:"id" doc:"API key public ID"`
	Name       string    `json:"name" doc:"User-friendly name"`
	KeyPrefix  string    `json:"key_prefix" doc:"First 8 characters for identification"`
	IsActive   bool      `json:"is_active" doc:"Whether the key is active"`
	CreatedAt  string    `json:"created_at" doc:"Creation timestamp in ISO8601 format"`
	LastUsedAt *string   `json:"last_used_at,omitempty" doc:"Last usage timestamp in ISO8601 format"`
	ExpiresAt  *string   `json:"expires_at,omitempty" doc:"Expiration timestamp in ISO8601 format"`
}

// APIKeyListResponseModel represents a list of API keys
type APIKeyListResponseModel struct {
	ID         uuid.UUID `json:"id" doc:"API key public ID"`
	Name       string    `json:"name" doc:"User-friendly name"`
	KeyPrefix  string    `json:"key_prefix" doc:"First 8 characters for identification"`
	IsActive   bool      `json:"is_active" doc:"Whether the key is active"`
	CreatedAt  string    `json:"created_at" doc:"Creation timestamp in ISO8601 format"`
	LastUsedAt *string   `json:"last_used_at,omitempty" doc:"Last usage timestamp in ISO8601 format"`
	ExpiresAt  *string   `json:"expires_at,omitempty" doc:"Expiration timestamp in ISO8601 format"`
}
