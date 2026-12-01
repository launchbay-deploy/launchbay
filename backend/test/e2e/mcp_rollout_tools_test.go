package e2e

import (
	"context"
	"fmt"
	"net/http"
	"testing"
	"time"

	"launchbay/ent"
	deployent "launchbay/ent/deploy"
	entrollout "launchbay/ent/rollout"
	"launchbay/internal/dto"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The rollout tools, called the way Claude calls them, checked against what
// the REST API says about the same rollouts.

func (f *mcpFixture) rolloutsPath(tn *tenant, app *ent.Application) string {
	return fmt.Sprintf("/api/v1/organizations/%s/application-groups/%s/applications/%s/rollouts",
		tn.org.PublicID, tn.appGroup.PublicID, app.PublicID)
}

func (f *mcpFixture) restGetRollout(t *testing.T, tn *tenant, app *ent.Application, id string) dto.RolloutDetailResponseModel {
	t.Helper()
	resp := f.do(t, http.MethodGet, f.rolloutsPath(tn, app)+"/"+id, bearer(f.userToken(t, tn)), nil)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	return decodeJSON[dto.RolloutDetailResponseModel](t, resp)
}

func (f *mcpFixture) rolloutCount(t *testing.T) int {
	t.Helper()
	n, err := f.client.Rollout.Query().Count(context.Background())
	require.NoError(t, err)
	return n
}

type toolRollout struct {
	ID          string `json:"id"`
	StoppedBy   string `json:"stopped_by"`
	Status      string `json:"status"`
	Mode        string `json:"mode"`
	OnFailure   string `json:"on_failure"`
	Version     string `json:"version"`
	StartedBy   string `json:"started_by"`
	Summary     string `json:"summary"`
	Application struct {
		Name string `json:"name"`
	} `json:"application"`
	ConnectedApp *struct {
		Name string `json:"name"`
	} `json:"connected_app"`
	DeployTargets []struct {
		DeployTarget  map[string]string `json:"deploy_target"`
		State         string            `json:"state"`
		DeployID      string            `json:"deploy_id"`
		DeployStatus  string            `json:"deploy_status"`
		RefusedReason string            `json:"refused_reason"`
	} `json:"deploy_targets"`
}

var prodEverywhere = []map[string]string{
	{"environment": "prod", "region": "us"},
	{"environment": "prod", "region": "eu"},
}

func TestMCP_RolloutToolsAreListed(t *testing.T) {
	f := setupMCP(t, true)
	session := f.readSession(t, f.alpha)

	tools, err := session.ListTools(context.Background(), nil)
	require.NoError(t, err)
	byName := map[string]*mcp.Tool{}
	for _, tool := range tools.Tools {
		byName[tool.Name] = tool
	}

	create := byName["create_rollout"]
	require.NotNil(t, create, "create_rollout is listed")
	require.NotNil(t, create.Annotations.DestructiveHint)
	assert.True(t, *create.Annotations.DestructiveHint, "create_rollout is destructive")

	for _, name := range []string{"get_rollout", "list_rollouts"} {
		tool := byName[name]
		require.NotNil(t, tool, "%s is listed", name)
		assert.True(t, tool.Annotations.ReadOnlyHint, "%s is read-only", name)
	}
}

func TestMCP_CreateRolloutNeedsDeployScope(t *testing.T) {
	f := setupMCP(t, true)
	seedShop(t, f)
	session := f.readSession(t, f.alpha)
	before := f.deployCount(t)

	msg := callToolErr(t, session, "create_rollout", map[string]any{
		"application": "shop", "version": "2.0.0", "deploy_targets": prodEverywhere, "mode": "all_at_once",
	})
	assert.Contains(t, msg, `"deploy"`)
	assert.Equal(t, before, f.deployCount(t), "nothing was deployed")
	assert.Zero(t, f.rolloutCount(t))
}

func TestMCP_CreateRollout(t *testing.T) {
	f := setupMCP(t, true)
	s := seedShop(t, f)
	session := f.deploySession(t, f.alpha, "Claude")

	t.Run("refuses what REST refuses, and deploys nothing", func(t *testing.T) {
		before := f.deployCount(t)
		// dev/eu has a deploy running.
		msg := callToolErr(t, session, "create_rollout", map[string]any{
			"application": "shop", "version": "2.0.0", "mode": "all_at_once",
			"deploy_targets": []map[string]string{{"environment": "prod", "region": "eu"}, {"environment": "dev", "region": "eu"}},
		})
		assert.Contains(t, msg, "environment=dev, region=eu")
		assert.Contains(t, msg, "already in progress")

		msg = callToolErr(t, session, "create_rollout", map[string]any{
			"application": "shop", "version": "2.0.0", "mode": "all_at_once",
			"deploy_targets": []map[string]string{{"environment": "prod", "region": "eu"}},
		})
		assert.Contains(t, msg, "at least two")

		msg = callToolErr(t, session, "create_rollout", map[string]any{
			"application": "shop", "version": "9.9.9", "mode": "all_at_once", "deploy_targets": prodEverywhere,
		})
		assert.Contains(t, msg, "9.9.9")

		assert.Equal(t, before, f.deployCount(t))
		assert.Zero(t, f.rolloutCount(t))
	})

	t.Run("rolls the version out in the order given, as the user, through the connected app", func(t *testing.T) {
		got := callToolOK[toolRollout](t, session, "create_rollout", map[string]any{
			"application": "shop", "version": "2.0.0", "deploy_targets": prodEverywhere, "mode": "all_at_once",
		})
		assert.Equal(t, "running", got.Status)
		assert.Equal(t, "all_at_once", got.Mode)
		assert.Equal(t, "continue", got.OnFailure)
		assert.Equal(t, "2.0.0", got.Version)
		assert.Equal(t, "shop", got.Application.Name)
		assert.Equal(t, "User alpha (user-alpha)", got.StartedBy)
		require.NotNil(t, got.ConnectedApp)
		assert.Equal(t, "Claude", got.ConnectedApp.Name)
		assert.Contains(t, got.Summary, got.ID)
		require.Len(t, got.DeployTargets, 2)
		assert.Equal(t, prodEverywhere[0], got.DeployTargets[0].DeployTarget)
		assert.Equal(t, "started", got.DeployTargets[0].State)
		assert.Equal(t, "pending", got.DeployTargets[0].DeployStatus)

		rest := f.restGetRollout(t, f.alpha, s.app, got.ID)
		assert.Equal(t, s.v200.PublicID, rest.VersionID)
		require.NotNil(t, rest.CreatedBy)
		assert.Equal(t, f.alpha.user.PublicID, rest.CreatedBy.ID, "created as the grant's user")
		require.NotNil(t, rest.ConnectedApp)
		assert.Equal(t, "Claude", rest.ConnectedApp.Name)

		for i, target := range rest.Targets {
			require.NotNil(t, target.Deploy)
			assert.Equal(t, got.DeployTargets[i].DeployID, target.Deploy.ID.String())
			dep := f.restGetDeploy(t, f.alpha, s.app, target.Deploy.ID.String())
			require.NotNil(t, dep.CreatedBy)
			assert.Equal(t, f.alpha.user.PublicID, dep.CreatedBy.ID, "each deploy is the user's")
			require.NotNil(t, dep.ConnectedApp, "and came through the connected app")
			assert.Equal(t, "Claude", dep.ConnectedApp.Name)
			require.NotNil(t, dep.Rollout)
			assert.Equal(t, got.ID, dep.Rollout.ID.String())
		}

		t.Run("and get_deploy and list_deploys name the rollout of each deploy", func(t *testing.T) {
			read := f.readSession(t, f.alpha)
			type toolDeploy struct {
				ID      string `json:"id"`
				Rollout string `json:"rollout"`
			}
			one := callToolOK[toolDeploy](t, read, "get_deploy", map[string]any{"deploy_id": got.DeployTargets[0].DeployID})
			assert.Equal(t, got.ID, one.Rollout)

			list := callToolOK[struct {
				Deploys []toolDeploy `json:"deploys"`
			}](t, read, "list_deploys", map[string]any{"application": "shop"})
			named := map[string]string{}
			for _, d := range list.Deploys {
				named[d.ID] = d.Rollout
			}
			for _, target := range got.DeployTargets {
				assert.Equal(t, got.ID, named[target.DeployID])
			}
		})

		t.Run("and get_rollout and list_rollouts show it", func(t *testing.T) {
			read := f.readSession(t, f.alpha)
			one := callToolOK[toolRollout](t, read, "get_rollout", map[string]any{"application": "shop", "rollout_id": got.ID})
			assert.Equal(t, got.ID, one.ID)
			assert.Equal(t, got.DeployTargets, one.DeployTargets)

			list := callToolOK[struct {
				Rollouts []toolRollout `json:"rollouts"`
			}](t, read, "list_rollouts", map[string]any{"application": "shop"})
			require.Len(t, list.Rollouts, 1)
			assert.Equal(t, got.ID, list.Rollouts[0].ID)
		})

		t.Run("but not to another organization", func(t *testing.T) {
			other := f.readSession(t, f.beta)
			msg := callToolErr(t, other, "get_rollout", map[string]any{"application": s.app.PublicID.String(), "rollout_id": got.ID})
			assert.NotContains(t, msg, "2.0.0")
		})
	})
}

func TestMCP_StopRollout(t *testing.T) {
	f := setupMCP(t, true)
	s := seedShop(t, f)
	session := f.deploySession(t, f.alpha, "Claude")

	oneAtATime := func(t *testing.T) toolRollout {
		t.Helper()
		// Each test's rollout needs prod free of the last one: its deploys
		// finished, and the rollout ended with nothing left locked, as the
		// worker would have left it.
		ctx := context.Background()
		f.client.Deploy.Update().Where(deployent.StatusEQ(deployent.StatusPending)).
			SetStatus(deployent.StatusSuccess).SetFinished(time.Now()).ExecX(ctx)
		f.client.RolloutTarget.Update().ClearLockKey().ExecX(ctx)
		f.client.Rollout.Update().SetStatus(entrollout.StatusStopped).SetFinished(time.Now()).ExecX(ctx)
		return callToolOK[toolRollout](t, session, "create_rollout", map[string]any{
			"application": "shop", "version": "2.0.0", "deploy_targets": prodEverywhere, "mode": "one_at_a_time",
		})
	}

	t.Run("is listed as destructive", func(t *testing.T) {
		tools, err := session.ListTools(context.Background(), nil)
		require.NoError(t, err)
		for _, tool := range tools.Tools {
			if tool.Name == "stop_rollout" {
				require.NotNil(t, tool.Annotations.DestructiveHint)
				assert.True(t, *tool.Annotations.DestructiveHint)
				return
			}
		}
		t.Fatal("stop_rollout is not listed")
	})

	t.Run("needs the deploy scope", func(t *testing.T) {
		rollout := oneAtATime(t)
		msg := callToolErr(t, f.readSession(t, f.alpha), "stop_rollout", map[string]any{"application": "shop", "rollout_id": rollout.ID})
		assert.Contains(t, msg, `"deploy"`)
		assert.Equal(t, "running", f.restGetRollout(t, f.alpha, s.app, rollout.ID).Status)
		callToolOK[toolRollout](t, session, "stop_rollout", map[string]any{"application": "shop", "rollout_id": rollout.ID})
	})

	t.Run("stops a one-at-a-time rollout, as the user, leaving its deploy alone", func(t *testing.T) {
		rollout := oneAtATime(t)
		assert.Equal(t, "one_at_a_time", rollout.Mode)
		assert.Equal(t, "stop", rollout.OnFailure)
		assert.Equal(t, "started", rollout.DeployTargets[0].State)
		assert.Equal(t, "waiting", rollout.DeployTargets[1].State)

		got := callToolOK[toolRollout](t, session, "stop_rollout", map[string]any{"application": "shop", "rollout_id": rollout.ID})
		assert.Equal(t, "stopping", got.Status)
		assert.Equal(t, "user-alpha", got.StoppedBy)
		assert.Contains(t, got.Summary, "cancel_deploy", "the summary says the deploy under way is still going")

		rest := f.restGetRollout(t, f.alpha, s.app, rollout.ID)
		assert.Equal(t, "stopping", rest.Status)
		assert.Equal(t, "user-alpha", rest.StoppedBy)
		assert.Equal(t, dto.DeployStatusPending, f.restGetDeploy(t, f.alpha, s.app, rollout.DeployTargets[0].DeployID).Status)

		t.Run("and refuses what REST refuses", func(t *testing.T) {
			msg := callToolErr(t, session, "stop_rollout", map[string]any{"application": "shop", "rollout_id": rollout.ID})
			assert.Contains(t, msg, "already stopping")
		})
	})
}

func TestMCP_LockedTargets(t *testing.T) {
	f := setupMCP(t, true)
	seedShop(t, f)
	session := f.deploySession(t, f.alpha, "Claude")
	rollout := callToolOK[toolRollout](t, session, "create_rollout", map[string]any{
		"application": "shop", "version": "2.0.0", "deploy_targets": prodEverywhere, "mode": "one_at_a_time",
	})

	t.Run("get_application says which deploy targets a rollout has locked", func(t *testing.T) {
		app := callToolOK[struct {
			DeployTargets []struct {
				DeployTarget    map[string]string `json:"deploy_target"`
				LockedByRollout string            `json:"locked_by_rollout"`
			} `json:"deploy_targets"`
		}](t, session, "get_application", map[string]any{"application": "shop"})

		locked := map[string]string{}
		for _, target := range app.DeployTargets {
			if target.LockedByRollout != "" {
				locked[target.DeployTarget["environment"]+"/"+target.DeployTarget["region"]] = target.LockedByRollout
			}
		}
		assert.Equal(t, map[string]string{"prod/us": rollout.ID, "prod/eu": rollout.ID}, locked,
			"where its deploy is under way as much as where it has yet to deploy")
	})

	t.Run("create_deploy to one is refused as REST refuses it", func(t *testing.T) {
		before := f.deployCount(t)
		msg := callToolErr(t, session, "create_deploy", map[string]any{
			"application": "shop", "version": "2.0.0", "deploy_target": map[string]string{"environment": "prod", "region": "eu"},
		})
		assert.Contains(t, msg, "locked by rollout "+rollout.ID)
		assert.Equal(t, before, f.deployCount(t))
	})

	t.Run("and stop_rollout releases it", func(t *testing.T) {
		callToolOK[toolRollout](t, session, "stop_rollout", map[string]any{"application": "shop", "rollout_id": rollout.ID})
		callToolOK[toolDeployAction](t, session, "create_deploy", map[string]any{
			"application": "shop", "version": "2.0.0", "deploy_target": map[string]string{"environment": "prod", "region": "eu"},
		})
	})
}
