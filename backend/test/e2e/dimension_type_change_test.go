package e2e

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
	"time"

	"launchbay/ent"
	deployent "launchbay/ent/deploy"
	"launchbay/internal/dto"
	"launchbay/internal/logic"
	"launchbay/internal/repository"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Changing an existing dimension between fixed and open. See "Changing a
// dimension's type" in adr/dimension-types/dimension-types.md.

// branchConfig is branch applying only in dev, as fixed with values or as
// open with none.
func branchConfig(t logic.DimensionType, values ...string) *logic.DimensionConfig {
	if values == nil {
		values = []string{}
	}
	return &logic.DimensionConfig{
		Dimensions:     map[string][]string{"environment": {"dev", "prod"}, "branch": values},
		DimensionTypes: map[string]logic.DimensionType{"environment": logic.DimensionTypeFixed, "branch": t},
		Rules: []logic.DimensionRule{{
			RuleType:  logic.RuleTypeApplies,
			Dimension: "branch",
			When:      map[string][]string{"environment": {"dev"}},
		}},
	}
}

type typeChangeFixture struct {
	*appliesFixture
	other        *ent.Application
	otherVersion *ent.Version
}

// setupFixedBranch saves branch as a fixed dimension with a value that is not
// a DNS label, and puts two applications on the group, each with deploys.
// The API refuses such a value now, so it is written to the database the way
// a group saved before fixed values were held to the DNS label form holds it.
func setupFixedBranch(t *testing.T) *typeChangeFixture {
	t.Helper()
	f := setupMCP(t, true)
	ctx := context.Background()

	resp := f.rest(t, http.MethodPost, f.dimensionGroupsPath(), dto.CreateDimensionGroupRequestModel{
		Name: "branches", Config: branchConfig(logic.DimensionTypeFixed, "main"),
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
	legacy := branchConfig(logic.DimensionTypeFixed, "main", "Feature_X")
	encoded, err := json.Marshal(legacy)
	require.NoError(t, err)
	var legacyMap map[string]interface{}
	require.NoError(t, json.Unmarshal(encoded, &legacyMap))
	f.client.DimensionGroup.UpdateOneID(groupID).SetConfig(legacyMap).ExecX(ctx)
	group.Config = legacy
	app, version := f.openApplication(t, "previewed", groupID)
	other, otherVersion := f.openApplication(t, "other", groupID)
	return &typeChangeFixture{
		appliesFixture: &appliesFixture{mcpFixture: f, group: group, app: app, version: version},
		other:          other,
		otherVersion:   otherVersion,
	}
}

func (f *typeChangeFixture) saveGroup(t *testing.T, config *logic.DimensionConfig) *http.Response {
	t.Helper()
	return f.rest(t, http.MethodPut, f.groupPath(), dto.UpdateDimensionGroupRequestModel{Name: "branches", Config: config})
}

// deployAndFinish creates a deploy as tn's user and finishes it.
func (f *typeChangeFixture) deployAndFinish(t *testing.T, app *ent.Application, version *ent.Version, target map[string]string) {
	t.Helper()
	status, body := f.restCreateDeploy(t, f.alpha, app, version.PublicID, target)
	require.Equal(t, http.StatusCreated, status, "%v", body)
	_, err := f.client.Deploy.Update().Where(deployent.PublicID(deployID(t, body))).
		SetStatus(deployent.StatusSuccess).SetFinished(time.Now()).Save(context.Background())
	require.NoError(t, err)
}

// typeChangeRefusal is a 409's problem details: the summary, and one entry per blocker.
type typeChangeRefusal struct {
	Detail string `json:"detail"`
	Errors []struct {
		Message  string `json:"message"`
		Location string `json:"location"`
	} `json:"errors"`
}

func (r typeChangeRefusal) messages() []string {
	out := make([]string, len(r.Errors))
	for i, e := range r.Errors {
		out[i] = e.Message
	}
	return out
}

func openValuesOf(t *testing.T, f *typeChangeFixture, app *ent.Application) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, v := range f.openValues(t, app) {
		out[v.Dimension+"="+v.Value] = string(v.Status)
	}
	return out
}

func TestTypeChange_FixedToOpenIsRefusedWithEveryBlocker(t *testing.T) {
	f := setupFixedBranch(t)
	main := "main-server"

	// A target variable entry naming a branch.
	resp := f.rest(t, http.MethodPut, f.applicationPath()+"/target-variables", dto.ReplaceTargetVariablesRequestModel{
		Variables: []dto.TargetVariableRequestModel{{
			Name:    "server",
			Entries: []dto.TargetVariableEntryRequestModel{{Dimensions: map[string][]string{"branch": {"main"}}, Value: &main}},
		}},
	})
	require.Equal(t, http.StatusOK, resp.StatusCode)
	// A deployment requirement naming a branch.
	resp = f.rest(t, http.MethodPut, f.applicationPath(), dto.UpdateApplicationRequestModel{
		VersionRequirements: &dto.VersionRequirements{VersionType: &dto.VersionType{Type: "semver"}},
		DeploymentRequirements: &dto.DeploymentRequirements{Rules: []dto.DeploymentRule{{
			Name:         "releases on main",
			Match:        dto.DeploymentRuleMatch{Dimensions: map[string][]string{"branch": {"main"}}},
			Requirements: []dto.DeploymentRequirement{{Type: dto.DeploymentRequirementSemverReleaseOnly}},
		}}},
	})
	require.Equal(t, http.StatusOK, resp.StatusCode)

	// And a group rule naming a branch, kept in the config that opens it.
	opened := branchConfig(logic.DimensionTypeOpen)
	opened.Rules = append(opened.Rules, logic.DimensionRule{
		RuleType: logic.RuleTypeForbid, When: map[string][]string{"branch": {"main"}}, Then: map[string][]string{"environment": {"prod"}},
	})

	resp = f.saveGroup(t, opened)
	require.Equal(t, http.StatusConflict, resp.StatusCode)
	got := decodeJSON[typeChangeRefusal](t, resp)
	assert.Contains(t, got.Detail, `"branch"`)
	require.Len(t, got.Errors, 3, "%v", got.messages())
	all := fmt.Sprint(got.messages())
	assert.Contains(t, all, "rule 2")
	assert.Contains(t, all, `previewed: target variable "server" entry 1`)
	assert.Contains(t, all, `previewed: deployment requirement rule 1 ("releases on main")`)

	// Nothing changed.
	resp = f.rest(t, http.MethodGet, f.groupPath(), nil)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	assert.Equal(t, logic.DimensionTypeFixed, decodeJSON[dto.DimensionGroupDetailResponseModel](t, resp).Config.DimensionTypes["branch"])
}

func TestTypeChange_AnSatelliteNamingABranchDoesNotBlockOpeningIt(t *testing.T) {
	// A satellite may name open values (see "Open Dimension" in the backend
	// glossary), so one naming a branch stays valid after the change.
	f := setupFixedBranch(t)
	_, err := f.client.Satellite.Create().
		SetPublicID(uuid.New()).SetName("main-satellite").SetIsActive(true).
		SetTargets(map[string][]string{"branch": {"main"}}).SetLastSeen(time.Now()).
		SetOrganizationID(f.alpha.org.ID).Save(context.Background())
	require.NoError(t, err)

	resp := f.saveGroup(t, branchConfig(logic.DimensionTypeOpen))
	assert.Equal(t, http.StatusOK, resp.StatusCode)
}

func TestTypeChange_FixedToOpenAdoptsEveryDeployedValuePerApplication(t *testing.T) {
	f := setupFixedBranch(t)
	f.deployAndFinish(t, f.app, f.version, devBranch("main"))
	f.deployAndFinish(t, f.app, f.version, devBranch("Feature_X"))
	f.deployAndFinish(t, f.other, f.otherVersion, devBranch("main"))
	f.deployAndFinish(t, f.app, f.version, map[string]string{"environment": "prod"})

	resp := f.saveGroup(t, branchConfig(logic.DimensionTypeOpen))
	require.Equal(t, http.StatusOK, resp.StatusCode)

	assert.Equal(t, map[string]string{"branch=main": "active", "branch=Feature_X": "active"}, openValuesOf(t, f, f.app))
	assert.Equal(t, map[string]string{"branch=main": "active"}, openValuesOf(t, f, f.other))

	// No existing deploy became an invalid combination.
	resp = f.rest(t, http.MethodGet, f.applicationPath()+"/invalid-deploys", nil)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	assert.Equal(t, 0, decodeJSON[dto.InvalidDeploysResponseModel](t, resp).InvalidDeployCount)
}

func TestTypeChange_AGrandfatheredValueCanBeDeployedAgainButANewOneMustBeADNSLabel(t *testing.T) {
	f := setupFixedBranch(t)
	f.deployAndFinish(t, f.app, f.version, devBranch("Feature_X"))
	require.Equal(t, http.StatusOK, f.saveGroup(t, branchConfig(logic.DimensionTypeOpen)).StatusCode)

	status, body := f.createDeploy(t, devBranch("Feature_X"))
	assert.Equal(t, http.StatusCreated, status, "%v", body)

	status, body = f.createDeploy(t, devBranch("Feature_Y"))
	assert.Equal(t, http.StatusBadRequest, status)
	assert.Contains(t, fmt.Sprint(body), "DNS label")

	// Grandfathered for its own application only.
	status, body = f.restCreateDeploy(t, f.alpha, f.other, f.otherVersion.PublicID, devBranch("Feature_X"))
	assert.Equal(t, http.StatusBadRequest, status)
	assert.Contains(t, fmt.Sprint(body), "DNS label")

	status, body = f.createDeploy(t, devBranch("feature-y"))
	assert.Equal(t, http.StatusCreated, status, "%v", body)
}

func TestTypeChange_OpenToFixedIsRefusedWhileAnActiveOpenValueExists(t *testing.T) {
	f := setupFixedBranch(t)
	require.Equal(t, http.StatusOK, f.saveGroup(t, branchConfig(logic.DimensionTypeOpen)).StatusCode)
	f.deployAndFinish(t, f.app, f.version, devBranch("feature-a"))
	f.deployAndFinish(t, f.other, f.otherVersion, devBranch("feature-b"))

	resp := f.saveGroup(t, branchConfig(logic.DimensionTypeFixed, "main"))
	require.Equal(t, http.StatusConflict, resp.StatusCode)
	got := decodeJSON[typeChangeRefusal](t, resp)
	assert.ElementsMatch(t, []string{
		"previewed: branch=feature-a is an active open value",
		"other: branch=feature-b is an active open value",
	}, got.messages())

	// Retire both, and the change goes through with the value list given.
	for _, app := range []*ent.Application{f.app, f.other} {
		for _, v := range f.openValues(t, app) {
			path := fmt.Sprintf("/api/v1/organizations/%s/application-groups/%s/applications/%s/open-values/%s/retire",
				f.alpha.org.PublicID, f.alpha.appGroup.PublicID, app.PublicID, v.PublicID)
			require.Equal(t, http.StatusOK, f.rest(t, http.MethodPost, path, nil).StatusCode)
		}
	}
	resp = f.saveGroup(t, branchConfig(logic.DimensionTypeFixed, "main"))
	require.Equal(t, http.StatusOK, resp.StatusCode)
	saved := decodeJSON[dto.DimensionGroupDetailResponseModel](t, resp)
	assert.Equal(t, logic.DimensionTypeFixed, saved.Config.DimensionTypes["branch"])
	assert.Equal(t, []string{"main"}, saved.Config.Dimensions["branch"])
}

func TestTypeChange_OpenToFixedNeedsAValueList(t *testing.T) {
	f := setupFixedBranch(t)
	require.Equal(t, http.StatusOK, f.saveGroup(t, branchConfig(logic.DimensionTypeOpen)).StatusCode)

	resp := f.saveGroup(t, branchConfig(logic.DimensionTypeFixed))
	assert.Equal(t, http.StatusBadRequest, resp.StatusCode)
}

func TestTypeChange_MCPDeploysToAGrandfatheredValue(t *testing.T) {
	f := setupFixedBranch(t)
	f.deployAndFinish(t, f.app, f.version, devBranch("Feature_X"))
	require.Equal(t, http.StatusOK, f.saveGroup(t, branchConfig(logic.DimensionTypeOpen)).StatusCode)
	session := f.deploySession(t, f.alpha, "Claude")

	got := callToolOK[toolDeployAction](t, session, "create_deploy", map[string]any{
		"application": "previewed", "version": "1.0.0", "deploy_target": devBranch("Feature_X"),
	})
	assert.Equal(t, devBranch("Feature_X"), got.DeployTarget)

	msg := callToolErr(t, session, "create_deploy", map[string]any{
		"application": "previewed", "version": "1.0.0", "deploy_target": devBranch("Feature_Y"),
	})
	assert.Contains(t, msg, "DNS label")
}

func TestTypeChange_ADeployValidatedAgainstTheOldConfigIsRefused(t *testing.T) {
	// A deploy checked against the group just before a dimension changed type
	// must not land after it: its open value would be missing, or it would
	// leave an open value on a dimension that is fixed now.
	f := setupFixedBranch(t)
	ctx := context.Background()
	stale := f.app.QueryDimensiongroup().OnlyX(ctx)
	require.Equal(t, http.StatusOK, f.saveGroup(t, branchConfig(logic.DimensionTypeOpen)).StatusCode)

	_, err := repository.NewDeployRepository(f.client).Create(ctx, stale, devBranch("Feature_Y"),
		nil, nil, nil, f.version.ID, f.app.ID, repository.DeployCreatedBy{}, nil, nil)
	assert.ErrorIs(t, err, repository.ErrDimensionGroupChanged)
}
