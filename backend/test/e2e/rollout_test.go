package e2e

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	entdeploy "launchbay/ent/deploy"
	"launchbay/internal/dto"
	"launchbay/internal/handler"
	"launchbay/internal/repository"
	"launchbay/internal/service"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humachi"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// rolloutFixture is the requirements fixture (one dimension, env, with dev,
// staging and prod) on a router that also serves rollouts.
//
// No worker runs in these tests. Where the worker would move a rollout on,
// the test says so by calling advance, and it ends deploys through the same
// service the worker ends them through.
type rolloutFixture struct {
	*requirementsFixture
	rollouts service.RolloutService
	deploys  service.DeployService
}

func setupRolloutFixture(t *testing.T) *rolloutFixture {
	t.Helper()
	client, cleanup := SetupTestDB(t)
	t.Cleanup(cleanup)

	orgRepo := repository.NewOrganizationRepository(client)
	dimGroupRepo := repository.NewDimensionGroupRepository(client)
	applicationGroupRepo := repository.NewApplicationGroupRepository(client)
	applicationRepo := repository.NewApplicationRepository(client)
	currentVersionRepo := repository.NewApplicationCurrentVersionRepository(client)
	versionRepo := repository.NewVersionRepository(client)
	deployRepo := repository.NewDeployRepository(client)
	userRepo := repository.NewUserRepository(client)

	stepSequenceSchemaService := service.NewStepSequenceSchemaService(
		service.NewStepTypeRegistryService(repository.NewStepTypeRegistryRepository(client), orgRepo))
	applicationService := service.NewApplicationService(applicationRepo, applicationGroupRepo, dimGroupRepo, orgRepo, currentVersionRepo, versionRepo, deployRepo, nil)
	deployService := service.NewDeployService(deployRepo, versionRepo, applicationRepo, applicationGroupRepo, orgRepo, dimGroupRepo,
		repository.NewSatelliteRepository(client), repository.NewSatelliteJobRepository(client), currentVersionRepo,
		repository.NewDeployStepRepository(client), userRepo, stepSequenceSchemaService, nil, nil)
	rolloutService := service.NewRolloutService(repository.NewRolloutRepository(client), orgRepo, applicationGroupRepo, applicationRepo, versionRepo, userRepo, deployService)

	router := chi.NewMux()
	router.Use(MockAuthMiddleware(t, client))
	api := humachi.New(router, huma.DefaultConfig("LaunchBay API", "0.0.1"))
	v1 := huma.NewGroup(api, "/api/v1")
	handler.NewOrganizationHandler(service.NewOrganizationService(orgRepo)).RegisterRoutes(v1)
	handler.NewDimensionGroupHandler(service.NewDimensionGroupService(dimGroupRepo, orgRepo)).RegisterRoutes(v1)
	handler.NewApplicationGroupHandler(service.NewApplicationGroupService(applicationGroupRepo, orgRepo)).RegisterRoutes(v1)
	handler.NewApplicationHandler(applicationService, stepSequenceSchemaService, service.NewStepSequenceService(applicationService, stepSequenceSchemaService, nil)).RegisterRoutes(v1)
	handler.NewVersionHandler(service.NewVersionService(versionRepo, applicationRepo, applicationGroupRepo, orgRepo, currentVersionRepo)).RegisterRoutes(v1)
	handler.NewDeployHandler(deployService).RegisterRoutes(v1)
	handler.NewRolloutHandler(rolloutService).RegisterRoutes(v1)
	handler.NewDimensionGroupReassignHandler(service.NewDimensionGroupReassignService(orgRepo, applicationGroupRepo, applicationRepo, dimGroupRepo, deployRepo, currentVersionRepo, applicationService)).RegisterRoutes(v1)
	handler.NewOpenValueHandler(service.NewOpenValueService(orgRepo, applicationGroupRepo, applicationRepo, currentVersionRepo, repository.NewOpenValueRepository(client))).RegisterRoutes(v1)
	handler.NewDeployFreezeHandler(service.NewDeployFreezeService(orgRepo, applicationGroupRepo, applicationRepo, repository.NewDeployFreezeRepository(client))).RegisterRoutes(v1)

	org := CreateTestOrganization(t, client)
	CreateTestUser(t, client, org)
	base := &requirementsFixture{router: router, client: client, org: org}

	var dimGroup dto.DimensionGroupDetailResponseModel
	base.decode(t, base.do(t, http.MethodPost, base.orgPath()+"/dimension-groups", map[string]any{
		"name":        "envs",
		"description": "",
		"config":      map[string]any{"dimensions": map[string]any{"env": []string{"dev", "staging", "prod"}}, "rules": []any{}},
	}), http.StatusCreated, &dimGroup)
	base.dimGroupID = dimGroup.ID

	var appGroup dto.ApplicationGroupDetailResponseModel
	base.decode(t, base.do(t, http.MethodPost, base.orgPath()+"/application-groups", map[string]any{"name": "apps"}), http.StatusCreated, &appGroup)
	base.appGroupID = appGroup.ID

	return &rolloutFixture{requirementsFixture: base, rollouts: rolloutService, deploys: deployService}
}

func envs(values ...string) []map[string]string {
	targets := make([]map[string]string, 0, len(values))
	for _, value := range values {
		targets = append(targets, map[string]string{"env": value})
	}
	return targets
}

func (f *rolloutFixture) rolloutsPath(appID uuid.UUID) string {
	return f.appsPath() + "/" + appID.String() + "/rollouts"
}

// createRollout asks for a rollout of version to targets, with whatever else
// the request should carry.
func (f *rolloutFixture) createRollout(t *testing.T, appID, versionID uuid.UUID, targets []map[string]string, extra map[string]any) *httptest.ResponseRecorder {
	t.Helper()
	body := map[string]any{"version_id": versionID, "targets": targets, "mode": "all_at_once"}
	for key, value := range extra {
		body[key] = value
	}
	return f.do(t, http.MethodPost, f.rolloutsPath(appID), body)
}

func (f *rolloutFixture) mustCreateRollout(t *testing.T, appID, versionID uuid.UUID, targets []map[string]string, extra map[string]any) dto.RolloutDetailResponseModel {
	t.Helper()
	var rollout dto.RolloutDetailResponseModel
	f.decode(t, f.createRollout(t, appID, versionID, targets, extra), http.StatusCreated, &rollout)
	return rollout
}

func (f *rolloutFixture) getRollout(t *testing.T, appID, rolloutID uuid.UUID) dto.RolloutDetailResponseModel {
	t.Helper()
	var rollout dto.RolloutDetailResponseModel
	f.decode(t, f.do(t, http.MethodGet, f.rolloutsPath(appID)+"/"+rolloutID.String(), nil), http.StatusOK, &rollout)
	return rollout
}

// listDeploys returns the application's deploys, oldest first.
func (f *rolloutFixture) listDeploys(t *testing.T, appID uuid.UUID) []dto.DeployListResponseModel {
	t.Helper()
	var list struct {
		Data []dto.DeployListResponseModel `json:"data"`
	}
	f.decode(t, f.do(t, http.MethodGet, f.appsPath()+"/"+appID.String()+"/deploys", nil), http.StatusOK, &list)
	for i, j := 0, len(list.Data)-1; i < j; i, j = i+1, j-1 {
		list.Data[i], list.Data[j] = list.Data[j], list.Data[i]
	}
	return list.Data
}

// endDeploy ends a deploy the way the worker does, and then lets the worker's
// sweep have its turn.
func (f *rolloutFixture) endDeploy(t *testing.T, deployID uuid.UUID, succeeded bool) {
	t.Helper()
	ctx := context.Background()
	dep, err := f.client.Deploy.Query().Where(entdeploy.PublicID(deployID)).Only(ctx)
	require.NoError(t, err)
	if succeeded {
		require.NoError(t, f.deploys.MarkDeploySuccess(ctx, dep.ID))
	} else {
		require.NoError(t, f.deploys.MarkDeployFailure(ctx, dep.ID))
	}
	require.NoError(t, f.rollouts.AdvanceAll(ctx))
}

func deployEnvs(deploys []dto.DeployListResponseModel) []string {
	var values []string
	for _, dep := range deploys {
		values = append(values, dep.Targets["env"])
	}
	return values
}

// refusedRollout asserts the rollout was refused, with nothing deployed and no
// rollout recorded, and returns why.
func (f *rolloutFixture) refusedRollout(t *testing.T, appID uuid.UUID, w *httptest.ResponseRecorder) string {
	t.Helper()
	require.Contains(t, []int{http.StatusBadRequest, http.StatusUnprocessableEntity}, w.Code, w.Body.String())
	assert.Empty(t, f.listDeploys(t, appID), "nothing is deployed by a rollout that is refused")
	assert.Zero(t, f.client.Rollout.Query().CountX(context.Background()), "a refused rollout is not recorded")
	return w.Body.String()
}

func TestAnAllAtOnceRolloutCreatesADeployPerTargetInTheOrderGiven(t *testing.T) {
	f := setupRolloutFixture(t)
	app := f.mustCreateApp(t, nil, nil)
	version := f.addVersion(t, app.ID, "1.0.0")

	// Not the order the dimension group declares: the order is the caller's.
	rollout := f.mustCreateRollout(t, app.ID, version, envs("prod", "dev", "staging"), nil)

	assert.Equal(t, "all_at_once", rollout.Mode)
	assert.Equal(t, "continue", rollout.OnFailure)
	assert.Equal(t, "running", rollout.Status)
	assert.Equal(t, "1.0.0", rollout.Version)
	require.Len(t, rollout.Targets, 3)

	deploys := f.listDeploys(t, app.ID)
	assert.Equal(t, []string{"prod", "dev", "staging"}, deployEnvs(deploys))
	for i, dep := range deploys {
		require.NotNil(t, dep.Rollout, "a rollout's deploy says which rollout made it")
		assert.Equal(t, rollout.ID, dep.Rollout.ID)
		assert.Equal(t, version, dep.VersionID)

		target := rollout.Targets[i]
		assert.Equal(t, dep.Targets, target.Targets)
		assert.Equal(t, "started", target.State)
		require.NotNil(t, target.Deploy)
		assert.Equal(t, dep.ID, target.Deploy.ID)
	}

	t.Run("and can be read back", func(t *testing.T) {
		assert.Equal(t, rollout, f.getRollout(t, app.ID, rollout.ID))

		var list struct {
			Data []dto.RolloutListResponseModel `json:"data"`
		}
		f.decode(t, f.do(t, http.MethodGet, f.rolloutsPath(app.ID), nil), http.StatusOK, &list)
		require.Len(t, list.Data, 1)
		assert.Equal(t, rollout.ID, list.Data[0].ID)
		assert.Equal(t, 3, list.Data[0].TargetCount)
	})

	t.Run("a deploy made on its own names no rollout", func(t *testing.T) {
		other := f.mustCreateApp(t, nil, nil)
		dep := createdDeploy(t, f.deploy(t, other.ID, f.addVersion(t, other.ID, "1.0.0"), "dev"))
		assert.Nil(t, dep.Rollout)
	})
}

func TestARolloutsDeploysAreStartedByWhoeverCreatedTheRollout(t *testing.T) {
	f := setupRolloutFixture(t)
	app := f.mustCreateApp(t, nil, nil)

	rollout := f.mustCreateRollout(t, app.ID, f.addVersion(t, app.ID, "1.0.0"), envs("dev", "prod"), nil)

	require.NotNil(t, rollout.CreatedBy)
	assert.Equal(t, "testuser", rollout.CreatedBy.Username)
	for _, dep := range f.listDeploys(t, app.ID) {
		require.NotNil(t, dep.CreatedBy)
		assert.Equal(t, "testuser", dep.CreatedBy.Username)
	}
}

func TestARolloutIsRefusedWholeWhenAnyTargetWouldBeRefused(t *testing.T) {
	t.Run("a target that is not a valid combination", func(t *testing.T) {
		f := setupRolloutFixture(t)
		app := f.mustCreateApp(t, nil, nil)
		why := f.refusedRollout(t, app.ID, f.createRollout(t, app.ID, f.addVersion(t, app.ID, "1.0.0"), envs("dev", "qa"), nil))
		assert.Contains(t, why, "env=qa", "the refusal names the target it is about")
	})

	t.Run("a target a deployment requirement refuses the version for", func(t *testing.T) {
		f := setupRolloutFixture(t)
		app := f.mustCreateApp(t, semverType(""), releaseOnlyIn("prod", "Prod releases only"))
		why := f.refusedRollout(t, app.ID, f.createRollout(t, app.ID, f.addVersion(t, app.ID, "2.0.0-rc1"), envs("dev", "prod"), nil))
		assert.Contains(t, why, "env=prod")
		assert.Contains(t, why, "Prod releases only")
	})

	t.Run("a target that already has a deploy under way", func(t *testing.T) {
		f := setupRolloutFixture(t)
		app := f.mustCreateApp(t, nil, nil)
		version := f.addVersion(t, app.ID, "1.0.0")
		createdDeploy(t, f.deploy(t, app.ID, version, "prod"))

		w := f.createRollout(t, app.ID, version, envs("dev", "prod"), nil)
		require.Equal(t, http.StatusBadRequest, w.Code, w.Body.String())
		assert.Contains(t, w.Body.String(), "env=prod")
		assert.Equal(t, []string{"prod"}, deployEnvs(f.listDeploys(t, app.ID)), "only the deploy that was already there")
		assert.Zero(t, f.client.Rollout.Query().CountX(context.Background()))
	})

	t.Run("a version the application does not have", func(t *testing.T) {
		f := setupRolloutFixture(t)
		app := f.mustCreateApp(t, nil, nil)
		w := f.createRollout(t, app.ID, uuid.New(), envs("dev", "prod"), nil)
		assert.Equal(t, http.StatusNotFound, w.Code, w.Body.String())
	})
}

func TestARolloutNamesItsTargetsProperly(t *testing.T) {
	f := setupRolloutFixture(t)
	app := f.mustCreateApp(t, nil, nil)
	version := f.addVersion(t, app.ID, "1.0.0")

	t.Run("at least two", func(t *testing.T) {
		f.refusedRollout(t, app.ID, f.createRollout(t, app.ID, version, envs("dev"), nil))
	})

	t.Run("none twice", func(t *testing.T) {
		why := f.refusedRollout(t, app.ID, f.createRollout(t, app.ID, version, envs("dev", "prod", "dev"), nil))
		assert.Contains(t, why, "env=dev")
		assert.Contains(t, why, "twice")
	})

	t.Run("every value, a rotating dimension's included", func(t *testing.T) {
		var group dto.DimensionGroupDetailResponseModel
		f.decode(t, f.do(t, http.MethodPost, f.orgPath()+"/dimension-groups", map[string]any{
			"name":        "slotted",
			"description": "",
			"config": map[string]any{
				"dimensions":      map[string]any{"env": []string{"dev", "prod"}, "slot": []string{"a", "b"}},
				"dimension_types": map[string]any{"slot": "rotating"},
				"rules":           []any{},
			},
		}), http.StatusCreated, &group)
		envOnly := f.dimGroupID
		f.dimGroupID = group.ID
		t.Cleanup(func() { f.dimGroupID = envOnly })
		slotted := f.mustCreateApp(t, nil, nil)
		slottedVersion := f.addVersion(t, slotted.ID, "1.0.0")

		// Leaving the slot out asks Launchbay to pick one, which a deploy may
		// and a rollout may not.
		why := f.refusedRollout(t, slotted.ID, f.createRollout(t, slotted.ID, slottedVersion,
			[]map[string]string{{"env": "dev"}, {"env": "prod", "slot": "a"}}, nil))
		assert.Contains(t, why, "rotating")

		named := []map[string]string{{"env": "dev", "slot": "a"}, {"env": "dev", "slot": "b"}}
		rollout := f.mustCreateRollout(t, slotted.ID, slottedVersion, named, nil)
		assert.Len(t, f.listDeploys(t, slotted.ID), 2)
		assert.Equal(t, named[1], rollout.Targets[1].Targets)
	})
}

func TestAnAllAtOnceRolloutOnlyContinuesOnFailure(t *testing.T) {
	f := setupRolloutFixture(t)
	app := f.mustCreateApp(t, nil, nil)
	version := f.addVersion(t, app.ID, "1.0.0")

	f.refusedRollout(t, app.ID, f.createRollout(t, app.ID, version, envs("dev", "prod"), map[string]any{"on_failure": "stop"}))

	rollout := f.mustCreateRollout(t, app.ID, version, envs("dev", "prod"), map[string]any{"on_failure": "continue"})
	assert.Equal(t, "continue", rollout.OnFailure)
}

func TestARolloutEndsWhenEveryDeployHas(t *testing.T) {
	t.Run("succeeded when they all succeeded", func(t *testing.T) {
		f := setupRolloutFixture(t)
		app := f.mustCreateApp(t, nil, nil)
		rollout := f.mustCreateRollout(t, app.ID, f.addVersion(t, app.ID, "1.0.0"), envs("dev", "staging", "prod"), nil)

		f.endDeploy(t, rollout.Targets[0].Deploy.ID, true)
		f.endDeploy(t, rollout.Targets[1].Deploy.ID, true)
		running := f.getRollout(t, app.ID, rollout.ID)
		assert.Equal(t, "running", running.Status, "one deploy is still going")
		assert.Nil(t, running.Finished)

		f.endDeploy(t, rollout.Targets[2].Deploy.ID, true)
		ended := f.getRollout(t, app.ID, rollout.ID)
		assert.Equal(t, "succeeded", ended.Status)
		assert.NotNil(t, ended.Finished)
		assert.Empty(t, ended.EndedReason)
		for _, target := range ended.Targets {
			assert.Equal(t, dto.DeployStatusSuccess, target.Deploy.Status)
		}
	})

	t.Run("failed when one did not, after the rest have had their go", func(t *testing.T) {
		f := setupRolloutFixture(t)
		app := f.mustCreateApp(t, nil, nil)
		rollout := f.mustCreateRollout(t, app.ID, f.addVersion(t, app.ID, "1.0.0"), envs("dev", "staging", "prod"), nil)

		f.endDeploy(t, rollout.Targets[0].Deploy.ID, false)
		assert.Equal(t, "running", f.getRollout(t, app.ID, rollout.ID).Status, "a failure does not end an all-at-once rollout")

		f.endDeploy(t, rollout.Targets[1].Deploy.ID, true)
		f.endDeploy(t, rollout.Targets[2].Deploy.ID, true)
		ended := f.getRollout(t, app.ID, rollout.ID)
		assert.Equal(t, "failed", ended.Status)
		assert.Contains(t, ended.EndedReason, "env=dev")
		assert.NotContains(t, ended.EndedReason, "env=prod")
	})
}

func TestMovingARolloutOnAgainDeploysNothingTwice(t *testing.T) {
	f := setupRolloutFixture(t)
	app := f.mustCreateApp(t, nil, nil)
	rollout := f.mustCreateRollout(t, app.ID, f.addVersion(t, app.ID, "1.0.0"), envs("dev", "prod"), nil)

	// The worker's sweep comes round whether or not anything has changed.
	for range 3 {
		require.NoError(t, f.rollouts.AdvanceAll(context.Background()))
	}
	assert.Len(t, f.listDeploys(t, app.ID), 2)

	// Nor once it has ended: a finished deploy leaves its target free, and
	// the rollout must not take that for a target it has yet to deploy to.
	f.endDeploy(t, rollout.Targets[0].Deploy.ID, true)
	f.endDeploy(t, rollout.Targets[1].Deploy.ID, true)
	require.NoError(t, f.rollouts.AdvanceAll(context.Background()))
	assert.Len(t, f.listDeploys(t, app.ID), 2)
	assert.Equal(t, "succeeded", f.getRollout(t, app.ID, rollout.ID).Status)
}

func TestARolloutForcesEachDeployThatNeedsIt(t *testing.T) {
	f := setupRolloutFixture(t)
	app := f.mustCreateApp(t, semverType(""), releaseOnlyIn("prod", "Prod releases only"))
	rc := f.addVersion(t, app.ID, "2.0.0-rc1")
	force := map[string]any{"force": map[string]any{"reason": "  prod is down, rc1 has the fix  "}}

	t.Run("only on an application that allows forced deploys", func(t *testing.T) {
		why := f.refusedRollout(t, app.ID, f.createRollout(t, app.ID, rc, envs("dev", "prod"), force))
		assert.Contains(t, why, "does not allow forced deploys")
	})

	f.allowForcedDeploys(t, app.ID)
	rollout := f.mustCreateRollout(t, app.ID, rc, envs("dev", "prod"), force)
	assert.Equal(t, "prod is down, rc1 has the fix", rollout.ForceReason)

	deploys := f.listDeploys(t, app.ID)
	require.Equal(t, []string{"dev", "prod"}, deployEnvs(deploys))
	assert.Nil(t, deploys[0].Forced, "no rule names dev, so nothing was set aside for it")
	require.NotNil(t, deploys[1].Forced)
	assert.Equal(t, "prod is down, rc1 has the fix", deploys[1].Forced.Reason)
	assert.Equal(t, []string{"Prod releases only"}, deploys[1].Forced.DeploymentRules)
	assert.Equal(t, "testuser", deploys[1].Forced.ForcedBy)
}

func TestDeletingAnApplicationDeletesItsRollouts(t *testing.T) {
	f := setupRolloutFixture(t)
	app := f.mustCreateApp(t, nil, nil)
	rollout := f.mustCreateRollout(t, app.ID, f.addVersion(t, app.ID, "1.0.0"), envs("dev", "prod"), nil)
	f.endDeploy(t, rollout.Targets[0].Deploy.ID, true)
	f.endDeploy(t, rollout.Targets[1].Deploy.ID, false)

	w := f.do(t, http.MethodDelete, f.appsPath()+"/"+app.ID.String(), nil)
	require.Equal(t, http.StatusNoContent, w.Code, w.Body.String())

	ctx := context.Background()
	assert.Zero(t, f.client.Rollout.Query().CountX(ctx))
	assert.Zero(t, f.client.RolloutTarget.Query().CountX(ctx))
	assert.Zero(t, f.client.Deploy.Query().CountX(ctx))
}

func TestDeletingARolloutsFailedDeployDoesNotMakeTheRolloutSucceed(t *testing.T) {
	f := setupRolloutFixture(t)
	app := f.mustCreateApp(t, nil, nil)
	rollout := f.mustCreateRollout(t, app.ID, f.addVersion(t, app.ID, "1.0.0"), envs("dev", "prod"), nil)
	dev := rollout.Targets[0].Deploy.ID
	f.endDeploy(t, dev, false)

	w := f.do(t, http.MethodDelete, f.appsPath()+"/"+app.ID.String()+"/deploys/"+dev.String(), nil)
	require.Equal(t, http.StatusNoContent, w.Code, w.Body.String())
	require.NoError(t, f.rollouts.AdvanceAll(context.Background()))
	assert.Equal(t, []string{"prod"}, deployEnvs(f.listDeploys(t, app.ID)), "dev is not deployed to again")

	f.endDeploy(t, rollout.Targets[1].Deploy.ID, true)
	ended := f.getRollout(t, app.ID, rollout.ID)
	assert.Equal(t, "failed", ended.Status)
	assert.Contains(t, ended.EndedReason, "env=dev")
	assert.Equal(t, "started", ended.Targets[0].State)
	assert.Nil(t, ended.Targets[0].Deploy)
}

// A deploy service whose rollout deploys fail in a way that may pass.
type flakyDeploys struct {
	service.DeployService
	failures int
}

func (d *flakyDeploys) CreateForRollout(ctx context.Context, org, group, app uuid.UUID, req dto.CreateDeployRequestModel, origin service.DeployOrigin, target int) (*dto.DeployDetailResponseModel, error) {
	if d.failures > 0 {
		d.failures--
		return nil, errors.New("pq: the database system is starting up")
	}
	return d.DeployService.CreateForRollout(ctx, org, group, app, req, origin, target)
}

func TestSomethingGoingWrongIsNotARefusal(t *testing.T) {
	f := setupRolloutFixture(t)
	app := f.mustCreateApp(t, nil, nil)
	version := f.addVersion(t, app.ID, "1.0.0")

	// The same rollout service, creating its deploys through one that fails
	// twice before the database is back.
	flaky := &flakyDeploys{DeployService: f.deploys, failures: 2}
	rollouts := service.NewRolloutService(repository.NewRolloutRepository(f.client),
		repository.NewOrganizationRepository(f.client), repository.NewApplicationGroupRepository(f.client),
		repository.NewApplicationRepository(f.client), repository.NewVersionRepository(f.client),
		repository.NewUserRepository(f.client), flaky)

	created, err := rollouts.Create(context.Background(), f.org.PublicID, f.appGroupID, app.ID,
		dto.CreateRolloutRequestModel{VersionID: version, Targets: envs("dev", "prod"), Mode: "all_at_once"}, service.DeployOrigin{})
	require.NoError(t, err)
	assert.Equal(t, "running", created.Status)
	assert.Equal(t, "waiting", created.Targets[0].State, "nothing is recorded against a target for an error that may pass")
	assert.Empty(t, created.Targets[0].RefusedReason)

	assert.Error(t, rollouts.AdvanceAll(context.Background()), "still down")
	require.NoError(t, rollouts.AdvanceAll(context.Background()), "and back")
	assert.Equal(t, []string{"dev", "prod"}, deployEnvs(f.listDeploys(t, app.ID)))
}
