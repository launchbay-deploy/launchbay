package e2e

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"launchbay/ent"
	"launchbay/ent/useridentity"
	"launchbay/internal/auth"
	"launchbay/internal/dto"
	"launchbay/internal/handler"
	"launchbay/internal/repository"
	"launchbay/internal/service"
	"launchbay/internal/signin"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humachi"
	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type signInFixture struct {
	router  http.Handler
	client  *ent.Client
	authSvc service.AuthService
	org     *ent.Organization
}

// setupSignIn serves the authentication routes with the given sign-in
// settings and no auth middleware, the way an anonymous browser reaches them.
func setupSignIn(t *testing.T, settings signin.Settings) *signInFixture {
	t.Helper()

	client, cleanup := SetupTestDB(t)
	t.Cleanup(cleanup)

	var verifier signin.Verifier
	switch {
	case settings.CodeRedemption == signin.RedeemOnAPI:
		verifier = signin.NewOIDCCodeRedeemer(settings.Issuer, settings.ClientID, settings.ClientSecret)
	case settings.Method == signin.MethodOIDC:
		verifier = signin.NewOIDCVerifier(settings.Issuer, settings.ClientID)
	}

	authSvc := service.NewAuthService(
		repository.NewUserIdentityRepository(client),
		repository.NewAPIKeyRepository(client),
		repository.NewUserRepository(client),
		repository.NewOrganizationRepository(client),
		repository.NewUserSettingsRepository(client),
		repository.NewApplicationRepository(client),
		"test-secret", 15*time.Minute,
		settings, verifier,
	)

	router := chi.NewMux()
	api := humachi.New(router, huma.DefaultConfig("LaunchBay API", "0.0.1"))
	handler.NewAuthHandler(authSvc).RegisterRoutes(huma.NewGroup(api, "/api/v1"))

	return &signInFixture{router: router, client: client, authSvc: authSvc, org: CreateTestOrganization(t, client)}
}

func oidcSettings(fi *fakeIssuer) signin.Settings {
	return signin.Settings{
		Method:               signin.MethodOIDC,
		Issuer:               fi.Issuer,
		ClientID:             fi.ClientID,
		CodeRedemption:       signin.RedeemInBrowser,
		RefreshTokenLifetime: 12 * time.Hour,
	}
}

// frontendOrigin is the redirect URI the frontend signs in with, in tests.
const frontendOrigin = "https://launchbay.example.com"

// apiRedemptionSettings are those of an installation with a client secret,
// such as one signing in with Google.
func apiRedemptionSettings(fi *fakeIssuer) signin.Settings {
	s := oidcSettings(fi)
	s.CodeRedemption = signin.RedeemOnAPI
	s.ClientSecret = fi.ClientSecret
	s.RedirectURI = frontendOrigin
	return s
}

func passwordSettings() signin.Settings {
	return signin.Settings{Method: signin.MethodPassword, RefreshTokenLifetime: 7 * 24 * time.Hour}
}

func (f *signInFixture) createUser(t *testing.T, username string, email *string) *ent.User {
	t.Helper()
	u, err := f.client.User.Create().
		SetName(username).
		SetUsername(username).
		SetNillableEmail(email).
		SetOrganizationID(f.org.ID).
		Save(context.Background())
	require.NoError(t, err)
	return u
}

func (f *signInFixture) post(t *testing.T, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	b, err := json.Marshal(body)
	require.NoError(t, err)
	return doRequest(t, f.router, http.MethodPost, "/api/v1"+path, string(b))
}

func (f *signInFixture) exchange(t *testing.T, idToken string) *httptest.ResponseRecorder {
	t.Helper()
	return f.post(t, "/auth/exchange", map[string]string{"id_token": idToken})
}

// exchangeCode hands the API an authorization code to redeem, the way the
// frontend does when the installation has a client secret.
func (f *signInFixture) exchangeCode(t *testing.T, code, codeVerifier, redirectURI string) *httptest.ResponseRecorder {
	t.Helper()
	return f.post(t, "/auth/exchange-code", map[string]string{
		"code": code, "code_verifier": codeVerifier, "redirect_uri": redirectURI,
	})
}

// signedInAs checks the response carries launchbay tokens for user.
func (f *signInFixture) signedInAs(t *testing.T, rec *httptest.ResponseRecorder, user *ent.User) dto.LoginResponseModel {
	t.Helper()
	require.Equal(t, http.StatusOK, rec.Code, "body: %s", rec.Body.String())

	var tokens dto.LoginResponseModel
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &tokens))

	authCtx, err := f.authSvc.ValidateToken(context.Background(), tokens.AccessToken)
	require.NoError(t, err)
	assert.Equal(t, user.PublicID, authCtx.UserID)
	return tokens
}

func (f *signInFixture) oidcIdentities(t *testing.T) []*ent.UserIdentity {
	t.Helper()
	ids, err := f.client.UserIdentity.Query().
		Where(useridentity.Provider("oidc")).
		WithUser().
		All(context.Background())
	require.NoError(t, err)
	return ids
}

func ptr[T any](v T) *T { return &v }

func TestOIDCSignIn(t *testing.T) {
	fi := newFakeIssuer(t, false)
	f := setupSignIn(t, oidcSettings(fi))

	alice := f.createUser(t, "alice", ptr("alice@example.com"))
	f.createUser(t, "bob", ptr("bob@example.com"))

	t.Run("first sign-in links by verified email", func(t *testing.T) {
		rec := f.exchange(t, fi.IDToken(t, "idp|alice", map[string]any{
			"email": "Alice@Example.com", "email_verified": true,
		}))
		f.signedInAs(t, rec, alice)

		ids := f.oidcIdentities(t)
		require.Len(t, ids, 1)
		assert.Equal(t, fi.Issuer, ids[0].Issuer)
		assert.Equal(t, "idp|alice", ids[0].ProviderUserID)
		assert.Equal(t, alice.ID, ids[0].UserID)
	})

	t.Run("second sign-in reuses the identity even if the email changed", func(t *testing.T) {
		rec := f.exchange(t, fi.IDToken(t, "idp|alice", map[string]any{
			"email": "alice@elsewhere.example", "email_verified": true,
		}))
		f.signedInAs(t, rec, alice)
		assert.Len(t, f.oidcIdentities(t), 1)
	})

	t.Run("an email no user has is refused, telling them to get invited", func(t *testing.T) {
		rec := f.exchange(t, fi.IDToken(t, "idp|mallory", map[string]any{
			"email": "mallory@example.com", "email_verified": true,
		}))
		assert.Equal(t, http.StatusForbidden, rec.Code, "body: %s", rec.Body.String())
		assert.Contains(t, rec.Body.String(), "invite")
	})

	t.Run("an email the provider says is unverified never links", func(t *testing.T) {
		rec := f.exchange(t, fi.IDToken(t, "idp|bob", map[string]any{
			"email": "bob@example.com", "email_verified": false,
		}))
		assert.Equal(t, http.StatusForbidden, rec.Code, "body: %s", rec.Body.String())
	})

	t.Run("an email without email_verified does not link by default", func(t *testing.T) {
		rec := f.exchange(t, fi.IDToken(t, "idp|bob", map[string]any{
			"email": "bob@example.com",
		}))
		assert.Equal(t, http.StatusForbidden, rec.Code, "body: %s", rec.Body.String())
	})

	t.Run("a token without an email is refused", func(t *testing.T) {
		rec := f.exchange(t, fi.IDToken(t, "idp|anonymous", nil))
		assert.Equal(t, http.StatusForbidden, rec.Code, "body: %s", rec.Body.String())
	})

	assert.Len(t, f.oidcIdentities(t), 1, "none of the refused sign-ins created an identity")

	otherKey, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)

	for name, token := range map[string]string{
		"wrong issuer":   fi.IDToken(t, "idp|alice", map[string]any{"iss": "https://elsewhere.example.com"}),
		"wrong audience": fi.IDToken(t, "idp|alice", map[string]any{"aud": "some-other-app"}),
		"expired":        fi.IDToken(t, "idp|alice", map[string]any{"exp": time.Now().Add(-time.Minute).Unix()}),
		"unknown key":    fi.IDTokenSignedBy(t, otherKey, "not-a-key-the-issuer-has", "idp|alice"),
		"not a token":    "not-a-jwt",
	} {
		t.Run("rejects a token with "+name, func(t *testing.T) {
			rec := f.exchange(t, token)
			assert.Equal(t, http.StatusUnauthorized, rec.Code, "body: %s", rec.Body.String())
		})
	}
}

func TestOIDCSignInTrustingUnverifiedEmail(t *testing.T) {
	fi := newFakeIssuer(t, false)
	settings := oidcSettings(fi)
	settings.TrustUnverifiedEmail = true
	f := setupSignIn(t, settings)

	erin := f.createUser(t, "erin", ptr("erin@example.com"))
	f.createUser(t, "frank", ptr("frank@example.com"))

	t.Run("an email without email_verified links", func(t *testing.T) {
		rec := f.exchange(t, fi.IDToken(t, "entra|erin", map[string]any{"email": "erin@example.com"}))
		f.signedInAs(t, rec, erin)
	})

	t.Run("an explicit email_verified of false still does not", func(t *testing.T) {
		rec := f.exchange(t, fi.IDToken(t, "entra|frank", map[string]any{
			"email": "frank@example.com", "email_verified": false,
		}))
		assert.Equal(t, http.StatusForbidden, rec.Code, "body: %s", rec.Body.String())
	})
}

// TestOIDCSignInRedeemingCodesOnTheAPI signs in against a provider whose
// token endpoint, like Google's, requires the client secret.
func TestOIDCSignInRedeemingCodesOnTheAPI(t *testing.T) {
	fi := newFakeIssuer(t, false)
	f := setupSignIn(t, apiRedemptionSettings(fi))

	judy := f.createUser(t, "judy", ptr("judy@example.com"))
	judysToken := func(t *testing.T) string {
		return fi.IDToken(t, "google|judy", map[string]any{"email": "judy@example.com", "email_verified": true})
	}
	const verifier = "a-pkce-code-verifier-that-is-long-enough-to-be-valid"

	t.Run("the API redeems the code with the secret and signs the person in", func(t *testing.T) {
		code := fi.IssueCode(t, judysToken(t), verifier, frontendOrigin)
		f.signedInAs(t, f.exchangeCode(t, code, verifier, frontendOrigin), judy)

		ids := f.oidcIdentities(t)
		require.Len(t, ids, 1)
		assert.Equal(t, "google|judy", ids[0].ProviderUserID)
	})

	t.Run("a code redeems once", func(t *testing.T) {
		code := fi.IssueCode(t, judysToken(t), verifier, frontendOrigin)
		f.signedInAs(t, f.exchangeCode(t, code, verifier, frontendOrigin), judy)

		rec := f.exchangeCode(t, code, verifier, frontendOrigin)
		assert.Equal(t, http.StatusUnauthorized, rec.Code, "body: %s", rec.Body.String())
	})

	t.Run("the wrong PKCE verifier is refused by the provider", func(t *testing.T) {
		code := fi.IssueCode(t, judysToken(t), verifier, frontendOrigin)
		rec := f.exchangeCode(t, code, "some-other-verifier-that-is-also-long-enough", frontendOrigin)
		assert.Equal(t, http.StatusUnauthorized, rec.Code, "body: %s", rec.Body.String())
	})

	t.Run("a redirect URI other than the frontend origin is refused before reaching the provider", func(t *testing.T) {
		const elsewhere = "https://attacker.example.com"
		code := fi.IssueCode(t, judysToken(t), verifier, elsewhere)
		before := fi.TokenRequests

		rec := f.exchangeCode(t, code, verifier, elsewhere)
		assert.Equal(t, http.StatusBadRequest, rec.Code, "body: %s", rec.Body.String())
		assert.Equal(t, before, fi.TokenRequests)
	})

	t.Run("the redeemed ID token is still verified", func(t *testing.T) {
		code := fi.IssueCode(t, fi.IDToken(t, "google|judy", map[string]any{
			"email": "judy@example.com", "email_verified": true, "aud": "some-other-client",
		}), verifier, frontendOrigin)
		rec := f.exchangeCode(t, code, verifier, frontendOrigin)
		assert.Equal(t, http.StatusUnauthorized, rec.Code, "body: %s", rec.Body.String())
	})

	t.Run("an installation with the wrong secret cannot redeem", func(t *testing.T) {
		settings := apiRedemptionSettings(fi)
		settings.ClientSecret = "not-the-secret"
		g := setupSignIn(t, settings)

		code := fi.IssueCode(t, judysToken(t), verifier, frontendOrigin)
		rec := g.exchangeCode(t, code, verifier, frontendOrigin)
		assert.Equal(t, http.StatusUnauthorized, rec.Code, "body: %s", rec.Body.String())
		assert.NotContains(t, rec.Body.String(), "not-the-secret")
	})
}

func TestSignInMethodIsExclusive(t *testing.T) {
	t.Run("password sign-in is refused in oidc mode", func(t *testing.T) {
		fi := newFakeIssuer(t, false)
		f := setupSignIn(t, oidcSettings(fi))
		createPasswordUser(t, f, "grace", "correct-horse")

		rec := f.post(t, "/auth/login", map[string]string{"username": "grace", "password": "correct-horse"})
		assert.Equal(t, http.StatusForbidden, rec.Code, "body: %s", rec.Body.String())
	})

	t.Run("the exchange is refused in password mode", func(t *testing.T) {
		fi := newFakeIssuer(t, false)
		f := setupSignIn(t, passwordSettings())
		f.createUser(t, "heidi", ptr("heidi@example.com"))

		rec := f.exchange(t, fi.IDToken(t, "idp|heidi", map[string]any{
			"email": "heidi@example.com", "email_verified": true,
		}))
		assert.Equal(t, http.StatusForbidden, rec.Code, "body: %s", rec.Body.String())
	})

	t.Run("the code exchange is refused in password mode", func(t *testing.T) {
		f := setupSignIn(t, passwordSettings())
		rec := f.exchangeCode(t, "code", "verifier", frontendOrigin)
		assert.Equal(t, http.StatusForbidden, rec.Code, "body: %s", rec.Body.String())
	})

	t.Run("the code exchange is refused in oidc mode without a client secret", func(t *testing.T) {
		fi := newFakeIssuer(t, false)
		f := setupSignIn(t, oidcSettings(fi))
		before := fi.TokenRequests

		rec := f.exchangeCode(t, fi.IssueCode(t, fi.IDToken(t, "idp|x", nil), "verifier", frontendOrigin), "verifier", frontendOrigin)
		assert.Equal(t, http.StatusForbidden, rec.Code, "body: %s", rec.Body.String())
		assert.Equal(t, before, fi.TokenRequests)
	})
}

func createPasswordUser(t *testing.T, f *signInFixture, username, password string) *ent.User {
	t.Helper()
	u := f.createUser(t, username, nil)
	hash, err := auth.HashPassword(password)
	require.NoError(t, err)
	_, err = repository.NewUserIdentityRepository(f.client).Create(context.Background(), u.ID, "password", username, hash, nil)
	require.NoError(t, err)
	return u
}

func TestRefreshRejectsDeletedUser(t *testing.T) {
	f := setupSignIn(t, passwordSettings())
	ivan := createPasswordUser(t, f, "ivan", "correct-horse")

	rec := f.post(t, "/auth/login", map[string]string{"username": "ivan", "password": "correct-horse"})
	tokens := f.signedInAs(t, rec, ivan)

	rec = f.post(t, "/auth/refresh", map[string]string{"refresh_token": tokens.RefreshToken})
	f.signedInAs(t, rec, ivan)

	ctx := context.Background()
	_, err := f.client.UserIdentity.Delete().Where(useridentity.UserID(ivan.ID)).Exec(ctx)
	require.NoError(t, err)
	require.NoError(t, f.client.User.DeleteOne(ivan).Exec(ctx))

	rec = f.post(t, "/auth/refresh", map[string]string{"refresh_token": tokens.RefreshToken})
	assert.Equal(t, http.StatusUnauthorized, rec.Code, "body: %s", rec.Body.String())
}

func TestAuthConfig(t *testing.T) {
	get := func(t *testing.T, f *signInFixture) map[string]any {
		t.Helper()
		rec := doRequest(t, f.router, http.MethodGet, "/api/v1/auth/config", "")
		require.Equal(t, http.StatusOK, rec.Code, "body: %s", rec.Body.String())
		var body map[string]any
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
		return body
	}

	t.Run("password", func(t *testing.T) {
		body := get(t, setupSignIn(t, passwordSettings()))
		assert.Equal(t, "password", body["sign_in_method"])
		assert.NotContains(t, body, "issuer")
		assert.NotContains(t, body, "client_id")
	})

	t.Run("oidc", func(t *testing.T) {
		fi := newFakeIssuer(t, false)
		body := get(t, setupSignIn(t, oidcSettings(fi)))
		assert.Equal(t, "oidc", body["sign_in_method"])
		assert.Equal(t, fi.Issuer, body["issuer"])
		assert.Equal(t, fi.ClientID, body["client_id"])
		assert.Equal(t, []any{"openid", "email", "profile"}, body["scopes"])
		assert.Equal(t, "browser", body["code_redemption"])
	})

	t.Run("oidc with a client secret says so, and never what it is", func(t *testing.T) {
		fi := newFakeIssuer(t, false)
		f := setupSignIn(t, apiRedemptionSettings(fi))
		body := get(t, f)
		assert.Equal(t, "api", body["code_redemption"])

		rec := doRequest(t, f.router, http.MethodGet, "/api/v1/auth/config", "")
		assert.NotContains(t, rec.Body.String(), fi.ClientSecret)
	})
}

// TestAuth0InstallationUpgrade starts an installation configured only with the
// old AUTH0_* variables plus AUTH0_CLIENT_ID, whose users were linked by the
// old per-request Auth0 path, and checks they sign in without relinking.
func TestAuth0InstallationUpgrade(t *testing.T) {
	fi := newFakeIssuer(t, true) // Auth0 issuers end in "/"

	settings, _, err := signin.Resolve(signin.Env{
		Auth0Enabled:  true,
		Auth0Issuer:   fi.Issuer,
		Auth0ClientID: fi.ClientID,
		Auth0JWKSURL:  fi.Issuer + ".well-known/jwks.json",
	})
	require.NoError(t, err)
	require.Equal(t, signin.MethodOIDC, settings.Method)

	f := setupSignIn(t, settings)
	ctx := context.Background()
	identities := repository.NewUserIdentityRepository(f.client)

	// Identities as the old Auth0 path stored them: with and without an Auth0
	// organization suffix. Neither user has an email, so only the identity
	// can sign them in.
	carol := f.createUser(t, "carol", nil)
	_, err = identities.Create(ctx, carol.ID, "auth0", "auth0|carol:org_abc", "",
		map[string]any{"auth0_org_id": "org_abc", "email": "carol@example.com"})
	require.NoError(t, err)
	dave := f.createUser(t, "dave", nil)
	_, err = identities.Create(ctx, dave.ID, "auth0", "google-oauth2|dave", "",
		map[string]any{"auth0_org_id": "", "email": "dave@example.com"})
	require.NoError(t, err)

	// What the API does at startup, twice, as a restart would.
	for range 2 {
		require.NoError(t, identities.AdoptAuth0Identities(ctx, settings.Issuer))
	}

	f.signedInAs(t, f.exchange(t, fi.IDToken(t, "auth0|carol", nil)), carol)
	f.signedInAs(t, f.exchange(t, fi.IDToken(t, "google-oauth2|dave", nil)), dave)
	assert.Len(t, f.oidcIdentities(t), 2, "no new identities were linked")
}

func TestAdoptAuth0IdentitiesRefusesCollisions(t *testing.T) {
	f := setupSignIn(t, passwordSettings())
	ctx := context.Background()
	identities := repository.NewUserIdentityRepository(f.client)

	// The same Auth0 user in two Auth0 organizations, linked to two users.
	judy := f.createUser(t, "judy", nil)
	first, err := identities.Create(ctx, judy.ID, "auth0", "auth0|judy:org_a", "", map[string]any{"auth0_org_id": "org_a"})
	require.NoError(t, err)
	judyAgain := f.createUser(t, "judy2", nil)
	second, err := identities.Create(ctx, judyAgain.ID, "auth0", "auth0|judy:org_b", "", map[string]any{"auth0_org_id": "org_b"})
	require.NoError(t, err)

	err = identities.AdoptAuth0Identities(ctx, "https://tenant.auth0.com/")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "auth0|judy")
	assert.Contains(t, err.Error(), first.PublicID.String())
	assert.Contains(t, err.Error(), second.PublicID.String())

	remaining, err := f.client.UserIdentity.Query().Where(useridentity.Provider("auth0")).Count(ctx)
	require.NoError(t, err)
	assert.Equal(t, 2, remaining, "nothing was rewritten")
}
