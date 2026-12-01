package e2e

import (
	"context"
	"encoding/json"
	"fmt"
	"launchbay/ent"
	deployent "launchbay/ent/deploy"
	"launchbay/internal/dto"
	"launchbay/internal/logic"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// An applies rule says a dimension applies only to some deploy targets. Here
// region applies only in prod, so dev targets have no region at all.

func regionOnlyInProdConfig() *logic.DimensionConfig {
	return &logic.DimensionConfig{
		Dimensions: map[string][]string{
			"environment": {"dev", "prod"},
			"region":      {"us", "eu"},
		},
		Rules: []logic.DimensionRule{{
			RuleType:  logic.RuleTypeApplies,
			Dimension: "region",
			When:      map[string][]string{"environment": {"prod"}},
		}},
	}
}

type appliesFixture struct {
	*mcpFixture
	group   dto.DimensionGroupDetailResponseModel
	app     *ent.Application
	version *ent.Version
}

func (f *mcpFixture) rest(t *testing.T, method, path string, body any) *http.Response {
	t.Helper()
	headers := bearer(f.userToken(t, f.alpha))
	if source, ok := ifMatchSource(method, path); ok {
		read := f.do(t, http.MethodGet, source, bearer(f.userToken(t, f.alpha)), nil)
		headers["If-Match"] = read.Header.Get("ETag")
	}
	var reader *strings.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		require.NoError(t, err)
		reader = strings.NewReader(string(raw))
		headers["Content-Type"] = "application/json"
		return f.do(t, method, path, headers, reader)
	}
	return f.do(t, method, path, headers, nil)
}

func (f *mcpFixture) dimensionGroupsPath() string {
	return fmt.Sprintf("/api/v1/organizations/%s/dimension-groups", f.alpha.org.PublicID)
}

// setupApplies saves the region-only-in-prod group through the API and puts
// an application with one version on it.
func setupApplies(t *testing.T) *appliesFixture {
	t.Helper()
	f := setupMCP(t, true)
	ctx := context.Background()

	resp := f.rest(t, http.MethodPost, f.dimensionGroupsPath(), dto.CreateDimensionGroupRequestModel{
		Name: "applies", Config: regionOnlyInProdConfig(),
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
	app, err := f.client.Application.Create().
		SetPublicID(uuid.New()).SetName("previewed").
		SetApplicationgroupID(f.alpha.appGroup.ID).SetDimensiongroupID(groupID).
		SetStepSequenceDefinition(testStepSequence()).
		Save(ctx)
	require.NoError(t, err)
	version, err := f.client.Version.Create().
		SetPublicID(uuid.New()).SetVersion("1.0.0").SetApplicationID(app.ID).Save(ctx)
	require.NoError(t, err)

	return &appliesFixture{mcpFixture: f, group: group, app: app, version: version}
}

func (f *appliesFixture) createDeploy(t *testing.T, target map[string]string) (int, map[string]any) {
	t.Helper()
	return f.restCreateDeploy(t, f.alpha, f.app, f.version.PublicID, target)
}

func (f *appliesFixture) preflight(t *testing.T, target map[string]string) dto.DeployPreflightResponseModel {
	t.Helper()
	resp := f.rest(t, http.MethodPost, f.deploysPath(f.alpha, f.app)+"?preflight=true",
		dto.CreateDeployRequestModel{VersionID: f.version.PublicID, Targets: target})
	require.Equal(t, http.StatusOK, resp.StatusCode)
	return *decodeJSON[struct {
		Preflight *dto.DeployPreflightResponseModel `json:"preflight"`
	}](t, resp).Preflight
}

func TestApplies_GroupSavesWithAnAppliesRuleAndReadsItBack(t *testing.T) {
	f := setupApplies(t)

	resp := f.rest(t, http.MethodGet, f.dimensionGroupsPath()+"/"+f.group.ID.String(), nil)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	got := decodeJSON[dto.DimensionGroupDetailResponseModel](t, resp)
	require.Len(t, got.Config.Rules, 1)
	assert.Equal(t, logic.RuleTypeApplies, got.Config.Rules[0].RuleType)
	assert.Equal(t, "region", got.Config.Rules[0].Dimension)
	assert.Equal(t, map[string][]string{"environment": {"prod"}}, got.Config.Rules[0].When)
}

func TestApplies_GroupWithAnAppliesRuleOnAnUndeclaredDimensionIsRefused(t *testing.T) {
	f := setupMCP(t, true)
	for name, rule := range map[string]logic.DimensionRule{
		"about it":    {RuleType: logic.RuleTypeApplies, Dimension: "tenant", When: map[string][]string{"environment": {"prod"}}},
		"conditioned": {RuleType: logic.RuleTypeApplies, Dimension: "region", When: map[string][]string{"stage": {"prod"}}},
	} {
		t.Run(name, func(t *testing.T) {
			config := regionOnlyInProdConfig()
			config.Rules = []logic.DimensionRule{rule}
			resp := f.rest(t, http.MethodPost, f.dimensionGroupsPath(), dto.CreateDimensionGroupRequestModel{Name: "bad", Config: config})
			require.Equal(t, http.StatusBadRequest, resp.StatusCode)
			body := decodeJSON[map[string]any](t, resp)
			assert.Contains(t, fmt.Sprint(body), "does not exist")
		})
	}
}

func TestApplies_ValidCombinationsLeaveOutADimensionThatDoesNotApply(t *testing.T) {
	f := setupApplies(t)

	resp := f.rest(t, http.MethodGet, f.dimensionGroupsPath()+"/"+f.group.ID.String()+"/all-valid-combinations", nil)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	got := decodeJSON[dto.DimensionGroupValidCombinationsResponseModel](t, resp)
	assert.Equal(t, []map[string]string{
		{"environment": "dev"},
		{"environment": "prod", "region": "us"},
		{"environment": "prod", "region": "eu"},
	}, got.Combinations)
	assert.Equal(t, 3, got.Total)
}

func TestApplies_DeployCreationTakesExactlyTheDimensionsThatApply(t *testing.T) {
	f := setupApplies(t)

	status, body := f.createDeploy(t, map[string]string{"environment": "dev"})
	assert.Equal(t, http.StatusCreated, status, "%v", body)
	status, body = f.createDeploy(t, map[string]string{"environment": "prod", "region": "eu"})
	assert.Equal(t, http.StatusCreated, status, "%v", body)

	status, body = f.createDeploy(t, map[string]string{"environment": "dev", "region": "us"})
	assert.Equal(t, http.StatusBadRequest, status)
	assert.Contains(t, fmt.Sprint(body), "region does not apply to this deploy target")

	status, body = f.createDeploy(t, map[string]string{"environment": "prod"})
	assert.Equal(t, http.StatusBadRequest, status)
	assert.Contains(t, fmt.Sprint(body), "region applies to this deploy target and needs a value")
}

func TestApplies_PreflightReportsTheSameRefusals(t *testing.T) {
	f := setupApplies(t)

	assert.True(t, f.preflight(t, map[string]string{"environment": "dev"}).Valid)

	extra := f.preflight(t, map[string]string{"environment": "dev", "region": "us"})
	assert.False(t, extra.Valid)
	assert.Equal(t, []dto.ValidationError{{
		Attribute: "region", ProvidedValue: "us", Error: logic.ReasonDoesNotApply,
	}}, extra.Errors)

	missing := f.preflight(t, map[string]string{"environment": "prod"})
	assert.False(t, missing.Valid)
	assert.Equal(t, []dto.ValidationError{{
		Attribute: "region", Error: logic.ReasonAppliesButMissing, ValidValues: []string{"us", "eu"},
	}}, missing.Errors)
}

func TestApplies_RemovingTheRuleMakesEarlierDeploysInvalid(t *testing.T) {
	f := setupApplies(t)
	ctx := context.Background()
	dev := map[string]string{"environment": "dev"}
	_, err := f.client.Deploy.Create().
		SetApplication(f.app).SetVersion(f.version).SetStatus(deployent.StatusSuccess).
		SetTargets(dev).SetCreatedByUserID(f.alpha.user.ID).Save(ctx)
	require.NoError(t, err)

	invalidDeploys := func() dto.InvalidDeploysResponseModel {
		path := strings.TrimSuffix(f.deploysPath(f.alpha, f.app), "/deploys") + "/invalid-deploys"
		resp := f.rest(t, http.MethodGet, path, nil)
		require.Equal(t, http.StatusOK, resp.StatusCode)
		return decodeJSON[dto.InvalidDeploysResponseModel](t, resp)
	}
	assert.Empty(t, invalidDeploys().InvalidCombinations, "dev without a region is a valid combination")

	config := regionOnlyInProdConfig()
	config.Rules = nil
	resp := f.rest(t, http.MethodPut, f.dimensionGroupsPath()+"/"+f.group.ID.String(),
		dto.UpdateDimensionGroupRequestModel{Config: config})
	require.Equal(t, http.StatusOK, resp.StatusCode)

	got := invalidDeploys()
	assert.Equal(t, 1, got.InvalidDeployCount)
	assert.Equal(t, []map[string]string{dev}, got.InvalidCombinations, "region now applies to dev too")
}

func TestApplies_TargetVariableEntryNotNamingTheDimensionMatches(t *testing.T) {
	f := setupApplies(t)
	dev := "dev-server"
	path := strings.TrimSuffix(f.deploysPath(f.alpha, f.app), "/deploys") + "/target-variables"
	resp := f.rest(t, http.MethodPut, path, dto.ReplaceTargetVariablesRequestModel{Variables: []dto.TargetVariableRequestModel{{
		Name:    "server",
		Entries: []dto.TargetVariableEntryRequestModel{{Dimensions: map[string][]string{"environment": {"dev"}}, Value: &dev}},
	}}})
	require.Equal(t, http.StatusOK, resp.StatusCode)

	status, body := f.createDeploy(t, map[string]string{"environment": "dev"})
	require.Equal(t, http.StatusCreated, status, "%v", body)
	created := f.restGetDeploy(t, f.alpha, f.app, body["deploy"].(map[string]any)["id"].(string))
	require.Contains(t, created.TargetVariables, "server")
	assert.Equal(t, &dev, created.TargetVariables["server"].Value)
}

func TestApplies_MCPShowsTargetsOfDifferingShapesAndTheRules(t *testing.T) {
	f := setupApplies(t)
	session := f.readSession(t, f.alpha)

	listed := callToolOK[struct {
		DeployTargets []map[string]string `json:"deploy_targets"`
	}](t, session, "list_deploy_targets", map[string]any{"application": "previewed"})
	assert.ElementsMatch(t, []map[string]string{
		{"environment": "dev"},
		{"environment": "prod", "region": "us"},
		{"environment": "prod", "region": "eu"},
	}, listed.DeployTargets)

	app := callToolOK[struct {
		DeployTargets []struct {
			DeployTarget map[string]string `json:"deploy_target"`
		} `json:"deploy_targets"`
		Applies []struct {
			Dimension string              `json:"dimension"`
			When      map[string][]string `json:"when"`
		} `json:"applies"`
	}](t, session, "get_application", map[string]any{"application": "previewed"})
	var targets []map[string]string
	for _, target := range app.DeployTargets {
		targets = append(targets, target.DeployTarget)
	}
	assert.ElementsMatch(t, listed.DeployTargets, targets)
	require.Len(t, app.Applies, 1)
	assert.Equal(t, "region", app.Applies[0].Dimension)
	assert.Equal(t, map[string][]string{"environment": {"prod"}}, app.Applies[0].When)
}

func TestApplies_MCPCreateDeployTakesATargetWithoutADimensionThatDoesNotApply(t *testing.T) {
	f := setupApplies(t)
	session := f.deploySession(t, f.alpha, "Claude")

	got := callToolOK[toolDeployAction](t, session, "create_deploy", map[string]any{
		"application": "previewed", "version": "1.0.0", "deploy_target": map[string]string{"environment": "dev"},
	})
	assert.Equal(t, map[string]string{"environment": "dev"}, got.DeployTarget)

	msg := callToolErr(t, session, "create_deploy", map[string]any{
		"application": "previewed", "version": "1.0.0", "deploy_target": map[string]string{"environment": "prod"},
	})
	assert.Contains(t, msg, "missing: region")
}
