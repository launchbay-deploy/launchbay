package signin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"
)

// IDClaims is what launchbay reads from a verified ID token.
type IDClaims struct {
	Subject string
	Email   string
	// EmailVerified is nil when the token has no email_verified claim.
	EmailVerified *bool
}

// Verifier checks an ID token from the identity provider.
type Verifier interface {
	// Verify checks the token's signature against the provider's published
	// keys, that it was issued by the configured issuer for the configured
	// client ID, and that it has not expired.
	Verify(ctx context.Context, rawIDToken string) (*IDClaims, error)
}

// CodeRedeemer redeems an authorization code at the identity provider's token
// endpoint, as a confidential client. Only used when the installation has a
// client secret; otherwise the browser redeems the code.
type CodeRedeemer interface {
	// Redeem exchanges the code, with the PKCE verifier the frontend created
	// it with, for the provider's ID token. The ID token still has to be
	// verified.
	Redeem(ctx context.Context, code, codeVerifier, redirectURI string) (rawIDToken string, err error)
}

// tokenRequestTimeout bounds the call to the provider's token endpoint.
const tokenRequestTimeout = 15 * time.Second

// oidcVerifier discovers the identity provider on first use rather than at
// construction, so the API starts even while the provider is unreachable; a
// failed discovery is retried on the next sign-in.
type oidcVerifier struct {
	issuer       string
	clientID     string
	clientSecret string

	mu       sync.Mutex
	provider *oidc.Provider
	verifier *oidc.IDTokenVerifier
}

// NewOIDCVerifier returns a Verifier for ID tokens issued by issuer to
// clientID. Keys come from the issuer's discovery document and are refetched
// when a token names a key the verifier has not seen.
func NewOIDCVerifier(issuer, clientID string) Verifier {
	return &oidcVerifier{issuer: issuer, clientID: clientID}
}

// NewOIDCCodeRedeemer returns a Verifier that is also a CodeRedeemer, redeeming
// codes with clientSecret. The two share one discovery of the provider.
func NewOIDCCodeRedeemer(issuer, clientID, clientSecret string) interface {
	Verifier
	CodeRedeemer
} {
	return &oidcVerifier{issuer: issuer, clientID: clientID, clientSecret: clientSecret}
}

func (v *oidcVerifier) Redeem(ctx context.Context, code, codeVerifier, redirectURI string) (string, error) {
	if v.clientSecret == "" {
		return "", errors.New("no client secret is configured, so codes are redeemed by the browser")
	}
	provider, err := v.discover()
	if err != nil {
		return "", err
	}

	config := oauth2.Config{
		ClientID:     v.clientID,
		ClientSecret: v.clientSecret,
		Endpoint:     provider.Endpoint(),
		RedirectURL:  redirectURI,
	}
	ctx = context.WithValue(ctx, oauth2.HTTPClient, &http.Client{Timeout: tokenRequestTimeout})
	token, err := config.Exchange(ctx, code, oauth2.VerifierOption(codeVerifier))
	if err != nil {
		return "", fmt.Errorf("redeeming the authorization code: %w", err)
	}

	rawIDToken, ok := token.Extra("id_token").(string)
	if !ok || rawIDToken == "" {
		return "", errors.New("the identity provider's token response has no ID token")
	}
	return rawIDToken, nil
}

func (v *oidcVerifier) Verify(ctx context.Context, rawIDToken string) (*IDClaims, error) {
	verifier, err := v.idTokenVerifier()
	if err != nil {
		return nil, err
	}

	token, err := verifier.Verify(ctx, rawIDToken)
	if err != nil {
		return nil, err
	}

	var claims struct {
		Email         string        `json:"email"`
		EmailVerified *boolOrString `json:"email_verified"`
	}
	if err := token.Claims(&claims); err != nil {
		return nil, fmt.Errorf("reading ID token claims: %w", err)
	}

	result := &IDClaims{Subject: token.Subject, Email: claims.Email}
	if claims.EmailVerified != nil {
		verified := bool(*claims.EmailVerified)
		result.EmailVerified = &verified
	}
	return result, nil
}

func (v *oidcVerifier) idTokenVerifier() (*oidc.IDTokenVerifier, error) {
	provider, err := v.discover()
	if err != nil {
		return nil, err
	}

	v.mu.Lock()
	defer v.mu.Unlock()
	if v.verifier == nil {
		v.verifier = provider.Verifier(&oidc.Config{ClientID: v.clientID})
	}
	return v.verifier, nil
}

// discover reads the provider's discovery document once, and again after a
// failure.
func (v *oidcVerifier) discover() (*oidc.Provider, error) {
	v.mu.Lock()
	defer v.mu.Unlock()

	if v.provider != nil {
		return v.provider, nil
	}

	// The provider fetches keys with this context for as long as it lives, so
	// it must not be a request's.
	provider, err := oidc.NewProvider(context.Background(), v.issuer)
	if err != nil {
		return nil, fmt.Errorf("discovering identity provider %s: %w", v.issuer, err)
	}
	v.provider = provider
	return provider, nil
}

// boolOrString reads email_verified, which some providers send as the string
// "true" or "false" rather than a boolean.
type boolOrString bool

func (b *boolOrString) UnmarshalJSON(data []byte) error {
	var asBool bool
	if err := json.Unmarshal(data, &asBool); err == nil {
		*b = boolOrString(asBool)
		return nil
	}
	var asString string
	if err := json.Unmarshal(data, &asString); err != nil {
		return fmt.Errorf("email_verified is neither a boolean nor a string: %s", data)
	}
	switch asString {
	case "true":
		*b = true
	case "false":
		*b = false
	default:
		return fmt.Errorf("email_verified is not \"true\" or \"false\": %q", asString)
	}
	return nil
}
