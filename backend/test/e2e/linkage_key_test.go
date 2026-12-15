package e2e

import (
	"encoding/json"
	"launchbay/internal/dto"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The Linkage Key is an application setting naming one of the version
// metadata keys its version requirements declare, checked the way the
// Shading Key is; the release tree links versions sharing a value for it.

func TestLinkageKeySetting(t *testing.T) {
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
		assert.NotContains(t, w.Body.String(), "linkage_key")
	})

	t.Run("an optional declared key can be set beside the shading key", func(t *testing.T) {
		w, updated := putApplication(t, router, path, `{"linkage_key": "chart", "shading_key": "db"}`)
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		assert.Equal(t, "chart", updated.LinkageKey)
		assert.Equal(t, "db", updated.ShadingKey)

		var fetched dto.ApplicationDetailResponseModel
		require.NoError(t, json.Unmarshal(doRequest(t, router, http.MethodGet, path, "").Body.Bytes(), &fetched))
		assert.Equal(t, "chart", fetched.LinkageKey)
	})

	t.Run("it is kept when the shading key changes", func(t *testing.T) {
		w, updated := putApplication(t, router, path, `{"shading_key": ""}`)
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		assert.Equal(t, "chart", updated.LinkageKey)
	})

	t.Run("a key the requirements do not declare is refused", func(t *testing.T) {
		w, _ := putApplication(t, router, path, `{"linkage_key": "git_commit"}`)
		require.Equal(t, http.StatusUnprocessableEntity, w.Code)
		assert.Contains(t, w.Body.String(), "body.linkage_key")
		assert.Contains(t, w.Body.String(), "the linkage key 'git_commit' is not one of the version metadata keys")
	})

	t.Run("requirements that stop declaring it are refused", func(t *testing.T) {
		w, _ := putApplication(t, router, path, `{"version_requirements": {"version_type": {"type": "semver"}, "version_metadata_requirements": [{"key": "db"}]}}`)
		require.Equal(t, http.StatusUnprocessableEntity, w.Code)
		assert.Contains(t, w.Body.String(), "cannot be removed while it is the linkage key")
	})

	t.Run("an empty string turns linkage off", func(t *testing.T) {
		w, updated := putApplication(t, router, path, `{"linkage_key": "", "version_requirements": {}}`)
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		assert.Empty(t, updated.LinkageKey)
		assert.NotContains(t, w.Body.String(), "linkage_key")
	})
}

func TestLinkageKeyOnCreate(t *testing.T) {
	router, client, cleanup := setupApplicationRouter(t)
	defer cleanup()

	org := CreateTestOrganization(t, client)
	CreateTestUser(t, client, org)
	app, appGroup := createApplicationFixture(t, client, org, true)
	dimGroupID := client.Application.QueryDimensiongroup(app).OnlyX(t.Context()).PublicID
	path := "/api/v1/organizations/" + org.PublicID.String() + "/application-groups/" + appGroup.PublicID.String() + "/applications"

	create := func(name, linkageKey string) *http.Response {
		body, err := json.Marshal(map[string]any{
			"name":                 name,
			"dimension_group_id":   dimGroupID,
			"version_requirements": declaringDbAndChart(),
			"linkage_key":          linkageKey,
		})
		require.NoError(t, err)
		return doRequest(t, router, http.MethodPost, path, string(body)).Result()
	}

	res := create("shop-api", "db")
	require.Equal(t, http.StatusCreated, res.StatusCode)
	var created dto.ApplicationDetailResponseModel
	require.NoError(t, json.NewDecoder(res.Body).Decode(&created))
	assert.Equal(t, "db", created.LinkageKey)

	res = create("shop-web", "git_commit")
	assert.Equal(t, http.StatusUnprocessableEntity, res.StatusCode)
}

func TestReleaseTreeCarriesLinkage(t *testing.T) {
	router, client, cleanup := setupVersionRouter(t)
	defer cleanup()

	org := CreateTestOrganization(t, client)
	CreateTestUser(t, client, org)
	app, appGroup := createApplicationFixture(t, client, org, true)

	now := time.Now()
	withCommit := func(name string, at time.Duration, commit string) {
		client.Version.Create().SetPublicID(uuid.New()).SetVersion(name).SetApplicationID(app.ID).
			SetCreatedAt(now.Add(at)).SetMetadata(map[string]interface{}{"commit": commit}).SaveX(t.Context())
	}
	withCommit("1.4.0", -6*time.Hour, "a0")
	withCommit("1.4.1-feat-c.1", -5*time.Hour, "c1")
	withCommit("1.4.1-feat-c.2", -4*time.Hour, "c2")
	withCommit("1.4.1", -3*time.Hour, "c2")
	withCommit("1.4.2-fix-d.1", -2*time.Hour, "d1")
	withCommit("1.4.2-fix-e.1", -time.Hour, "d1")
	withCommit("1.4.2", -30*time.Minute, "d1")

	// builds maps each version on the tree to its build.
	builds := func(tree dto.ReleaseTreeDetailResponseModel) map[string]dto.ReleaseTreeBuild {
		out := map[string]dto.ReleaseTreeBuild{}
		for _, c := range tree.Columns {
			if c.Release != nil {
				out[c.Release.Version] = *c.Release
			}
			for _, l := range c.Lines {
				for _, b := range l.Builds {
					out[b.Version] = b
				}
			}
		}
		return out
	}

	t.Run("no linkage key, no linkage", func(t *testing.T) {
		code, tree := getReleaseTree(t, router, org, appGroup, app.PublicID)
		require.Equal(t, http.StatusOK, code)
		assert.Empty(t, tree.LinkageKey)
		for name, b := range builds(tree) {
			assert.Empty(t, b.Became, name)
			assert.Empty(t, b.BuiltAs, name)
			assert.Empty(t, b.LinkageConflicts, name)
		}
	})

	t.Run("the build that became a release, and conflicts", func(t *testing.T) {
		app.Update().SetLinkageKey("commit").SaveX(t.Context())

		code, tree := getReleaseTree(t, router, org, appGroup, app.PublicID)
		require.Equal(t, http.StatusOK, code)
		assert.Equal(t, "commit", tree.LinkageKey)
		got := builds(tree)
		assert.Equal(t, "1.4.1", got["1.4.1-feat-c.2"].Became)
		assert.Equal(t, "1.4.1-feat-c.2", got["1.4.1"].BuiltAs)
		assert.Empty(t, got["1.4.1-feat-c.1"].Became)
		assert.Equal(t, []string{"1.4.2-fix-e.1", "1.4.2-fix-d.1"}, got["1.4.2"].LinkageConflicts)
		assert.Equal(t, []string{"1.4.2", "1.4.2-fix-e.1"}, got["1.4.2-fix-d.1"].LinkageConflicts)
		assert.Empty(t, got["1.4.2"].BuiltAs)
	})
}
