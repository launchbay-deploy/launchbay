// Package signin decides how people sign in to an installation: its sign-in
// method and, for OIDC, the identity provider it trusts (see the Sign-in
// section of CONTEXT.md and adr/authentication/oidc-sign-in.md).
package signin

import (
	"fmt"
	"net/url"
	"strings"
	"time"
)

// Method is an installation's sign-in method. There is exactly one.
type Method string

const (
	MethodPassword Method = "password"
	MethodOIDC     Method = "oidc"
)

// Default refresh token lifetimes. OIDC sessions are shorter because
// disabling someone at the identity provider only takes effect in launchbay
// once their refresh token expires.
const (
	defaultPasswordRefreshLifetime = 7 * 24 * time.Hour
	defaultOIDCRefreshLifetime     = 12 * time.Hour
)

// CodeRedemption is who redeems the authorization code at the identity
// provider's token endpoint.
type CodeRedemption string

const (
	// RedeemInBrowser: the frontend redeems the code itself, as a public
	// client. What Entra ID's single-page-application registrations, Auth0 and
	// Keycloak expect, and the default.
	RedeemInBrowser CodeRedemption = "browser"
	// RedeemOnAPI: the frontend hands the code to the API, which redeems it
	// with the client secret. For providers such as Google whose token
	// endpoint requires a secret, which must not reach the browser.
	RedeemOnAPI CodeRedemption = "api"
)

// Scopes are the scopes the frontend requests from the identity provider.
var Scopes = []string{"openid", "email", "profile"}

// Env holds the raw sign-in configuration as read from the environment.
type Env struct {
	SignInMethod     string
	OIDCIssuer       string
	OIDCClientID     string
	OIDCClientSecret string
	// FrontendBaseURL is where the frontend is served. With a client secret,
	// its origin is the only redirect URI the API redeems codes for.
	FrontendBaseURL      string
	TrustUnverifiedEmail bool
	// RefreshTokenLifetime is zero when not configured.
	RefreshTokenLifetime time.Duration

	// Deprecated names from when Auth0 was the only identity provider.
	Auth0Enabled  bool
	Auth0Issuer   string
	Auth0ClientID string
	Auth0JWKSURL  string
	Auth0Audience string
}

// Settings is the resolved sign-in configuration.
type Settings struct {
	Method Method
	// Issuer and ClientID are set when Method is MethodOIDC.
	Issuer   string
	ClientID string
	// CodeRedemption is set when Method is MethodOIDC.
	CodeRedemption CodeRedemption
	// ClientSecret and RedirectURI are set when CodeRedemption is
	// RedeemOnAPI. ClientSecret is never logged or returned by the API.
	ClientSecret string
	RedirectURI  string
	// TrustUnverifiedEmail allows linking by an email the identity provider
	// does not state is verified (Entra ID sends no email_verified claim). An
	// explicit email_verified of false never links.
	TrustUnverifiedEmail bool
	RefreshTokenLifetime time.Duration
}

// Resolve turns the environment into Settings. The warnings name deprecated
// variables in use; the error explains a configuration the API must not start
// with.
func Resolve(env Env) (Settings, []string, error) {
	var warnings []string
	warn := func(format string, args ...any) {
		warnings = append(warnings, fmt.Sprintf(format, args...))
	}

	var method Method
	switch env.SignInMethod {
	case "":
		method = MethodPassword
		if env.OIDCIssuer != "" || env.Auth0Enabled {
			method = MethodOIDC
		}
	case string(MethodPassword), string(MethodOIDC):
		method = Method(env.SignInMethod)
	default:
		return Settings{}, nil, fmt.Errorf("SIGN_IN_METHOD must be %q or %q, got %q", MethodPassword, MethodOIDC, env.SignInMethod)
	}

	// The AUTH0_ names are aliases only when they are in effect: in password
	// mode, suggesting OIDC_ISSUER would switch the installation to oidc.
	issuer, clientID := env.OIDCIssuer, env.OIDCClientID
	for _, alias := range []struct {
		old, replacement, value string
		target                  *string
	}{
		{"AUTH0_ISSUER", "OIDC_ISSUER", env.Auth0Issuer, &issuer},
		{"AUTH0_CLIENT_ID", "OIDC_CLIENT_ID", env.Auth0ClientID, &clientID},
	} {
		switch {
		case alias.value == "":
		case method == MethodPassword:
			warn("%s is ignored because the sign-in method is password", alias.old)
		case *alias.target == "":
			*alias.target = alias.value
			warn("%s is deprecated; use %s", alias.old, alias.replacement)
		default:
			warn("%s is ignored because %s is set", alias.old, alias.replacement)
		}
	}
	if env.Auth0Enabled {
		warn("AUTH0_ENABLED is deprecated; use SIGN_IN_METHOD=oidc")
	}
	if env.Auth0JWKSURL != "" {
		warn("AUTH0_JWKS_URL is ignored; keys are found through the issuer's discovery document")
	}
	if env.Auth0Audience != "" {
		warn("AUTH0_AUDIENCE is ignored; ID tokens are checked against the client ID")
	}

	settings := Settings{Method: method, RefreshTokenLifetime: env.RefreshTokenLifetime}

	if method == MethodOIDC {
		if issuer == "" {
			return Settings{}, warnings, fmt.Errorf("sign-in method is oidc but OIDC_ISSUER is not set")
		}
		if clientID == "" {
			return Settings{}, warnings, fmt.Errorf("sign-in method is oidc but OIDC_CLIENT_ID is not set. " +
				"If you are upgrading an Auth0 installation, copy the frontend's AUTH0_CLIENT_ID to the API")
		}
		settings.Issuer = issuer
		settings.ClientID = clientID
		settings.TrustUnverifiedEmail = env.TrustUnverifiedEmail

		settings.CodeRedemption = RedeemInBrowser
		if secret := strings.TrimSpace(env.OIDCClientSecret); secret != "" {
			redirectURI, err := frontendOrigin(env.FrontendBaseURL)
			if err != nil {
				return Settings{}, warnings, fmt.Errorf("OIDC_CLIENT_SECRET is set, so the API redeems sign-in codes for the frontend's address, "+
					"but FRONTEND_BASE_URL is not usable: %w", err)
			}
			settings.CodeRedemption = RedeemOnAPI
			settings.ClientSecret = secret
			settings.RedirectURI = redirectURI
		}
	} else if env.OIDCClientSecret != "" {
		warn("OIDC_CLIENT_SECRET is ignored because the sign-in method is password")
	}

	if settings.RefreshTokenLifetime == 0 {
		settings.RefreshTokenLifetime = defaultPasswordRefreshLifetime
		if method == MethodOIDC {
			settings.RefreshTokenLifetime = defaultOIDCRefreshLifetime
		}
	}

	return settings, warnings, nil
}

// frontendOrigin is the redirect URI the frontend signs in with: its origin,
// scheme and host, with no path and no trailing slash. That is what the
// frontend sends as redirect_uri, and what the identity provider has
// registered.
func frontendOrigin(frontendBaseURL string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(frontendBaseURL))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", fmt.Errorf("%q is not an absolute http or https URL", frontendBaseURL)
	}
	return u.Scheme + "://" + u.Host, nil
}
