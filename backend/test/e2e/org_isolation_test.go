package e2e

import (
	"context"
	"encoding/json"
	"launchbay/ent"
	apiroutes "launchbay/internal/api"
	"launchbay/internal/auth"
	"launchbay/internal/dto"
	"launchbay/internal/handler"
	appmiddleware "launchbay/internal/middleware"
	"launchbay/internal/repository"
	"launchbay/internal/service"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humachi"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// switchableAuth injects an auth context for whichever principal the test has
// currently selected, so one router can act as callers from different
// organizations. Setting it to nil makes requests unauthenticated.
type switchableAuth struct {
	current *auth.AuthContext
}

func (s *switchableAuth) middleware() func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if s.current != nil {
				r = r.WithContext(auth.SetAuthContext(r.Context(), s.current))
			}
			next.ServeHTTP(w, r)
		})
	}
}

func (s *switchableAuth) actAs(user *ent.User, org *ent.Organization) {
	s.current = &auth.AuthContext{
		AuthType:        auth.AuthTypeUser,
		UserID:          user.PublicID,
		Username:        user.Username,
		OrganizationID:  org.PublicID,
		IsAuthenticated: true,
	}
}

func (s *switchableAuth) actAsAnonymous() {
	s.current = nil
}

// setupIsolationRouter builds a router wired the same way cmd/api does,
// including OrgScopeMiddleware. The other e2e suites deliberately omit that
// middleware; this one exists to exercise it.
func setupIsolationRouter(t *testing.T) (http.Handler, *switchableAuth, *ent.Client, func()) {
	t.Helper()

	client, cleanup := SetupTestDB(t)

	orgRepo := repository.NewOrganizationRepository(client)
	orgService := service.NewOrganizationService(orgRepo)
	orgHandler := handler.NewOrganizationHandler(orgService)

	appGroupRepo := repository.NewApplicationGroupRepository(client)
	appGroupService := service.NewApplicationGroupService(appGroupRepo, orgRepo)
	appGroupHandler := handler.NewApplicationGroupHandler(appGroupService)

	appRepo := repository.NewApplicationRepository(client)
	versionRepo := repository.NewVersionRepository(client)
	versionService := service.NewVersionService(versionRepo, appRepo, appGroupRepo, orgRepo, repository.NewApplicationCurrentVersionRepository(client))
	versionHandler := handler.NewVersionHandler(versionService)

	authState := &switchableAuth{}

	router := chi.NewMux()
	router.Use(authState.middleware())

	config := huma.DefaultConfig("LaunchBay API", "0.0.1")
	api := humachi.New(router, config)
	apiV1Group := huma.NewGroup(api, "/api/v1")

	// The line under test.
	apiV1Group.UseMiddleware(appmiddleware.OrgScopeMiddleware(api))

	orgHandler.RegisterRoutes(apiV1Group)
	appGroupHandler.RegisterRoutes(apiV1Group)
	versionHandler.RegisterRoutes(apiV1Group)

	return router, authState, client, cleanup
}

type tenant struct {
	org      *ent.Organization
	user     *ent.User
	appGroup *ent.ApplicationGroup
	version  *ent.Version
}

// createTenant builds a complete, independent tenant: organization, user,
// application group, dimension group, application and a version.
func createTenant(t *testing.T, client *ent.Client, slug string) *tenant {
	t.Helper()
	ctx := context.Background()

	org, err := client.Organization.Create().
		SetPublicID(uuid.New()).
		SetName(slug).
		SetDisplayName(strings.ToUpper(slug)).
		Save(ctx)
	require.NoError(t, err)

	user, err := client.User.Create().
		SetPublicID(uuid.New()).
		SetName("User " + slug).
		SetUsername("user-" + slug).
		SetOrganizationID(org.ID).
		Save(ctx)
	require.NoError(t, err)

	appGroup, err := client.ApplicationGroup.Create().
		SetPublicID(uuid.New()).
		SetName("group-" + slug).
		SetOrganizationID(org.ID).
		Save(ctx)
	require.NoError(t, err)

	dimGroup, err := client.DimensionGroup.Create().
		SetPublicID(uuid.New()).
		SetName("dims-" + slug).
		SetOrganizationID(org.ID).
		SetConfig(map[string]interface{}{
			"dimensions": map[string]interface{}{"environment": []string{"dev"}},
		}).
		Save(ctx)
	require.NoError(t, err)

	app, err := client.Application.Create().
		SetPublicID(uuid.New()).
		SetName("app-" + slug).
		SetApplicationgroupID(appGroup.ID).
		SetDimensiongroupID(dimGroup.ID).
		SetStepSequenceDefinition(testStepSequence()).
		Save(ctx)
	require.NoError(t, err)

	version, err := client.Version.Create().
		SetPublicID(uuid.New()).
		SetVersion("1.0.0").
		SetApplicationID(app.ID).
		Save(ctx)
	require.NoError(t, err)

	return &tenant{org: org, user: user, appGroup: appGroup, version: version}
}

func doRequest(t *testing.T, router http.Handler, method, path string, body string) *httptest.ResponseRecorder {
	t.Helper()

	var reader *strings.Reader
	if body == "" {
		reader = strings.NewReader("")
	} else {
		reader = strings.NewReader(body)
	}

	req := httptest.NewRequest(method, path, reader)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	return rec
}

func TestOrgIsolation_CrossTenantAccessIsDenied(t *testing.T) {
	router, authState, client, cleanup := setupIsolationRouter(t)
	defer cleanup()

	acme := createTenant(t, client, "acme")
	globex := createTenant(t, client, "globex")

	// Every request below is made by a legitimately authenticated user of acme.
	authState.actAs(acme.user, acme.org)

	t.Run("can read own organization's application groups", func(t *testing.T) {
		rec := doRequest(t, router, http.MethodGet,
			"/api/v1/organizations/"+acme.org.PublicID.String()+"/application-groups", "")

		require.Equal(t, http.StatusOK, rec.Code, "body: %s", rec.Body.String())
		assert.Contains(t, rec.Body.String(), "group-acme")
	})

	t.Run("cannot read another organization's application groups", func(t *testing.T) {
		rec := doRequest(t, router, http.MethodGet,
			"/api/v1/organizations/"+globex.org.PublicID.String()+"/application-groups", "")

		assert.Equal(t, http.StatusForbidden, rec.Code)
		assert.NotContains(t, rec.Body.String(), "group-globex")
	})

	t.Run("cannot write into another organization", func(t *testing.T) {
		rec := doRequest(t, router, http.MethodPost,
			"/api/v1/organizations/"+globex.org.PublicID.String()+"/application-groups",
			`{"name":"planted-by-acme"}`)

		assert.Equal(t, http.StatusForbidden, rec.Code)

		// Nothing was created.
		count, err := client.ApplicationGroup.Query().All(context.Background())
		require.NoError(t, err)
		for _, g := range count {
			assert.NotEqual(t, "planted-by-acme", g.Name)
		}
	})

	t.Run("cannot read another organization directly", func(t *testing.T) {
		rec := doRequest(t, router, http.MethodGet,
			"/api/v1/organizations/"+globex.org.PublicID.String(), "")

		assert.Equal(t, http.StatusForbidden, rec.Code)
	})

	t.Run("cannot delete another organization", func(t *testing.T) {
		rec := doRequest(t, router, http.MethodDelete,
			"/api/v1/organizations/"+globex.org.PublicID.String(), "")

		assert.Equal(t, http.StatusForbidden, rec.Code)

		// globex still exists.
		exists, err := client.Organization.Get(context.Background(), globex.org.ID)
		require.NoError(t, err)
		assert.Equal(t, globex.org.ID, exists.ID)
	})

	t.Run("organization listing only discloses the caller's organization", func(t *testing.T) {
		rec := doRequest(t, router, http.MethodGet, "/api/v1/organizations", "")
		require.Equal(t, http.StatusOK, rec.Code)

		var orgs []dto.OrganizationListResponseModel
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &orgs))

		require.Len(t, orgs, 1)
		assert.Equal(t, acme.org.PublicID, orgs[0].ID)
	})

	t.Run("myorgs only discloses the caller's organization", func(t *testing.T) {
		rec := doRequest(t, router, http.MethodGet, "/api/v1/myorgs", "")
		require.Equal(t, http.StatusOK, rec.Code)

		var me dto.MeResponseModel
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &me))

		require.Len(t, me.Organizations, 1)
		assert.Equal(t, acme.org.PublicID, me.Organizations[0].ID)
	})

	t.Run("org-less version lookup does not cross tenants", func(t *testing.T) {
		own := doRequest(t, router, http.MethodGet,
			"/api/v1/versions/"+acme.version.PublicID.String(), "")
		require.Equal(t, http.StatusOK, own.Code, "body: %s", own.Body.String())

		other := doRequest(t, router, http.MethodGet,
			"/api/v1/versions/"+globex.version.PublicID.String(), "")
		assert.Equal(t, http.StatusNotFound, other.Code,
			"another tenant's version must be indistinguishable from a missing one")
	})

	t.Run("unauthenticated requests are rejected on org routes", func(t *testing.T) {
		authState.actAsAnonymous()
		defer authState.actAs(acme.user, acme.org)

		rec := doRequest(t, router, http.MethodGet,
			"/api/v1/organizations/"+acme.org.PublicID.String()+"/application-groups", "")

		assert.Equal(t, http.StatusUnauthorized, rec.Code)
	})

	t.Run("a malformed organization id is rejected before reaching a handler", func(t *testing.T) {
		rec := doRequest(t, router, http.MethodGet,
			"/api/v1/organizations/not-a-uuid/application-groups", "")

		assert.Equal(t, http.StatusBadRequest, rec.Code)
	})
}

// TestOrgIsolation_RouteCoverage fails when a route is added that carries no
// organization in its path, unless it is explicitly listed below as handling
// its own authorization. It exists so that adding an endpoint like
// GET /versions/{version_id} is a deliberate decision rather than an oversight.
func TestOrgIsolation_RouteCoverage(t *testing.T) {
	// Routes that legitimately have no organization in their path. Each must
	// either be public or perform its own authorization check.
	selfAuthorizing := map[string]string{
		// Filtered or checked against the caller's organization in the handler.
		"GET /api/v1/organizations":         "listing filtered to the caller's organization",
		"GET /api/v1/myorgs":                "listing filtered to the caller's organization",
		"GET /api/v1/versions/{version_id}": "handler compares the version's org to the caller's",

		// Identity comes from the auth context; these routes cannot name another
		// principal, so there is nothing to authorize against.
		"GET /api/v1/auth/me":          "returns the caller's own profile",
		"PUT /api/v1/auth/me/settings": "updates the caller's own settings",

		// Consent for a connected app. The request names no organization: it
		// is decided by the signed-in user, for themselves, in their own
		// organization, which the service takes from the auth context.
		"GET /api/v1/auth/authorization-requests/{authorization_request_id}":          "the caller consents for themselves",
		"POST /api/v1/auth/authorization-requests/{authorization_request_id}/approve": "the caller consents for themselves",
		"POST /api/v1/auth/authorization-requests/{authorization_request_id}/deny":    "the caller consents for themselves",
		"GET /api/v1/auth/me/grants":                    "lists the caller's own grants",
		"GET /api/v1/auth/me/grants/{grant_id}":         "reads one of the caller's own grants",
		"POST /api/v1/auth/me/grants/{grant_id}/revoke": "revokes one of the caller's own grants",

		// About the installation, not about any organization in it. Requires
		// any authenticated caller in the handler.
		"GET /api/v1/installation": "reports installation-wide facts, no organization data",

		// Pre-authentication routes.
		"POST /api/v1/auth/login":         "issues a token",
		"POST /api/v1/auth/refresh":       "exchanges a refresh token",
		"POST /api/v1/auth/exchange":      "exchanges an ID token",
		"POST /api/v1/auth/exchange-code": "redeems an authorization code",
		"GET /api/v1/auth/config":         "public sign-in configuration",

		// Public endpoints called by third parties, not by tenants.
		"GET /healthz": "liveness probe",
		"GET /api/v1/connections/github/callback": "GitHub OAuth callback",
		"POST /api/v1/webhooks/github":            "GitHub webhook receiver",
	}

	// The real route table, built with nil dependencies. Registration only reads
	// operation definitions, so this covers every route the server serves
	// without needing a database, a bucket or a GitHub app — and because it is
	// the same definition cmd/api uses, a new route cannot be added to the
	// server without appearing here.
	api := humachi.New(chi.NewMux(), apiroutes.NewHumaConfig("LaunchBay API", "0.0.1"))
	apiroutes.Register(api, huma.NewGroup(api, apiroutes.V1Prefix), apiroutes.NilHandlers())

	var unprotected []string
	for path, item := range api.OpenAPI().Paths {
		if _, scoped := appmiddleware.OrgParamForPath(path); scoped {
			continue
		}

		for method := range operationsOf(item) {
			key := method + " " + path
			if _, allowed := selfAuthorizing[key]; !allowed {
				unprotected = append(unprotected, key)
			}
		}
	}

	assert.Empty(t, unprotected,
		"these routes carry no organization in their path and are not listed as self-authorizing; "+
			"either scope them under /organizations/{org_id}/ or add an explicit authorization check and list them here")
}

// TestRegistrationEndpointsAreGone guards against the unauthenticated
// registration endpoints coming back: two of them let anyone create a user in
// any organization. Users are created through POST /organizations/{org_id}/users.
func TestRegistrationEndpointsAreGone(t *testing.T) {
	router := chi.NewMux()
	api := humachi.New(router, apiroutes.NewHumaConfig("LaunchBay API", "0.0.1"))
	apiroutes.Register(api, huma.NewGroup(api, apiroutes.V1Prefix), apiroutes.NilHandlers())

	for _, path := range []string{
		"/api/v1/auth/register",
		"/api/v1/auth/register-auth0-user",
		"/api/v1/auth/register-frontegg-user",
	} {
		t.Run(path, func(t *testing.T) {
			assert.NotContains(t, api.OpenAPI().Paths, path)

			rec := doRequest(t, router, http.MethodPost, path, "")
			assert.Equal(t, http.StatusNotFound, rec.Code)
		})
	}
}

// operationsOf returns the HTTP methods defined on an OpenAPI path item.
func operationsOf(item *huma.PathItem) map[string]*huma.Operation {
	ops := map[string]*huma.Operation{}
	for method, op := range map[string]*huma.Operation{
		http.MethodGet:    item.Get,
		http.MethodPost:   item.Post,
		http.MethodPut:    item.Put,
		http.MethodPatch:  item.Patch,
		http.MethodDelete: item.Delete,
	} {
		if op != nil {
			ops[method] = op
		}
	}
	return ops
}
