package signin

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestResolve(t *testing.T) {
	t.Run("defaults to password", func(t *testing.T) {
		s, warnings, err := Resolve(Env{})
		require.NoError(t, err)
		assert.Equal(t, MethodPassword, s.Method)
		assert.Equal(t, 7*24*time.Hour, s.RefreshTokenLifetime)
		assert.Empty(t, warnings)
	})

	t.Run("OIDC_ISSUER selects oidc", func(t *testing.T) {
		s, warnings, err := Resolve(Env{OIDCIssuer: "https://idp.example.com", OIDCClientID: "client"})
		require.NoError(t, err)
		assert.Equal(t, MethodOIDC, s.Method)
		assert.Equal(t, "https://idp.example.com", s.Issuer)
		assert.Equal(t, "client", s.ClientID)
		assert.Equal(t, 12*time.Hour, s.RefreshTokenLifetime)
		assert.False(t, s.TrustUnverifiedEmail)
		assert.Equal(t, RedeemInBrowser, s.CodeRedemption)
		assert.Empty(t, s.ClientSecret)
		assert.Empty(t, warnings)
	})

	t.Run("a client secret makes the API redeem codes for the frontend's origin", func(t *testing.T) {
		s, warnings, err := Resolve(Env{
			OIDCIssuer:       "https://accounts.google.com",
			OIDCClientID:     "client",
			OIDCClientSecret: " shh ",
			FrontendBaseURL:  "https://launchbay.example.com/some/path/",
		})
		require.NoError(t, err)
		assert.Equal(t, RedeemOnAPI, s.CodeRedemption)
		assert.Equal(t, "shh", s.ClientSecret)
		assert.Equal(t, "https://launchbay.example.com", s.RedirectURI)
		assert.Empty(t, warnings)
	})

	t.Run("a client secret without a usable frontend address is refused", func(t *testing.T) {
		for _, frontend := range []string{"", "launchbay.example.com", "ftp://launchbay.example.com"} {
			_, _, err := Resolve(Env{OIDCIssuer: "https://accounts.google.com", OIDCClientID: "client",
				OIDCClientSecret: "shh", FrontendBaseURL: frontend})
			require.Error(t, err, frontend)
			assert.Contains(t, err.Error(), "FRONTEND_BASE_URL")
			assert.NotContains(t, err.Error(), "shh")
		}
	})

	t.Run("a client secret is ignored, with a warning, in password mode", func(t *testing.T) {
		s, warnings, err := Resolve(Env{OIDCClientSecret: "shh"})
		require.NoError(t, err)
		assert.Equal(t, MethodPassword, s.Method)
		assert.Empty(t, s.ClientSecret)
		assert.Empty(t, s.CodeRedemption)
		require.Len(t, warnings, 1)
		assert.Contains(t, warnings[0], "OIDC_CLIENT_SECRET")
		assert.NotContains(t, warnings[0], "shh")
	})

	t.Run("an explicit method wins", func(t *testing.T) {
		s, _, err := Resolve(Env{SignInMethod: "password", OIDCIssuer: "https://idp.example.com", OIDCClientID: "client"})
		require.NoError(t, err)
		assert.Equal(t, MethodPassword, s.Method)
	})

	t.Run("an unknown method is refused", func(t *testing.T) {
		_, _, err := Resolve(Env{SignInMethod: "saml"})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "SIGN_IN_METHOD")
	})

	t.Run("oidc without an issuer is refused", func(t *testing.T) {
		_, _, err := Resolve(Env{SignInMethod: "oidc", OIDCClientID: "client"})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "OIDC_ISSUER")
	})

	t.Run("oidc without a client ID tells an Auth0 installation what to copy", func(t *testing.T) {
		_, _, err := Resolve(Env{Auth0Enabled: true, Auth0Issuer: "https://tenant.auth0.com/"})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "OIDC_CLIENT_ID")
		assert.Contains(t, err.Error(), "AUTH0_CLIENT_ID")
	})

	t.Run("an Auth0 installation's old variables still work, with deprecation warnings", func(t *testing.T) {
		s, warnings, err := Resolve(Env{
			Auth0Enabled:  true,
			Auth0Issuer:   "https://tenant.auth0.com/",
			Auth0ClientID: "abc123",
			Auth0JWKSURL:  "https://tenant.auth0.com/.well-known/jwks.json",
			Auth0Audience: "https://launchbay.example.com/api",
		})
		require.NoError(t, err)
		assert.Equal(t, MethodOIDC, s.Method)
		assert.Equal(t, "https://tenant.auth0.com/", s.Issuer)
		assert.Equal(t, "abc123", s.ClientID)

		joined := strings.Join(warnings, "\n")
		for _, name := range []string{"AUTH0_ENABLED", "AUTH0_ISSUER", "AUTH0_CLIENT_ID", "AUTH0_JWKS_URL", "AUTH0_AUDIENCE"} {
			assert.Contains(t, joined, name)
		}
	})

	t.Run("AUTH0_ISSUER alone does not select oidc, and says it is ignored", func(t *testing.T) {
		s, warnings, err := Resolve(Env{Auth0Issuer: "https://tenant.auth0.com/"})
		require.NoError(t, err)
		assert.Equal(t, MethodPassword, s.Method)

		// Renaming it to OIDC_ISSUER would switch the installation to oidc,
		// so it must not be suggested.
		joined := strings.Join(warnings, "\n")
		assert.NotContains(t, joined, "use OIDC_ISSUER")
		assert.Contains(t, joined, "AUTH0_ISSUER is ignored")
	})

	t.Run("the OIDC_ variables win over their AUTH0_ aliases", func(t *testing.T) {
		s, _, err := Resolve(Env{
			OIDCIssuer:    "https://new.example.com",
			OIDCClientID:  "new",
			Auth0Issuer:   "https://old.example.com",
			Auth0ClientID: "old",
		})
		require.NoError(t, err)
		assert.Equal(t, "https://new.example.com", s.Issuer)
		assert.Equal(t, "new", s.ClientID)
	})

	t.Run("an explicit refresh lifetime wins in either method", func(t *testing.T) {
		s, _, err := Resolve(Env{OIDCIssuer: "https://idp.example.com", OIDCClientID: "c", RefreshTokenLifetime: time.Hour})
		require.NoError(t, err)
		assert.Equal(t, time.Hour, s.RefreshTokenLifetime)

		s, _, err = Resolve(Env{RefreshTokenLifetime: time.Hour})
		require.NoError(t, err)
		assert.Equal(t, time.Hour, s.RefreshTokenLifetime)
	})

	t.Run("the trust flag is carried through", func(t *testing.T) {
		s, _, err := Resolve(Env{OIDCIssuer: "https://idp.example.com", OIDCClientID: "c", TrustUnverifiedEmail: true})
		require.NoError(t, err)
		assert.True(t, s.TrustUnverifiedEmail)
	})
}
