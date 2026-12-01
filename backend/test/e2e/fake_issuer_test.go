package e2e

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/require"
)

// fakeIssuer is an in-process OIDC identity provider: it serves a discovery
// document and a JWKS, and signs ID tokens the way a real provider would. Its
// token endpoint, like Google's for a Web application client, redeems codes
// only with the client secret and the PKCE verifier.
type fakeIssuer struct {
	Issuer       string
	ClientID     string
	ClientSecret string
	key          *rsa.PrivateKey

	mu    sync.Mutex
	codes map[string]issuedCode
	// TokenRequests counts requests to the token endpoint, redeemed or not.
	TokenRequests int
}

// issuedCode is what an authorization code was issued for.
type issuedCode struct {
	idToken       string
	codeChallenge string
	redirectURI   string
}

const fakeIssuerKID = "fake-issuer-key"

// newFakeIssuer starts a fake identity provider. With trailingSlash, its
// issuer ends in "/", as Auth0's does.
func newFakeIssuer(t *testing.T, trailingSlash bool) *fakeIssuer {
	t.Helper()

	key, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)

	f := &fakeIssuer{ClientID: "launchbay-spa", ClientSecret: "fake-issuer-secret", key: key, codes: map[string]issuedCode{}}

	mux := http.NewServeMux()
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	f.Issuer = srv.URL
	if trailingSlash {
		f.Issuer += "/"
	}
	base := strings.TrimSuffix(f.Issuer, "/")

	writeJSON := func(w http.ResponseWriter, v any) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(v)
	}
	mux.HandleFunc("/.well-known/openid-configuration", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{
			"issuer":                                f.Issuer,
			"authorization_endpoint":                base + "/authorize",
			"token_endpoint":                        base + "/oauth/token",
			"jwks_uri":                              base + "/jwks",
			"end_session_endpoint":                  base + "/logout",
			"response_types_supported":              []string{"code"},
			"subject_types_supported":               []string{"public"},
			"id_token_signing_alg_values_supported": []string{"RS256"},
		})
	})
	mux.HandleFunc("/jwks", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{
			"keys": []map[string]any{{
				"kid": fakeIssuerKID,
				"kty": "RSA",
				"alg": "RS256",
				"use": "sig",
				"n":   base64.RawURLEncoding.EncodeToString(key.PublicKey.N.Bytes()),
				"e":   base64.RawURLEncoding.EncodeToString(big.NewInt(int64(key.PublicKey.E)).Bytes()),
			}},
		})
	})
	mux.HandleFunc("POST /oauth/token", f.redeem)

	return f
}

// IssueCode issues an authorization code, as the provider does when it
// redirects back to redirectURI, that redeems for idToken with the PKCE
// verifier codeVerifier. Codes redeem once.
func (f *fakeIssuer) IssueCode(t *testing.T, idToken, codeVerifier, redirectURI string) string {
	t.Helper()
	code := rand.Text()
	f.mu.Lock()
	defer f.mu.Unlock()
	f.codes[code] = issuedCode{idToken: idToken, codeChallenge: pkceChallenge(codeVerifier), redirectURI: redirectURI}
	return code
}

func pkceChallenge(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

// redeem is the token endpoint. It accepts the client credentials either in
// the Authorization header or in the form, as RFC 6749 allows.
func (f *fakeIssuer) redeem(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.TokenRequests++

	tokenError := func(status int, code, description string) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": code, "error_description": description})
	}

	if err := r.ParseForm(); err != nil {
		tokenError(http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	clientID, clientSecret, ok := r.BasicAuth()
	if !ok {
		clientID, clientSecret = r.PostForm.Get("client_id"), r.PostForm.Get("client_secret")
	}
	if clientSecret == "" {
		tokenError(http.StatusBadRequest, "invalid_request", "client_secret is missing.")
		return
	}
	if clientID != f.ClientID || clientSecret != f.ClientSecret {
		tokenError(http.StatusUnauthorized, "invalid_client", "The OAuth client was not found.")
		return
	}
	if r.PostForm.Get("grant_type") != "authorization_code" {
		tokenError(http.StatusBadRequest, "unsupported_grant_type", "")
		return
	}

	issued, found := f.codes[r.PostForm.Get("code")]
	delete(f.codes, r.PostForm.Get("code"))
	if !found || issued.redirectURI != r.PostForm.Get("redirect_uri") ||
		issued.codeChallenge != pkceChallenge(r.PostForm.Get("code_verifier")) {
		tokenError(http.StatusBadRequest, "invalid_grant", "Bad Request")
		return
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"access_token": "provider-access-token",
		"token_type":   "Bearer",
		"expires_in":   3599,
		"id_token":     issued.idToken,
	})
}

// IDToken signs an ID token for sub. Claims in overrides replace the
// defaults (a valid, unexpired token for this issuer and client); a nil value
// removes the claim.
func (f *fakeIssuer) IDToken(t *testing.T, sub string, overrides map[string]any) string {
	t.Helper()
	return f.sign(t, fakeIssuerKID, f.key, sub, overrides)
}

// IDTokenSignedBy signs an ID token with another key under another key ID,
// as a token from somewhere else would be.
func (f *fakeIssuer) IDTokenSignedBy(t *testing.T, key *rsa.PrivateKey, kid, sub string) string {
	t.Helper()
	return f.sign(t, kid, key, sub, nil)
}

func (f *fakeIssuer) sign(t *testing.T, kid string, key *rsa.PrivateKey, sub string, overrides map[string]any) string {
	t.Helper()

	now := time.Now()
	claims := jwt.MapClaims{
		"iss": f.Issuer,
		"aud": f.ClientID,
		"sub": sub,
		"iat": now.Unix(),
		"exp": now.Add(time.Hour).Unix(),
	}
	for k, v := range overrides {
		if v == nil {
			delete(claims, k)
		} else {
			claims[k] = v
		}
	}

	token := jwt.NewWithClaims(jwt.SigningMethodRS256, claims)
	token.Header["kid"] = kid
	signed, err := token.SignedString(key)
	require.NoError(t, err)
	return signed
}
