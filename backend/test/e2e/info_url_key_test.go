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

// The Info URL Key is an application setting naming a version metadata key
// whose http or https value has more about a version. Unlike the shading
// and linkage keys it is free text, not tied to the version requirements.

func TestInfoURLKeySetting(t *testing.T) {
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
		assert.NotContains(t, w.Body.String(), "info_url_key")
	})

	t.Run("any key can be set, declared or not, trimmed", func(t *testing.T) {
		w, updated := putApplication(t, router, path, `{"info_url_key": "  pr_url "}`)
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		assert.Equal(t, "pr_url", updated.InfoURLKey)

		var fetched dto.ApplicationDetailResponseModel
		require.NoError(t, json.Unmarshal(doRequest(t, router, http.MethodGet, path, "").Body.Bytes(), &fetched))
		assert.Equal(t, "pr_url", fetched.InfoURLKey)
	})

	t.Run("it is kept when left out, and when the requirements change", func(t *testing.T) {
		w, updated := putApplication(t, router, path, `{"version_requirements": {}}`)
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		assert.Equal(t, "pr_url", updated.InfoURLKey)
	})

	t.Run("an empty string turns it off", func(t *testing.T) {
		w, updated := putApplication(t, router, path, `{"info_url_key": ""}`)
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		assert.Empty(t, updated.InfoURLKey)
	})
}

// TestMetadataKeysOnVersionsFromBeforeTheKeyWasRequired: an application whose
// versions were created before its version requirements made the key
// required, so the older ones have no value for it. The tree and the list
// still load; the older versions are simply unshaded, unlinked, in no
// conflict and without an info URL.
func TestMetadataKeysOnVersionsFromBeforeTheKeyWasRequired(t *testing.T) {
	versionRouter, client, cleanup := setupVersionRouter(t)
	defer cleanup()
	appRouter := setupApplicationRouterWithClient(t, client)

	org := CreateTestOrganization(t, client)
	CreateTestUser(t, client, org)
	app, appGroup := createApplicationFixture(t, client, org, true)
	path := applicationPath(org, appGroup, app.PublicID)

	// Before: versions with no metadata, or other metadata.
	now := time.Now()
	old := func(name string, at time.Duration, metadata map[string]interface{}) {
		client.Version.Create().SetPublicID(uuid.New()).SetVersion(name).SetApplicationID(app.ID).
			SetCreatedAt(now.Add(at)).SetMetadata(metadata).SaveX(t.Context())
	}
	old("1.0.0", -6*time.Hour, nil)
	old("1.0.1-feat-a.1", -5*time.Hour, map[string]interface{}{"ticket": "A-1"})
	old("1.0.1", -4*time.Hour, nil)

	// The keys become required, and the application names them.
	w, _ := putApplication(t, appRouter, path, `{
		"version_requirements": {"version_type": {"type": "semver"}, "version_metadata_requirements": [
			{"key": "commit", "optional": false}, {"key": "db", "optional": false}
		]},
		"linkage_key": "commit", "shading_key": "db", "info_url_key": "pr_url"
	}`)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())

	// After: versions created through the API, with the required values.
	create := func(name, commit, prURL string) {
		body, err := json.Marshal(map[string]any{"version": name, "metadata": map[string]any{"commit": commit, "db": "9b2d", "pr_url": prURL}})
		require.NoError(t, err)
		w := doRequest(t, versionRouter, http.MethodPost, path+"/versions", string(body))
		require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	}
	create("1.0.2-feat-b.1", "b1", "https://example.com/pull/2")
	create("1.0.2", "b1", "javascript:alert(1)")

	code, tree := getReleaseTree(t, versionRouter, org, appGroup, app.PublicID)
	require.Equal(t, http.StatusOK, code)
	got := map[string]dto.ReleaseTreeBuild{}
	for _, c := range tree.Columns {
		if c.Release != nil {
			got[c.Release.Version] = *c.Release
		}
		for _, l := range c.Lines {
			for _, b := range l.Builds {
				got[b.Version] = b
			}
		}
	}
	assert.Equal(t, "1.0.2", got["1.0.2-feat-b.1"].Became)
	assert.Equal(t, "1.0.2-feat-b.1", got["1.0.2"].BuiltAs)
	assert.Equal(t, "https://example.com/pull/2", got["1.0.2-feat-b.1"].InfoURL)
	assert.Empty(t, got["1.0.2"].InfoURL, "only an http or https address counts")
	for _, name := range []string{"1.0.0", "1.0.1-feat-a.1", "1.0.1"} {
		b, ok := got[name]
		require.True(t, ok, name)
		assert.Empty(t, b.Became, name)
		assert.Empty(t, b.BuiltAs, name)
		assert.Empty(t, b.LinkageConflicts, name)
		assert.Empty(t, b.ShadingValue, name)
		assert.Empty(t, b.InfoURL, name)
	}

	w = doRequest(t, versionRouter, http.MethodGet, path+"/versions", "")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var list dto.PaginatedResponse[dto.VersionListResponseModel]
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &list))
	infoURLs := map[string]string{}
	for _, v := range list.Data {
		infoURLs[v.Version] = v.InfoURL
	}
	assert.Equal(t, map[string]string{
		"1.0.0": "", "1.0.1-feat-a.1": "", "1.0.1": "",
		"1.0.2-feat-b.1": "https://example.com/pull/2", "1.0.2": "",
	}, infoURLs)
}
