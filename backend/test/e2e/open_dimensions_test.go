package e2e

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"launchbay/ent"
	deployent "launchbay/ent/deploy"
	"launchbay/ent/openvalue"
	"launchbay/ent/satellitejob"
	"launchbay/internal/dto"
	"launchbay/internal/logic"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// An open dimension declares no values: a deploy names one, and it becomes an
// open value of that application. Here branch is open and applies only in
// dev, so dev targets name a branch and prod targets have none.

func branchOnlyInDevConfig() *logic.DimensionConfig {
	return &logic.DimensionConfig{
		Dimensions: map[string][]string{
			"environment": {"dev", "prod"},
			"branch":      {},
		},
		DimensionTypes: map[string]logic.DimensionType{"branch": logic.DimensionTypeOpen},
		Rules: []logic.DimensionRule{{
			RuleType:  logic.RuleTypeApplies,
			Dimension: "branch",
			When:      map[string][]string{"environment": {"dev"}},
		}},
	}
}

// setupOpen saves the branch-only-in-dev group through the API and puts an
// application with one version on it.
func setupOpen(t *testing.T) *appliesFixture {
	t.Helper()
	f := setupMCP(t, true)
	ctx := context.Background()

	resp := f.rest(t, http.MethodPost, f.dimensionGroupsPath(), dto.CreateDimensionGroupRequestModel{
		Name: "previews", Config: branchOnlyInDevConfig(),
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
	app, version := f.openApplication(t, "previewed", groupID)
	return &appliesFixture{mcpFixture: f, group: group, app: app, version: version}
}

func (f *mcpFixture) openApplication(t *testing.T, name string, groupID int) (*ent.Application, *ent.Version) {
	t.Helper()
	ctx := context.Background()
	app, err := f.client.Application.Create().
		SetPublicID(uuid.New()).SetName(name).
		SetApplicationgroupID(f.alpha.appGroup.ID).SetDimensiongroupID(groupID).
		SetStepSequenceDefinition(testStepSequence()).
		Save(ctx)
	require.NoError(t, err)
	version, err := f.client.Version.Create().
		SetPublicID(uuid.New()).SetVersion("1.0.0").SetApplicationID(app.ID).Save(ctx)
	require.NoError(t, err)
	return app, version
}

func (f *appliesFixture) groupPath() string {
	return f.dimensionGroupsPath() + "/" + f.group.ID.String()
}

func (f *appliesFixture) applicationPath() string {
	return strings.TrimSuffix(f.deploysPath(f.alpha, f.app), "/deploys")
}

func (f *appliesFixture) openValues(t *testing.T, app *ent.Application) []*ent.OpenValue {
	t.Helper()
	values, err := f.client.OpenValue.Query().
		Where(openvalue.ApplicationID(app.ID)).
		Order(ent.Asc(openvalue.FieldValue)).
		All(context.Background())
	require.NoError(t, err)
	return values
}

// finish marks a deploy finished with status, so another to the same target
// is not refused as a conflict.
func (f *appliesFixture) finish(t *testing.T, body map[string]any, status deployent.Status) {
	t.Helper()
	id, err := uuid.Parse(body["deploy"].(map[string]any)["id"].(string))
	require.NoError(t, err)
	_, err = f.client.Deploy.Update().Where(deployent.PublicID(id)).
		SetStatus(status).SetFinished(time.Now()).Save(context.Background())
	require.NoError(t, err)
}

func devBranch(branch string) map[string]string {
	return map[string]string{"environment": "dev", "branch": branch}
}

func TestOpen_GroupSavesWithAnOpenDimensionThatHasNoValues(t *testing.T) {
	f := setupOpen(t)

	resp := f.rest(t, http.MethodGet, f.groupPath(), nil)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	got := decodeJSON[dto.DimensionGroupDetailResponseModel](t, resp)
	assert.Equal(t, map[string]logic.DimensionType{"environment": logic.DimensionTypeFixed, "branch": logic.DimensionTypeOpen},
		got.Config.DimensionTypes)
	assert.Empty(t, got.Config.Dimensions["branch"])
	assert.NotContains(t, got.Config.ValueColors, "branch")
	assert.Contains(t, got.Config.ValueColors, "environment")
}

func TestOpen_GroupsSavedBeforeTypesReadAsAllFixed(t *testing.T) {
	f := setupApplies(t)

	resp := f.rest(t, http.MethodGet, f.dimensionGroupsPath()+"/"+f.group.ID.String(), nil)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	got := decodeJSON[dto.DimensionGroupDetailResponseModel](t, resp)
	assert.Equal(t, map[string]logic.DimensionType{"environment": logic.DimensionTypeFixed, "region": logic.DimensionTypeFixed},
		got.Config.DimensionTypes)
}

func TestOpen_AnOpenDimensionWithValuesIsRefused(t *testing.T) {
	f := setupMCP(t, true)
	config := branchOnlyInDevConfig()
	config.Dimensions["branch"] = []string{"main"}
	resp := f.rest(t, http.MethodPost, f.dimensionGroupsPath(), dto.CreateDimensionGroupRequestModel{Name: "bad", Config: config})
	require.Equal(t, http.StatusBadRequest, resp.StatusCode)
	assert.Contains(t, fmt.Sprint(decodeJSON[map[string]any](t, resp)), "declares no values")
}

func TestOpen_ANewDimensionCanBeAddedOpen(t *testing.T) {
	// Changing an existing dimension's type is covered in
	// dimension_type_change_test.go.
	f := setupOpen(t)

	added := branchOnlyInDevConfig()
	added.Dimensions["tenant"] = []string{}
	added.DimensionTypes["tenant"] = logic.DimensionTypeOpen
	resp := f.rest(t, http.MethodPut, f.groupPath(), dto.UpdateDimensionGroupRequestModel{Config: added})
	require.Equal(t, http.StatusOK, resp.StatusCode)
}

func TestOpen_ValidCombinationsSayWhichOpenDimensionsApply(t *testing.T) {
	f := setupOpen(t)

	resp := f.rest(t, http.MethodGet, f.groupPath()+"/all-valid-combinations", nil)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	got := decodeJSON[dto.DimensionGroupValidCombinationsResponseModel](t, resp)
	assert.Equal(t, []map[string]string{{"environment": "dev"}, {"environment": "prod"}}, got.Combinations)
	assert.Equal(t, [][]string{{"branch"}, {}}, got.OpenDimensions)
	assert.Equal(t, []string{"branch", "environment"}, got.Dimensions)
}

func TestOpen_DeployingANewValueMakesItAnActiveOpenValueAndRedeployingReusesIt(t *testing.T) {
	f := setupOpen(t)

	status, body := f.createDeploy(t, devBranch("feature-login"))
	require.Equal(t, http.StatusCreated, status, "%v", body)
	values := f.openValues(t, f.app)
	require.Len(t, values, 1)
	assert.Equal(t, "branch", values[0].Dimension)
	assert.Equal(t, "feature-login", values[0].Value)
	assert.Equal(t, openvalue.StatusActive, values[0].Status)
	first := values[0].PublicID

	// The first deploy failing leaves the value active.
	f.finish(t, body, deployent.StatusFailure)
	values = f.openValues(t, f.app)
	require.Len(t, values, 1)
	assert.Equal(t, openvalue.StatusActive, values[0].Status)

	status, body = f.createDeploy(t, devBranch("feature-login"))
	require.Equal(t, http.StatusCreated, status, "%v", body)
	values = f.openValues(t, f.app)
	require.Len(t, values, 1, "the same value is reused")
	assert.Equal(t, first, values[0].PublicID)
}

func TestOpen_BadlyFormedValuesAreRefusedWithTheFormat(t *testing.T) {
	f := setupOpen(t)

	for _, bad := range []string{"Feature/Login", "-x", strings.Repeat("a", 64)} {
		status, body := f.createDeploy(t, devBranch(bad))
		assert.Equal(t, http.StatusBadRequest, status, bad)
		assert.Contains(t, fmt.Sprint(body), "DNS label", bad)
	}
	assert.Empty(t, f.openValues(t, f.app))

	preflight := f.preflight(t, devBranch("Feature/Login"))
	assert.False(t, preflight.Valid)
	require.Len(t, preflight.Errors, 1)
	assert.Equal(t, logic.ReasonOpenValueFormat, preflight.Errors[0].Error)
}

func TestOpen_AValueWhereTheDimensionDoesNotApplyIsRefused(t *testing.T) {
	f := setupOpen(t)

	status, body := f.createDeploy(t, map[string]string{"environment": "prod", "branch": "x"})
	assert.Equal(t, http.StatusBadRequest, status)
	assert.Contains(t, fmt.Sprint(body), "branch does not apply to this deploy target")

	status, body = f.createDeploy(t, map[string]string{"environment": "dev"})
	assert.Equal(t, http.StatusBadRequest, status)
	assert.Contains(t, fmt.Sprint(body), "branch applies to this deploy target and needs a value")

	status, body = f.createDeploy(t, map[string]string{"environment": "prod"})
	assert.Equal(t, http.StatusCreated, status, "%v", body)
	assert.Empty(t, f.openValues(t, f.app))
}

func TestOpen_ApplicationsSharingAGroupEachHaveTheirOwnOpenValues(t *testing.T) {
	f := setupOpen(t)
	other, otherVersion := f.openApplication(t, "other", f.app.DimensionGroupID)

	status, body := f.createDeploy(t, devBranch("feature-login"))
	require.Equal(t, http.StatusCreated, status, "%v", body)
	assert.Empty(t, f.openValues(t, other))

	status, body = f.restCreateDeploy(t, f.alpha, other, otherVersion.PublicID, devBranch("feature-login"))
	require.Equal(t, http.StatusCreated, status, "%v", body)
	mine, theirs := f.openValues(t, f.app), f.openValues(t, other)
	require.Len(t, mine, 1)
	require.Len(t, theirs, 1)
	assert.NotEqual(t, mine[0].PublicID, theirs[0].PublicID)
}

func TestOpen_DeploysToOpenValuesAreNeverInvalidCombinations(t *testing.T) {
	f := setupOpen(t)
	for _, branch := range []string{"feature-login", "feature-signup"} {
		status, body := f.createDeploy(t, devBranch(branch))
		require.Equal(t, http.StatusCreated, status, "%v", body)
		f.finish(t, body, deployent.StatusSuccess)
	}

	resp := f.rest(t, http.MethodGet, f.applicationPath()+"/invalid-deploys", nil)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	got := decodeJSON[dto.InvalidDeploysResponseModel](t, resp)
	assert.Empty(t, got.InvalidCombinations)
	assert.Zero(t, got.InvalidDeployCount)
}

func TestOpen_RulesNamingAnOpenDimensionAreRefused(t *testing.T) {
	f := setupMCP(t, true)
	for name, rule := range map[string]logic.DimensionRule{
		"restrict": {RuleType: logic.RuleTypeRestrict, When: map[string][]string{"environment": {"dev"}}, Then: map[string][]string{"branch": {"main"}}},
		"forbid":   {RuleType: logic.RuleTypeForbid, When: map[string][]string{"branch": {"main"}}, Then: map[string][]string{"environment": {"prod"}}},
	} {
		t.Run(name, func(t *testing.T) {
			config := branchOnlyInDevConfig()
			config.Rules = append(config.Rules, rule)
			resp := f.rest(t, http.MethodPost, f.dimensionGroupsPath(), dto.CreateDimensionGroupRequestModel{Name: "bad", Config: config})
			require.Equal(t, http.StatusBadRequest, resp.StatusCode)
			assert.Contains(t, fmt.Sprint(decodeJSON[map[string]any](t, resp)), `"branch" is open`)
		})
	}
}

func TestOpen_DeploymentRequirementsNamingAnOpenDimensionAreRefused(t *testing.T) {
	f := setupOpen(t)
	requirements := func(dimensions map[string][]string) dto.UpdateApplicationRequestModel {
		return dto.UpdateApplicationRequestModel{VersionRequirements: &dto.VersionRequirements{VersionType: &dto.VersionType{Type: "semver"}}, DeploymentRequirements: &dto.DeploymentRequirements{Rules: []dto.DeploymentRule{{
			Name:         "releases",
			Match:        dto.DeploymentRuleMatch{Dimensions: dimensions},
			Requirements: []dto.DeploymentRequirement{{Type: dto.DeploymentRequirementSemverReleaseOnly}},
		}}}}
	}

	resp := f.rest(t, http.MethodPut, f.applicationPath(), requirements(map[string][]string{"environment": {"dev"}, "branch": {"main"}}))
	require.Equal(t, http.StatusUnprocessableEntity, resp.StatusCode)
	assert.Contains(t, fmt.Sprint(decodeJSON[map[string]any](t, resp)), `"branch" is open`)

	resp = f.rest(t, http.MethodPut, f.applicationPath(), requirements(map[string][]string{"environment": {"dev"}}))
	require.Equal(t, http.StatusOK, resp.StatusCode)
}

func TestOpen_TargetVariableEntriesMatchEveryOpenValueAndCannotNameOne(t *testing.T) {
	f := setupOpen(t)
	path := f.applicationPath() + "/target-variables"
	dev, named := "dev-server", "branch-server"

	resp := f.rest(t, http.MethodPut, path, dto.ReplaceTargetVariablesRequestModel{Variables: []dto.TargetVariableRequestModel{{
		Name: "server",
		Entries: []dto.TargetVariableEntryRequestModel{
			{Dimensions: map[string][]string{"environment": {"dev"}}, Value: &dev},
			{Dimensions: map[string][]string{"environment": {"dev"}, "branch": {"x"}}, Value: &named},
		},
	}}})
	require.Equal(t, http.StatusUnprocessableEntity, resp.StatusCode)
	assert.Contains(t, fmt.Sprint(decodeJSON[map[string]any](t, resp)), `"branch" is open`)

	resp = f.rest(t, http.MethodPut, path, dto.ReplaceTargetVariablesRequestModel{Variables: []dto.TargetVariableRequestModel{{
		Name:    "server",
		Entries: []dto.TargetVariableEntryRequestModel{{Dimensions: map[string][]string{"environment": {"dev"}}, Value: &dev}},
	}}})
	require.Equal(t, http.StatusOK, resp.StatusCode)

	for _, branch := range []string{"feature-login", "feature-signup"} {
		status, body := f.createDeploy(t, devBranch(branch))
		require.Equal(t, http.StatusCreated, status, "%v", body)
		created := f.restGetDeploy(t, f.alpha, f.app, body["deploy"].(map[string]any)["id"].(string))
		require.Contains(t, created.TargetVariables, "server", branch)
		assert.Equal(t, &dev, created.TargetVariables["server"].Value, branch)
	}
}

func TestOpen_MCPCreatesADeployToANewOpenValueAndDescribesTheType(t *testing.T) {
	f := setupOpen(t)
	session := f.deploySession(t, f.alpha, "Claude")

	got := callToolOK[toolDeployAction](t, session, "create_deploy", map[string]any{
		"application": "previewed", "version": "1.0.0", "deploy_target": devBranch("feature-login"),
	})
	assert.Equal(t, devBranch("feature-login"), got.DeployTarget)
	require.Len(t, f.openValues(t, f.app), 1)

	msg := callToolErr(t, session, "create_deploy", map[string]any{
		"application": "previewed", "version": "1.0.0", "deploy_target": devBranch("Feature/Login"),
	})
	assert.Contains(t, msg, "DNS label")

	msg = callToolErr(t, session, "create_deploy", map[string]any{
		"application": "previewed", "version": "1.0.0", "deploy_target": map[string]string{"environment": "dev"},
	})
	assert.Contains(t, msg, "missing: branch")

	app := callToolOK[struct {
		DimensionTypes map[string]string `json:"dimension_types"`
		DeployTargets  []struct {
			DeployTarget   map[string]string `json:"deploy_target"`
			OpenDimensions []string          `json:"open_dimensions"`
			InProgress     []any             `json:"in_progress"`
		} `json:"deploy_targets"`
	}](t, session, "get_application", map[string]any{"application": "previewed"})
	assert.Equal(t, map[string]string{"environment": "fixed", "branch": "open"}, app.DimensionTypes)
	byTarget := map[string][]string{}
	var inProgress []map[string]string
	for _, target := range app.DeployTargets {
		byTarget[logic.CombinationKey(target.DeployTarget)] = target.OpenDimensions
		if len(target.InProgress) > 0 {
			inProgress = append(inProgress, target.DeployTarget)
		}
	}
	assert.Equal(t, []string{"branch"}, byTarget[logic.CombinationKey(map[string]string{"environment": "dev"})])
	assert.Contains(t, byTarget, logic.CombinationKey(map[string]string{"environment": "prod"}))
	assert.Equal(t, []map[string]string{devBranch("feature-login")}, inProgress,
		"the deploy to the open value shows as its own deploy target")
}

// openDeployFixture is a deploy fixture whose group has an open branch that
// applies only in dev.
func openDeployFixture(t *testing.T) (*deployFixture, func()) {
	t.Helper()
	fixture, cleanup := setupSecretDeployFixtureWithDimensions(t, map[string][]string{"environment": {"dev", "prod"}, "branch": {}})
	config := branchOnlyInDevConfig()
	_, err := fixture.client.DimensionGroup.UpdateOneID(fixture.app.DimensionGroupID).
		SetConfig(map[string]interface{}{
			"dimensions":      config.Dimensions,
			"dimension_types": config.DimensionTypes,
			"rules":           config.Rules,
		}).
		Save(context.Background())
	require.NoError(t, err)
	return fixture, cleanup
}

func TestOpen_StepsReadTheValueAsATargetVariable(t *testing.T) {
	fixture, cleanup := openDeployFixture(t)
	defer cleanup()
	message := "previewing [{{ target.branch }}] in [{{ target.environment }}]"
	fixture.setStepSequence(t, message)

	recorder, created := fixture.deploy(t, devBranch("feature-login"))
	require.Equal(t, http.StatusCreated, recorder.Code, recorder.Body.String())

	output := fixture.runLogStep(t, created.ID, message)
	assert.Contains(t, output, "previewing [feature-login] in [dev]")
}

// withEchoStepType registers a step type that runs on a satellite.
func withEchoStepType(t *testing.T, fixture *deployFixture) {
	t.Helper()
	fixture.client.StepTypeRegistry.Create().
		SetPublicID(uuid.New()).
		SetName("registry.echo").
		SetVersion("v1").
		SetType("RunDockerContainerV1").
		SetInputDefinition([]map[string]interface{}{
			{"name": "greeting", "type": "string", "required": true, "renderable": true},
		}).
		SetSpec(map[string]interface{}{
			"dockerImage":   "alpine:3",
			"dockerCommand": []interface{}{"echo", "{{ greeting }}"},
		}).
		SetOrganizationID(fixture.org.ID).
		SaveX(context.Background())
}

// A satellite declares its own targets, and may name open values: it takes the
// deploys to the values it names. Leaving the dimension out, or naming "*",
// takes every value.
func TestOpen_AnSatelliteTakesTheOpenValuesItsTargetsMatch(t *testing.T) {
	for name, tc := range map[string]struct {
		targets map[string][]string
		takes   bool
	}{
		"without the open dimension": {map[string][]string{"environment": {"dev"}}, true},
		"naming every value with *":  {map[string][]string{"environment": {"dev"}, "branch": {"*"}}, true},
		"naming the value":           {map[string][]string{"branch": {"feature-login"}}, true},
		"naming values by a glob":    {map[string][]string{"branch": {"feature-*"}}, true},
		"naming another value":       {map[string][]string{"environment": {"dev"}, "branch": {"feature-signup"}}, false},
		"another environment":        {map[string][]string{"environment": {"prod"}, "branch": {"*"}}, false},
	} {
		t.Run(name, func(t *testing.T) {
			fixture, cleanup := openDeployFixture(t)
			defer cleanup()
			ctx := context.Background()
			satellite := fixture.client.Satellite.Create().
				SetPublicID(uuid.New()).SetName("satellite").SetIsActive(true).
				SetTargets(tc.targets).SetLastSeen(time.Now()).
				SetOrganizationID(fixture.org.ID).
				SaveX(ctx)
			withEchoStepType(t, fixture)
			fixture.setStepSequence(t, "unused")

			recorder, created := fixture.deploy(t, devBranch("feature-login"))
			require.Equal(t, http.StatusCreated, recorder.Code, recorder.Body.String())
			fixture.runStep(t, created.ID, "registry.echo", map[string]interface{}{"greeting": "{{ target.branch }}"}, fixture.backends)

			jobs := fixture.client.SatelliteJob.Query().Where(satellitejob.OrganizationID(fixture.org.ID)).WithSatellite().AllX(ctx)
			if !tc.takes {
				assert.Empty(t, jobs)
				return
			}
			require.Len(t, jobs, 1)
			assert.Equal(t, satellite.ID, jobs[0].Edges.Satellite.ID)
			assert.Equal(t, []interface{}{"echo", "feature-login"}, jobs[0].JobConfig["command"])
		})
	}
}
