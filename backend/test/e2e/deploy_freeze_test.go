package e2e

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"launchbay/internal/dto"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// While a deploy freeze exists, nothing can be deployed to the deploy targets
// it covers. See "Deploy Freeze" in the backend glossary.

func (f *rolloutFixture) freezesPath(appID uuid.UUID) string {
	return f.appsPath() + "/" + appID.String() + "/deploy-freezes"
}

func (f *rolloutFixture) createFreeze(t *testing.T, appID uuid.UUID, dimensions map[string][]string, reason string) *httptest.ResponseRecorder {
	t.Helper()
	body := map[string]any{"reason": reason}
	if dimensions != nil {
		body["dimensions"] = dimensions
	}
	return f.do(t, http.MethodPost, f.freezesPath(appID), body)
}

func (f *rolloutFixture) mustFreeze(t *testing.T, appID uuid.UUID, envs ...string) dto.DeployFreezeDetailResponseModel {
	t.Helper()
	dimensions := map[string][]string{}
	if len(envs) > 0 {
		dimensions["env"] = envs
	}
	var freeze dto.DeployFreezeDetailResponseModel
	f.decode(t, f.createFreeze(t, appID, dimensions, "Christmas"), http.StatusCreated, &freeze)
	return freeze
}

func (f *rolloutFixture) lift(t *testing.T, appID, freezeID uuid.UUID) *httptest.ResponseRecorder {
	t.Helper()
	return f.do(t, http.MethodDelete, f.freezesPath(appID)+"/"+freezeID.String(), nil)
}

// assertFrozen asserts a response refuses because of freeze, saying why.
func assertFrozen(t *testing.T, w *httptest.ResponseRecorder, freeze dto.DeployFreezeDetailResponseModel) {
	t.Helper()
	require.Equal(t, http.StatusBadRequest, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), "frozen")
	assert.Contains(t, w.Body.String(), freeze.Reason)
	assert.Contains(t, w.Body.String(), freeze.ID.String())
}

func TestADeployFreezeRefusesDeploysToWhatItCovers(t *testing.T) {
	f := setupRolloutFixture(t)
	app := f.mustCreateApp(t, semverType(""), releaseOnlyIn("prod", "Prod releases only"))
	f.allowForcedDeploys(t, app.ID)
	version := f.addVersion(t, app.ID, "1.0.0")
	freeze := f.mustFreeze(t, app.ID, "prod")

	t.Run("it says who created it and why, in the list and on the application", func(t *testing.T) {
		assert.Equal(t, map[string][]string{"env": {"prod"}}, freeze.Dimensions)
		assert.NotEmpty(t, freeze.CreatedBy)
		assert.False(t, freeze.CreatedAt.IsZero())

		var list []dto.DeployFreezeListResponseModel
		f.decode(t, f.do(t, http.MethodGet, f.freezesPath(app.ID), nil), http.StatusOK, &list)
		require.Len(t, list, 1)
		assert.Equal(t, freeze.ID, list[0].ID)
		detail := f.detail(t, app.ID).DeployFreezes
		require.Len(t, detail, 1)
		assert.Equal(t, freeze.ID, detail[0].ID)
	})

	t.Run("a deploy is refused", func(t *testing.T) {
		assertFrozen(t, f.deploy(t, app.ID, version, "prod"), freeze)
	})

	t.Run("and so is a forced one, although it breaks a rule a force would set aside", func(t *testing.T) {
		assertFrozen(t, f.forceDeploy(t, app.ID, f.addVersion(t, app.ID, "2.0.0-rc1"), "prod", "prod is down"), freeze)
	})

	t.Run("and preflight says so before anyone tries", func(t *testing.T) {
		preflight := f.preflight(t, app.ID, version, "prod")
		assert.False(t, preflight.Valid)
		assert.Contains(t, preflight.ValidationMessage, freeze.ID.String())
	})

	t.Run("nothing was deployed, and other targets are not frozen", func(t *testing.T) {
		assert.Empty(t, f.listDeploys(t, app.ID))
		createdDeploy(t, f.deploy(t, app.ID, version, "dev"))
	})

	t.Run("nor are another application's", func(t *testing.T) {
		other := f.mustCreateApp(t, nil, nil)
		createdDeploy(t, f.deploy(t, other.ID, f.addVersion(t, other.ID, "1.0.0"), "prod"))
		assert.Equal(t, http.StatusNotFound, f.lift(t, other.ID, freeze.ID).Code, "a freeze is lifted through its own application")
	})

	t.Run("lifting one of two leaves what the other covers frozen", func(t *testing.T) {
		everything := f.mustFreeze(t, app.ID)
		require.Equal(t, http.StatusNoContent, f.lift(t, app.ID, freeze.ID).Code)
		assertFrozen(t, f.deploy(t, app.ID, version, "prod"), everything)
		assertFrozen(t, f.deploy(t, app.ID, version, "staging"), everything)

		require.Equal(t, http.StatusNoContent, f.lift(t, app.ID, everything.ID).Code)
		createdDeploy(t, f.deploy(t, app.ID, version, "prod"))
		assert.Equal(t, http.StatusNotFound, f.lift(t, app.ID, everything.ID).Code)
	})
}

func TestADeployFreezeNamesTargetsTheApplicationHas(t *testing.T) {
	f := setupRolloutFixture(t)
	app := f.mustCreateApp(t, nil, nil)

	for name, tc := range map[string]struct {
		dimensions map[string][]string
		reason     string
		want       string
	}{
		"a value the dimension does not have": {map[string][]string{"env": {"production"}}, "Christmas", "production"},
		"a dimension the group does not have": {map[string][]string{"region": {"us-east"}}, "Christmas", "region"},
		"a dimension with no values":          {map[string][]string{"env": {}}, "Christmas", "lists no values"},
		"no reason":                           {map[string][]string{"env": {"prod"}}, "  ", "reason"},
	} {
		t.Run(name, func(t *testing.T) {
			w := f.createFreeze(t, app.ID, tc.dimensions, tc.reason)
			require.Equal(t, http.StatusBadRequest, w.Code, w.Body.String())
			assert.Contains(t, w.Body.String(), tc.want)
		})
	}
	assert.Zero(t, f.client.DeployFreeze.Query().CountX(context.Background()))
}

func TestADeployUnderWayOutlivesAFreeze(t *testing.T) {
	f := setupRolloutFixture(t)
	app := f.mustCreateApp(t, nil, nil)
	deployed := createdDeploy(t, f.deploy(t, app.ID, f.addVersion(t, app.ID, "1.0.0"), "prod"))

	f.mustFreeze(t, app.ID, "prod")
	f.endDeploy(t, deployed.ID, true)

	current := f.detail(t, app.ID).CurrentDeployedVersions
	require.Len(t, current, 1)
	assert.Equal(t, "1.0.0", current[0].Version)
}

func TestARolloutAndADeployFreeze(t *testing.T) {
	t.Run("one naming a frozen target is refused whole", func(t *testing.T) {
		f := setupRolloutFixture(t)
		app := f.mustCreateApp(t, nil, nil)
		version := f.addVersion(t, app.ID, "1.0.0")
		freeze := f.mustFreeze(t, app.ID, "prod")
		assert.Contains(t, f.refusedRollout(t, app.ID, f.createRollout(t, app.ID, version, envs("dev", "prod"), oneAtATime(nil))), freeze.ID.String())
	})

	// A freeze added under way: prod is refused at its turn, for the freeze.
	start := func(t *testing.T, onFailure string) (*rolloutFixture, uuid.UUID, dto.RolloutDetailResponseModel) {
		f := setupRolloutFixture(t)
		app := f.mustCreateApp(t, nil, nil)
		version := f.addVersion(t, app.ID, "1.0.0")
		rollout := f.mustCreateRollout(t, app.ID, version, envs("dev", "prod", "staging"), oneAtATime(map[string]any{"on_failure": onFailure}))
		freeze := f.mustFreeze(t, app.ID, "prod")
		f.endDeploy(t, f.deployOf(t, app.ID, rollout.ID, 0), true)

		rollout = f.getRollout(t, app.ID, rollout.ID)
		assert.Equal(t, dto.RolloutTargetRefused, rollout.Targets[1].State)
		assert.Contains(t, rollout.Targets[1].RefusedReason, freeze.ID.String())
		return f, app.ID, rollout
	}
	t.Run("one that stops on failure ends there", func(t *testing.T) {
		_, _, rollout := start(t, "stop")
		assert.Equal(t, dto.RolloutStatusFailed, rollout.Status)
		assert.Equal(t, dto.RolloutTargetNotReached, rollout.Targets[2].State)
	})
	t.Run("one that continues goes on to the next target", func(t *testing.T) {
		f, appID, _ := start(t, "continue")
		require.NoError(t, f.rollouts.AdvanceAll(context.Background()))
		assert.Equal(t, []string{"dev", "staging"}, deployEnvs(f.listDeploys(t, appID)))
	})
}

func TestADeployWaitingOnTheApplicationSeesAFreezeCommittedMeanwhile(t *testing.T) {
	f := setupRolloutFixture(t)
	app := f.mustCreateApp(t, nil, nil)
	version := f.addVersion(t, app.ID, "1.0.0")
	stored := f.client.Application.Query().OnlyX(context.Background())
	ctx := context.Background()

	// The freeze is written but not committed, holding the lock creating one
	// takes. The deploy passes every check made before it asks for the lock.
	tx, err := f.client.Tx(ctx)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback() }()
	tx.Application.Query().ForUpdate().OnlyX(ctx)
	freeze := tx.DeployFreeze.Create().SetOrganizationID(f.org.ID).SetApplicationID(stored.ID).
		SetDimensions(map[string][]string{"env": {"prod"}}).SetReason("Christmas").SetCreatedBy("someone").SaveX(ctx)

	response := make(chan *httptest.ResponseRecorder, 1)
	go func() { response <- f.deploy(t, app.ID, version, "prod") }()
	require.Eventually(t, func() bool {
		rows, err := f.client.QueryContext(ctx, "SELECT 1 FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'")
		if err != nil {
			return false
		}
		defer rows.Close()
		return rows.Next()
	}, 10*time.Second, 10*time.Millisecond, "the deploy waits for the application's lock")
	require.NoError(t, tx.Commit())

	w := <-response
	require.Equal(t, http.StatusBadRequest, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), freeze.PublicID.String())
	assert.Empty(t, f.listDeploys(t, app.ID))
}

func TestReassigningSaysWhichFreezesStopCovering(t *testing.T) {
	f := setupRolloutFixture(t)
	app := f.mustCreateApp(t, nil, nil)
	freeze := f.mustFreeze(t, app.ID, "prod")
	f.mustFreeze(t, app.ID, "dev")

	var group dto.DimensionGroupDetailResponseModel
	f.decode(t, f.do(t, http.MethodPost, f.orgPath()+"/dimension-groups", map[string]any{
		"name": "no-prod", "description": "",
		"config": map[string]any{"dimensions": map[string]any{"env": []string{"dev", "live"}}, "rules": []any{}},
	}), http.StatusCreated, &group)

	var preview dto.ReassignDimensionGroupPreviewResponseModel
	f.decode(t, f.do(t, http.MethodGet, f.appsPath()+"/"+app.ID.String()+"/reassign-preview?dimension_group_id="+group.ID.String(), nil), http.StatusOK, &preview)
	require.Len(t, preview.DeployFreezes, 1)
	assert.Equal(t, freeze.ID, preview.DeployFreezes[0].ID)
	assert.Equal(t, "Christmas", preview.DeployFreezes[0].FreezeReason)
	assert.Contains(t, preview.DeployFreezes[0].Reason, "prod")
}

func TestADimensionAFreezeNamesCannotBeMadeOpen(t *testing.T) {
	f := setupRolloutFixture(t)
	app := f.mustCreateApp(t, nil, nil)
	f.mustFreeze(t, app.ID, "prod")

	w := f.do(t, http.MethodPut, f.orgPath()+"/dimension-groups/"+f.dimGroupID.String(), map[string]any{
		"config": map[string]any{"dimensions": map[string]any{"env": []string{}}, "rules": []any{}, "dimension_types": map[string]any{"env": "open"}},
	})
	require.Equal(t, http.StatusConflict, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), "deploy freeze")
}

func TestDeletingAnApplicationDeletesItsFreezes(t *testing.T) {
	f := setupRolloutFixture(t)
	app := f.mustCreateApp(t, nil, nil)
	f.mustFreeze(t, app.ID, "prod")
	w := f.do(t, http.MethodDelete, f.appsPath()+"/"+app.ID.String(), nil)
	require.Equal(t, http.StatusNoContent, w.Code, w.Body.String())
	assert.Zero(t, f.client.DeployFreeze.Query().CountX(context.Background()))
}
