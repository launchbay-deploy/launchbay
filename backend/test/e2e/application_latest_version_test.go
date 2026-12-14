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

// An application's newest version is not whichever one was created last: an
// application that uses semver orders its versions by semver, and a hotfix is
// routinely published after the release it is behind. The versions list
// endpoint can only order by creation date, so the answer has to come from the
// application itself.

func TestApplicationLatestVersionUsesSemverOrderNotCreationOrder(t *testing.T) {
	router, client, cleanup := setupApplicationRouter(t)
	defer cleanup()

	org := CreateTestOrganization(t, client)
	CreateTestUser(t, client, org)
	app, appGroup := createApplicationFixture(t, client, org, true)

	// 1.10.0 ships, then 1.9.1 is published as a hotfix on the older line.
	// Newest by creation is 1.9.1; newest by semver is 1.10.0.
	createVersionAt(t, client, app, "1.9.0", time.Now().Add(-72*time.Hour))
	createVersionAt(t, client, app, "1.10.0", time.Now().Add(-48*time.Hour))
	createVersionAt(t, client, app, "1.9.1", time.Now().Add(-1*time.Hour))

	detail := getApplicationDetail(t, router, org, appGroup, app)

	require.NotNil(t, detail.LatestVersion)
	assert.Equal(t, "1.10.0", detail.LatestVersion.Version,
		"a hotfix published later must not become the latest version")
}

func TestApplicationLatestVersionStripsTheConfiguredPrefix(t *testing.T) {
	router, client, cleanup := setupApplicationRouter(t)
	defer cleanup()

	org := CreateTestOrganization(t, client)
	CreateTestUser(t, client, org)
	app, appGroup := createApplicationFixture(t, client, org, true)
	app = app.Update().SetVersionRequirements(semverType("app-")).SaveX(t.Context())

	// As strings "app-1.9.1" sorts above "app-1.10.0", and "zzz" above both.
	// With the prefix removed they order by semver, and a version without the
	// prefix does not parse, so it can never be the latest.
	createVersionAt(t, client, app, "app-1.10.0", time.Now().Add(-48*time.Hour))
	createVersionAt(t, client, app, "app-1.9.1", time.Now().Add(-2*time.Hour))
	createVersionAt(t, client, app, "zzz", time.Now().Add(-1*time.Hour))

	detail := getApplicationDetail(t, router, org, appGroup, app)

	require.NotNil(t, detail.LatestVersion)
	assert.Equal(t, "app-1.10.0", detail.LatestVersion.Version)
}

func TestApplicationLatestVersionUsesCreationOrderWithoutSemver(t *testing.T) {
	router, client, cleanup := setupApplicationRouter(t)
	defer cleanup()

	org := CreateTestOrganization(t, client)
	CreateTestUser(t, client, org)
	app, appGroup := createApplicationFixture(t, client, org, false)

	// Names that semver could not order at all. The newest is simply the one
	// published last.
	createVersionAt(t, client, app, "2026-03-release", time.Now().Add(-48*time.Hour))
	createVersionAt(t, client, app, "2026-02-release", time.Now().Add(-1*time.Hour))

	detail := getApplicationDetail(t, router, org, appGroup, app)

	require.NotNil(t, detail.LatestVersion)
	assert.Equal(t, "2026-02-release", detail.LatestVersion.Version)
}

// The version type is the only switch: an application without one orders by
// creation, even for versions that would parse as semver.
func TestApplicationLatestVersionUsesCreationOrderWithoutAVersionType(t *testing.T) {
	router, client, cleanup := setupApplicationRouter(t)
	defer cleanup()

	org := CreateTestOrganization(t, client)
	CreateTestUser(t, client, org)
	app, appGroup := createApplicationFixture(t, client, org, false)

	createVersionAt(t, client, app, "1.10.0", time.Now().Add(-48*time.Hour))
	createVersionAt(t, client, app, "1.9.1", time.Now().Add(-1*time.Hour))

	detail := getApplicationDetail(t, router, org, appGroup, app)

	require.NotNil(t, detail.LatestVersion)
	assert.Equal(t, "1.9.1", detail.LatestVersion.Version)
}

func TestApplicationWithNoVersionsHasNoLatest(t *testing.T) {
	router, client, cleanup := setupApplicationRouter(t)
	defer cleanup()

	org := CreateTestOrganization(t, client)
	CreateTestUser(t, client, org)
	app, appGroup := createApplicationFixture(t, client, org, true)

	detail := getApplicationDetail(t, router, org, appGroup, app)

	assert.Nil(t, detail.LatestVersion, "an application with no versions has no newest one")
}

// createApplicationFixture makes an application whose version type is semver
// when semver is set, and one without a version type otherwise.
func createApplicationFixture(t *testing.T, client *ent.Client, org *ent.Organization, semver bool) (*ent.Application, *ent.ApplicationGroup) {
	t.Helper()

	dimGroup, err := client.DimensionGroup.Create().
		SetPublicID(uuid.New()).
		SetName("latest-version-dimensions").
		SetOrganizationID(org.ID).
		SetConfig(map[string]interface{}{
			"dimensions": map[string]interface{}{"environment": []interface{}{"dev", "prod"}},
		}).
		Save(t.Context())
	require.NoError(t, err)

	appGroup, err := client.ApplicationGroup.Create().
		SetPublicID(uuid.New()).
		SetName("latest-version-group").
		SetOrganizationID(org.ID).
		Save(t.Context())
	require.NoError(t, err)

	app, err := client.Application.Create().
		SetPublicID(uuid.New()).
		SetName("latest-version-app").
		SetApplicationgroupID(appGroup.ID).
		SetDimensiongroupID(dimGroup.ID).
		Save(t.Context())
	require.NoError(t, err)
	if semver {
		app = app.Update().SetVersionRequirements(semverType("")).SaveX(t.Context())
	}

	return app, appGroup
}

func createVersionAt(t *testing.T, client *ent.Client, app *ent.Application, name string, at time.Time) {
	t.Helper()

	_, err := client.Version.Create().
		SetPublicID(uuid.New()).
		SetVersion(name).
		SetApplicationID(app.ID).
		SetCreatedAt(at).
		Save(t.Context())
	require.NoError(t, err)
}

func getApplicationDetail(t *testing.T, router http.Handler, org *ent.Organization, appGroup *ent.ApplicationGroup, app *ent.Application) dto.ApplicationDetailResponseModel {
	t.Helper()

	url := "/api/v1/organizations/" + org.PublicID.String() +
		"/application-groups/" + appGroup.PublicID.String() +
		"/applications/" + app.PublicID.String()

	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, url, nil))
	require.Equal(t, http.StatusOK, w.Code, "body: %s", w.Body.String())

	var detail dto.ApplicationDetailResponseModel
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &detail))
	return detail
}
