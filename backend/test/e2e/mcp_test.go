package e2e

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"launchbay/ent"
	apiroutes "launchbay/internal/api"
	"launchbay/internal/auth"
	"launchbay/internal/config"
	"launchbay/internal/handler"
	"launchbay/internal/mcpserver"
	appmiddleware "launchbay/internal/middleware"
	"launchbay/internal/repository"
	"launchbay/internal/secrets"
	"launchbay/internal/service"
	"launchbay/internal/signin"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humachi"
	"github.com/go-chi/chi/v5"
	sdkauth "github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/modelcontextprotocol/go-sdk/oauthex"
	"github.com/rs/cors"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/oauth2"
)

const (
	mcpJWTSecret   = "test-secret"
	mcpSPAURL      = "http://spa.example"
	mcpRedirectURI = "http://127.0.0.1:33418/callback"
)

// mcpFixture is the API served over HTTP the way cmd/api wires it, with the
// real auth middleware, org scoping, route table, MCP mount and CORS, so that
// tests talk to it the way Claude and the SPA do.
type mcpFixture struct {
	srv    *httptest.Server
	client *ent.Client
	alpha  *tenant
	beta   *tenant
}

// mcpFixtureVersion is the version the fixture's installation reports.
const mcpFixtureVersion = "1.4.0-test"

func setupMCP(t *testing.T, enabled bool) *mcpFixture {
	t.Helper()

	client, cleanup := SetupTestDB(t)
	t.Cleanup(cleanup)

	// The public URL is the server's own, so it must exist before the router
	// that advertises it.
	var h http.Handler
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { h.ServeHTTP(w, r) }))
	t.Cleanup(srv.Close)

	cfg := &config.Config{
		MCPEnabled:         enabled,
		FrontendBaseURL:    mcpSPAURL,
		JWTSecret:          mcpJWTSecret,
		CORSAllowedOrigins: mcpSPAURL,
	}
	if enabled {
		cfg.APIPublicURL = srv.URL
	}

	orgRepo := repository.NewOrganizationRepository(client)
	userRepo := repository.NewUserRepository(client)
	appRepo := repository.NewApplicationRepository(client)
	appGroupRepo := repository.NewApplicationGroupRepository(client)

	authSvc := service.NewAuthService(
		repository.NewUserIdentityRepository(client),
		repository.NewAPIKeyRepository(client),
		userRepo, orgRepo,
		repository.NewUserSettingsRepository(client),
		appRepo,
		mcpJWTSecret, 15*time.Minute,
		signin.Settings{Method: signin.MethodPassword, RefreshTokenLifetime: time.Hour}, nil,
	)
	appGroupSvc := service.NewApplicationGroupService(appGroupRepo, orgRepo)
	dimGroupRepo := repository.NewDimensionGroupRepository(client)
	currentVersionRepo := repository.NewApplicationCurrentVersionRepository(client)
	versionRepo := repository.NewVersionRepository(client)
	deployRepo := repository.NewDeployRepository(client)
	appSvc := service.NewApplicationService(appRepo, appGroupRepo, dimGroupRepo, orgRepo,
		currentVersionRepo, versionRepo, deployRepo, nil)
	deploySvc := service.NewDeployService(deployRepo, versionRepo, appRepo, appGroupRepo, orgRepo, dimGroupRepo,
		repository.NewSatelliteRepository(client), repository.NewSatelliteJobRepository(client), currentVersionRepo,
		repository.NewDeployStepRepository(client), userRepo,
		service.NewStepSequenceSchemaService(service.NewStepTypeRegistryService(repository.NewStepTypeRegistryRepository(client), orgRepo)),
		nil, nil)

	var oauthSvc service.OAuthService
	if settings, ok := mcpserver.SettingsFromConfig(cfg); ok {
		oauthSvc = service.NewOAuthService(repository.NewOAuthRepository(client), userRepo, orgRepo, settings)
	}

	router := chi.NewMux()
	router.Use(appmiddleware.AuthMiddleware(authSvc))

	api := humachi.New(router, apiroutes.NewHumaConfig("LaunchBay API", "0.0.1"))
	v1 := huma.NewGroup(api, apiroutes.V1Prefix)
	v1.UseMiddleware(appmiddleware.OrgScopeMiddleware(api))

	handlers := apiroutes.NilHandlers()
	handlers.Auth = handler.NewAuthHandler(authSvc)
	handlers.Installation = handler.NewInstallationHandler(mcpFixtureVersion, oauthSvc)
	handlers.ApplicationGroup = handler.NewApplicationGroupHandler(appGroupSvc)
	handlers.OAuthConsent = handler.NewOAuthConsentHandler(oauthSvc)
	handlers.User = handler.NewUserHandler(service.NewUserService(userRepo, orgRepo))
	handlers.Deploy = handler.NewDeployHandler(deploySvc)
	rolloutSvc := service.NewRolloutService(repository.NewRolloutRepository(client), orgRepo, appGroupRepo, appRepo, versionRepo, userRepo, deploySvc)
	handlers.Rollout = handler.NewRolloutHandler(rolloutSvc)
	dimGroupSvc := service.NewDimensionGroupService(dimGroupRepo, orgRepo)
	handlers.DimensionGroup = handler.NewDimensionGroupHandler(dimGroupSvc)
	reassignSvc := service.NewDimensionGroupReassignService(orgRepo, appGroupRepo, appRepo, dimGroupRepo, deployRepo, currentVersionRepo, appSvc)
	handlers.Reassign = handler.NewDimensionGroupReassignHandler(reassignSvc)
	handlers.InvalidDeploys = handler.NewInvalidDeploysHandler(service.NewInvalidDeploysService(orgRepo, appGroupRepo, appRepo, deployRepo))
	openValueSvc := service.NewOpenValueService(orgRepo, appGroupRepo, appRepo, currentVersionRepo, repository.NewOpenValueRepository(client))
	handlers.OpenValues = handler.NewOpenValueHandler(openValueSvc)
	deployFreezeSvc := service.NewDeployFreezeService(orgRepo, appGroupRepo, appRepo, repository.NewDeployFreezeRepository(client))
	handlers.DeployFreezes = handler.NewDeployFreezeHandler(deployFreezeSvc)
	// A database backend with a throwaway key, so tests can store a secret
	// and check that its value never reaches a connected app.
	ring, err := secrets.NewKeyRing("v1:"+base64.StdEncoding.EncodeToString(make([]byte, 32)), "")
	require.NoError(t, err)
	registry, err := secrets.NewRegistry(secrets.BuiltInTypes(secrets.NewDatabaseBackend(repository.NewSecretValueRepository(client), ring)), nil)
	require.NoError(t, err)
	secretSvc := service.NewSecretService(
		repository.NewSecretRepository(client), orgRepo, repository.NewOrganizationBackendRepository(client),
		appGroupRepo, appRepo, dimGroupRepo, repository.NewSatelliteJobRepository(client),
		service.NewStepTypeRegistryService(repository.NewStepTypeRegistryRepository(client), orgRepo), registry)
	stepTypeSvc := service.NewStepTypeRegistryService(repository.NewStepTypeRegistryRepository(client), orgRepo)
	handlers.StepTypeRegistry = handler.NewStepTypeRegistryHandler(stepTypeSvc)
	schemaSvc := service.NewStepSequenceSchemaService(stepTypeSvc)
	stepSequenceSvc := service.NewStepSequenceService(appSvc, schemaSvc, secretSvc)
	handlers.Application = handler.NewApplicationHandler(appSvc, schemaSvc, stepSequenceSvc)
	handlers.Secret = handler.NewSecretHandler(secretSvc)
	targetVariablesSvc := service.NewTargetVariablesService(orgRepo, appGroupRepo, appRepo, secretSvc)
	handlers.TargetVariables = handler.NewTargetVariablesHandler(targetVariablesSvc)
	apiroutes.Register(api, v1, handlers)

	mcpserver.Mount(router, mcpserver.Dependencies{
		OAuth:            oauthSvc,
		Applications:     appSvc,
		StepSequences:    stepSequenceSvc,
		StepTypes:        stepTypeSvc,
		TargetVariables:  targetVariablesSvc,
		ApplicationGroup: appGroupSvc,
		DimensionGroups:  dimGroupSvc,
		Reassign:         reassignSvc,
		Versions:         service.NewVersionService(versionRepo, appRepo, appGroupRepo, orgRepo, currentVersionRepo),
		Deploys:          deploySvc,
		Rollouts:         rolloutSvc,
		DeployLogs:       service.NewDeployLogService(orgRepo, appGroupRepo, appRepo, deployRepo, repository.NewDeployLogRepository(client)),
		DeployTargets:    service.NewDeployTargetService(orgRepo, appRepo),
		OpenValues:       openValueSvc,
		DeployFreezes:    deployFreezeSvc,
		Version:          mcpFixtureVersion,
	})

	configured := cors.New(cors.Options{
		AllowedOrigins:   cfg.CORSOrigins(),
		AllowedMethods:   []string{"GET", "POST", "PUT", "PATCH", "DELETE", "OPTIONS"},
		AllowedHeaders:   []string{"Authorization", "Content-Type", "If-Match"},
		ExposedHeaders:   []string{"ETag"},
		AllowCredentials: true,
	}).Handler(router)
	h = mcpserver.WithOpenCORS(configured, router)

	return &mcpFixture{
		srv:    srv,
		client: client,
		alpha:  createTenant(t, client, "alpha"),
		beta:   createTenant(t, client, "beta"),
	}
}

func (f *mcpFixture) mcpURL() string { return f.srv.URL + "/mcp" }

// userToken is the session token the SPA holds for a signed-in user.
func (f *mcpFixture) userToken(t *testing.T, tn *tenant) string {
	t.Helper()
	token, err := auth.GenerateToken(auth.JWTConfig{Secret: []byte(mcpJWTSecret)},
		tn.user.PublicID, tn.org.PublicID, tn.user.Username, auth.AccessToken, 15*time.Minute)
	require.NoError(t, err)
	return token
}

func (f *mcpFixture) apiKey(t *testing.T, tn *tenant) string {
	t.Helper()
	key, prefix, hash, err := auth.GenerateAPIKey()
	require.NoError(t, err)
	_, err = repository.NewAPIKeyRepository(f.client).Create(context.Background(), tn.org.ID, "ci", hash, prefix, nil, nil)
	require.NoError(t, err)
	return key
}

// do sends a request without following redirects, as a client inspecting the
// response would.
func (f *mcpFixture) do(t *testing.T, method, path string, headers map[string]string, body io.Reader) *http.Response {
	t.Helper()
	target := path
	if !strings.HasPrefix(path, "http") {
		target = f.srv.URL + path
	}
	req, err := http.NewRequest(method, target, body)
	require.NoError(t, err)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	c := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := c.Do(req)
	require.NoError(t, err)
	t.Cleanup(func() { resp.Body.Close() })
	return resp
}

func decodeJSON[T any](t *testing.T, resp *http.Response) T {
	t.Helper()
	var v T
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&v))
	return v
}

func bearer(token string) map[string]string {
	return map[string]string{"Authorization": "Bearer " + token}
}

// conditionalJSON is the headers of a JSON write that names etag, as the
// GUI sends it.
func conditionalJSON(token, etag string) map[string]string {
	headers := bearer(token)
	headers["Content-Type"] = "application/json"
	headers["If-Match"] = quoted(etag)
	return headers
}

func (f *mcpFixture) register(t *testing.T, name string) string {
	t.Helper()
	body, _ := json.Marshal(map[string]any{
		"client_name":                name,
		"redirect_uris":              []string{mcpRedirectURI},
		"token_endpoint_auth_method": "none",
		"grant_types":                []string{"authorization_code", "refresh_token"},
	})
	resp := f.do(t, http.MethodPost, "/oauth/register", map[string]string{"Content-Type": "application/json"}, strings.NewReader(string(body)))
	require.Equal(t, http.StatusCreated, resp.StatusCode)
	reg := decodeJSON[map[string]any](t, resp)
	clientID, _ := reg["client_id"].(string)
	require.NotEmpty(t, clientID)
	return clientID
}

type pendingAuthorization struct {
	requestID string
	verifier  string
	state     string
}

func (f *mcpFixture) authorizeParams(clientID, challenge, state, scope string) url.Values {
	return url.Values{
		"response_type":         {"code"},
		"client_id":             {clientID},
		"redirect_uri":          {mcpRedirectURI},
		"scope":                 {scope},
		"state":                 {state},
		"code_challenge":        {challenge},
		"code_challenge_method": {"S256"},
		"resource":              {f.mcpURL()},
	}
}

// startAuthorization sends the browser to /oauth/authorize and follows it as
// far as the consent screen.
func (f *mcpFixture) startAuthorization(t *testing.T, clientID, scope string) pendingAuthorization {
	t.Helper()
	verifier := oauth2.GenerateVerifier()
	state := oauth2.GenerateVerifier()[:16]
	resp := f.do(t, http.MethodGet, "/oauth/authorize?"+
		f.authorizeParams(clientID, oauth2.S256ChallengeFromVerifier(verifier), state, scope).Encode(), nil, nil)
	require.Equal(t, http.StatusFound, resp.StatusCode)

	consent, err := url.Parse(resp.Header.Get("Location"))
	require.NoError(t, err)
	require.Equal(t, mcpSPAURL+"/oauth/consent", consent.Scheme+"://"+consent.Host+consent.Path)
	requestID := consent.Query().Get("request")
	require.NotEmpty(t, requestID)
	return pendingAuthorization{requestID: requestID, verifier: verifier, state: state}
}

// decide calls a consent operation as the SPA does for a signed-in user.
func (f *mcpFixture) decide(t *testing.T, token, requestID, decision string, body any) *http.Response {
	t.Helper()
	b, _ := json.Marshal(body)
	headers := bearer(token)
	headers["Content-Type"] = "application/json"
	return f.do(t, http.MethodPost, "/api/v1/auth/authorization-requests/"+requestID+"/"+decision, headers, strings.NewReader(string(b)))
}

// approve approves as tn's user and returns the code from the redirect back
// to the connected app.
func (f *mcpFixture) approve(t *testing.T, tn *tenant, p pendingAuthorization, scopes []string) string {
	t.Helper()
	resp := f.decide(t, f.userToken(t, tn), p.requestID, "approve", map[string]any{"scopes": scopes})
	require.Equal(t, http.StatusOK, resp.StatusCode)
	redirect, err := url.Parse(decodeJSON[map[string]string](t, resp)["redirect_to"])
	require.NoError(t, err)
	assert.Equal(t, mcpRedirectURI, redirect.Scheme+"://"+redirect.Host+redirect.Path)
	assert.Equal(t, p.state, redirect.Query().Get("state"))
	code := redirect.Query().Get("code")
	require.NotEmpty(t, code)
	return code
}

func (f *mcpFixture) exchange(t *testing.T, clientID, code, verifier string) (int, map[string]any) {
	t.Helper()
	form := url.Values{
		"grant_type":    {"authorization_code"},
		"code":          {code},
		"client_id":     {clientID},
		"redirect_uri":  {mcpRedirectURI},
		"code_verifier": {verifier},
		"resource":      {f.mcpURL()},
	}
	resp := f.do(t, http.MethodPost, "/oauth/token",
		map[string]string{"Content-Type": "application/x-www-form-urlencoded"}, strings.NewReader(form.Encode()))
	return resp.StatusCode, decodeJSON[map[string]any](t, resp)
}

// connect runs the whole flow for tn's user and returns an access token.
func (f *mcpFixture) connect(t *testing.T, tn *tenant, clientID string) string {
	t.Helper()
	access, _ := f.connectTokens(t, tn, clientID)
	return access
}

// connectTokens runs the whole flow for tn's user and returns the access and
// refresh tokens.
func (f *mcpFixture) connectTokens(t *testing.T, tn *tenant, clientID string) (access, refresh string) {
	t.Helper()
	return f.connectTokensWithScopes(t, tn, clientID, service.ScopeRead)
}

// connectTokensWithScopes runs the whole flow for tn's user, asking for and
// approving scopes, and returns the access and refresh tokens.
func (f *mcpFixture) connectTokensWithScopes(t *testing.T, tn *tenant, clientID string, scopes ...string) (access, refresh string) {
	t.Helper()
	p := f.startAuthorization(t, clientID, strings.Join(scopes, " "))
	code := f.approve(t, tn, p, scopes)
	status, tokens := f.exchange(t, clientID, code, p.verifier)
	require.Equal(t, http.StatusOK, status, "%v", tokens)
	return tokens["access_token"].(string), tokens["refresh_token"].(string)
}

type bearerTransport struct{ token string }

func (b bearerTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+b.token)
	return http.DefaultTransport.RoundTrip(r)
}

// mcpSession connects the go-sdk MCP client to /mcp with an access token.
func (f *mcpFixture) mcpSession(t *testing.T, token string) (*mcp.ClientSession, error) {
	t.Helper()
	client := mcp.NewClient(&mcp.Implementation{Name: "e2e", Version: "1"}, nil)
	session, err := client.Connect(context.Background(), &mcp.StreamableClientTransport{
		Endpoint:   f.mcpURL(),
		HTTPClient: &http.Client{Transport: bearerTransport{token: token}},
		MaxRetries: -1,
	}, nil)
	if err == nil {
		t.Cleanup(func() { session.Close() })
	}
	return session, err
}

type listedApplications struct {
	Applications []struct {
		ID               string `json:"id"`
		Name             string `json:"name"`
		ApplicationGroup string `json:"application_group"`
	} `json:"applications"`
}

func listApplications(t *testing.T, session *mcp.ClientSession) listedApplications {
	t.Helper()
	res, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: "list_applications"})
	require.NoError(t, err)
	require.False(t, res.IsError, "tool error: %v", res.Content)
	b, err := json.Marshal(res.StructuredContent)
	require.NoError(t, err)
	var out listedApplications
	require.NoError(t, json.Unmarshal(b, &out))
	return out
}

// mcpStatus is the HTTP status of a bare MCP initialize request made with
// headers.
func (f *mcpFixture) mcpStatus(t *testing.T, headers map[string]string) int {
	t.Helper()
	all := map[string]string{"Content-Type": "application/json", "Accept": "application/json, text/event-stream"}
	for k, v := range headers {
		all[k] = v
	}
	resp := f.do(t, http.MethodPost, "/mcp", all, strings.NewReader(
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"e2e","version":"1"}}}`))
	return resp.StatusCode
}

func TestMCP_Discovery(t *testing.T) {
	f := setupMCP(t, true)

	t.Run("an unauthenticated /mcp request is challenged towards the resource metadata", func(t *testing.T) {
		resp := f.do(t, http.MethodPost, "/mcp", map[string]string{"Content-Type": "application/json"}, strings.NewReader(`{}`))
		assert.Equal(t, http.StatusUnauthorized, resp.StatusCode)
		challenges, err := oauthex.ParseWWWAuthenticate(resp.Header.Values("WWW-Authenticate"))
		require.NoError(t, err)
		require.NotEmpty(t, challenges)
		assert.Equal(t, "bearer", challenges[0].Scheme)
		assert.Equal(t, f.srv.URL+"/.well-known/oauth-protected-resource/mcp", challenges[0].Params["resource_metadata"])
	})

	t.Run("protected resource metadata names the MCP server and launchbay as its authorization server", func(t *testing.T) {
		for _, path := range []string{"/.well-known/oauth-protected-resource/mcp", "/.well-known/oauth-protected-resource"} {
			resp := f.do(t, http.MethodGet, path, nil, nil)
			require.Equal(t, http.StatusOK, resp.StatusCode, path)
			prm := decodeJSON[oauthex.ProtectedResourceMetadata](t, resp)
			assert.Equal(t, f.mcpURL(), prm.Resource)
			assert.Equal(t, []string{f.srv.URL}, prm.AuthorizationServers)
			assert.ElementsMatch(t, []string{"read", "deploy", "configure"}, prm.ScopesSupported)
		}
	})

	t.Run("authorization server metadata advertises the endpoints under API_PUBLIC_URL", func(t *testing.T) {
		resp := f.do(t, http.MethodGet, "/.well-known/oauth-authorization-server", nil, nil)
		require.Equal(t, http.StatusOK, resp.StatusCode)
		asm := decodeJSON[map[string]any](t, resp)
		assert.Equal(t, f.srv.URL, asm["issuer"])
		assert.Equal(t, f.srv.URL+"/oauth/authorize", asm["authorization_endpoint"])
		assert.Equal(t, f.srv.URL+"/oauth/token", asm["token_endpoint"])
		assert.Equal(t, f.srv.URL+"/oauth/register", asm["registration_endpoint"])
		assert.ElementsMatch(t, []any{"read", "deploy", "configure"}, asm["scopes_supported"])
		assert.ElementsMatch(t, []any{"authorization_code", "refresh_token"}, asm["grant_types_supported"])
		assert.Equal(t, []any{"S256"}, asm["code_challenge_methods_supported"])
		assert.Equal(t, []any{"none"}, asm["token_endpoint_auth_methods_supported"])
		assert.Equal(t, []any{"code"}, asm["response_types_supported"])
	})

	t.Run("the metadata, registration and token endpoints answer any origin", func(t *testing.T) {
		for _, path := range []string{"/.well-known/oauth-authorization-server", "/.well-known/oauth-protected-resource/mcp", "/oauth/register", "/oauth/token"} {
			resp := f.do(t, http.MethodOptions, path, map[string]string{
				"Origin":                         "https://claude.ai",
				"Access-Control-Request-Method":  "POST",
				"Access-Control-Request-Headers": "content-type",
			}, nil)
			assert.Equal(t, "*", resp.Header.Get("Access-Control-Allow-Origin"), path)
		}
	})

	t.Run("the rest of the API still follows CORS_ALLOWED_ORIGINS", func(t *testing.T) {
		resp := f.do(t, http.MethodOptions, "/api/v1/auth/me", map[string]string{
			"Origin":                        "https://claude.ai",
			"Access-Control-Request-Method": "GET",
		}, nil)
		assert.Empty(t, resp.Header.Get("Access-Control-Allow-Origin"))
	})
}

func TestMCP_Registration(t *testing.T) {
	f := setupMCP(t, true)

	t.Run("registers a connected app and returns a client id", func(t *testing.T) {
		resp := f.do(t, http.MethodPost, "/oauth/register", map[string]string{"Content-Type": "application/json"},
			strings.NewReader(`{"client_name":"Claude","redirect_uris":["https://claude.ai/api/mcp/auth_callback"]}`))
		require.Equal(t, http.StatusCreated, resp.StatusCode)
		reg := decodeJSON[map[string]any](t, resp)
		assert.NotEmpty(t, reg["client_id"])
		assert.Equal(t, "Claude", reg["client_name"])
		assert.Equal(t, "none", reg["token_endpoint_auth_method"])
		assert.Equal(t, []any{"https://claude.ai/api/mcp/auth_callback"}, reg["redirect_uris"])
	})

	for name, body := range map[string]string{
		"no redirect uris":         `{"client_name":"Claude"}`,
		"a javascript redirect":    `{"client_name":"x","redirect_uris":["javascript:alert(1)"]}`,
		"a relative redirect":      `{"client_name":"x","redirect_uris":["/callback"]}`,
		"a body that is not JSON":  `not json`,
		"a redirect with fragment": `{"client_name":"x","redirect_uris":["https://example.com/cb#frag"]}`,
	} {
		t.Run("refuses "+name, func(t *testing.T) {
			resp := f.do(t, http.MethodPost, "/oauth/register", map[string]string{"Content-Type": "application/json"}, strings.NewReader(body))
			assert.Equal(t, http.StatusBadRequest, resp.StatusCode)
			assert.NotEmpty(t, decodeJSON[map[string]string](t, resp)["error"])
		})
	}
}

func TestMCP_Authorize(t *testing.T) {
	f := setupMCP(t, true)
	clientID := f.register(t, "Claude")
	challenge := oauth2.S256ChallengeFromVerifier(oauth2.GenerateVerifier())

	authorize := func(t *testing.T, mutate func(url.Values)) *http.Response {
		params := f.authorizeParams(clientID, challenge, "xyz", "read")
		mutate(params)
		return f.do(t, http.MethodGet, "/oauth/authorize?"+params.Encode(), nil, nil)
	}

	// Errors about the client or redirect URI are shown, never redirected.
	for name, mutate := range map[string]func(url.Values){
		"an unknown client":         func(p url.Values) { p.Set("client_id", "00000000-0000-0000-0000-000000000000") },
		"a malformed client id":     func(p url.Values) { p.Set("client_id", "claude") },
		"a mismatched redirect uri": func(p url.Values) { p.Set("redirect_uri", "https://attacker.example/cb") },
	} {
		t.Run("shows an error for "+name, func(t *testing.T) {
			resp := authorize(t, mutate)
			assert.Equal(t, http.StatusBadRequest, resp.StatusCode)
			assert.Empty(t, resp.Header.Get("Location"))
		})
	}

	// Anything else goes back to the client as an OAuth error.
	for name, tc := range map[string]struct {
		mutate func(url.Values)
		error  string
	}{
		"a missing PKCE challenge": {func(p url.Values) { p.Del("code_challenge"); p.Del("code_challenge_method") }, "invalid_request"},
		"a plain PKCE challenge":   {func(p url.Values) { p.Set("code_challenge_method", "plain") }, "invalid_request"},
		"a missing resource":       {func(p url.Values) { p.Del("resource") }, "invalid_target"},
		"another resource":         {func(p url.Values) { p.Set("resource", "https://elsewhere.example/mcp") }, "invalid_target"},
		"an unknown scope":         {func(p url.Values) { p.Set("scope", "read admin") }, "invalid_scope"},
		"another response type":    {func(p url.Values) { p.Set("response_type", "token") }, "unsupported_response_type"},
	} {
		t.Run("redirects with an error for "+name, func(t *testing.T) {
			resp := authorize(t, tc.mutate)
			require.Equal(t, http.StatusFound, resp.StatusCode)
			loc, err := url.Parse(resp.Header.Get("Location"))
			require.NoError(t, err)
			assert.Equal(t, mcpRedirectURI, loc.Scheme+"://"+loc.Host+loc.Path)
			assert.Equal(t, tc.error, loc.Query().Get("error"))
			assert.Equal(t, "xyz", loc.Query().Get("state"))
		})
	}

	t.Run("a valid request goes to the SPA consent route", func(t *testing.T) {
		resp := authorize(t, func(url.Values) {})
		require.Equal(t, http.StatusFound, resp.StatusCode)
		loc, err := url.Parse(resp.Header.Get("Location"))
		require.NoError(t, err)
		assert.Equal(t, mcpSPAURL+"/oauth/consent", loc.Scheme+"://"+loc.Host+loc.Path)
		assert.NotEmpty(t, loc.Query().Get("request"))
	})
}

func TestMCP_Consent(t *testing.T) {
	f := setupMCP(t, true)
	clientID := f.register(t, "Claude Desktop")
	alphaToken := f.userToken(t, f.alpha)

	t.Run("a signed-in user reads the pending request", func(t *testing.T) {
		p := f.startAuthorization(t, clientID, "read deploy")
		resp := f.do(t, http.MethodGet, "/api/v1/auth/authorization-requests/"+p.requestID, bearer(alphaToken), nil)
		require.Equal(t, http.StatusOK, resp.StatusCode)

		var req struct {
			ConnectedApp struct {
				ID   string `json:"id"`
				Name string `json:"name"`
			} `json:"connected_app"`
			Organization struct {
				ID   string `json:"id"`
				Name string `json:"name"`
			} `json:"organization"`
			RequestedScopes []string `json:"requested_scopes"`
		}
		require.NoError(t, json.NewDecoder(resp.Body).Decode(&req))
		assert.Equal(t, "Claude Desktop", req.ConnectedApp.Name)
		assert.Equal(t, clientID, req.ConnectedApp.ID)
		assert.Equal(t, f.alpha.org.PublicID.String(), req.Organization.ID)
		assert.Equal(t, "alpha", req.Organization.Name)
		assert.ElementsMatch(t, []string{"read", "deploy"}, req.RequestedScopes)
	})

	t.Run("reading it needs a signed-in user", func(t *testing.T) {
		p := f.startAuthorization(t, clientID, "read")
		path := "/api/v1/auth/authorization-requests/" + p.requestID
		assert.Equal(t, http.StatusUnauthorized, f.do(t, http.MethodGet, path, nil, nil).StatusCode)
		assert.Equal(t, http.StatusForbidden, f.do(t, http.MethodGet, path,
			map[string]string{"X-API-Key": f.apiKey(t, f.alpha)}, nil).StatusCode)
	})

	t.Run("approving with read redirects back with a code, once", func(t *testing.T) {
		p := f.startAuthorization(t, clientID, "read")
		f.approve(t, f.alpha, p, []string{"read"})

		again := f.decide(t, alphaToken, p.requestID, "approve", map[string]any{})
		assert.Equal(t, http.StatusNotFound, again.StatusCode)
		read := f.do(t, http.MethodGet, "/api/v1/auth/authorization-requests/"+p.requestID, bearer(alphaToken), nil)
		assert.Equal(t, http.StatusNotFound, read.StatusCode)
	})

	t.Run("a scope that was not requested cannot be granted", func(t *testing.T) {
		p := f.startAuthorization(t, clientID, "read")
		resp := f.decide(t, alphaToken, p.requestID, "approve", map[string]any{"scopes": []string{"read", "deploy"}})
		assert.Equal(t, http.StatusUnprocessableEntity, resp.StatusCode)
	})

	t.Run("denying redirects back with access_denied", func(t *testing.T) {
		p := f.startAuthorization(t, clientID, "read")
		resp := f.decide(t, alphaToken, p.requestID, "deny", nil)
		require.Equal(t, http.StatusOK, resp.StatusCode)
		redirect, err := url.Parse(decodeJSON[map[string]string](t, resp)["redirect_to"])
		require.NoError(t, err)
		assert.Equal(t, mcpRedirectURI, redirect.Scheme+"://"+redirect.Host+redirect.Path)
		assert.Equal(t, "access_denied", redirect.Query().Get("error"))
		assert.Equal(t, p.state, redirect.Query().Get("state"))
		assert.Empty(t, redirect.Query().Get("code"))
	})

	t.Run("an unknown request is not found", func(t *testing.T) {
		resp := f.do(t, http.MethodGet, "/api/v1/auth/authorization-requests/00000000-0000-0000-0000-000000000000", bearer(alphaToken), nil)
		assert.Equal(t, http.StatusNotFound, resp.StatusCode)
	})
}

func TestMCP_TokenExchange(t *testing.T) {
	f := setupMCP(t, true)
	clientID := f.register(t, "Claude")

	p := f.startAuthorization(t, clientID, "read")
	code := f.approve(t, f.alpha, p, nil)

	t.Run("a wrong verifier fails", func(t *testing.T) {
		status, body := f.exchange(t, clientID, code, oauth2.GenerateVerifier())
		assert.Equal(t, http.StatusBadRequest, status)
		assert.Equal(t, "invalid_grant", body["error"])
	})

	t.Run("another client cannot use the code", func(t *testing.T) {
		status, body := f.exchange(t, f.register(t, "Other"), code, p.verifier)
		assert.Equal(t, http.StatusBadRequest, status)
		assert.Equal(t, "invalid_grant", body["error"])
	})

	for name, redirectURI := range map[string]string{
		"a missing redirect uri fails":   "",
		"a different redirect uri fails": "https://attacker.example/cb",
	} {
		t.Run(name, func(t *testing.T) {
			form := url.Values{
				"grant_type":    {"authorization_code"},
				"code":          {code},
				"client_id":     {clientID},
				"code_verifier": {p.verifier},
				"resource":      {f.mcpURL()},
			}
			if redirectURI != "" {
				form.Set("redirect_uri", redirectURI)
			}
			resp := f.do(t, http.MethodPost, "/oauth/token",
				map[string]string{"Content-Type": "application/x-www-form-urlencoded"}, strings.NewReader(form.Encode()))
			assert.Equal(t, http.StatusBadRequest, resp.StatusCode)
			assert.Equal(t, "invalid_grant", decodeJSON[map[string]any](t, resp)["error"])
		})
	}

	var accessToken string
	t.Run("the right verifier gets an access and a refresh token", func(t *testing.T) {
		status, body := f.exchange(t, clientID, code, p.verifier)
		require.Equal(t, http.StatusOK, status, "%v", body)
		assert.Equal(t, "Bearer", body["token_type"])
		assert.EqualValues(t, 3600, body["expires_in"])
		assert.Equal(t, "read", body["scope"])
		assert.NotEmpty(t, body["refresh_token"])
		accessToken, _ = body["access_token"].(string)
		require.NotEmpty(t, accessToken)
		assert.Equal(t, http.StatusOK, f.mcpStatus(t, bearer(accessToken)))
	})

	t.Run("a code cannot be used twice, and reusing it ends the grant", func(t *testing.T) {
		status, body := f.exchange(t, clientID, code, p.verifier)
		assert.Equal(t, http.StatusBadRequest, status)
		assert.Equal(t, "invalid_grant", body["error"])
		assert.Equal(t, http.StatusUnauthorized, f.mcpStatus(t, bearer(accessToken)))
	})

	t.Run("an unknown code fails", func(t *testing.T) {
		status, body := f.exchange(t, clientID, "not-a-code", p.verifier)
		assert.Equal(t, http.StatusBadRequest, status)
		assert.Equal(t, "invalid_grant", body["error"])
	})
}

// TestMCP_ConnectAsClaudeDoes drives the whole flow with the go-sdk's own
// OAuth client: challenge, discovery, registration, authorization, consent
// (as the SPA would do it), code exchange, then tools.
func TestMCP_ConnectAsClaudeDoes(t *testing.T) {
	f := setupMCP(t, true)
	alphaToken := f.userToken(t, f.alpha)

	noRedirects := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

	// The browser half: follow /oauth/authorize to the consent screen,
	// approve there as the signed-in user, and hand the code back.
	fetcher := func(ctx context.Context, args *sdkauth.AuthorizationArgs) (*sdkauth.AuthorizationResult, error) {
		resp, err := noRedirects.Get(args.URL)
		if err != nil {
			return nil, err
		}
		resp.Body.Close()
		require.Equal(t, http.StatusFound, resp.StatusCode)
		consent, err := url.Parse(resp.Header.Get("Location"))
		require.NoError(t, err)

		decision := f.decide(t, alphaToken, consent.Query().Get("request"), "approve", map[string]any{"scopes": []string{"read"}})
		require.Equal(t, http.StatusOK, decision.StatusCode)
		back, err := url.Parse(decodeJSON[map[string]string](t, decision)["redirect_to"])
		require.NoError(t, err)
		return &sdkauth.AuthorizationResult{Code: back.Query().Get("code"), State: back.Query().Get("state")}, nil
	}

	oauthHandler, err := sdkauth.NewAuthorizationCodeHandler(&sdkauth.AuthorizationCodeHandlerConfig{
		DynamicClientRegistrationConfig: &sdkauth.DynamicClientRegistrationConfig{
			Metadata: &oauthex.ClientRegistrationMetadata{
				ClientName:   "Claude (e2e)",
				RedirectURIs: []string{mcpRedirectURI},
			},
		},
		AuthorizationCodeFetcher: fetcher,
	})
	require.NoError(t, err)

	client := mcp.NewClient(&mcp.Implementation{Name: "e2e", Version: "1"}, nil)
	session, err := client.Connect(context.Background(), &mcp.StreamableClientTransport{
		Endpoint:     f.mcpURL(),
		OAuthHandler: oauthHandler,
		MaxRetries:   -1,
	}, nil)
	require.NoError(t, err)
	defer session.Close()

	tools, err := session.ListTools(context.Background(), nil)
	require.NoError(t, err)
	idx := slices.IndexFunc(tools.Tools, func(tool *mcp.Tool) bool { return tool.Name == "list_applications" })
	require.GreaterOrEqual(t, idx, 0, "list_applications is listed")
	require.NotNil(t, tools.Tools[idx].Annotations)
	assert.True(t, tools.Tools[idx].Annotations.ReadOnlyHint)

	apps := listApplications(t, session)
	require.Len(t, apps.Applications, 1)
	assert.Equal(t, "app-alpha", apps.Applications[0].Name)
	assert.Equal(t, "group-alpha", apps.Applications[0].ApplicationGroup)
	assert.NotEmpty(t, apps.Applications[0].ID)
}

func TestMCP_OrgIsolation(t *testing.T) {
	f := setupMCP(t, true)
	clientID := f.register(t, "Claude")

	for _, tc := range []struct {
		tn   *tenant
		want string
	}{{f.alpha, "app-alpha"}, {f.beta, "app-beta"}} {
		session, err := f.mcpSession(t, f.connect(t, tc.tn, clientID))
		require.NoError(t, err)
		apps := listApplications(t, session)
		var names []string
		for _, a := range apps.Applications {
			names = append(names, a.Name)
		}
		assert.Equal(t, []string{tc.want}, names, "a grant sees only its own organization's applications")
	}
}

func TestMCP_ReapprovingReplacesTheGrant(t *testing.T) {
	f := setupMCP(t, true)
	clientID := f.register(t, "Claude")

	first := f.connect(t, f.alpha, clientID)
	assert.Equal(t, http.StatusOK, f.mcpStatus(t, bearer(first)))

	second := f.connect(t, f.alpha, clientID)
	assert.Equal(t, http.StatusUnauthorized, f.mcpStatus(t, bearer(first)), "the earlier grant's token stops working")
	assert.Equal(t, http.StatusOK, f.mcpStatus(t, bearer(second)))

	// A grant to another connected app is not replaced.
	other := f.connect(t, f.alpha, f.register(t, "Claude Code"))
	assert.Equal(t, http.StatusOK, f.mcpStatus(t, bearer(second)))
	assert.Equal(t, http.StatusOK, f.mcpStatus(t, bearer(other)))
}

func TestMCP_TokenKindsStayApart(t *testing.T) {
	f := setupMCP(t, true)
	grantToken := f.connect(t, f.alpha, f.register(t, "Claude"))
	userToken := f.userToken(t, f.alpha)
	apiKey := f.apiKey(t, f.alpha)

	t.Run("a grant token is rejected on /api/v1", func(t *testing.T) {
		for _, path := range []string{
			"/api/v1/auth/me",
			"/api/v1/organizations/" + f.alpha.org.PublicID.String() + "/application-groups",
		} {
			ok := f.do(t, http.MethodGet, path, bearer(userToken), nil)
			require.Equal(t, http.StatusOK, ok.StatusCode, "the user's own token works on %s", path)

			resp := f.do(t, http.MethodGet, path, bearer(grantToken), nil)
			assert.Equal(t, http.StatusUnauthorized, resp.StatusCode, path)
		}
	})

	t.Run("a user token and an API key are rejected on /mcp", func(t *testing.T) {
		assert.Equal(t, http.StatusOK, f.mcpStatus(t, bearer(grantToken)))
		assert.Equal(t, http.StatusUnauthorized, f.mcpStatus(t, bearer(userToken)))
		assert.Equal(t, http.StatusUnauthorized, f.mcpStatus(t, map[string]string{"Authorization": apiKey}))
		assert.Equal(t, http.StatusUnauthorized, f.mcpStatus(t, bearer(apiKey)))
		assert.Equal(t, http.StatusUnauthorized, f.mcpStatus(t, map[string]string{"X-API-Key": apiKey}))
	})

	t.Run("the go-sdk client cannot connect with a user token", func(t *testing.T) {
		_, err := f.mcpSession(t, userToken)
		assert.Error(t, err)
	})
}

func TestMCP_DisabledByDefault(t *testing.T) {
	f := setupMCP(t, false)

	for _, route := range []struct{ method, path string }{
		{http.MethodGet, "/.well-known/oauth-protected-resource"},
		{http.MethodGet, "/.well-known/oauth-protected-resource/mcp"},
		{http.MethodGet, "/.well-known/oauth-authorization-server"},
		{http.MethodPost, "/oauth/register"},
		{http.MethodGet, "/oauth/authorize"},
		{http.MethodPost, "/oauth/token"},
		{http.MethodPost, "/mcp"},
	} {
		resp := f.do(t, route.method, route.path, nil, strings.NewReader("{}"))
		assert.Equal(t, http.StatusNotFound, resp.StatusCode, "%s %s", route.method, route.path)
	}

	for _, route := range []struct{ method, path string }{
		{http.MethodGet, "/api/v1/auth/authorization-requests/00000000-0000-0000-0000-000000000000"},
		{http.MethodGet, "/api/v1/auth/me/grants"},
		{http.MethodGet, "/api/v1/auth/me/grants/00000000-0000-0000-0000-000000000000"},
		{http.MethodPost, "/api/v1/auth/me/grants/00000000-0000-0000-0000-000000000000/revoke"},
	} {
		resp := f.do(t, route.method, route.path, bearer(f.userToken(t, f.alpha)), nil)
		assert.Equal(t, http.StatusNotFound, resp.StatusCode, "%s %s", route.method, route.path)
	}
}
