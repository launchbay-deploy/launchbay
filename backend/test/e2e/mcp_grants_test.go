package e2e

import (
	"context"
	"encoding/json"
	"launchbay/ent/authorizationrequest"
	"launchbay/ent/grant"
	"launchbay/internal/queue"
	"launchbay/internal/repository"
	"launchbay/internal/service"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// refresh presents a refresh token at the token endpoint as clientID.
func (f *mcpFixture) refresh(t *testing.T, clientID, refreshToken string) (int, map[string]any) {
	t.Helper()
	resp := f.do(t, http.MethodPost, "/oauth/token",
		map[string]string{"Content-Type": "application/x-www-form-urlencoded"},
		strings.NewReader(refreshForm(clientID, refreshToken)))
	return resp.StatusCode, decodeJSON[map[string]any](t, resp)
}

func refreshForm(clientID, refreshToken string) string {
	return url.Values{
		"grant_type":    {"refresh_token"},
		"refresh_token": {refreshToken},
		"client_id":     {clientID},
	}.Encode()
}

// refreshOK refreshes and returns the new access and refresh tokens.
func (f *mcpFixture) refreshOK(t *testing.T, clientID, refreshToken string) (access, refresh string) {
	t.Helper()
	status, body := f.refresh(t, clientID, refreshToken)
	require.Equal(t, http.StatusOK, status, "%v", body)
	access, _ = body["access_token"].(string)
	refresh, _ = body["refresh_token"].(string)
	require.NotEmpty(t, access)
	require.NotEmpty(t, refresh)
	return access, refresh
}

func (f *mcpFixture) assertRefreshFails(t *testing.T, clientID, refreshToken, msg string) {
	t.Helper()
	status, body := f.refresh(t, clientID, refreshToken)
	assert.Equal(t, http.StatusBadRequest, status, msg)
	assert.Equal(t, "invalid_grant", body["error"], msg)
}

type listedGrant struct {
	ID           string `json:"id"`
	ConnectedApp struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	} `json:"connected_app"`
	Scopes     []string   `json:"scopes"`
	CreatedAt  time.Time  `json:"created_at"`
	LastUsedAt *time.Time `json:"last_used_at"`
	ExpiresAt  time.Time  `json:"expires_at"`
}

// listGrants lists tn's user's grants the way the settings page does.
func (f *mcpFixture) listGrants(t *testing.T, tn *tenant) []listedGrant {
	t.Helper()
	resp := f.do(t, http.MethodGet, "/api/v1/auth/me/grants", bearer(f.userToken(t, tn)), nil)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	return decodeJSON[[]listedGrant](t, resp)
}

func (f *mcpFixture) revokeGrant(t *testing.T, tn *tenant, grantID string) int {
	t.Helper()
	return f.do(t, http.MethodPost, "/api/v1/auth/me/grants/"+grantID+"/revoke", bearer(f.userToken(t, tn)), nil).StatusCode
}

// idle makes every grant of tn's user look last used at usedAt. Nothing a
// client can do makes time pass, so this is the one place a test reaches into
// the grant rows.
func (f *mcpFixture) idle(t *testing.T, tn *tenant, usedAt time.Time) {
	t.Helper()
	_, err := f.client.Grant.Update().
		Where(grant.UserID(tn.user.ID)).
		SetLastUsedAt(usedAt).
		Save(context.Background())
	require.NoError(t, err)
}

func TestMCP_RefreshRotates(t *testing.T) {
	f := setupMCP(t, true)
	clientID := f.register(t, "Claude")
	access1, refresh1 := f.connectTokens(t, f.alpha, clientID)

	status, body := f.refresh(t, clientID, refresh1)
	require.Equal(t, http.StatusOK, status, "%v", body)
	assert.Equal(t, "Bearer", body["token_type"])
	assert.EqualValues(t, 3600, body["expires_in"])
	assert.Equal(t, "read", body["scope"])
	access2, _ := body["access_token"].(string)
	refresh2, _ := body["refresh_token"].(string)
	require.NotEmpty(t, access2)
	require.NotEmpty(t, refresh2)
	assert.NotEqual(t, refresh1, refresh2, "every refresh issues a new refresh token")
	assert.NotEqual(t, access1, access2)

	assert.Equal(t, http.StatusOK, f.mcpStatus(t, bearer(access2)), "the new access token works")

	// The rotated token keeps rotating.
	access3, refresh3 := f.refreshOK(t, clientID, refresh2)
	assert.Equal(t, http.StatusOK, f.mcpStatus(t, bearer(access3)))

	t.Run("another client cannot use the refresh token", func(t *testing.T) {
		f.assertRefreshFails(t, f.register(t, "Other"), refresh3, "a refresh token is bound to its connected app")
		f.assertRefreshFails(t, "", refresh3, "client_id is required")
	})

	t.Run("an unknown refresh token fails", func(t *testing.T) {
		f.assertRefreshFails(t, clientID, "not-a-refresh-token", "unknown token")
	})

	t.Run("a refresh cannot widen the scopes", func(t *testing.T) {
		resp := f.do(t, http.MethodPost, "/oauth/token",
			map[string]string{"Content-Type": "application/x-www-form-urlencoded"},
			strings.NewReader(refreshForm(clientID, refresh3)+"&scope=read+deploy"))
		assert.Equal(t, http.StatusBadRequest, resp.StatusCode)
		assert.Equal(t, "invalid_scope", decodeJSON[map[string]any](t, resp)["error"])
	})

	t.Run("the rotated chain is still alive", func(t *testing.T) {
		access4, _ := f.refreshOK(t, clientID, refresh3)
		assert.Equal(t, http.StatusOK, f.mcpStatus(t, bearer(access4)))
	})
}

func TestMCP_RefreshTokenReuseRevokesTheGrant(t *testing.T) {
	f := setupMCP(t, true)
	clientID := f.register(t, "Claude")
	_, refresh1 := f.connectTokens(t, f.alpha, clientID)

	access2, refresh2 := f.refreshOK(t, clientID, refresh1)
	require.Equal(t, http.StatusOK, f.mcpStatus(t, bearer(access2)))

	// Someone presents the token that was already rotated away.
	f.assertRefreshFails(t, clientID, refresh1, "an already-rotated refresh token fails")

	assert.Equal(t, http.StatusUnauthorized, f.mcpStatus(t, bearer(access2)), "the new access token fails too")
	f.assertRefreshFails(t, clientID, refresh2, "the new refresh token fails too")
	assert.Empty(t, f.listGrants(t, f.alpha), "the grant is gone from the user's connected apps")

	// Another user's grant to the same connected app is untouched.
	betaAccess, betaRefresh := f.connectTokens(t, f.beta, clientID)
	assert.Equal(t, http.StatusOK, f.mcpStatus(t, bearer(betaAccess)))
	f.refreshOK(t, clientID, betaRefresh)
}

func TestMCP_ConcurrentRefreshesOfOneToken(t *testing.T) {
	f := setupMCP(t, true)
	clientID := f.register(t, "Claude")
	_, refreshToken := f.connectTokens(t, f.alpha, clientID)

	const n = 8
	statuses := make([]int, n)
	errs := make([]error, n)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			resp, err := http.Post(f.srv.URL+"/oauth/token", "application/x-www-form-urlencoded",
				strings.NewReader(refreshForm(clientID, refreshToken)))
			if err != nil {
				errs[i] = err
				return
			}
			defer resp.Body.Close()
			var body map[string]any
			_ = json.NewDecoder(resp.Body).Decode(&body)
			statuses[i] = resp.StatusCode
		}()
	}
	close(start)
	wg.Wait()

	wins := 0
	for i := range n {
		require.NoError(t, errs[i])
		if statuses[i] == http.StatusOK {
			wins++
		} else {
			assert.Equal(t, http.StatusBadRequest, statuses[i])
		}
	}
	assert.Equal(t, 1, wins, "exactly one refresh with the same token succeeds: %v", statuses)

	f.assertRefreshFails(t, clientID, refreshToken, "the token cannot be used again afterwards")
}

func TestMCP_IdleGrantsExpire(t *testing.T) {
	f := setupMCP(t, true)
	clientID := f.register(t, "Claude")

	t.Run("a grant used within 30 days keeps working", func(t *testing.T) {
		access, refreshToken := f.connectTokens(t, f.alpha, clientID)
		f.idle(t, f.alpha, time.Now().Add(-29*24*time.Hour))
		assert.Equal(t, http.StatusOK, f.mcpStatus(t, bearer(access)))
		f.refreshOK(t, clientID, refreshToken)
	})

	t.Run("a grant unused for 30 days is rejected on /mcp", func(t *testing.T) {
		access, _ := f.connectTokens(t, f.alpha, clientID)
		require.Equal(t, http.StatusOK, f.mcpStatus(t, bearer(access)))
		f.idle(t, f.alpha, time.Now().Add(-31*24*time.Hour))
		assert.Equal(t, http.StatusUnauthorized, f.mcpStatus(t, bearer(access)))
		assert.Empty(t, f.listGrants(t, f.alpha), "an expired grant is not listed")
	})

	t.Run("a grant unused for 30 days is rejected on refresh", func(t *testing.T) {
		_, refreshToken := f.connectTokens(t, f.alpha, clientID)
		f.idle(t, f.alpha, time.Now().Add(-31*24*time.Hour))
		f.assertRefreshFails(t, clientID, refreshToken, "an idle grant cannot be refreshed")
	})

	t.Run("using a grant keeps it alive", func(t *testing.T) {
		access, refreshToken := f.connectTokens(t, f.alpha, clientID)
		f.idle(t, f.alpha, time.Now().Add(-29*24*time.Hour))
		_, refreshToken = f.refreshOK(t, clientID, refreshToken)
		listed := f.listGrants(t, f.alpha)
		require.Len(t, listed, 1)
		require.NotNil(t, listed[0].LastUsedAt)
		assert.WithinDuration(t, time.Now(), *listed[0].LastUsedAt, time.Minute, "refreshing records use")
		assert.WithinDuration(t, time.Now().Add(30*24*time.Hour), listed[0].ExpiresAt, time.Minute)
		assert.Equal(t, http.StatusOK, f.mcpStatus(t, bearer(access)))
		f.refreshOK(t, clientID, refreshToken)
	})
}

func TestMCP_DeletingTheUserEndsTheirGrants(t *testing.T) {
	f := setupMCP(t, true)
	clientID := f.register(t, "Claude")
	access, refreshToken := f.connectTokens(t, f.alpha, clientID)
	betaAccess := f.connect(t, f.beta, clientID)
	require.Equal(t, http.StatusOK, f.mcpStatus(t, bearer(access)))

	resp := f.do(t, http.MethodDelete,
		"/api/v1/organizations/"+f.alpha.org.PublicID.String()+"/users/"+f.alpha.user.PublicID.String(),
		map[string]string{"Authorization": f.apiKey(t, f.alpha)}, nil)
	require.Equal(t, http.StatusNoContent, resp.StatusCode)

	assert.Equal(t, http.StatusUnauthorized, f.mcpStatus(t, bearer(access)), "the access token fails")
	f.assertRefreshFails(t, clientID, refreshToken, "the refresh token fails")
	assert.Equal(t, http.StatusOK, f.mcpStatus(t, bearer(betaAccess)), "other users' grants are untouched")
}

func TestMCP_RevokeAConnectedApp(t *testing.T) {
	f := setupMCP(t, true)
	claude := f.register(t, "Claude")
	claudeCode := f.register(t, "Claude Code")

	access, refreshToken := f.connectTokens(t, f.alpha, claude)
	otherAccess := f.connect(t, f.alpha, claudeCode)

	// Approving deploy on a second connection shows up in the listed scopes.
	p := f.startAuthorization(t, claudeCode, "read deploy")
	code := f.approve(t, f.alpha, p, []string{"read", "deploy"})
	status, tokens := f.exchange(t, claudeCode, code, p.verifier)
	require.Equal(t, http.StatusOK, status, "%v", tokens)
	assert.Equal(t, http.StatusUnauthorized, f.mcpStatus(t, bearer(otherAccess)), "re-approving replaced the earlier grant")
	otherAccess = tokens["access_token"].(string)

	listed := f.listGrants(t, f.alpha)
	require.Len(t, listed, 2, "only live grants are listed")
	byApp := map[string]listedGrant{}
	for _, g := range listed {
		byApp[g.ConnectedApp.Name] = g
	}
	require.Contains(t, byApp, "Claude")
	require.Contains(t, byApp, "Claude Code")
	assert.Equal(t, claude, byApp["Claude"].ConnectedApp.ID)
	assert.Equal(t, []string{"read"}, byApp["Claude"].Scopes)
	assert.Equal(t, []string{"read", "deploy"}, byApp["Claude Code"].Scopes)
	assert.WithinDuration(t, time.Now(), byApp["Claude"].CreatedAt, time.Minute)
	require.NotNil(t, byApp["Claude"].LastUsedAt)

	detail := f.do(t, http.MethodGet, "/api/v1/auth/me/grants/"+byApp["Claude"].ID, bearer(f.userToken(t, f.alpha)), nil)
	require.Equal(t, http.StatusOK, detail.StatusCode)
	d := decodeJSON[map[string]any](t, detail)
	assert.Equal(t, f.mcpURL(), d["resource"])

	require.Equal(t, http.StatusNoContent, f.revokeGrant(t, f.alpha, byApp["Claude"].ID))

	assert.Equal(t, http.StatusUnauthorized, f.mcpStatus(t, bearer(access)), "the access token fails on its next request")
	f.assertRefreshFails(t, claude, refreshToken, "the refresh token fails")
	assert.Equal(t, http.StatusOK, f.mcpStatus(t, bearer(otherAccess)), "the other connected app keeps working")

	listed = f.listGrants(t, f.alpha)
	require.Len(t, listed, 1)
	assert.Equal(t, "Claude Code", listed[0].ConnectedApp.Name)

	assert.Equal(t, http.StatusNotFound, f.revokeGrant(t, f.alpha, byApp["Claude"].ID), "a revoked grant cannot be revoked again")
	assert.Equal(t, http.StatusNotFound,
		f.do(t, http.MethodGet, "/api/v1/auth/me/grants/"+byApp["Claude"].ID, bearer(f.userToken(t, f.alpha)), nil).StatusCode)
	assert.Equal(t, http.StatusNotFound, f.revokeGrant(t, f.alpha, uuid.NewString()))
}

func TestMCP_GrantsAreTheUsersOwn(t *testing.T) {
	f := setupMCP(t, true)
	clientID := f.register(t, "Claude")
	alphaAccess := f.connect(t, f.alpha, clientID)
	betaAccess := f.connect(t, f.beta, clientID)

	alphaGrants := f.listGrants(t, f.alpha)
	betaGrants := f.listGrants(t, f.beta)
	require.Len(t, alphaGrants, 1)
	require.Len(t, betaGrants, 1)
	assert.NotEqual(t, alphaGrants[0].ID, betaGrants[0].ID)

	// A second user in alpha's own organization sees none of them either.
	other, err := f.client.User.Create().
		SetPublicID(uuid.New()).SetName("Colleague").SetUsername("colleague-alpha").
		SetOrganizationID(f.alpha.org.ID).Save(context.Background())
	require.NoError(t, err)
	colleagueTenant := *f.alpha
	colleagueTenant.user = other
	assert.Empty(t, f.listGrants(t, &colleagueTenant))

	for _, caller := range []*tenant{f.beta, &colleagueTenant} {
		get := f.do(t, http.MethodGet, "/api/v1/auth/me/grants/"+alphaGrants[0].ID, bearer(f.userToken(t, caller)), nil)
		assert.Equal(t, http.StatusNotFound, get.StatusCode, "another user's grant is not found")
		assert.Equal(t, http.StatusNotFound, f.revokeGrant(t, caller, alphaGrants[0].ID), "another user's grant cannot be revoked")
	}
	assert.Equal(t, http.StatusOK, f.mcpStatus(t, bearer(alphaAccess)), "alpha's grant is untouched")

	t.Run("only a signed-in user manages grants", func(t *testing.T) {
		for _, headers := range []map[string]string{
			nil,
			{"Authorization": f.apiKey(t, f.alpha)},
			bearer(alphaAccess),
		} {
			resp := f.do(t, http.MethodGet, "/api/v1/auth/me/grants", headers, nil)
			assert.Contains(t, []int{http.StatusUnauthorized, http.StatusForbidden}, resp.StatusCode, "%v", headers)
		}
	})

	require.Equal(t, http.StatusNoContent, f.revokeGrant(t, f.beta, betaGrants[0].ID))
	assert.Equal(t, http.StatusUnauthorized, f.mcpStatus(t, bearer(betaAccess)))
	assert.Equal(t, http.StatusOK, f.mcpStatus(t, bearer(alphaAccess)))
}

func TestMCP_CleanupOfUnusedConnectedApps(t *testing.T) {
	f := setupMCP(t, true)
	ctx := context.Background()
	repo := repository.NewOAuthRepository(f.client)

	neverUsed := f.register(t, "Never used")

	denied := f.register(t, "Denied")
	p := f.startAuthorization(t, denied, "read")
	require.Equal(t, http.StatusOK, f.decide(t, f.userToken(t, f.alpha), p.requestID, "deny", nil).StatusCode)

	approved := f.register(t, "Approved")
	approvedAccess, approvedRefresh := f.connectTokens(t, f.alpha, approved)
	_, approvedRefresh2 := f.refreshOK(t, approved, approvedRefresh)

	revoked := f.register(t, "Revoked")
	f.connect(t, f.alpha, revoked)
	for _, g := range f.listGrants(t, f.alpha) {
		if g.ConnectedApp.Name == "Revoked" {
			require.Equal(t, http.StatusNoContent, f.revokeGrant(t, f.alpha, g.ID))
		}
	}

	// Someone is looking at this one's consent screen right now.
	deciding := f.register(t, "Deciding")
	pending := f.startAuthorization(t, deciding, "read")

	// An authorization request nobody decided on, long expired.
	expired := f.startAuthorization(t, approved, "read")
	_, err := f.client.AuthorizationRequest.Update().
		Where(authorizationrequest.PublicID(uuid.MustParse(expired.requestID))).
		SetExpiresAt(time.Now().Add(-time.Hour)).Save(ctx)
	require.NoError(t, err)

	// Whether a connected app still exists, as a client sees it: a known app
	// with a malformed request is redirected an error (and nothing is
	// stored), an unknown one gets an error page.
	authorizeStatus := func(clientID string) int {
		t.Helper()
		v := f.authorizeParams(clientID, "too-short", "s", "read")
		return f.do(t, http.MethodGet, "/oauth/authorize?"+v.Encode(), nil, nil).StatusCode
	}

	t.Run("within the retention period nothing is deleted", func(t *testing.T) {
		worker := queue.NewCleanupOAuthWorker(repo, service.ConnectedAppRetention, service.GrantIdleTimeout)
		require.NoError(t, worker.Cleanup(ctx, time.Now()))
		assert.Equal(t, http.StatusFound, authorizeStatus(neverUsed))
		assert.Equal(t, http.StatusFound, authorizeStatus(denied))
	})

	// Every app is now older than a zero retention period, and every rotated
	// token older than a zero idle timeout.
	worker := queue.NewCleanupOAuthWorker(repo, 0, 0)
	require.NoError(t, worker.Cleanup(ctx, time.Now()))

	assert.Equal(t, http.StatusBadRequest, authorizeStatus(neverUsed), "a never-approved app is deleted")
	assert.Equal(t, http.StatusBadRequest, authorizeStatus(denied), "a denied app is deleted")
	assert.Equal(t, http.StatusFound, authorizeStatus(approved), "an approved app is kept")
	assert.Equal(t, http.StatusFound, authorizeStatus(revoked), "an app whose grant ended is kept")
	assert.Equal(t, http.StatusFound, authorizeStatus(deciding), "an app awaiting a decision is kept")

	resp := f.decide(t, f.userToken(t, f.alpha), pending.requestID, "approve", map[string]any{"scopes": []string{"read"}})
	assert.Equal(t, http.StatusOK, resp.StatusCode, "a pending request survives")

	n, err := f.client.AuthorizationRequest.Query().
		Where(authorizationrequest.PublicID(uuid.MustParse(expired.requestID))).Count(ctx)
	require.NoError(t, err)
	assert.Zero(t, n, "an expired undecided authorization request is deleted")

	// The approved app's grant still works. A pruned rotated token is now
	// just unknown: refused, without ending the grant.
	assert.Equal(t, http.StatusOK, f.mcpStatus(t, bearer(approvedAccess)))
	f.assertRefreshFails(t, approved, approvedRefresh, "a pruned rotated token is refused")
	f.refreshOK(t, approved, approvedRefresh2)
}
