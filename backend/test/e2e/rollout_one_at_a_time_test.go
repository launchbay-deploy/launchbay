package e2e

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"launchbay/ent/application"
	entdeploy "launchbay/ent/deploy"
	"launchbay/internal/dto"
	"launchbay/internal/repository"
	"launchbay/internal/service"
	"launchbay/internal/targetvar"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A one-at-a-time rollout: each deploy has to finish before the next deploy
// target's is created. See "Rollout Mode", "On Failure" and "Stop" in the
// backend glossary.

func oneAtATime(extra map[string]any) map[string]any {
	body := map[string]any{"mode": "one_at_a_time"}
	for key, value := range extra {
		body[key] = value
	}
	return body
}

// cancelDeploy ends a deploy as cancelled, and lets the worker's sweep have
// its turn.
func (f *rolloutFixture) cancelDeploy(t *testing.T, deployID uuid.UUID) {
	t.Helper()
	ctx := context.Background()
	require.NoError(t, f.client.Deploy.Update().Where(entdeploy.PublicID(deployID)).
		SetStatus(entdeploy.StatusCancelled).SetFinished(time.Now()).Exec(ctx))
	require.NoError(t, f.rollouts.AdvanceAll(ctx))
}

func (f *rolloutFixture) stopRollout(t *testing.T, appID, rolloutID uuid.UUID) *httptest.ResponseRecorder {
	t.Helper()
	return f.do(t, http.MethodPost, f.rolloutsPath(appID)+"/"+rolloutID.String()+"/stop", map[string]any{})
}

// deployOf returns the deploy a rollout has created for its target at position.
func (f *rolloutFixture) deployOf(t *testing.T, appID, rolloutID uuid.UUID, position int) uuid.UUID {
	t.Helper()
	target := f.getRollout(t, appID, rolloutID).Targets[position]
	require.NotNil(t, target.Deploy, "the rollout has no deploy for target %d (%s)", position, target.State)
	return target.Deploy.ID
}

func targetStates(rollout dto.RolloutDetailResponseModel) []string {
	states := make([]string, len(rollout.Targets))
	for i, target := range rollout.Targets {
		states[i] = target.State
	}
	return states
}

func TestAOneAtATimeRolloutFinishesEachDeployBeforeCreatingTheNext(t *testing.T) {
	f := setupRolloutFixture(t)
	app := f.mustCreateApp(t, nil, nil)
	rollout := f.mustCreateRollout(t, app.ID, f.addVersion(t, app.ID, "1.0.0"), envs("dev", "staging", "prod"), oneAtATime(nil))

	assert.Equal(t, "one_at_a_time", rollout.Mode)
	assert.Equal(t, "stop", rollout.OnFailure, "stopping is what a one-at-a-time rollout does unless told otherwise")
	assert.Equal(t, []string{"started", "waiting", "waiting"}, targetStates(rollout))
	assert.Equal(t, []string{"dev"}, deployEnvs(f.listDeploys(t, app.ID)))

	// However often the worker looks, nothing more starts while dev is going.
	for range 3 {
		require.NoError(t, f.rollouts.AdvanceAll(context.Background()))
	}
	assert.Equal(t, []string{"dev"}, deployEnvs(f.listDeploys(t, app.ID)))

	f.endDeploy(t, f.deployOf(t, app.ID, rollout.ID, 0), true)
	assert.Equal(t, []string{"dev", "staging"}, deployEnvs(f.listDeploys(t, app.ID)))
	assert.Equal(t, "running", f.getRollout(t, app.ID, rollout.ID).Status)

	f.endDeploy(t, f.deployOf(t, app.ID, rollout.ID, 1), true)
	assert.Equal(t, []string{"dev", "staging", "prod"}, deployEnvs(f.listDeploys(t, app.ID)))

	f.endDeploy(t, f.deployOf(t, app.ID, rollout.ID, 2), true)
	ended := f.getRollout(t, app.ID, rollout.ID)
	assert.Equal(t, "succeeded", ended.Status)
	assert.NotNil(t, ended.Finished)
	for _, dep := range f.listDeploys(t, app.ID) {
		require.NotNil(t, dep.Rollout)
		assert.Equal(t, rollout.ID, dep.Rollout.ID)
	}
}

func TestADeployOfARolloutIsDecidedAtItsTurn(t *testing.T) {
	f := setupRolloutFixture(t)
	app := f.mustCreateApp(t, nil, nil)
	setEndpoint := func(value string) {
		_, err := f.client.Application.Update().Where(application.PublicID(app.ID)).
			SetTargetVariables([]targetvar.TargetVariable{{Name: "endpoint", Entries: []targetvar.Entry{{Value: value}}}}).
			Save(context.Background())
		require.NoError(t, err)
	}
	endpointOf := func(deployID uuid.UUID) string {
		var dep dto.DeployDetailResponseModel
		f.decode(t, f.do(t, http.MethodGet, f.appsPath()+"/"+app.ID.String()+"/deploys/"+deployID.String(), nil), http.StatusOK, &dep)
		require.NotNil(t, dep.TargetVariables["endpoint"].Value)
		return *dep.TargetVariables["endpoint"].Value
	}

	setEndpoint("https://old.example")
	rollout := f.mustCreateRollout(t, app.ID, f.addVersion(t, app.ID, "1.0.0"), envs("dev", "prod"), oneAtATime(nil))
	dev := f.deployOf(t, app.ID, rollout.ID, 0)

	// Corrected while dev is deploying: prod's deploy does not exist yet.
	setEndpoint("https://new.example")
	f.endDeploy(t, dev, true)

	assert.Equal(t, "https://old.example", endpointOf(dev), "a deploy keeps what it was created with")
	assert.Equal(t, "https://new.example", endpointOf(f.deployOf(t, app.ID, rollout.ID, 1)), "one created later gets what is there then")
}

func TestOnFailureStopEndsTheRolloutAtTheFirstDeployThatDoesNotSucceed(t *testing.T) {
	start := func(t *testing.T) (*rolloutFixture, dto.ApplicationDetailResponseModel, dto.RolloutDetailResponseModel) {
		f := setupRolloutFixture(t)
		app := f.mustCreateApp(t, semverType(""), nil)
		rollout := f.mustCreateRollout(t, app.ID, f.addVersion(t, app.ID, "1.0.0-rc1"), envs("dev", "staging", "prod"), oneAtATime(map[string]any{"on_failure": "stop"}))
		return f, app, rollout
	}

	t.Run("a deploy that fails", func(t *testing.T) {
		f, app, rollout := start(t)
		f.endDeploy(t, f.deployOf(t, app.ID, rollout.ID, 0), true)
		f.endDeploy(t, f.deployOf(t, app.ID, rollout.ID, 1), false)

		ended := f.getRollout(t, app.ID, rollout.ID)
		assert.Equal(t, "failed", ended.Status)
		assert.NotNil(t, ended.Finished)
		assert.Contains(t, ended.EndedReason, "env=staging")
		assert.Equal(t, []string{"started", "started", "not_reached"}, targetStates(ended))
		assert.Equal(t, []string{"dev", "staging"}, deployEnvs(f.listDeploys(t, app.ID)), "prod is left as it was")

		require.NoError(t, f.rollouts.AdvanceAll(context.Background()))
		assert.Equal(t, []string{"dev", "staging"}, deployEnvs(f.listDeploys(t, app.ID)), "and stays so")
	})

	t.Run("a deploy that is cancelled", func(t *testing.T) {
		f, app, rollout := start(t)
		f.cancelDeploy(t, f.deployOf(t, app.ID, rollout.ID, 0))

		ended := f.getRollout(t, app.ID, rollout.ID)
		assert.Equal(t, "failed", ended.Status)
		assert.Contains(t, ended.EndedReason, "env=dev")
		assert.Contains(t, ended.EndedReason, "cancelled")
		assert.Equal(t, []string{"started", "not_reached", "not_reached"}, targetStates(ended))
	})

	t.Run("a deploy that is refused when its turn comes", func(t *testing.T) {
		f, app, rollout := start(t)
		// The rollout was accepted, and then staging got a rule its version
		// does not meet. A deploy is judged when it is created.
		require.Equal(t, http.StatusOK, f.updateApp(t, app.ID, map[string]any{
			"deployment_requirements": releaseOnlyIn("staging", "Staging takes releases only"),
		}).Code)
		f.endDeploy(t, f.deployOf(t, app.ID, rollout.ID, 0), true)

		ended := f.getRollout(t, app.ID, rollout.ID)
		assert.Equal(t, "failed", ended.Status)
		assert.Equal(t, []string{"started", "refused", "not_reached"}, targetStates(ended))
		assert.Contains(t, ended.Targets[1].RefusedReason, "Staging takes releases only")
		assert.Nil(t, ended.Targets[1].Deploy)
		assert.Contains(t, ended.EndedReason, "env=staging")
	})
}

func TestOnFailureContinueGoesThroughEveryTarget(t *testing.T) {
	f := setupRolloutFixture(t)
	app := f.mustCreateApp(t, semverType(""), nil)
	rollout := f.mustCreateRollout(t, app.ID, f.addVersion(t, app.ID, "1.0.0-rc1"), envs("dev", "staging", "prod"), oneAtATime(map[string]any{"on_failure": "continue"}))
	assert.Equal(t, "continue", rollout.OnFailure)

	// dev fails, and staging is refused when its turn comes.
	require.Equal(t, http.StatusOK, f.updateApp(t, app.ID, map[string]any{
		"deployment_requirements": releaseOnlyIn("staging", "Staging takes releases only"),
	}).Code)
	f.endDeploy(t, f.deployOf(t, app.ID, rollout.ID, 0), false)

	going := f.getRollout(t, app.ID, rollout.ID)
	assert.Equal(t, "running", going.Status)
	assert.Equal(t, []string{"started", "refused", "started"}, targetStates(going), "still one at a time, but nothing stops it")

	f.endDeploy(t, f.deployOf(t, app.ID, rollout.ID, 2), true)
	ended := f.getRollout(t, app.ID, rollout.ID)
	assert.Equal(t, "failed", ended.Status, "it reached every target, and two did not succeed")
	assert.Contains(t, ended.EndedReason, "env=dev")
	assert.Contains(t, ended.EndedReason, "env=staging")
	assert.NotContains(t, ended.EndedReason, "env=prod")
}

func TestStoppingARollout(t *testing.T) {
	t.Run("starts nothing more and lets the deploy under way finish", func(t *testing.T) {
		f := setupRolloutFixture(t)
		app := f.mustCreateApp(t, nil, nil)
		rollout := f.mustCreateRollout(t, app.ID, f.addVersion(t, app.ID, "1.0.0"), envs("dev", "staging", "prod"), oneAtATime(nil))
		dev := f.deployOf(t, app.ID, rollout.ID, 0)

		var stopping dto.RolloutDetailResponseModel
		f.decode(t, f.stopRollout(t, app.ID, rollout.ID), http.StatusOK, &stopping)
		assert.Equal(t, "stopping", stopping.Status)
		assert.Equal(t, "testuser", stopping.StoppedBy)
		assert.Nil(t, stopping.Finished)

		var dep dto.DeployDetailResponseModel
		f.decode(t, f.do(t, http.MethodGet, f.appsPath()+"/"+app.ID.String()+"/deploys/"+dev.String(), nil), http.StatusOK, &dep)
		assert.Equal(t, dto.DeployStatusPending, dep.Status, "stopping a rollout does not cancel its deploy")

		f.endDeploy(t, dev, true)
		ended := f.getRollout(t, app.ID, rollout.ID)
		assert.Equal(t, "stopped", ended.Status)
		assert.NotNil(t, ended.Finished)
		assert.Contains(t, ended.EndedReason, "testuser")
		assert.Equal(t, []string{"started", "not_reached", "not_reached"}, targetStates(ended))
		assert.Equal(t, []string{"dev"}, deployEnvs(f.listDeploys(t, app.ID)))

		t.Run("and a stopped rollout cannot be stopped again", func(t *testing.T) {
			assert.Equal(t, http.StatusBadRequest, f.stopRollout(t, app.ID, rollout.ID).Code)
		})
	})

	t.Run("with nothing left to start, ends as its last deploy does", func(t *testing.T) {
		f := setupRolloutFixture(t)
		app := f.mustCreateApp(t, nil, nil)
		rollout := f.mustCreateRollout(t, app.ID, f.addVersion(t, app.ID, "1.0.0"), envs("dev", "prod"), oneAtATime(nil))
		f.endDeploy(t, f.deployOf(t, app.ID, rollout.ID, 0), true)

		require.Equal(t, http.StatusOK, f.stopRollout(t, app.ID, rollout.ID).Code)
		f.endDeploy(t, f.deployOf(t, app.ID, rollout.ID, 1), true)
		assert.Equal(t, "succeeded", f.getRollout(t, app.ID, rollout.ID).Status, "nothing was left undone")
	})

	t.Run("is refused for an all-at-once rollout, which has nothing left to start", func(t *testing.T) {
		f := setupRolloutFixture(t)
		app := f.mustCreateApp(t, nil, nil)
		rollout := f.mustCreateRollout(t, app.ID, f.addVersion(t, app.ID, "1.0.0"), envs("dev", "prod"), nil)

		w := f.stopRollout(t, app.ID, rollout.ID)
		require.Equal(t, http.StatusBadRequest, w.Code, w.Body.String())
		assert.Contains(t, w.Body.String(), "all_at_once")
		assert.Equal(t, "running", f.getRollout(t, app.ID, rollout.ID).Status)
	})

	t.Run("is refused for one that has ended", func(t *testing.T) {
		f := setupRolloutFixture(t)
		app := f.mustCreateApp(t, nil, nil)
		rollout := f.mustCreateRollout(t, app.ID, f.addVersion(t, app.ID, "1.0.0"), envs("dev", "prod"), oneAtATime(nil))
		f.endDeploy(t, f.deployOf(t, app.ID, rollout.ID, 0), false)

		w := f.stopRollout(t, app.ID, rollout.ID)
		require.Equal(t, http.StatusBadRequest, w.Code, w.Body.String())
		assert.Equal(t, "failed", f.getRollout(t, app.ID, rollout.ID).Status)
	})

	t.Run("is not found for a rollout the application does not have", func(t *testing.T) {
		f := setupRolloutFixture(t)
		app := f.mustCreateApp(t, nil, nil)
		assert.Equal(t, http.StatusNotFound, f.stopRollout(t, app.ID, uuid.New()).Code)
	})
}

func TestARolloutCarriesOnAfterARestart(t *testing.T) {
	f := setupRolloutFixture(t)
	app := f.mustCreateApp(t, nil, nil)
	rollout := f.mustCreateRollout(t, app.ID, f.addVersion(t, app.ID, "1.0.0"), envs("dev", "prod"), oneAtATime(nil))

	// dev ends while nothing is running to notice.
	dep, err := f.client.Deploy.Query().Where(entdeploy.PublicID(f.deployOf(t, app.ID, rollout.ID, 0))).Only(context.Background())
	require.NoError(t, err)
	require.NoError(t, f.deploys.MarkDeploySuccess(context.Background(), dep.ID))

	// A worker that has just started holds nothing of the rollout but what
	// the database does.
	orgRepo := repository.NewOrganizationRepository(f.client)
	appGroupRepo := repository.NewApplicationGroupRepository(f.client)
	appRepo := repository.NewApplicationRepository(f.client)
	versionRepo := repository.NewVersionRepository(f.client)
	userRepo := repository.NewUserRepository(f.client)
	restarted := service.NewRolloutService(repository.NewRolloutRepository(f.client), orgRepo, appGroupRepo, appRepo, versionRepo, userRepo, f.deploys)
	require.NoError(t, restarted.AdvanceAll(context.Background()))

	assert.Equal(t, []string{"dev", "prod"}, deployEnvs(f.listDeploys(t, app.ID)))
}
