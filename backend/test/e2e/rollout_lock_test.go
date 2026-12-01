package e2e

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"launchbay/ent/application"
	entdeploy "launchbay/ent/deploy"
	"launchbay/internal/dto"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A rollout locks the deploy targets it has not finished with: nothing but
// the rollout can deploy to them. See "Locked" in the backend glossary.

// lockedEnvs returns the env of each deploy target the application reports as
// locked, with the rollout locking it.
func (f *rolloutFixture) lockedEnvs(t *testing.T, appID uuid.UUID) map[string]uuid.UUID {
	t.Helper()
	locked := map[string]uuid.UUID{}
	for _, target := range f.detail(t, appID).LockedTargets {
		locked[target.Targets["env"]] = target.RolloutID
	}
	return locked
}

func TestARolloutLocksTheTargetsItHasNotReached(t *testing.T) {
	f := setupRolloutFixture(t)
	app := f.mustCreateApp(t, semverType(""), releaseOnlyIn("prod", "Prod releases only"))
	f.allowForcedDeploys(t, app.ID)
	version := f.addVersion(t, app.ID, "1.0.0")
	rollout := f.mustCreateRollout(t, app.ID, version, envs("dev", "staging", "prod"), oneAtATime(nil))

	t.Run("and the application says which, and by which rollout", func(t *testing.T) {
		assert.Equal(t, map[string]uuid.UUID{"dev": rollout.ID, "staging": rollout.ID, "prod": rollout.ID}, f.lockedEnvs(t, app.ID),
			"dev, where its deploy is under way, as much as the two it has not reached")
	})

	t.Run("a deploy made on its own is refused, naming the rollout", func(t *testing.T) {
		w := f.deploy(t, app.ID, version, "prod")
		require.Equal(t, http.StatusBadRequest, w.Code, w.Body.String())
		assert.Contains(t, w.Body.String(), "locked")
		assert.Contains(t, w.Body.String(), rollout.ID.String())
	})

	t.Run("and so is a forced one: forcing sets aside deployment requirements and nothing else", func(t *testing.T) {
		w := f.forceDeploy(t, app.ID, f.addVersion(t, app.ID, "2.0.0-rc1"), "prod", "prod is down")
		require.Equal(t, http.StatusBadRequest, w.Code, w.Body.String())
		assert.Contains(t, w.Body.String(), rollout.ID.String())
	})

	t.Run("and preflight says so before anyone tries", func(t *testing.T) {
		preflight := f.preflight(t, app.ID, version, "prod")
		assert.False(t, preflight.Valid)
		assert.Contains(t, preflight.ValidationMessage, rollout.ID.String())
	})

	t.Run("a second rollout sharing a target is refused, and one sharing none is not", func(t *testing.T) {
		other := f.addVersion(t, app.ID, "1.1.0")
		w := f.createRollout(t, app.ID, other, envs("staging", "prod"), oneAtATime(nil))
		require.Equal(t, http.StatusBadRequest, w.Code, w.Body.String())
		assert.Contains(t, w.Body.String(), rollout.ID.String())
		assert.Equal(t, 1, f.client.Rollout.Query().CountX(context.Background()))
	})

	t.Run("a target comes free once the rollout's deploy to it has ended", func(t *testing.T) {
		f.endDeploy(t, f.deployOf(t, app.ID, rollout.ID, 0), true)
		// The rollout is now on staging; dev is done with.
		assert.Equal(t, map[string]uuid.UUID{"staging": rollout.ID, "prod": rollout.ID}, f.lockedEnvs(t, app.ID))
		createdDeploy(t, f.deploy(t, app.ID, f.addVersion(t, app.ID, "1.2.0"), "dev"))
	})

	t.Run("another application's targets are its own", func(t *testing.T) {
		second := f.mustCreateApp(t, nil, nil)
		f.mustCreateRollout(t, second.ID, f.addVersion(t, second.ID, "1.0.0"), envs("dev", "staging", "prod"), oneAtATime(nil))
		assert.Equal(t, 2, f.client.Rollout.Query().CountX(context.Background()))
	})

	t.Run("and a second rollout on the same application runs alongside when it shares no target", func(t *testing.T) {
		// Everything under way finishes: dev is free again, the first rollout
		// is done with staging and moves on to prod.
		f.client.Deploy.Update().Where(entdeploy.StatusEQ(entdeploy.StatusPending)).
			Where(entdeploy.HasApplicationWith(application.PublicID(app.ID))).
			SetStatus(entdeploy.StatusSuccess).ExecX(context.Background())
		require.NoError(t, f.rollouts.AdvanceAll(context.Background()))
		require.Equal(t, map[string]uuid.UUID{"prod": rollout.ID}, f.lockedEnvs(t, app.ID))
		alongside := f.mustCreateRollout(t, app.ID, version, envs("dev", "staging"), oneAtATime(nil))
		assert.Equal(t, map[string]uuid.UUID{"prod": rollout.ID, "dev": alongside.ID, "staging": alongside.ID}, f.lockedEnvs(t, app.ID))
	})
}

func TestARolloutWaitsForNobodyButIsKeptOffATargetAnotherHas(t *testing.T) {
	f := setupRolloutFixture(t)
	app := f.mustCreateApp(t, nil, nil)
	version := f.addVersion(t, app.ID, "1.0.0")

	// Three targets do not split into two rollouts of two, so the second has
	// to wait for staging, which the first rollout has locked until its
	// deploy there has ended.
	first := f.mustCreateRollout(t, app.ID, version, envs("dev", "staging"), oneAtATime(nil))
	w := f.createRollout(t, app.ID, version, envs("staging", "prod"), oneAtATime(nil))
	require.Equal(t, http.StatusBadRequest, w.Code, "staging is locked by the first rollout")
	assert.Contains(t, w.Body.String(), first.ID.String())

	f.endDeploy(t, f.deployOf(t, app.ID, first.ID, 0), true)
	w = f.createRollout(t, app.ID, version, envs("staging", "prod"), oneAtATime(nil))
	require.Equal(t, http.StatusBadRequest, w.Code, "and still is while that rollout's deploy to it is under way")

	f.endDeploy(t, f.deployOf(t, app.ID, first.ID, 1), true)
	second := f.mustCreateRollout(t, app.ID, version, envs("staging", "prod"), oneAtATime(nil))
	assert.Equal(t, map[string]uuid.UUID{"staging": second.ID, "prod": second.ID}, f.lockedEnvs(t, app.ID))
}

func TestARolloutThatEndsEarlyReleasesWhatItDidNotReach(t *testing.T) {
	t.Run("stopping it does so at once, while its deploy is still under way", func(t *testing.T) {
		f := setupRolloutFixture(t)
		app := f.mustCreateApp(t, nil, nil)
		version := f.addVersion(t, app.ID, "1.0.0")
		rollout := f.mustCreateRollout(t, app.ID, version, envs("dev", "staging", "prod"), oneAtATime(nil))

		require.Equal(t, http.StatusOK, f.stopRollout(t, app.ID, rollout.ID).Code)
		assert.Equal(t, "stopping", f.getRollout(t, app.ID, rollout.ID).Status, "dev's deploy has not finished")
		assert.Equal(t, map[string]uuid.UUID{"dev": rollout.ID}, f.lockedEnvs(t, app.ID), "only where that deploy is")

		// The hotfix this was stopped for.
		createdDeploy(t, f.deploy(t, app.ID, version, "prod"))
	})

	t.Run("failing does", func(t *testing.T) {
		f := setupRolloutFixture(t)
		app := f.mustCreateApp(t, nil, nil)
		version := f.addVersion(t, app.ID, "1.0.0")
		rollout := f.mustCreateRollout(t, app.ID, version, envs("dev", "staging", "prod"), oneAtATime(nil))

		f.endDeploy(t, f.deployOf(t, app.ID, rollout.ID, 0), false)
		assert.Equal(t, "failed", f.getRollout(t, app.ID, rollout.ID).Status)
		assert.Empty(t, f.lockedEnvs(t, app.ID))
		createdDeploy(t, f.deploy(t, app.ID, version, "staging"))
	})
}

func TestAnAllAtOnceRolloutLocksEachTargetUntilItsDeployHasEnded(t *testing.T) {
	f := setupRolloutFixture(t)
	app := f.mustCreateApp(t, nil, nil)
	rollout := f.mustCreateRollout(t, app.ID, f.addVersion(t, app.ID, "1.0.0"), envs("dev", "prod"), nil)
	assert.Equal(t, map[string]uuid.UUID{"dev": rollout.ID, "prod": rollout.ID}, f.lockedEnvs(t, app.ID))

	f.endDeploy(t, rollout.Targets[0].Deploy.ID, false)
	assert.Equal(t, map[string]uuid.UUID{"prod": rollout.ID}, f.lockedEnvs(t, app.ID), "a deploy that failed has ended too")

	f.endDeploy(t, rollout.Targets[1].Deploy.ID, true)
	assert.Empty(t, f.lockedEnvs(t, app.ID))
}

func TestALockedTargetRefusesADeployWhateverItsRolloutsDeployIsDoing(t *testing.T) {
	f := setupRolloutFixture(t)
	app := f.mustCreateApp(t, nil, nil)
	version := f.addVersion(t, app.ID, "1.0.0")
	rollout := f.mustCreateRollout(t, app.ID, version, envs("dev", "prod"), oneAtATime(nil))

	// Being cancelled is not having ended: the deploy is still working
	// through the step it is on.
	for _, status := range []entdeploy.Status{entdeploy.StatusAccepted, entdeploy.StatusCancelling} {
		f.client.Deploy.Update().Where(entdeploy.PublicID(f.deployOf(t, app.ID, rollout.ID, 0))).SetStatus(status).ExecX(context.Background())
		require.NoError(t, f.rollouts.AdvanceAll(context.Background()))
		w := f.deploy(t, app.ID, version, "dev")
		require.Equal(t, http.StatusBadRequest, w.Code, "while the rollout's deploy is %s: %s", status, w.Body.String())
	}
}

func TestOneOfADeployAndARolloutForTheSameTargetWins(t *testing.T) {
	f := setupRolloutFixture(t)

	for range 8 {
		app := f.mustCreateApp(t, nil, nil)
		version := f.addVersion(t, app.ID, "1.0.0")

		var wg sync.WaitGroup
		var deployCode, rolloutCode int
		wg.Add(2)
		go func() {
			defer wg.Done()
			deployCode = f.deploy(t, app.ID, version, "prod").Code
		}()
		go func() {
			defer wg.Done()
			rolloutCode = f.createRollout(t, app.ID, version, envs("dev", "prod"), oneAtATime(nil)).Code
		}()
		wg.Wait()

		deployed, rolledOut := deployCode == http.StatusCreated, rolloutCode == http.StatusCreated
		assert.True(t, deployed != rolledOut, "exactly one of them goes ahead: deploy %d, rollout %d", deployCode, rolloutCode)
	}
}

func TestWhatIsRefusedWhileARolloutHasTargetsAhead(t *testing.T) {
	t.Run("deleting the version it deploys", func(t *testing.T) {
		f := setupRolloutFixture(t)
		app := f.mustCreateApp(t, nil, nil)
		version := f.addVersion(t, app.ID, "1.0.0")
		rollout := f.mustCreateRollout(t, app.ID, version, envs("dev", "prod"), oneAtATime(nil))
		versionPath := f.appsPath() + "/" + app.ID.String() + "/versions/" + version.String()

		w := f.do(t, http.MethodDelete, versionPath, nil)
		require.Equal(t, http.StatusConflict, w.Code, w.Body.String())
		assert.Contains(t, w.Body.String(), rollout.ID.String())

		// Another version is nothing to the rollout.
		other := f.addVersion(t, app.ID, "0.9.0")
		assert.Equal(t, http.StatusNoContent, f.do(t, http.MethodDelete, f.appsPath()+"/"+app.ID.String()+"/versions/"+other.String(), nil).Code)

		// Stopped and its deploy finished, the rollout no longer stands in
		// the way. What the version's own deploys make of deleting it is as
		// it was before rollouts.
		require.Equal(t, http.StatusOK, f.stopRollout(t, app.ID, rollout.ID).Code)
		f.endDeploy(t, f.deployOf(t, app.ID, rollout.ID, 0), true)
		assert.NotEqual(t, http.StatusConflict, f.do(t, http.MethodDelete, versionPath, nil).Code)
	})

	t.Run("retiring an open value it has yet to deploy to", func(t *testing.T) {
		f := setupRolloutFixture(t)
		var branches dto.DimensionGroupDetailResponseModel
		f.decode(t, f.do(t, http.MethodPost, f.orgPath()+"/dimension-groups", map[string]any{
			"name": "branches", "description": "",
			"config": map[string]any{
				"dimensions":      map[string]any{"env": []string{"dev", "prod"}, "branch": []string{}},
				"dimension_types": map[string]any{"branch": "open"},
				"rules":           []any{},
			},
		}), http.StatusCreated, &branches)
		f.dimGroupID = branches.ID
		app := f.mustCreateApp(t, nil, nil)
		rollout := f.mustCreateRollout(t, app.ID, f.addVersion(t, app.ID, "1.0.0"),
			[]map[string]string{{"env": "dev", "branch": "login"}, {"env": "prod", "branch": "login"}}, oneAtATime(nil))

		openValues := f.appsPath() + "/" + app.ID.String() + "/open-values"
		var values []dto.OpenValueListResponseModel
		f.decode(t, f.do(t, http.MethodGet, openValues, nil), http.StatusOK, &values)
		require.Len(t, values, 1, "the first deploy to login brought it into being")
		retire := func() *httptest.ResponseRecorder {
			return f.do(t, http.MethodPost, openValues+"/"+values[0].ID.String()+"/retire", map[string]any{})
		}

		// dev's deploy ends without the worker having looked yet: no deploy to
		// login is under way, and prod's login is still ahead of the rollout.
		require.NoError(t, f.client.Deploy.Update().SetStatus("success").Exec(context.Background()))
		w := retire()
		require.Equal(t, http.StatusConflict, w.Code, w.Body.String())
		assert.Contains(t, w.Body.String(), rollout.ID.String())

		require.Equal(t, http.StatusOK, f.stopRollout(t, app.ID, rollout.ID).Code)
		assert.Equal(t, http.StatusOK, retire().Code, "once the rollout has ended")
	})

	t.Run("reassigning the application's dimension group", func(t *testing.T) {
		f := setupRolloutFixture(t)
		app := f.mustCreateApp(t, nil, nil)
		rollout := f.mustCreateRollout(t, app.ID, f.addVersion(t, app.ID, "1.0.0"), envs("dev", "prod"), oneAtATime(nil))
		var other dto.DimensionGroupDetailResponseModel
		f.decode(t, f.do(t, http.MethodPost, f.orgPath()+"/dimension-groups", map[string]any{
			"name": "other", "description": "",
			"config": map[string]any{"dimensions": map[string]any{"env": []string{"dev", "staging", "prod"}}, "rules": []any{}},
		}), http.StatusCreated, &other)
		reassign := func() int {
			return f.do(t, http.MethodPost, f.appsPath()+"/"+app.ID.String()+"/reassign-dimension-group",
				map[string]any{"dimension_group_id": other.ID}).Code
		}

		// dev's deploy ends without the worker having looked yet: no deploy is
		// under way to refuse the reassign, and prod is still locked.
		require.NoError(t, f.client.Deploy.Update().SetStatus("cancelled").Exec(context.Background()))
		w := f.do(t, http.MethodPost, f.appsPath()+"/"+app.ID.String()+"/reassign-dimension-group", map[string]any{"dimension_group_id": other.ID})
		require.Equal(t, http.StatusConflict, w.Code, w.Body.String())
		assert.Contains(t, w.Body.String(), rollout.ID.String())

		require.NoError(t, f.rollouts.AdvanceAll(context.Background()))
		assert.Equal(t, "failed", f.getRollout(t, app.ID, rollout.ID).Status)
		assert.Equal(t, http.StatusOK, reassign(), "once the rollout has ended")
	})
}
