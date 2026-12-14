package e2e

import (
	"encoding/json"
	"launchbay/ent"
	"launchbay/internal/dto"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The release tree endpoint lays out an application's published versions; the
// tree logic itself is pinned in internal/logic. These tests cover what only
// the endpoint does: loading the application's versions, applying its
// Ordering Rule and version prefix, and leaving drafts out.

func getReleaseTree(t *testing.T, router http.Handler, org *ent.Organization, appGroup *ent.ApplicationGroup, appID uuid.UUID) (int, dto.ReleaseTreeDetailResponseModel) {
	t.Helper()

	url := "/api/v1/organizations/" + org.PublicID.String() +
		"/application-groups/" + appGroup.PublicID.String() +
		"/applications/" + appID.String() + "/release-tree"
	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, url, nil))

	var tree dto.ReleaseTreeDetailResponseModel
	if w.Code == http.StatusOK {
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &tree))
	}
	return w.Code, tree
}

func TestReleaseTreeEndpoint(t *testing.T) {
	router, client, cleanup := setupVersionRouter(t)
	defer cleanup()

	org := CreateTestOrganization(t, client)
	CreateTestUser(t, client, org)
	app, appGroup := createApplicationFixture(t, client, org, true)
	app = app.Update().SetVersionRequirements(semverType("v")).SaveX(t.Context())

	now := time.Now()
	createVersionAt(t, client, app, "v1.4.0", now.Add(-5*time.Hour))
	createVersionAt(t, client, app, "v1.4.1-feat-c.1", now.Add(-4*time.Hour))
	createVersionAt(t, client, app, "v1.4.1-feat-c.2", now.Add(-3*time.Hour))
	createVersionAt(t, client, app, "v1.4.3-fix-login.1", now.Add(-2*time.Hour))
	createVersionAt(t, client, app, "nightly", now.Add(-1*time.Hour))
	_, err := client.Version.Create().SetPublicID(uuid.New()).SetVersion("v1.4.1-draft.1").
		SetApplicationID(app.ID).SetDraft(true).Save(t.Context())
	require.NoError(t, err)

	code, tree := getReleaseTree(t, router, org, appGroup, app.PublicID)
	require.Equal(t, http.StatusOK, code)

	require.Len(t, tree.Columns, 2)
	missing, released := tree.Columns[0], tree.Columns[1]

	assert.Equal(t, "v1.4.2", missing.Version)
	assert.False(t, missing.Released)
	assert.Nil(t, missing.Release)
	require.Len(t, missing.Lines, 1)
	assert.Equal(t, "fix-login", missing.Lines[0].Name)
	assert.Equal(t, "v1.4.3", missing.Lines[0].ReleaseVersion)

	assert.Equal(t, "v1.4.0", released.Version)
	assert.True(t, released.Released)
	require.NotNil(t, released.Release)
	assert.Equal(t, "v1.4.0", released.Release.Version)
	assert.NotNil(t, released.MetadataVariants)
	require.Len(t, released.Lines, 1, "the draft is not on the tree")
	line := released.Lines[0]
	assert.Equal(t, "feat-c", line.Name)
	assert.Equal(t, "v1.4.1", line.ReleaseVersion)
	require.Len(t, line.Builds, 2)
	assert.Equal(t, "v1.4.1-feat-c.1", line.Builds[0].Version)
	assert.Equal(t, "v1.4.1-feat-c.2", line.Builds[1].Version)
	assert.NotEqual(t, uuid.Nil, line.Builds[1].ID)
}

func TestReleaseTreeEndpointIsEmptyWithoutTheSemverVersionType(t *testing.T) {
	router, client, cleanup := setupVersionRouter(t)
	defer cleanup()

	org := CreateTestOrganization(t, client)
	CreateTestUser(t, client, org)
	app, appGroup := createApplicationFixture(t, client, org, false)
	createVersionAt(t, client, app, "1.4.0", time.Now())

	code, tree := getReleaseTree(t, router, org, appGroup, app.PublicID)
	require.Equal(t, http.StatusOK, code)
	assert.NotNil(t, tree.Columns)
	assert.Empty(t, tree.Columns)
}

func TestReleaseTreeEndpointUnknownApplication(t *testing.T) {
	router, client, cleanup := setupVersionRouter(t)
	defer cleanup()

	org := CreateTestOrganization(t, client)
	CreateTestUser(t, client, org)
	_, appGroup := createApplicationFixture(t, client, org, true)

	code, _ := getReleaseTree(t, router, org, appGroup, uuid.New())
	assert.Equal(t, http.StatusNotFound, code)
}
