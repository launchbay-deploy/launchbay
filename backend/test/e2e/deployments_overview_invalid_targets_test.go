package e2e

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"launchbay/internal/dto"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// An application's dimension group changes over time, and a deploy keeps the
// dimensions it ran with. So an application can carry deploys against
// combinations the group no longer permits: nothing can deploy to them and
// nothing can supersede what is there. The overview names them, so that
// whatever judges whether an application is healthy can skip them rather than
// hold it to a target it no longer has.

func TestDeploymentsOverviewNamesTargetsTheDimensionGroupNoLongerPermits(t *testing.T) {
	router, client := setupDeployTestRouter(t)
	defer client.Close()
	ctx := context.Background()

	org, err := client.Organization.Create().
		SetPublicID(uuid.New()).SetName("test-org").SetDisplayName("Test Org").Save(ctx)
	require.NoError(t, err)
	CreateTestUser(t, client, org)

	// The group declares one dimension. It used to declare a second.
	dimGroup, err := client.DimensionGroup.Create().
		SetPublicID(uuid.New()).SetName("Test Dimensions").SetOrganizationID(org.ID).
		SetConfig(map[string]interface{}{
			"dimensions": map[string]interface{}{
				"environment": []interface{}{"staging", "prod"},
			},
		}).Save(ctx)
	require.NoError(t, err)

	appGroup, err := client.ApplicationGroup.Create().
		SetPublicID(uuid.New()).SetName("Test App Group").SetOrganizationID(org.ID).Save(ctx)
	require.NoError(t, err)

	app, err := client.Application.Create().
		SetPublicID(uuid.New()).SetName("test-app").
		SetApplicationgroupID(appGroup.ID).SetDimensiongroupID(dimGroup.ID).Save(ctx)
	require.NoError(t, err)

	version, err := client.Version.Create().
		SetPublicID(uuid.New()).SetVersion("1.0.0").SetApplicationID(app.ID).Save(ctx)
	require.NoError(t, err)

	// Two deploys to targets the group still permits, and two to one it does
	// not: the same retired target twice, so it must be named once.
	for _, targets := range []map[string]string{
		{"environment": "staging"},
		{"environment": "prod"},
		{"environment": "staging", "provider": "azure"},
		{"environment": "staging", "provider": "azure"},
	} {
		_, err := client.Deploy.Create().
			SetPublicID(uuid.New()).SetStatus("success").SetTargets(targets).
			SetVersionID(version.ID).SetApplicationID(app.ID).Save(ctx)
		require.NoError(t, err)
	}

	item := overviewItemFor(t, router, org.PublicID, app.PublicID)

	assert.Len(t, item.Deploys, 4, "every deploy stays in the overview: they are real history")
	assert.Equal(t, []map[string]string{{"environment": "staging", "provider": "azure"}},
		item.InvalidCombinations)
}

func TestDeploymentsOverviewNamesNoTargetsWhenEveryDeployIsStillReachable(t *testing.T) {
	router, client := setupDeployTestRouter(t)
	defer client.Close()
	ctx := context.Background()

	org, err := client.Organization.Create().
		SetPublicID(uuid.New()).SetName("test-org").SetDisplayName("Test Org").Save(ctx)
	require.NoError(t, err)
	CreateTestUser(t, client, org)

	dimGroup, err := client.DimensionGroup.Create().
		SetPublicID(uuid.New()).SetName("Test Dimensions").SetOrganizationID(org.ID).
		SetConfig(map[string]interface{}{
			"dimensions": map[string]interface{}{
				"environment": []interface{}{"staging", "prod"},
			},
		}).Save(ctx)
	require.NoError(t, err)

	appGroup, err := client.ApplicationGroup.Create().
		SetPublicID(uuid.New()).SetName("Test App Group").SetOrganizationID(org.ID).Save(ctx)
	require.NoError(t, err)

	app, err := client.Application.Create().
		SetPublicID(uuid.New()).SetName("test-app").
		SetApplicationgroupID(appGroup.ID).SetDimensiongroupID(dimGroup.ID).Save(ctx)
	require.NoError(t, err)

	version, err := client.Version.Create().
		SetPublicID(uuid.New()).SetVersion("1.0.0").SetApplicationID(app.ID).Save(ctx)
	require.NoError(t, err)

	_, err = client.Deploy.Create().
		SetPublicID(uuid.New()).SetStatus("failure").SetTargets(map[string]string{"environment": "prod"}).
		SetVersionID(version.ID).SetApplicationID(app.ID).Save(ctx)
	require.NoError(t, err)

	item := overviewItemFor(t, router, org.PublicID, app.PublicID)

	assert.Empty(t, item.InvalidCombinations,
		"a failing deploy to a target that still exists must not be explained away")
}

// overviewItemFor reads the organization's deployments overview and returns
// the entry for one application.
func overviewItemFor(t *testing.T, router http.Handler, orgID, appID uuid.UUID) dto.DeploymentOverviewItemResponseModel {
	t.Helper()

	req := httptest.NewRequest(http.MethodGet, "/api/v1/organizations/"+orgID.String()+"/deployments-overview", nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())

	var overview dto.DeploymentsOverviewResponseModel
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &overview))

	for _, item := range overview.Deployments {
		if item.ID == appID {
			return item
		}
	}
	t.Fatalf("application %s is not in the deployments overview", appID)
	return dto.DeploymentOverviewItemResponseModel{}
}
