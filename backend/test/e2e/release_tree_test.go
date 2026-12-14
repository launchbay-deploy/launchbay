package e2e

import (
	"encoding/json"
	"launchbay/ent"
	"launchbay/ent/application"
	"launchbay/ent/deploy"
	"launchbay/ent/version"
	"launchbay/internal/dto"
	"net/http"
	"net/http/httptest"
	neturl "net/url"
	"strconv"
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
	return getReleaseTreeBefore(t, router, org, appGroup, appID, "")
}

func getReleaseTreeBefore(t *testing.T, router http.Handler, org *ent.Organization, appGroup *ent.ApplicationGroup, appID uuid.UUID, before string) (int, dto.ReleaseTreeDetailResponseModel) {
	t.Helper()
	query := neturl.Values{}
	if before != "" {
		query.Set("before", before)
	}
	return getReleaseTreeQuery(t, router, org, appGroup, appID, query)
}

func getReleaseTreeQuery(t *testing.T, router http.Handler, org *ent.Organization, appGroup *ent.ApplicationGroup, appID uuid.UUID, query neturl.Values) (int, dto.ReleaseTreeDetailResponseModel) {
	t.Helper()

	url := "/api/v1/organizations/" + org.PublicID.String() +
		"/application-groups/" + appGroup.PublicID.String() +
		"/applications/" + appID.String() + "/release-tree"
	if len(query) > 0 {
		url += "?" + query.Encode()
	}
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

// setLive makes the named version the current version of target, as a
// successful deploy would.
func setLive(t *testing.T, client *ent.Client, app *ent.Application, name string, target map[string]string) {
	t.Helper()
	v := client.Version.Query().Where(version.HasApplicationWith(application.ID(app.ID)), version.Version(name)).OnlyX(t.Context())
	dep := client.Deploy.Create().SetApplicationID(app.ID).SetVersionID(v.ID).
		SetStatus(deploy.StatusSuccess).SetTargets(target).SaveX(t.Context())
	client.ApplicationCurrentVersion.Create().SetApplicationID(app.ID).SetDimensionCombination(target).
		SetCurrentVersionID(v.ID).SetCurrentDeployID(dep.ID).SaveX(t.Context())
}

func TestReleaseTreeEndpointShowsWhereVersionsAreLive(t *testing.T) {
	router, client, cleanup := setupVersionRouter(t)
	defer cleanup()

	org := CreateTestOrganization(t, client)
	CreateTestUser(t, client, org)
	// The fixture's dimension group has environment dev and prod.
	app, appGroup := createApplicationFixture(t, client, org, true)

	now := time.Now()
	for i := range 8 {
		createVersionAt(t, client, app, "1.0."+strconv.Itoa(i), now.Add(time.Duration(i-20)*time.Hour))
	}
	createVersionAt(t, client, app, "1.0.8-feat-a.1", now.Add(-time.Hour))
	setLive(t, client, app, "1.0.0", map[string]string{"environment": "prod"})
	setLive(t, client, app, "1.0.8-feat-a.1", map[string]string{"environment": "dev"})
	// A combination the group does not permit is not live anywhere.
	setLive(t, client, app, "1.0.6", map[string]string{"environment": "qa"})

	code, tree := getReleaseTree(t, router, org, appGroup, app.PublicID)
	require.Equal(t, http.StatusOK, code)

	cores := []string{}
	for _, c := range tree.Columns {
		cores = append(cores, c.Version)
	}
	assert.Equal(t, []string{"1.0.7", "1.0.6", "1.0.5", "1.0.4", "1.0.3", "1.0.2", "1.0.0"}, cores)

	newest := tree.Columns[0]
	require.Len(t, newest.Lines, 1)
	assert.Equal(t, []map[string]string{{"environment": "dev"}}, newest.Lines[0].Builds[0].LiveOn)
	assert.NotNil(t, newest.Release.LiveOn)
	assert.Empty(t, newest.Release.LiveOn)
	assert.Empty(t, tree.Columns[1].Release.LiveOn, "qa is not a valid combination")

	pinned := tree.Columns[6]
	assert.True(t, pinned.Pinned)
	assert.Equal(t, 1, pinned.HiddenReleases, "the gap hides 1.0.1")
	assert.Equal(t, []map[string]string{{"environment": "prod"}}, pinned.Release.LiveOn)
	assert.False(t, tree.Columns[5].Pinned)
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

func columnVersions(tree dto.ReleaseTreeDetailResponseModel) []string {
	out := []string{}
	for _, c := range tree.Columns {
		out = append(out, c.Version)
	}
	return out
}

func TestReleaseTreeEndpointPagesBackWithBefore(t *testing.T) {
	router, client, cleanup := setupVersionRouter(t)
	defer cleanup()

	org := CreateTestOrganization(t, client)
	CreateTestUser(t, client, org)
	app, appGroup := createApplicationFixture(t, client, org, true)
	app = app.Update().SetVersionRequirements(semverType("v")).SaveX(t.Context())

	now := time.Now()
	for i := range 14 {
		createVersionAt(t, client, app, "v1.0."+strconv.Itoa(i), now.Add(time.Duration(i-40)*time.Hour))
	}

	code, first := getReleaseTree(t, router, org, appGroup, app.PublicID)
	require.Equal(t, http.StatusOK, code)
	assert.Equal(t, []string{"v1.0.13", "v1.0.12", "v1.0.11", "v1.0.10", "v1.0.9", "v1.0.8"}, columnVersions(first))
	assert.Equal(t, 8, first.OlderReleases)
	assert.Equal(t, "v1.0.8", first.OlderBefore)
	assert.Equal(t, 0, first.NewerReleases)

	code, second := getReleaseTreeBefore(t, router, org, appGroup, app.PublicID, first.OlderBefore)
	require.Equal(t, http.StatusOK, code)
	assert.Equal(t, []string{"v1.0.7", "v1.0.6", "v1.0.5", "v1.0.4", "v1.0.3", "v1.0.2"}, columnVersions(second))
	assert.Equal(t, 2, second.OlderReleases)
	assert.Equal(t, 6, second.NewerReleases)
	assert.Empty(t, second.NewerBefore, "the newer page is the first page")

	for _, bad := range []string{"1.0.8", "v1.0.8-rc.1", "vnightly"} {
		code, _ := getReleaseTreeBefore(t, router, org, appGroup, app.PublicID, bad)
		assert.Equal(t, http.StatusUnprocessableEntity, code, bad)
	}
}

func TestReleaseTreeEndpointShowsTheAskedNumberOfReleases(t *testing.T) {
	router, client, cleanup := setupVersionRouter(t)
	defer cleanup()

	org := CreateTestOrganization(t, client)
	CreateTestUser(t, client, org)
	app, appGroup := createApplicationFixture(t, client, org, true)
	app = app.Update().SetVersionRequirements(semverType("v")).SaveX(t.Context())

	now := time.Now()
	for i := range 14 {
		createVersionAt(t, client, app, "v1.0."+strconv.Itoa(i), now.Add(time.Duration(i-40)*time.Hour))
	}

	code, first := getReleaseTreeQuery(t, router, org, appGroup, app.PublicID, neturl.Values{"releases": {"9"}})
	require.Equal(t, http.StatusOK, code)
	assert.Equal(t, []string{"v1.0.13", "v1.0.12", "v1.0.11", "v1.0.10", "v1.0.9", "v1.0.8", "v1.0.7", "v1.0.6", "v1.0.5"}, columnVersions(first))
	assert.Equal(t, 5, first.OlderReleases)
	assert.Equal(t, "v1.0.5", first.OlderBefore)

	code, second := getReleaseTreeQuery(t, router, org, appGroup, app.PublicID, neturl.Values{"releases": {"9"}, "before": {first.OlderBefore}})
	require.Equal(t, http.StatusOK, code)
	assert.Equal(t, []string{"v1.0.4", "v1.0.3", "v1.0.2", "v1.0.1", "v1.0.0"}, columnVersions(second))
	assert.Equal(t, 9, second.NewerReleases)

	for _, bad := range []string{"0", "31", "six"} {
		code, _ := getReleaseTreeQuery(t, router, org, appGroup, app.PublicID, neturl.Values{"releases": {bad}})
		assert.Equal(t, http.StatusUnprocessableEntity, code, bad)
	}
	code, _ = getReleaseTreeQuery(t, router, org, appGroup, app.PublicID, neturl.Values{"releases": {"30"}})
	assert.Equal(t, http.StatusOK, code)
}

func TestReleaseTreeEndpointFoldsLinesWithNoRecentBuild(t *testing.T) {
	router, client, cleanup := setupVersionRouter(t)
	defer cleanup()

	org := CreateTestOrganization(t, client)
	CreateTestUser(t, client, org)
	app, appGroup := createApplicationFixture(t, client, org, true)

	now := time.Now()
	day := 24 * time.Hour
	createVersionAt(t, client, app, "1.0.0", now.Add(-90*day))
	createVersionAt(t, client, app, "1.0.1-feat-old.1", now.Add(-30*day))
	createVersionAt(t, client, app, "1.0.1-fix-live.1", now.Add(-30*day))
	createVersionAt(t, client, app, "1.0.1-feat-new.1", now.Add(-day))
	setLive(t, client, app, "1.0.1-fix-live.1", map[string]string{"environment": "dev"})

	code, tree := getReleaseTree(t, router, org, appGroup, app.PublicID)
	require.Equal(t, http.StatusOK, code)
	require.Len(t, tree.Columns, 1)
	folded := map[string]bool{}
	for _, l := range tree.Columns[0].Lines {
		folded[l.Name] = l.Folded
	}
	assert.Equal(t, map[string]bool{"feat-old": true, "fix-live": false, "feat-new": false}, folded)
}

func TestReleaseTreeEndpointDrawsAnOnlyRCApplicationFromTheStart(t *testing.T) {
	router, client, cleanup := setupVersionRouter(t)
	defer cleanup()

	org := CreateTestOrganization(t, client)
	CreateTestUser(t, client, org)
	app, appGroup := createApplicationFixture(t, client, org, true)
	app = app.Update().SetVersionRequirements(semverType("v")).SaveX(t.Context())

	now := time.Now()
	createVersionAt(t, client, app, "v1.0.0-rc.1", now.Add(-2*time.Hour))
	createVersionAt(t, client, app, "v1.0.0-rc.2", now.Add(-time.Hour))
	setLive(t, client, app, "v1.0.0-rc.2", map[string]string{"environment": "prod"})

	code, tree := getReleaseTree(t, router, org, appGroup, app.PublicID)
	require.Equal(t, http.StatusOK, code)

	require.Len(t, tree.Columns, 1)
	start := tree.Columns[0]
	assert.True(t, start.Start)
	assert.False(t, start.Released)
	assert.Nil(t, start.Release)
	assert.Empty(t, start.Version)
	assert.False(t, start.Pinned)
	require.Len(t, start.Lines, 1)
	line := start.Lines[0]
	assert.Equal(t, "rc", line.Name)
	assert.Equal(t, "v1.0.0", line.ReleaseVersion)
	require.Len(t, line.Builds, 2)
	assert.Equal(t, []map[string]string{{"environment": "prod"}}, line.Builds[1].LiveOn)
}
