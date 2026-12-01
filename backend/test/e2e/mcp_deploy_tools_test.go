package e2e

import (
	"context"
	"encoding/json"
	"fmt"
	"launchbay/ent"
	deployent "launchbay/ent/deploy"
	"launchbay/internal/dto"
	"launchbay/internal/service"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The deploy tools, called the way Claude calls them, checked against what
// the REST API says about the same deploys.

// deploySession connects a connected app named name for tn's user with the
// read and deploy scopes.
func (f *mcpFixture) deploySession(t *testing.T, tn *tenant, name string) *mcp.ClientSession {
	t.Helper()
	access, _ := f.connectTokensWithScopes(t, tn, f.register(t, name), service.ScopeRead, service.ScopeDeploy)
	session, err := f.mcpSession(t, access)
	require.NoError(t, err)
	return session
}

func (f *mcpFixture) deploysPath(tn *tenant, app *ent.Application) string {
	return fmt.Sprintf("/api/v1/organizations/%s/application-groups/%s/applications/%s/deploys",
		tn.org.PublicID, tn.appGroup.PublicID, app.PublicID)
}

// restCreateDeploy creates a deploy through the REST API as tn's user.
func (f *mcpFixture) restCreateDeploy(t *testing.T, tn *tenant, app *ent.Application, versionID uuid.UUID, target map[string]string) (int, map[string]any) {
	t.Helper()
	body, _ := json.Marshal(dto.CreateDeployRequestModel{VersionID: versionID, Targets: target})
	headers := bearer(f.userToken(t, tn))
	headers["Content-Type"] = "application/json"
	resp := f.do(t, http.MethodPost, f.deploysPath(tn, app), headers, strings.NewReader(string(body)))
	return resp.StatusCode, decodeJSON[map[string]any](t, resp)
}

// restGetDeploy reads a deploy through the REST API as tn's user.
func (f *mcpFixture) restGetDeploy(t *testing.T, tn *tenant, app *ent.Application, id string) dto.DeployDetailResponseModel {
	t.Helper()
	resp := f.do(t, http.MethodGet, f.deploysPath(tn, app)+"/"+id, bearer(f.userToken(t, tn)), nil)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	return decodeJSON[dto.DeployDetailResponseModel](t, resp)
}

// restListDeploys lists an application's deploys through the REST API.
func (f *mcpFixture) restListDeploys(t *testing.T, tn *tenant, app *ent.Application) []dto.DeployListResponseModel {
	t.Helper()
	resp := f.do(t, http.MethodGet, f.deploysPath(tn, app), bearer(f.userToken(t, tn)), nil)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	return decodeJSON[struct {
		Data []dto.DeployListResponseModel `json:"data"`
	}](t, resp).Data
}

func (f *mcpFixture) deployCount(t *testing.T) int {
	t.Helper()
	n, err := f.client.Deploy.Query().Count(context.Background())
	require.NoError(t, err)
	return n
}

type toolDeployAction struct {
	ID           string            `json:"id"`
	Status       string            `json:"status"`
	Version      string            `json:"version"`
	VersionID    string            `json:"version_id"`
	DeployTarget map[string]string `json:"deploy_target"`
	StartedBy    string            `json:"started_by"`
	ConnectedApp *struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	} `json:"connected_app"`
	Summary     string `json:"summary"`
	Application struct {
		Name string `json:"name"`
	} `json:"application"`
}

func TestMCP_DeployToolsAreListedDestructive(t *testing.T) {
	f := setupMCP(t, true)
	// A read-only grant sees them too, so the model can say why it can't act.
	session := f.readSession(t, f.alpha)

	tools, err := session.ListTools(context.Background(), nil)
	require.NoError(t, err)
	byName := map[string]*mcp.Tool{}
	for _, tool := range tools.Tools {
		byName[tool.Name] = tool
	}
	for _, name := range []string{"create_deploy", "cancel_deploy"} {
		tool := byName[name]
		require.NotNil(t, tool, "%s is listed", name)
		require.NotNil(t, tool.Annotations, name)
		assert.False(t, tool.Annotations.ReadOnlyHint, "%s is not read-only", name)
		require.NotNil(t, tool.Annotations.DestructiveHint, name)
		assert.True(t, *tool.Annotations.DestructiveHint, "%s is destructive", name)
		assert.Greater(t, len(tool.Description), 80, name)
	}
}

func TestMCP_DeployToolsNeedDeployScope(t *testing.T) {
	f := setupMCP(t, true)
	s := seedShop(t, f)
	session := f.readSession(t, f.alpha)
	before := f.deployCount(t)

	msg := callToolErr(t, session, "create_deploy", map[string]any{
		"application":   "shop",
		"version":       "2.0.0",
		"deploy_target": map[string]string{"environment": "prod", "region": "eu"},
	})
	assert.Contains(t, msg, `"deploy"`)

	msg = callToolErr(t, session, "cancel_deploy", map[string]any{"deploy_id": s.devEURunning.PublicID.String()})
	assert.Contains(t, msg, `"deploy"`)

	assert.Equal(t, before, f.deployCount(t), "nothing was deployed")
	running, err := f.client.Deploy.Get(context.Background(), s.devEURunning.ID)
	require.NoError(t, err)
	assert.Equal(t, deployent.StatusRunning, running.Status, "nothing was cancelled")
}

func TestMCP_CreateDeploy(t *testing.T) {
	f := setupMCP(t, true)
	s := seedShop(t, f)
	session := f.deploySession(t, f.alpha, "Claude")

	t.Run("a full, valid target deploys, recorded as through the connected app", func(t *testing.T) {
		got := callToolOK[toolDeployAction](t, session, "create_deploy", map[string]any{
			"application":   "shop",
			"version":       "2.0.0",
			"deploy_target": map[string]string{"environment": "prod", "region": "eu"},
		})
		assert.Equal(t, "pending", got.Status)
		assert.Equal(t, "2.0.0", got.Version)
		assert.Equal(t, s.v200.PublicID.String(), got.VersionID)
		assert.Equal(t, map[string]string{"environment": "prod", "region": "eu"}, got.DeployTarget)
		assert.Equal(t, "User alpha (user-alpha)", got.StartedBy)
		require.NotNil(t, got.ConnectedApp)
		assert.Equal(t, "Claude", got.ConnectedApp.Name)
		assert.Contains(t, got.Summary, got.ID)

		rest := f.restGetDeploy(t, f.alpha, s.app, got.ID)
		assert.Equal(t, dto.DeployStatusPending, rest.Status)
		require.NotNil(t, rest.CreatedBy)
		assert.Equal(t, f.alpha.user.PublicID, rest.CreatedBy.ID, "deployed as the grant's user")
		require.NotNil(t, rest.ConnectedApp)
		assert.Equal(t, "Claude", rest.ConnectedApp.Name)
		assert.Equal(t, got.ConnectedApp.ID, rest.ConnectedApp.ID.String())
		assert.Equal(t, "user-alpha", rest.Variables["deploy"].(map[string]any)["deployed_by"])

		var listed *dto.DeployListResponseModel
		for _, d := range f.restListDeploys(t, f.alpha, s.app) {
			if d.ID.String() == got.ID {
				listed = &d
			}
		}
		require.NotNil(t, listed, "the deploy is in the history")
		require.NotNil(t, listed.ConnectedApp)
		assert.Equal(t, "Claude", listed.ConnectedApp.Name)

		read := callToolOK[toolDeploy](t, session, "get_deploy", map[string]any{"deploy_id": got.ID})
		assert.Equal(t, "Claude", read.ConnectedApp, "get_deploy says it came through Claude")
	})

	t.Run("a version is found by ID too", func(t *testing.T) {
		got := callToolOK[toolDeployAction](t, session, "create_deploy", map[string]any{
			"application":   s.app.PublicID.String(),
			"version":       s.v110.PublicID.String(),
			"deploy_target": map[string]string{"environment": "prod", "region": "us"},
		})
		assert.Equal(t, "1.1.0", got.Version)
	})

	before := f.deployCount(t)

	t.Run("a partial target lists the candidates and deploys nothing", func(t *testing.T) {
		msg := callToolErr(t, session, "create_deploy", map[string]any{
			"application":   "shop",
			"version":       "2.0.0",
			"deploy_target": map[string]string{"environment": "prod"},
		})
		assert.Contains(t, msg, "region")
		assert.Contains(t, msg, "{environment=prod, region=eu}")
		assert.Contains(t, msg, "{environment=prod, region=us}")
		assert.NotContains(t, msg, "environment=dev")
	})

	t.Run("an invalid combination is refused with the valid values", func(t *testing.T) {
		msg := callToolErr(t, session, "create_deploy", map[string]any{
			"application":   "shop",
			"version":       "2.0.0",
			"deploy_target": map[string]string{"environment": "dev", "region": "us"},
		})
		assert.Contains(t, msg, "not a valid combination")
		assert.Contains(t, msg, "environment: dev, prod")
		assert.Contains(t, msg, "region: eu, us")

		msg = callToolErr(t, session, "create_deploy", map[string]any{
			"application":   "shop",
			"version":       "2.0.0",
			"deploy_target": map[string]string{"environment": "staging", "region": "eu"},
		})
		assert.Contains(t, msg, "not a valid combination", "a value no valid combination has")
	})

	t.Run("an unknown dimension is refused", func(t *testing.T) {
		msg := callToolErr(t, session, "create_deploy", map[string]any{
			"application":   "shop",
			"version":       "2.0.0",
			"deploy_target": map[string]string{"environment": "prod", "region": "eu", "tier": "gold"},
		})
		assert.Contains(t, msg, `"tier"`)
	})

	t.Run("an unknown version is refused, naming the versions", func(t *testing.T) {
		msg := callToolErr(t, session, "create_deploy", map[string]any{
			"application":   "shop",
			"version":       "9.9.9",
			"deploy_target": map[string]string{"environment": "prod", "region": "eu"},
		})
		assert.Contains(t, msg, `"9.9.9" not found`)
		assert.Contains(t, msg, "2.0.0, 1.1.0, 1.0.0")

		msg = callToolErr(t, session, "create_deploy", map[string]any{
			"application":   "shop",
			"version":       f.alpha.version.PublicID.String(),
			"deploy_target": map[string]string{"environment": "prod", "region": "eu"},
		})
		assert.Contains(t, msg, "not found", "another application's version is not this one's")
	})

	t.Run("a deploy in progress to the same target blocks a new one, as in REST", func(t *testing.T) {
		msg := callToolErr(t, session, "create_deploy", map[string]any{
			"application":   "shop",
			"version":       "1.1.0",
			"deploy_target": map[string]string{"environment": "dev", "region": "eu"},
		})
		assert.Contains(t, msg, "already in progress")
		assert.Contains(t, msg, s.devEURunning.PublicID.String())
	})

	t.Run("another organization's application is not found", func(t *testing.T) {
		beta := f.deploySession(t, f.beta, "Claude")
		msg := callToolErr(t, beta, "create_deploy", map[string]any{
			"application":   s.app.PublicID.String(),
			"version":       "2.0.0",
			"deploy_target": map[string]string{"environment": "prod", "region": "eu"},
		})
		assert.Contains(t, msg, "not found")
	})

	assert.Equal(t, before, f.deployCount(t), "no failed call deployed anything")

	t.Run("a REST-created deploy names no connected app", func(t *testing.T) {
		status, body := f.restCreateDeploy(t, f.alpha, s.alphaDefaultApp, f.alpha.version.PublicID, map[string]string{"environment": "dev"})
		require.Equal(t, http.StatusCreated, status, "%v", body)
		created, _ := body["deploy"].(map[string]any)
		require.NotNil(t, created)
		assert.NotContains(t, created, "connected_app")
		assert.NotNil(t, created["created_by"])

		rest := f.restGetDeploy(t, f.alpha, s.alphaDefaultApp, created["id"].(string))
		assert.Nil(t, rest.ConnectedApp)
		require.NotNil(t, rest.CreatedBy)

		got := callToolOK[toolDeploy](t, session, "get_deploy", map[string]any{"deploy_id": rest.ID.String()})
		assert.Equal(t, "User alpha (user-alpha)", got.StartedBy)
		assert.Empty(t, got.ConnectedApp)
	})
}

// The same fixtures as TestDeploymentRequirementsSemverReleaseOnly: prod
// only takes release versions. Every case gets the same answer through MCP
// as through REST.
func TestMCP_CreateDeployAppliesDeploymentRequirements(t *testing.T) {
	f := setupMCP(t, true)
	ctx := context.Background()

	dims, err := f.client.DimensionGroup.Create().
		SetPublicID(uuid.New()).
		SetName("test-dimensions").
		SetOrganizationID(f.alpha.org.ID).
		SetConfig(map[string]interface{}{
			"dimensions": map[string]interface{}{"env": []string{"dev", "staging", "prod"}},
		}).
		Save(ctx)
	require.NoError(t, err)

	requirements := dto.DeploymentRequirements{Rules: []dto.DeploymentRule{{
		Name:         "Production requires stable releases",
		Match:        dto.DeploymentRuleMatch{Dimensions: map[string][]string{"env": {"prod"}}},
		Requirements: []dto.DeploymentRequirement{{Type: dto.DeploymentRequirementSemverReleaseOnly}},
	}}}
	raw, err := json.Marshal(requirements)
	require.NoError(t, err)
	var requirementsMap map[string]interface{}
	require.NoError(t, json.Unmarshal(raw, &requirementsMap))

	newApp := func(name string) (*ent.Application, *ent.Version, *ent.Version) {
		app, err := f.client.Application.Create().
			SetPublicID(uuid.New()).
			SetName(name).
			SetApplicationgroupID(f.alpha.appGroup.ID).
			SetDimensiongroupID(dims.ID).
			SetDeploymentRequirements(requirementsMap).
			SetVersionRequirements(map[string]interface{}{"version_type": map[string]interface{}{"type": "semver"}}).
			SetStepSequenceDefinition(testStepSequence()).
			Save(ctx)
		require.NoError(t, err)
		release, err := f.client.Version.Create().SetPublicID(uuid.New()).SetVersion("1.0.0").SetApplicationID(app.ID).Save(ctx)
		require.NoError(t, err)
		prerelease, err := f.client.Version.Create().SetPublicID(uuid.New()).SetVersion("2.0.0-beta1").SetApplicationID(app.ID).Save(ctx)
		require.NoError(t, err)
		return app, release, prerelease
	}
	// One application per path, so that neither's deploys conflict with the
	// other's.
	viaREST, restRelease, restPrerelease := newApp("via-rest")
	_, _, _ = newApp("via-mcp")

	session := f.deploySession(t, f.alpha, "Claude")

	for _, tc := range []struct {
		name       string
		prerelease bool
		env        string
		allowed    bool
	}{
		{"release version can deploy to prod", false, "prod", true},
		{"pre-release version cannot deploy to prod", true, "prod", false},
		{"pre-release version can deploy to dev", true, "dev", true},
		{"pre-release version can deploy to staging", true, "staging", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			target := map[string]string{"env": tc.env}
			restVersion, mcpVersion := restRelease, "1.0.0"
			if tc.prerelease {
				restVersion, mcpVersion = restPrerelease, "2.0.0-beta1"
			}

			status, body := f.restCreateDeploy(t, f.alpha, viaREST, restVersion.PublicID, target)
			res := callTool(t, session, "create_deploy", map[string]any{
				"application": "via-mcp", "version": mcpVersion, "deploy_target": target,
			})

			if tc.allowed {
				assert.Equal(t, http.StatusCreated, status, "%v", body)
				assert.False(t, res.IsError, toolText(res))
				return
			}
			assert.Equal(t, http.StatusBadRequest, status)
			require.True(t, res.IsError, "the requirement applies through MCP too")
			detail, _ := body["detail"].(string)
			assert.Contains(t, detail, "not a release version")
			assert.Equal(t, detail, toolText(res), "the same refusal as REST")
		})
	}

	t.Run("force through MCP follows the API", func(t *testing.T) {
		forcible, _, _ := newApp("forcible")
		target := map[string]string{"env": "prod"}

		msg := callToolErr(t, session, "create_deploy", map[string]any{
			"application": "forcible", "version": "2.0.0-beta1", "deploy_target": target,
			"force": map[string]any{"reason": "hotfix"},
		})
		assert.Contains(t, msg, "does not allow forced deploys")

		f.client.Application.UpdateOneID(forcible.ID).SetAllowForcedDeploys(true).ExecX(ctx)
		app := callToolOK[struct {
			AllowForcedDeploys bool `json:"allow_forced_deploys"`
		}](t, session, "get_application", map[string]any{"application": "forcible"})
		assert.True(t, app.AllowForcedDeploys)

		got := callToolOK[struct {
			ID     string                 `json:"id"`
			Forced *dto.DeployForcedModel `json:"forced"`
		}](t, session, "create_deploy", map[string]any{
			"application": "forcible", "version": "2.0.0-beta1", "deploy_target": target,
			"force": map[string]any{"reason": "hotfix"},
		})
		require.NotNil(t, got.Forced)
		assert.Equal(t, "hotfix", got.Forced.Reason)
		assert.Equal(t, []string{"Production requires stable releases"}, got.Forced.DeploymentRules)
		assert.Equal(t, "user-alpha", got.Forced.ForcedBy, "the user the grant acts for")
		assert.Equal(t, got.Forced, f.restGetDeploy(t, f.alpha, forcible, got.ID).Forced, "the same record as REST")
	})

	// A version prod refuses is no upgrade there, through MCP as through
	// REST: both read the same available upgrades.
	t.Run("a refused version is no available upgrade", func(t *testing.T) {
		upgrades, release, _ := newApp("upgrades")
		for _, env := range []string{"dev", "prod"} {
			status, body := f.restCreateDeploy(t, f.alpha, upgrades, release.PublicID, map[string]string{"env": env})
			require.Equal(t, http.StatusCreated, status, "%v", body)
			id := uuid.MustParse(body["deploy"].(map[string]any)["id"].(string))
			dep := f.client.Deploy.Query().Where(deployent.PublicID(id)).OnlyX(ctx).Update().SetStatus(deployent.StatusSuccess).SaveX(ctx)
			f.client.ApplicationCurrentVersion.Create().SetApplicationID(upgrades.ID).SetDimensionCombination(dep.Targets).
				SetCurrentVersionID(release.ID).SetCurrentDeployID(dep.ID).SaveX(ctx)
		}

		got := callToolOK[toolApplication](t, session, "get_application", map[string]any{"application": "upgrades"})
		upgradeByEnv := map[string]string{}
		for _, target := range got.DeployTargets {
			if target.AvailableUpgrade != nil {
				upgradeByEnv[target.DeployTarget["env"]] = target.AvailableUpgrade.Version
			}
		}
		assert.Equal(t, map[string]string{"dev": "2.0.0-beta1"}, upgradeByEnv)
	})
}

func TestMCP_CancelDeploy(t *testing.T) {
	f := setupMCP(t, true)
	s := seedShop(t, f)
	session := f.deploySession(t, f.alpha, "Claude")

	t.Run("another organization's deploy is not found", func(t *testing.T) {
		beta := f.deploySession(t, f.beta, "Claude")
		msg := callToolErr(t, beta, "cancel_deploy", map[string]any{"deploy_id": s.devEURunning.PublicID.String()})
		assert.Contains(t, msg, "not found")
		running, err := f.client.Deploy.Get(context.Background(), s.devEURunning.ID)
		require.NoError(t, err)
		assert.Equal(t, deployent.StatusRunning, running.Status)
	})

	t.Run("a running deploy is cancelled", func(t *testing.T) {
		got := callToolOK[toolDeployAction](t, session, "cancel_deploy", map[string]any{"deploy_id": s.devEURunning.PublicID.String()})
		assert.Equal(t, s.devEURunning.PublicID.String(), got.ID)
		assert.Equal(t, "cancelling", got.Status)
		assert.Contains(t, got.Summary, "Cancelling")

		rest := f.restGetDeploy(t, f.alpha, s.app, got.ID)
		assert.Equal(t, dto.DeployStatusCancelling, rest.Status)
	})

	t.Run("a finished deploy cannot be cancelled", func(t *testing.T) {
		msg := callToolErr(t, session, "cancel_deploy", map[string]any{"deploy_id": s.prodEU.PublicID.String()})
		assert.Contains(t, msg, "'success'")
		assert.Contains(t, msg, "only pending or running deploys can be cancelled")
	})

	t.Run("bad input is a tool error", func(t *testing.T) {
		assert.Contains(t, callToolErr(t, session, "cancel_deploy", map[string]any{"deploy_id": "the last one"}), "deploy_id")
		assert.Contains(t, callToolErr(t, session, "cancel_deploy", map[string]any{"deploy_id": uuid.NewString()}), "not found")
		assert.Contains(t, callToolErr(t, session, "cancel_deploy",
			map[string]any{"deploy_id": s.prodEU.PublicID.String(), "mode": "gently"}), "soft or hard")
	})
}
