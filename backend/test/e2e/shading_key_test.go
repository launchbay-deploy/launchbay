package e2e

import (
	"encoding/json"
	"launchbay/ent"
	"launchbay/internal/dto"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The Shading Key is an application setting naming one of the version
// metadata keys its version requirements declare; the release tree shades
// versions by their value for it.

// declaringDbAndChart is semver version requirements declaring a required db
// key and an optional chart key.
func declaringDbAndChart() map[string]any {
	vr := semverType("")
	vr["version_metadata_requirements"] = []any{
		map[string]any{"key": "db"},
		map[string]any{"key": "chart", "optional": true},
	}
	return vr
}

func applicationPath(org *ent.Organization, appGroup *ent.ApplicationGroup, appID uuid.UUID) string {
	return "/api/v1/organizations/" + org.PublicID.String() +
		"/application-groups/" + appGroup.PublicID.String() +
		"/applications/" + appID.String()
}

// putApplication updates the application with body, sending its current ETag.
func putApplication(t *testing.T, router http.Handler, path, body string) (*httptest.ResponseRecorder, dto.ApplicationDetailResponseModel) {
	t.Helper()
	req := httptest.NewRequest(http.MethodPut, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("If-Match", currentIfMatch(t, router, http.MethodPut, path))
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	var app dto.ApplicationDetailResponseModel
	if w.Code == http.StatusOK {
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &app))
	}
	return w, app
}

func TestShadingKeySetting(t *testing.T) {
	router, client, cleanup := setupApplicationRouter(t)
	defer cleanup()

	org := CreateTestOrganization(t, client)
	CreateTestUser(t, client, org)
	app, appGroup := createApplicationFixture(t, client, org, true)
	app.Update().SetVersionRequirements(declaringDbAndChart()).SaveX(t.Context())
	path := applicationPath(org, appGroup, app.PublicID)

	t.Run("none by default", func(t *testing.T) {
		w := doRequest(t, router, http.MethodGet, path, "")
		require.Equal(t, http.StatusOK, w.Code)
		assert.NotContains(t, w.Body.String(), "shading_key")
	})

	t.Run("an optional declared key can be set", func(t *testing.T) {
		w, updated := putApplication(t, router, path, `{"shading_key": "chart"}`)
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		assert.Equal(t, "chart", updated.ShadingKey)

		var fetched dto.ApplicationDetailResponseModel
		require.NoError(t, json.Unmarshal(doRequest(t, router, http.MethodGet, path, "").Body.Bytes(), &fetched))
		assert.Equal(t, "chart", fetched.ShadingKey)
	})

	t.Run("it is kept when left out", func(t *testing.T) {
		w, updated := putApplication(t, router, path, `{"allow_forced_deploys": true}`)
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		assert.Equal(t, "chart", updated.ShadingKey)
	})

	t.Run("a key the requirements do not declare is refused", func(t *testing.T) {
		w, _ := putApplication(t, router, path, `{"shading_key": "git_commit"}`)
		require.Equal(t, http.StatusUnprocessableEntity, w.Code)
		assert.Contains(t, w.Body.String(), "body.shading_key")
		assert.Contains(t, w.Body.String(), "the shading key 'git_commit' is not one of the version metadata keys")
	})

	t.Run("requirements that stop declaring it are refused", func(t *testing.T) {
		w, _ := putApplication(t, router, path, `{"version_requirements": {"version_type": {"type": "semver"}, "version_metadata_requirements": [{"key": "db"}]}}`)
		require.Equal(t, http.StatusUnprocessableEntity, w.Code)
		assert.Contains(t, w.Body.String(), "body.version_requirements.version_metadata_requirements")
		assert.Contains(t, w.Body.String(), "cannot be removed while it is the shading key")
	})

	t.Run("unless the same update changes it", func(t *testing.T) {
		w, updated := putApplication(t, router, path, `{"shading_key": "db", "version_requirements": {"version_type": {"type": "semver"}, "version_metadata_requirements": [{"key": "db"}]}}`)
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		assert.Equal(t, "db", updated.ShadingKey)
	})

	t.Run("an empty string turns shading off", func(t *testing.T) {
		w, updated := putApplication(t, router, path, `{"shading_key": "", "version_requirements": {}}`)
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		assert.Empty(t, updated.ShadingKey)
		assert.NotContains(t, w.Body.String(), "shading_key")
	})
}

func TestShadingKeyOnCreate(t *testing.T) {
	router, client, cleanup := setupApplicationRouter(t)
	defer cleanup()

	org := CreateTestOrganization(t, client)
	CreateTestUser(t, client, org)
	app, appGroup := createApplicationFixture(t, client, org, true)
	dimGroupID := client.Application.QueryDimensiongroup(app).OnlyX(t.Context()).PublicID
	path := "/api/v1/organizations/" + org.PublicID.String() + "/application-groups/" + appGroup.PublicID.String() + "/applications"

	create := func(name, shadingKey string) *httptest.ResponseRecorder {
		body, err := json.Marshal(map[string]any{
			"name":                 name,
			"dimension_group_id":   dimGroupID,
			"version_requirements": declaringDbAndChart(),
			"shading_key":          shadingKey,
		})
		require.NoError(t, err)
		return doRequest(t, router, http.MethodPost, path, string(body))
	}

	w := create("shop-api", "db")
	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	var created dto.ApplicationDetailResponseModel
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &created))
	assert.Equal(t, "db", created.ShadingKey)

	w = create("shop-web", "git_commit")
	require.Equal(t, http.StatusUnprocessableEntity, w.Code)
	assert.Contains(t, w.Body.String(), "body.shading_key")
}

func TestReleaseTreeCarriesShadingValues(t *testing.T) {
	router, client, cleanup := setupVersionRouter(t)
	defer cleanup()

	org := CreateTestOrganization(t, client)
	CreateTestUser(t, client, org)
	app, appGroup := createApplicationFixture(t, client, org, true)

	now := time.Now()
	withMetadata := func(name string, at time.Duration, metadata map[string]interface{}) {
		client.Version.Create().SetPublicID(uuid.New()).SetVersion(name).SetApplicationID(app.ID).
			SetCreatedAt(now.Add(at)).SetMetadata(metadata).SaveX(t.Context())
	}
	withMetadata("1.4.0", -3*time.Hour, map[string]interface{}{"db": "9b2d4a", "chart": "1.2"})
	withMetadata("1.4.1-feat-c.1", -2*time.Hour, map[string]interface{}{"db": "c41f07"})
	withMetadata("1.4.1-feat-cart.1", -time.Hour, nil)

	t.Run("no shading key, no values", func(t *testing.T) {
		code, tree := getReleaseTree(t, router, org, appGroup, app.PublicID)
		require.Equal(t, http.StatusOK, code)
		assert.Empty(t, tree.ShadingKey)
		require.Len(t, tree.Columns, 1)
		assert.Empty(t, tree.Columns[0].Release.ShadingValue)
		for _, line := range tree.Columns[0].Lines {
			assert.Empty(t, line.Builds[0].ShadingValue)
		}
	})

	t.Run("each version's value for the shading key", func(t *testing.T) {
		app.Update().SetShadingKey("db").SaveX(t.Context())

		code, tree := getReleaseTree(t, router, org, appGroup, app.PublicID)
		require.Equal(t, http.StatusOK, code)
		assert.Equal(t, "db", tree.ShadingKey)
		require.Len(t, tree.Columns, 1)
		column := tree.Columns[0]
		assert.Equal(t, "9b2d4a", column.Release.ShadingValue)
		values := map[string]string{}
		for _, line := range column.Lines {
			values[line.Name] = line.Builds[0].ShadingValue
		}
		assert.Equal(t, map[string]string{"feat-c": "c41f07", "feat-cart": ""}, values)
	})
}
