package e2e

import (
	"context"
	"net/http"
	"testing"
	"time"

	deployent "launchbay/ent/deploy"
	"launchbay/internal/dto"
	"launchbay/internal/repository"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// An open value is listed for its application once something has deployed to
// it, and can be retired: it loses its current version, keeps its deploys,
// and comes back when deployed to again. See "Retire (an open value)" in the
// backend glossary.

func (f *appliesFixture) openValuesPath() string {
	return f.applicationPath() + "/open-values"
}

func (f *appliesFixture) listOpenValues(t *testing.T, query string) []dto.OpenValueListResponseModel {
	t.Helper()
	resp := f.rest(t, http.MethodGet, f.openValuesPath()+query, nil)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	return decodeJSON[[]dto.OpenValueListResponseModel](t, resp)
}

func (f *appliesFixture) retire(t *testing.T, id uuid.UUID) *http.Response {
	t.Helper()
	return f.rest(t, http.MethodPost, f.openValuesPath()+"/"+id.String()+"/retire", nil)
}

// openValueNamed finds value among the application's open values.
func (f *appliesFixture) openValueNamed(t *testing.T, value string) dto.OpenValueListResponseModel {
	t.Helper()
	for _, v := range f.listOpenValues(t, "") {
		if v.Value == value {
			return v
		}
	}
	require.Failf(t, "no such open value", "%s", value)
	return dto.OpenValueListResponseModel{}
}

// deployID is the ID of the deploy a create-deploy response returned.
func deployID(t *testing.T, body map[string]any) uuid.UUID {
	t.Helper()
	id, err := uuid.Parse(body["deploy"].(map[string]any)["id"].(string))
	require.NoError(t, err)
	return id
}

// succeed finishes a deploy successfully and records its version as current
// on its target, as the worker does.
func (f *appliesFixture) succeed(t *testing.T, body map[string]any) {
	t.Helper()
	ctx := context.Background()
	f.finish(t, body, deployent.StatusSuccess)
	dep, err := f.client.Deploy.Query().Where(deployent.PublicID(deployID(t, body))).Only(ctx)
	require.NoError(t, err)
	_, err = repository.NewApplicationCurrentVersionRepository(f.client).
		UpsertCurrentVersion(ctx, f.app.ID, dep.Targets, f.version.ID, dep.ID)
	require.NoError(t, err)
}

// deployTo creates a deploy to target and finishes it successfully.
func (f *appliesFixture) deployTo(t *testing.T, target map[string]string) uuid.UUID {
	t.Helper()
	status, body := f.createDeploy(t, target)
	require.Equal(t, http.StatusCreated, status, "%v", body)
	f.succeed(t, body)
	return deployID(t, body)
}

func TestOpenValues_ListingShowsActiveValuesWithCurrentVersionAndLastDeploy(t *testing.T) {
	f := setupOpen(t)
	f.deployTo(t, devBranch("feature-a"))
	last := f.deployTo(t, devBranch("feature-a"))
	f.deployTo(t, map[string]string{"environment": "prod"})

	values := f.listOpenValues(t, "")
	require.Len(t, values, 1, "a target with no open value adds none")
	got := values[0]
	assert.Equal(t, "branch", got.Dimension)
	assert.Equal(t, "feature-a", got.Value)
	assert.Equal(t, dto.OpenValueStatusActive, got.Status)
	require.Len(t, got.CurrentVersions, 1)
	assert.Equal(t, devBranch("feature-a"), got.CurrentVersions[0].Targets)
	assert.Equal(t, "1.0.0", got.CurrentVersions[0].Version)
	assert.Equal(t, last, got.CurrentVersions[0].DeployID)
	require.NotNil(t, got.LastDeploy)
	assert.Equal(t, last, got.LastDeploy.ID)
	assert.Equal(t, dto.DeployStatus("success"), got.LastDeploy.Status)
}

func TestOpenValues_AValueWithOnlyAFailedDeployHasNoCurrentVersion(t *testing.T) {
	f := setupOpen(t)
	status, body := f.createDeploy(t, devBranch("broken"))
	require.Equal(t, http.StatusCreated, status, "%v", body)
	f.finish(t, body, deployent.StatusFailure)

	got := f.openValueNamed(t, "broken")
	assert.Empty(t, got.CurrentVersions)
	require.NotNil(t, got.LastDeploy)
	assert.Equal(t, dto.DeployStatus("failure"), got.LastDeploy.Status)
}

func TestOpenValues_ListingFiltersByStatusAndDimension(t *testing.T) {
	f := setupOpen(t)
	f.deployTo(t, devBranch("feature-a"))
	f.deployTo(t, devBranch("feature-b"))
	resp := f.retire(t, f.openValueNamed(t, "feature-b").ID)
	require.Equal(t, http.StatusOK, resp.StatusCode)

	active := f.listOpenValues(t, "?status=active")
	require.Len(t, active, 1)
	assert.Equal(t, "feature-a", active[0].Value)

	retired := f.listOpenValues(t, "?status=retired")
	require.Len(t, retired, 1)
	assert.Equal(t, "feature-b", retired[0].Value)

	assert.Len(t, f.listOpenValues(t, "?dimension=branch"), 2)
	assert.Empty(t, f.listOpenValues(t, "?dimension=environment"), "a fixed dimension has no open values")

	resp = f.rest(t, http.MethodGet, f.openValuesPath()+"?status=gone", nil)
	assert.Equal(t, http.StatusUnprocessableEntity, resp.StatusCode)
}

func TestOpenValues_RetiringRemovesTheCurrentVersionAndKeepsTheDeploys(t *testing.T) {
	f := setupOpen(t)
	retiredDeploy := f.deployTo(t, devBranch("feature-a"))
	keptDeploy := f.deployTo(t, devBranch("feature-b"))
	before := f.deployCount(t)

	resp := f.retire(t, f.openValueNamed(t, "feature-a").ID)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	got := decodeJSON[dto.OpenValueDetailResponseModel](t, resp)
	assert.Equal(t, dto.OpenValueStatusRetired, got.Status)
	assert.Empty(t, got.CurrentVersions)
	require.NotNil(t, got.LastDeploy, "the last deploy is still there to show")
	assert.Equal(t, retiredDeploy, got.LastDeploy.ID)

	assert.Equal(t, before, f.deployCount(t), "deploys stay in the history")
	assert.Equal(t, dto.DeployStatus("success"), f.restGetDeploy(t, f.alpha, f.app, retiredDeploy.String()).Status)

	other := f.openValueNamed(t, "feature-b")
	assert.Equal(t, dto.OpenValueStatusActive, other.Status, "other values are untouched")
	require.Len(t, other.CurrentVersions, 1)
	assert.Equal(t, keptDeploy, other.CurrentVersions[0].DeployID)

	// Retiring it again changes nothing.
	resp = f.retire(t, got.ID)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	assert.Equal(t, dto.OpenValueStatusRetired, decodeJSON[dto.OpenValueDetailResponseModel](t, resp).Status)
}

func TestOpenValues_DeployingToARetiredValueMakesItActiveAgain(t *testing.T) {
	f := setupOpen(t)
	f.deployTo(t, devBranch("feature-a"))
	value := f.openValueNamed(t, "feature-a")
	require.Equal(t, http.StatusOK, f.retire(t, value.ID).StatusCode)

	again := f.deployTo(t, devBranch("feature-a"))

	got := f.openValueNamed(t, "feature-a")
	assert.Equal(t, value.ID, got.ID, "it is the same open value")
	assert.Equal(t, dto.OpenValueStatusActive, got.Status)
	require.Len(t, got.CurrentVersions, 1)
	assert.Equal(t, again, got.CurrentVersions[0].DeployID)
}

func TestOpenValues_RetireIsRefusedWhileADeployToTheValueHasNotFinished(t *testing.T) {
	f := setupOpen(t)
	f.deployTo(t, devBranch("feature-a"))
	status, body := f.createDeploy(t, devBranch("feature-a"))
	require.Equal(t, http.StatusCreated, status, "%v", body)
	live := deployID(t, body)
	value := f.openValueNamed(t, "feature-a")

	for _, s := range []deployent.Status{
		deployent.StatusPending, deployent.StatusAccepted, deployent.StatusRunning, deployent.StatusCancelling,
	} {
		_, err := f.client.Deploy.Update().Where(deployent.PublicID(live)).SetStatus(s).Save(context.Background())
		require.NoError(t, err)

		resp := f.retire(t, value.ID)
		require.Equal(t, http.StatusConflict, resp.StatusCode, "status %s", s)
		problem := decodeJSON[map[string]any](t, resp)
		assert.Contains(t, problem["detail"], "branch=feature-a", "status %s", s)
		assert.Contains(t, problem["detail"], live.String(), "status %s", s)
		assert.Contains(t, problem["detail"], string(s), "status %s", s)

		got := f.openValueNamed(t, "feature-a")
		assert.Equal(t, dto.OpenValueStatusActive, got.Status, "status %s", s)
		assert.Len(t, got.CurrentVersions, 1, "status %s", s)
	}

	_, err := f.client.Deploy.Update().Where(deployent.PublicID(live)).
		SetStatus(deployent.StatusCancelled).SetFinished(time.Now()).Save(context.Background())
	require.NoError(t, err)
	assert.Equal(t, http.StatusOK, f.retire(t, value.ID).StatusCode, "a finished deploy does not block it")
}

func TestOpenValues_ALiveDeployToAnotherValueDoesNotBlockRetiring(t *testing.T) {
	f := setupOpen(t)
	f.deployTo(t, devBranch("feature-a"))
	status, body := f.createDeploy(t, devBranch("feature-b"))
	require.Equal(t, http.StatusCreated, status, "%v", body)

	assert.Equal(t, http.StatusOK, f.retire(t, f.openValueNamed(t, "feature-a").ID).StatusCode)
}

func TestOpenValues_OnlyTheApplicationsOrganizationCanListOrRetire(t *testing.T) {
	f := setupOpen(t)
	f.deployTo(t, devBranch("feature-a"))
	value := f.openValueNamed(t, "feature-a")
	outsider := bearer(f.userToken(t, f.beta))

	resp := f.do(t, http.MethodGet, f.openValuesPath(), outsider, nil)
	assert.Equal(t, http.StatusForbidden, resp.StatusCode)
	resp = f.do(t, http.MethodPost, f.openValuesPath()+"/"+value.ID.String()+"/retire", outsider, nil)
	assert.Equal(t, http.StatusForbidden, resp.StatusCode)
	resp = f.do(t, http.MethodPost, f.openValuesPath()+"/"+value.ID.String()+"/retire", nil, nil)
	assert.Equal(t, http.StatusUnauthorized, resp.StatusCode)

	assert.Equal(t, dto.OpenValueStatusActive, f.openValueNamed(t, "feature-a").Status)
}

func TestOpenValues_RetiringAnUnknownValueIsNotFound(t *testing.T) {
	f := setupOpen(t)
	assert.Equal(t, http.StatusNotFound, f.retire(t, uuid.New()).StatusCode)

	// Another application's value is unknown here, even in the same group.
	other, otherVersion := f.openApplication(t, "other", f.app.DimensionGroupID)
	status, body := f.restCreateDeploy(t, f.alpha, other, otherVersion.PublicID, devBranch("feature-a"))
	require.Equal(t, http.StatusCreated, status, "%v", body)
	values := f.openValues(t, other)
	require.Len(t, values, 1)
	assert.Equal(t, http.StatusNotFound, f.retire(t, values[0].PublicID).StatusCode)
}

func TestOpenValues_MCPRetireNeedsTheDeployScope(t *testing.T) {
	f := setupOpen(t)
	f.deployTo(t, devBranch("feature-a"))
	args := map[string]any{"application": "previewed", "dimension": "branch", "value": "feature-a"}

	msg := callToolErr(t, f.readSession(t, f.alpha), "retire_open_value", args)
	assert.Contains(t, msg, `"deploy"`)
	assert.Equal(t, dto.OpenValueStatusActive, f.openValueNamed(t, "feature-a").Status)

	session := f.deploySession(t, f.alpha, "Claude")
	got := callToolOK[struct {
		Dimension string `json:"dimension"`
		Value     string `json:"value"`
		Status    string `json:"status"`
	}](t, session, "retire_open_value", args)
	assert.Equal(t, "branch", got.Dimension)
	assert.Equal(t, "feature-a", got.Value)
	assert.Equal(t, "retired", got.Status)
	assert.Equal(t, dto.OpenValueStatusRetired, f.openValueNamed(t, "feature-a").Status)

	msg = callToolErr(t, session, "retire_open_value",
		map[string]any{"application": "previewed", "dimension": "branch", "value": "never-deployed"})
	assert.Contains(t, msg, "never-deployed")
}

func TestOpenValues_MCPRetireIsRefusedWhileADeployIsLive(t *testing.T) {
	f := setupOpen(t)
	status, body := f.createDeploy(t, devBranch("feature-a"))
	require.Equal(t, http.StatusCreated, status, "%v", body)

	msg := callToolErr(t, f.deploySession(t, f.alpha, "Claude"), "retire_open_value",
		map[string]any{"application": "previewed", "dimension": "branch", "value": "feature-a"})
	assert.Contains(t, msg, "has not finished")
}

type toolOpenDimension struct {
	AcceptsNewValues bool     `json:"accepts_new_values"`
	Active           []string `json:"active"`
}

func TestOpenValues_MCPListDeployTargetsShowsActiveOpenValues(t *testing.T) {
	f := setupOpen(t)
	f.deployTo(t, devBranch("feature-b"))
	f.deployTo(t, devBranch("feature-a"))
	f.deployTo(t, devBranch("old"))
	require.Equal(t, http.StatusOK, f.retire(t, f.openValueNamed(t, "old").ID).StatusCode)
	session := f.readSession(t, f.alpha)

	got := callToolOK[struct {
		DeployTargets []map[string]string          `json:"deploy_targets"`
		OpenValues    map[string]toolOpenDimension `json:"open_values"`
	}](t, session, "list_deploy_targets", map[string]any{"application": "previewed"})
	assert.Len(t, got.DeployTargets, 2, "dev and prod")
	assert.Equal(t, map[string]toolOpenDimension{
		"branch": {AcceptsNewValues: true, Active: []string{"feature-a", "feature-b"}},
	}, got.OpenValues)

	only := callToolOK[struct {
		DeployTargets []map[string]string          `json:"deploy_targets"`
		OpenValues    map[string]toolOpenDimension `json:"open_values"`
	}](t, session, "list_deploy_targets", map[string]any{"application": "previewed", "only_open_values": true})
	assert.Empty(t, only.DeployTargets)
	assert.Equal(t, got.OpenValues, only.OpenValues)
}

func TestOpenValues_MCPRetireIsListedDestructive(t *testing.T) {
	f := setupOpen(t)
	tools, err := f.readSession(t, f.alpha).ListTools(context.Background(), nil)
	require.NoError(t, err)
	for _, tool := range tools.Tools {
		if tool.Name == "retire_open_value" {
			require.NotNil(t, tool.Annotations)
			assert.False(t, tool.Annotations.ReadOnlyHint)
			require.NotNil(t, tool.Annotations.DestructiveHint)
			assert.True(t, *tool.Annotations.DestructiveHint)
			return
		}
	}
	t.Fatal("retire_open_value is not listed")
}
