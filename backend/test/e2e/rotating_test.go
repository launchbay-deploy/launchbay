package e2e

import (
	"context"
	"fmt"
	"net/http"
	"testing"
	"time"

	"launchbay/ent"
	deployent "launchbay/ent/deploy"
	"launchbay/ent/satellitejob"
	"launchbay/internal/dto"
	"launchbay/internal/logic"
	"launchbay/internal/repository"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A rotating dimension: Launchbay picks the value when a deploy leaves it
// out. See "Rotating Dimension" in the backend glossary.

// slotInProdConfig has a rotating slot a, b, c that applies only in prod.
func slotInProdConfig() *logic.DimensionConfig {
	return &logic.DimensionConfig{
		Dimensions: map[string][]string{
			"environment": {"dev", "prod"},
			"region":      {"us", "eu"},
			"slot":        {"a", "b", "c"},
		},
		DimensionTypes: map[string]logic.DimensionType{"slot": logic.DimensionTypeRotating},
		Rules: []logic.DimensionRule{{
			RuleType:  logic.RuleTypeApplies,
			Dimension: "slot",
			When:      map[string][]string{"environment": {"prod"}},
		}},
	}
}

type rotatingFixture struct {
	*appliesFixture
	v2 *ent.Version
}

func setupRotating(t *testing.T) *rotatingFixture {
	t.Helper()
	f := setupMCP(t, true)
	ctx := context.Background()

	resp := f.rest(t, http.MethodPost, f.dimensionGroupsPath(), dto.CreateDimensionGroupRequestModel{
		Name: "slots", Config: slotInProdConfig(),
	})
	require.Equal(t, http.StatusCreated, resp.StatusCode)
	group := decodeJSON[dto.DimensionGroupDetailResponseModel](t, resp)
	stored, err := f.client.DimensionGroup.Query().All(ctx)
	require.NoError(t, err)
	var groupID int
	for _, g := range stored {
		if g.PublicID == group.ID {
			groupID = g.ID
		}
	}
	app, version := f.openApplication(t, "rotated", groupID)
	v2, err := f.client.Version.Create().
		SetPublicID(uuid.New()).SetVersion("2.0.0").SetApplicationID(app.ID).Save(ctx)
	require.NoError(t, err)
	return &rotatingFixture{appliesFixture: &appliesFixture{mcpFixture: f, group: group, app: app, version: version}, v2: v2}
}

func prodUS(slot string) map[string]string {
	if slot == "" {
		return map[string]string{"environment": "prod", "region": "us"}
	}
	return map[string]string{"environment": "prod", "region": "us", "slot": slot}
}

// deployVersion creates a deploy of version to target and returns its body.
func (f *rotatingFixture) deployVersion(t *testing.T, version *ent.Version, target map[string]string) (int, map[string]any) {
	t.Helper()
	return f.restCreateDeploy(t, f.alpha, f.app, version.PublicID, target)
}

func deployedTargets(t *testing.T, body map[string]any) map[string]string {
	t.Helper()
	raw := body["deploy"].(map[string]any)["targets"].(map[string]any)
	out := make(map[string]string, len(raw))
	for k, v := range raw {
		out[k] = v.(string)
	}
	return out
}

// succeedWith finishes a deploy successfully, recording version as current.
func (f *rotatingFixture) succeedWith(t *testing.T, body map[string]any, version *ent.Version) {
	t.Helper()
	held := f.version
	f.version = version
	f.succeed(t, body)
	f.version = held
}

func TestRotating_AGroupWithARotatingDimensionSavesAndASecondIsRefused(t *testing.T) {
	f := setupRotating(t)

	resp := f.rest(t, http.MethodGet, f.groupPath(), nil)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	got := decodeJSON[dto.DimensionGroupDetailResponseModel](t, resp)
	assert.Equal(t, logic.DimensionTypeRotating, got.Config.DimensionTypes["slot"])
	assert.Equal(t, map[string]logic.RotationMode{"slot": logic.RotationModeCycle}, got.Config.RotationModes)
	assert.Equal(t, []string{"a", "b", "c"}, got.Config.Dimensions["slot"])

	two := slotInProdConfig()
	two.DimensionTypes["region"] = logic.DimensionTypeRotating
	resp = f.rest(t, http.MethodPost, f.dimensionGroupsPath(), dto.CreateDimensionGroupRequestModel{Name: "two", Config: two})
	require.Equal(t, http.StatusBadRequest, resp.StatusCode)
	assert.Contains(t, fmt.Sprint(decodeJSON[map[string]any](t, resp)), "at most one rotating dimension")
}

func TestRotating_AFixedDimensionCanBecomeRotatingAndBack(t *testing.T) {
	f := setupRotating(t)

	fixed := slotInProdConfig()
	fixed.DimensionTypes["slot"] = logic.DimensionTypeFixed
	resp := f.rest(t, http.MethodPut, f.groupPath(), dto.UpdateDimensionGroupRequestModel{Config: fixed})
	require.Equal(t, http.StatusOK, resp.StatusCode)
	assert.Equal(t, logic.DimensionTypeFixed, decodeJSON[dto.DimensionGroupDetailResponseModel](t, resp).Config.DimensionTypes["slot"])

	resp = f.rest(t, http.MethodPut, f.groupPath(), dto.UpdateDimensionGroupRequestModel{Config: slotInProdConfig()})
	require.Equal(t, http.StatusOK, resp.StatusCode)
	assert.Equal(t, logic.DimensionTypeRotating, decodeJSON[dto.DimensionGroupDetailResponseModel](t, resp).Config.DimensionTypes["slot"])
}

func TestRotating_CyclesThroughTheSlots(t *testing.T) {
	f := setupRotating(t)

	for _, want := range []string{"a", "b", "c", "a"} {
		status, body := f.deployVersion(t, f.version, prodUS(""))
		require.Equal(t, http.StatusCreated, status, "%v", body)
		assert.Equal(t, prodUS(want), deployedTargets(t, body))
		f.succeed(t, body)

		// Deploy history shows the picked slot.
		got := f.restGetDeploy(t, f.alpha, f.app, body["deploy"].(map[string]any)["id"].(string))
		assert.Equal(t, prodUS(want), got.Targets)
	}
}

func TestRotating_AFailedSlotIsPickedAgain(t *testing.T) {
	f := setupRotating(t)
	// a and b on v1, b deployed last.
	for _, slot := range []string{"a", "b"} {
		status, body := f.deployVersion(t, f.version, prodUS(slot))
		require.Equal(t, http.StatusCreated, status, "%v", body)
		f.succeed(t, body)
	}

	status, body := f.deployVersion(t, f.v2, prodUS(""))
	require.Equal(t, http.StatusCreated, status, "%v", body)
	assert.Equal(t, prodUS("c"), deployedTargets(t, body))
	f.finish(t, body, deployent.StatusFailure)

	status, body = f.deployVersion(t, f.v2, prodUS(""))
	require.Equal(t, http.StatusCreated, status, "%v", body)
	assert.Equal(t, prodUS("c"), deployedTargets(t, body), "the failed slot is retried")
	f.succeedWith(t, body, f.v2)

	status, body = f.deployVersion(t, f.v2, prodUS(""))
	require.Equal(t, http.StatusCreated, status, "%v", body)
	assert.Equal(t, prodUS("a"), deployedTargets(t, body), "and then the rotation moves on")
}

func TestRotating_APickIsRefusedWhileASiblingIsDeployingButANamedSlotIsNot(t *testing.T) {
	f := setupRotating(t)
	status, body := f.deployVersion(t, f.version, prodUS("a"))
	require.Equal(t, http.StatusCreated, status, "%v", body)
	running := deployID(t, body)

	for _, s := range []deployent.Status{
		deployent.StatusPending, deployent.StatusAccepted, deployent.StatusRunning, deployent.StatusCancelling,
	} {
		_, err := f.client.Deploy.Update().Where(deployent.PublicID(running)).SetStatus(s).Save(context.Background())
		require.NoError(t, err)

		status, body = f.deployVersion(t, f.version, prodUS(""))
		require.Equal(t, http.StatusBadRequest, status, "status %s", s)
		assert.Contains(t, fmt.Sprint(body), "slot=a", "status %s", s)
	}

	status, body = f.deployVersion(t, f.version, prodUS("b"))
	assert.Equal(t, http.StatusCreated, status, "%v", body)

	// Another region's slots are not siblings.
	status, body = f.deployVersion(t, f.version, map[string]string{"environment": "prod", "region": "eu"})
	assert.Equal(t, http.StatusCreated, status, "%v", body)
}

func TestRotating_PreflightReportsThePickedSlot(t *testing.T) {
	f := setupRotating(t)
	got := f.preflight(t, prodUS(""))
	assert.True(t, got.Valid, "%v", got.Errors)
	assert.Equal(t, prodUS("a"), got.Targets)

	// Dev has no slot: nothing to pick, and the target is valid as it is.
	got = f.preflight(t, map[string]string{"environment": "dev", "region": "us"})
	assert.True(t, got.Valid, "%v", got.Errors)
	assert.Equal(t, map[string]string{"environment": "dev", "region": "us"}, got.Targets)
}

func TestRotating_TargetVariablesAndRequirementsCanNameSlots(t *testing.T) {
	f := setupRotating(t)
	blue, green := "blue-pool", "green-pool"
	resp := f.rest(t, http.MethodPut, f.applicationPath()+"/target-variables", dto.ReplaceTargetVariablesRequestModel{
		Variables: []dto.TargetVariableRequestModel{{
			Name: "pool",
			Entries: []dto.TargetVariableEntryRequestModel{
				{Dimensions: map[string][]string{"slot": {"a"}}, Value: &blue},
				{Dimensions: map[string][]string{"slot": {"b"}}, Value: &green},
			},
		}},
	})
	require.Equal(t, http.StatusOK, resp.StatusCode)
	resp = f.rest(t, http.MethodPut, f.applicationPath(), dto.UpdateApplicationRequestModel{
		VersionRequirements: &dto.VersionRequirements{VersionType: &dto.VersionType{Type: "semver"}},
		DeploymentRequirements: &dto.DeploymentRequirements{Rules: []dto.DeploymentRule{{
			Name:         "releases in slot c",
			Match:        dto.DeploymentRuleMatch{Dimensions: map[string][]string{"slot": {"c"}}},
			Requirements: []dto.DeploymentRequirement{{Type: dto.DeploymentRequirementSemverReleaseOnly}},
		}}},
	})
	require.Equal(t, http.StatusOK, resp.StatusCode)

	status, body := f.deployVersion(t, f.version, prodUS(""))
	require.Equal(t, http.StatusCreated, status, "%v", body)
	got := f.restGetDeploy(t, f.alpha, f.app, body["deploy"].(map[string]any)["id"].(string))
	require.Contains(t, got.TargetVariables, "pool")
	assert.Equal(t, &blue, got.TargetVariables["pool"].Value, "the entry for the picked slot applies")
}

func TestRotating_MCPCreateDeployPicksTheSlotAndGetApplicationDescribesIt(t *testing.T) {
	f := setupRotating(t)
	session := f.deploySession(t, f.alpha, "Claude")

	got := callToolOK[toolDeployAction](t, session, "create_deploy", map[string]any{
		"application": "rotated", "version": "1.0.0", "deploy_target": prodUS(""),
	})
	assert.Equal(t, prodUS("a"), got.DeployTarget)

	app := callToolOK[struct {
		DimensionTypes map[string]string `json:"dimension_types"`
		RotationModes  map[string]string `json:"rotation_modes"`
	}](t, session, "get_application", map[string]any{"application": "rotated"})
	assert.Equal(t, "rotating", app.DimensionTypes["slot"])
	assert.Equal(t, map[string]string{"slot": "cycle"}, app.RotationModes)

	// A target missing something else is still refused with the candidates.
	msg := callToolErr(t, session, "create_deploy", map[string]any{
		"application": "rotated", "version": "1.0.0", "deploy_target": map[string]string{"environment": "prod"},
	})
	assert.Contains(t, msg, "missing: region")
}

// A satellite naming a slot takes the deploys that land on it, picked or named.
func TestRotating_AnSatelliteNamingASlotTakesTheDeploysPickedForIt(t *testing.T) {
	for name, tc := range map[string]struct {
		targets map[string][]string
		takes   bool
	}{
		"naming the picked slot": {map[string][]string{"slot": {"a"}}, true},
		"naming another slot":    {map[string][]string{"slot": {"b"}}, false},
		"leaving the slot out":   {map[string][]string{"environment": {"prod"}}, true},
	} {
		t.Run(name, func(t *testing.T) {
			fixture, cleanup := setupSecretDeployFixtureWithDimensions(t, map[string][]string{
				"environment": {"dev", "prod"}, "region": {"us", "eu"}, "slot": {"a", "b", "c"},
			})
			defer cleanup()
			ctx := context.Background()
			config := slotInProdConfig()
			_, err := fixture.client.DimensionGroup.UpdateOneID(fixture.app.DimensionGroupID).
				SetConfig(map[string]interface{}{
					"dimensions":      config.Dimensions,
					"dimension_types": config.DimensionTypes,
					"rules":           config.Rules,
				}).
				Save(ctx)
			require.NoError(t, err)
			satellite := fixture.client.Satellite.Create().
				SetPublicID(uuid.New()).SetName("satellite").SetIsActive(true).
				SetTargets(tc.targets).SetLastSeen(time.Now()).
				SetOrganizationID(fixture.org.ID).
				SaveX(ctx)
			withEchoStepType(t, fixture)
			fixture.setStepSequence(t, "unused")

			recorder, created := fixture.deploy(t, prodUS(""))
			require.Equal(t, http.StatusCreated, recorder.Code, recorder.Body.String())
			fixture.runStep(t, created.ID, "registry.echo", map[string]interface{}{"greeting": "{{ target.slot }}"}, fixture.backends)

			jobs := fixture.client.SatelliteJob.Query().Where(satellitejob.OrganizationID(fixture.org.ID)).WithSatellite().AllX(ctx)
			if !tc.takes {
				assert.Empty(t, jobs)
				return
			}
			require.Len(t, jobs, 1)
			assert.Equal(t, satellite.ID, jobs[0].Edges.Satellite.ID)
			assert.Equal(t, []interface{}{"echo", "a"}, jobs[0].JobConfig["command"])
		})
	}
}

func TestRotating_TwoDeploysPickedTheSameSlotAtOnceAreNotBothCreated(t *testing.T) {
	// Two deploys leaving out the slot, checked at the same moment, both pick
	// a. Creating the second, under the application's lock, finds the first.
	f := setupRotating(t)
	ctx := context.Background()
	status, body := f.deployVersion(t, f.version, prodUS(""))
	require.Equal(t, http.StatusCreated, status, "%v", body)
	require.Equal(t, prodUS("a"), deployedTargets(t, body))

	group := f.app.QueryDimensiongroup().OnlyX(ctx)
	_, err := repository.NewDeployRepository(f.client).Create(ctx, group, prodUS("a"),
		nil, nil, nil, f.version.ID, f.app.ID, repository.DeployCreatedBy{}, nil, nil)
	assert.ErrorIs(t, err, repository.ErrTargetBusy)
}

// useFill saves the group with the slot's rotation mode set to fill.
func (f *rotatingFixture) useFill(t *testing.T) {
	t.Helper()
	config := slotInProdConfig()
	config.RotationModes = map[string]logic.RotationMode{"slot": logic.RotationModeFill}
	resp := f.rest(t, http.MethodPut, f.groupPath(), dto.UpdateDimensionGroupRequestModel{Config: config})
	require.Equal(t, http.StatusOK, resp.StatusCode)
	assert.Equal(t, map[string]logic.RotationMode{"slot": logic.RotationModeFill},
		decodeJSON[dto.DimensionGroupDetailResponseModel](t, resp).Config.RotationModes)
}

func TestFill_BringsEverySlotUpToTheVersionAndThenHasNothingToDo(t *testing.T) {
	f := setupRotating(t)
	for _, slot := range []string{"a", "b", "c"} {
		status, body := f.deployVersion(t, f.version, prodUS(slot))
		require.Equal(t, http.StatusCreated, status, "%v", body)
		f.succeed(t, body)
	}
	f.useFill(t)

	for _, want := range []string{"a", "b", "c"} {
		status, body := f.deployVersion(t, f.v2, prodUS(""))
		require.Equal(t, http.StatusCreated, status, "%v", body)
		assert.Equal(t, prodUS(want), deployedTargets(t, body))
		f.succeedWith(t, body, f.v2)
	}

	status, body := f.deployVersion(t, f.v2, prodUS(""))
	assert.Equal(t, http.StatusBadRequest, status)
	assert.Contains(t, fmt.Sprint(body), "nothing to do")

	// A named slot still deploys.
	status, body = f.deployVersion(t, f.v2, prodUS("b"))
	assert.Equal(t, http.StatusCreated, status, "%v", body)
}

func TestFill_PicksASlotWhoseDeployFailedAgain(t *testing.T) {
	f := setupRotating(t)
	f.useFill(t)

	status, body := f.deployVersion(t, f.v2, prodUS(""))
	require.Equal(t, http.StatusCreated, status, "%v", body)
	require.Equal(t, prodUS("a"), deployedTargets(t, body))
	f.finish(t, body, deployent.StatusFailure)

	status, body = f.deployVersion(t, f.v2, prodUS(""))
	require.Equal(t, http.StatusCreated, status, "%v", body)
	assert.Equal(t, prodUS("a"), deployedTargets(t, body), "a does not run v2")
}

func TestFill_PreflightAndMCPReportThePick(t *testing.T) {
	f := setupRotating(t)
	f.useFill(t)
	status, body := f.deployVersion(t, f.v2, prodUS("a"))
	require.Equal(t, http.StatusCreated, status, "%v", body)
	f.succeedWith(t, body, f.v2)

	resp := f.rest(t, http.MethodPost, f.deploysPath(f.alpha, f.app)+"?preflight=true",
		dto.CreateDeployRequestModel{VersionID: f.v2.PublicID, Targets: prodUS("")})
	require.Equal(t, http.StatusOK, resp.StatusCode)
	preflight := decodeJSON[struct {
		Preflight dto.DeployPreflightResponseModel `json:"preflight"`
	}](t, resp).Preflight
	assert.True(t, preflight.Valid, "%v", preflight.Errors)
	assert.Equal(t, prodUS("b"), preflight.Targets)

	session := f.deploySession(t, f.alpha, "Claude")
	got := callToolOK[toolDeployAction](t, session, "create_deploy", map[string]any{
		"application": "rotated", "version": "2.0.0", "deploy_target": prodUS(""),
	})
	assert.Equal(t, prodUS("b"), got.DeployTarget)

	app := callToolOK[struct {
		RotationModes map[string]string `json:"rotation_modes"`
	}](t, session, "get_application", map[string]any{"application": "rotated"})
	assert.Equal(t, map[string]string{"slot": "fill"}, app.RotationModes)
}

func TestFill_AGroupWithoutAModeReadsAsCycle(t *testing.T) {
	f := setupRotating(t)
	resp := f.rest(t, http.MethodGet, f.groupPath(), nil)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	assert.Equal(t, map[string]logic.RotationMode{"slot": logic.RotationModeCycle},
		decodeJSON[dto.DimensionGroupDetailResponseModel](t, resp).Config.RotationModes)
}

func TestFill_MCPSaysThereIsNothingToDo(t *testing.T) {
	f := setupRotating(t)
	f.useFill(t)
	for _, slot := range []string{"a", "b", "c"} {
		status, body := f.deployVersion(t, f.v2, prodUS(slot))
		require.Equal(t, http.StatusCreated, status, "%v", body)
		f.succeedWith(t, body, f.v2)
	}

	msg := callToolErr(t, f.deploySession(t, f.alpha, "Claude"), "create_deploy", map[string]any{
		"application": "rotated", "version": "2.0.0", "deploy_target": prodUS(""),
	})
	assert.Contains(t, msg, "nothing to do")
}
