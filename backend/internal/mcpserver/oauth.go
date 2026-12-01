package mcpserver

import (
	"encoding/json"
	"errors"
	"html"
	"net/http"

	"launchbay/internal/logger"
	"launchbay/internal/service"

	sdkauth "github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/oauthex"
)

// maxRequestBody bounds registration and token request bodies.
const maxRequestBody = 64 << 10

func protectedResourceMetadataHandler(s service.OAuthSettings) http.Handler {
	return sdkauth.ProtectedResourceMetadataHandler(&oauthex.ProtectedResourceMetadata{
		Resource:               s.ResourceURL(),
		AuthorizationServers:   []string{s.PublicURL},
		ScopesSupported:        service.SupportedScopes,
		BearerMethodsSupported: []string{"header"},
		ResourceName:           "launchbay",
	})
}

// authServerMetadata is the authorization-server metadata document (RFC
// 8414), limited to what launchbay supports.
type authServerMetadata struct {
	Issuer                            string   `json:"issuer"`
	AuthorizationEndpoint             string   `json:"authorization_endpoint"`
	TokenEndpoint                     string   `json:"token_endpoint"`
	RegistrationEndpoint              string   `json:"registration_endpoint"`
	ScopesSupported                   []string `json:"scopes_supported"`
	ResponseTypesSupported            []string `json:"response_types_supported"`
	GrantTypesSupported               []string `json:"grant_types_supported"`
	TokenEndpointAuthMethodsSupported []string `json:"token_endpoint_auth_methods_supported"`
	CodeChallengeMethodsSupported     []string `json:"code_challenge_methods_supported"`
}

var grantTypes = []string{"authorization_code", "refresh_token"}

func authServerMetadataHandler(s service.OAuthSettings) http.Handler {
	doc := authServerMetadata{
		Issuer:                            s.PublicURL,
		AuthorizationEndpoint:             s.PublicURL + AuthorizePath,
		TokenEndpoint:                     s.PublicURL + TokenPath,
		RegistrationEndpoint:              s.PublicURL + RegisterPath,
		ScopesSupported:                   service.SupportedScopes,
		ResponseTypesSupported:            []string{"code"},
		GrantTypesSupported:               grantTypes,
		TokenEndpointAuthMethodsSupported: []string{"none"},
		CodeChallengeMethodsSupported:     []string{"S256"},
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		writeJSON(w, http.StatusOK, doc)
	})
}

type authorizationServer struct {
	oauth service.OAuthService
}

// clientRegistrationRequest is the subset of RFC 7591 client metadata
// launchbay reads. Everything else a client sends is ignored.
type clientRegistrationRequest struct {
	ClientName   string   `json:"client_name"`
	RedirectURIs []string `json:"redirect_uris"`
}

type clientRegistrationResponse struct {
	ClientID                string   `json:"client_id"`
	ClientIDIssuedAt        int64    `json:"client_id_issued_at"`
	ClientName              string   `json:"client_name"`
	RedirectURIs            []string `json:"redirect_uris"`
	GrantTypes              []string `json:"grant_types"`
	ResponseTypes           []string `json:"response_types"`
	TokenEndpointAuthMethod string   `json:"token_endpoint_auth_method"`
}

// register handles Dynamic Client Registration (RFC 7591). Every client is a
// public client: launchbay issues no client secrets and relies on PKCE.
func (a *authorizationServer) register(w http.ResponseWriter, r *http.Request) {
	var req clientRegistrationRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxRequestBody)).Decode(&req); err != nil {
		writeOAuthError(w, http.StatusBadRequest, &service.OAuthError{Code: "invalid_client_metadata", Description: "the body must be a JSON object"})
		return
	}

	app, err := a.oauth.RegisterClient(r.Context(), service.ClientRegistration{
		ClientName:   req.ClientName,
		RedirectURIs: req.RedirectURIs,
	})
	if err != nil {
		a.fail(w, err)
		return
	}

	writeJSON(w, http.StatusCreated, clientRegistrationResponse{
		ClientID:                app.PublicID.String(),
		ClientIDIssuedAt:        app.CreatedAt.Unix(),
		ClientName:              app.Name,
		RedirectURIs:            app.RedirectUris,
		GrantTypes:              grantTypes,
		ResponseTypes:           []string{"code"},
		TokenEndpointAuthMethod: "none",
	})
}

// authorize handles the authorization endpoint. A valid request is stored
// and the browser is sent to the SPA's consent screen.
func (a *authorizationServer) authorize(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	consentURL, err := a.oauth.Authorize(r.Context(), service.AuthorizeParams{
		ResponseType:        q.Get("response_type"),
		ClientID:            q.Get("client_id"),
		RedirectURI:         q.Get("redirect_uri"),
		Scope:               q.Get("scope"),
		State:               q.Get("state"),
		CodeChallenge:       q.Get("code_challenge"),
		CodeChallengeMethod: q.Get("code_challenge_method"),
		Resource:            q.Get("resource"),
	})
	if err != nil {
		var authErr *service.AuthorizeError
		if !errors.As(err, &authErr) {
			logger.Error("Authorization request failed", "error", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		if redirect := authErr.Redirect(); redirect != "" {
			http.Redirect(w, r, redirect, http.StatusFound)
			return
		}
		writeErrorPage(w, &authErr.OAuthError)
		return
	}
	http.Redirect(w, r, consentURL, http.StatusFound)
}

// token handles the token endpoint.
func (a *authorizationServer) token(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxRequestBody)
	if err := r.ParseForm(); err != nil {
		writeOAuthError(w, http.StatusBadRequest, &service.OAuthError{Code: "invalid_request", Description: "the body must be form-encoded"})
		return
	}

	switch grantType := r.PostForm.Get("grant_type"); grantType {
	case "authorization_code":
		res, err := a.oauth.ExchangeCode(r.Context(), service.CodeExchange{
			Code:         r.PostForm.Get("code"),
			ClientID:     r.PostForm.Get("client_id"),
			RedirectURI:  r.PostForm.Get("redirect_uri"),
			CodeVerifier: r.PostForm.Get("code_verifier"),
			Resource:     r.PostForm.Get("resource"),
		})
		if err != nil {
			a.fail(w, err)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Pragma", "no-cache")
		writeJSON(w, http.StatusOK, res)
	case "refresh_token":
		res, err := a.oauth.Refresh(r.Context(), service.RefreshExchange{
			RefreshToken: r.PostForm.Get("refresh_token"),
			ClientID:     r.PostForm.Get("client_id"),
			Scope:        r.PostForm.Get("scope"),
			Resource:     r.PostForm.Get("resource"),
		})
		if err != nil {
			a.fail(w, err)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Pragma", "no-cache")
		writeJSON(w, http.StatusOK, res)
	default:
		writeOAuthError(w, http.StatusBadRequest, &service.OAuthError{Code: "unsupported_grant_type", Description: "grant_type must be authorization_code or refresh_token"})
	}
}

func (a *authorizationServer) fail(w http.ResponseWriter, err error) {
	var oauthErr *service.OAuthError
	if errors.As(err, &oauthErr) {
		writeOAuthError(w, http.StatusBadRequest, oauthErr)
		return
	}
	logger.Error("OAuth request failed", "error", err)
	writeOAuthError(w, http.StatusInternalServerError, &service.OAuthError{Code: "server_error", Description: "internal error"})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeOAuthError(w http.ResponseWriter, status int, e *service.OAuthError) {
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, status, map[string]string{"error": e.Code, "error_description": e.Description})
}

// writeErrorPage shows an authorization error to the person in the browser,
// for errors that must not be redirected to the client.
func writeErrorPage(w http.ResponseWriter, e *service.OAuthError) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusBadRequest)
	_, _ = w.Write([]byte("<!doctype html><title>launchbay: cannot connect</title>" +
		"<h1>This app cannot connect to launchbay</h1><p>" + html.EscapeString(e.Description) +
		"</p><p><code>" + html.EscapeString(e.Code) + "</code></p>"))
}
