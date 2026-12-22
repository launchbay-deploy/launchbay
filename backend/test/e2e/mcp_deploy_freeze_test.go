package e2e

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type toolDeployFreeze struct {
	DeployFreeze struct {
		ID         string              `json:"id"`
		Dimensions map[string][]string `json:"dimensions"`
		Reason     string              `json:"reason"`
		CreatedBy  string              `json:"created_by"`
	} `json:"deploy_freeze"`
}

func TestMCP_DeployFreeze(t *testing.T) {
	f := setupMCP(t, true)
	seedShop(t, f)
	session := f.configureSession(t, f.alpha)
	deployer := f.deploySession(t, f.alpha, "Claude")

	t.Run("refuses what REST refuses", func(t *testing.T) {
		msg := callToolErr(t, session, "create_deploy_freeze", map[string]any{
			"application": "shop", "dimensions": map[string][]string{"region": {"mars"}}, "reason": "Christmas",
		})
		assert.Contains(t, msg, "mars")
		callToolErr(t, session, "create_deploy_freeze", map[string]any{"application": "shop", "reason": ""})
		assert.Zero(t, f.client.DeployFreeze.Query().CountX(context.Background()))
	})

	frozen := callToolOK[toolDeployFreeze](t, session, "create_deploy_freeze", map[string]any{
		"application": "shop", "dimensions": map[string][]string{"environment": {"prod"}, "region": {"us"}}, "reason": "Christmas",
	})
	assert.Equal(t, f.alpha.user.Username, frozen.DeployFreeze.CreatedBy)

	t.Run("get_application lists it, and says which deploy targets it covers", func(t *testing.T) {
		app := callToolOK[struct {
			DeployFreezes []struct {
				ID     string `json:"id"`
				Reason string `json:"reason"`
			} `json:"deploy_freezes"`
			DeployTargets []struct {
				DeployTarget map[string]string `json:"deploy_target"`
				FrozenBy     []string          `json:"frozen_by"`
			} `json:"deploy_targets"`
		}](t, session, "get_application", map[string]any{"application": "shop"})
		require.Len(t, app.DeployFreezes, 1)
		assert.Equal(t, "Christmas", app.DeployFreezes[0].Reason)
		covered := map[string][]string{}
		for _, target := range app.DeployTargets {
			if len(target.FrozenBy) > 0 {
				covered[target.DeployTarget["environment"]+"/"+target.DeployTarget["region"]] = target.FrozenBy
			}
		}
		assert.Equal(t, map[string][]string{"prod/us": {frozen.DeployFreeze.ID}}, covered)
	})

	deploy := map[string]any{"application": "shop", "version": "2.0.0", "deploy_target": map[string]string{"environment": "prod", "region": "us"}}
	t.Run("create_deploy is refused until it is lifted", func(t *testing.T) {
		assert.Contains(t, callToolErr(t, deployer, "create_deploy", deploy), "Christmas")
		callToolOK[toolDeployFreeze](t, session, "lift_deploy_freeze", map[string]any{"application": "shop", "deploy_freeze_id": frozen.DeployFreeze.ID})
		callToolOK[toolDeployAction](t, deployer, "create_deploy", deploy)
	})

	t.Run("both tools need the configure scope", func(t *testing.T) {
		assert.Contains(t, callToolErr(t, deployer, "create_deploy_freeze", map[string]any{"application": "shop", "reason": "x"}), `"configure"`)
		assert.Contains(t, callToolErr(t, deployer, "lift_deploy_freeze", map[string]any{"application": "shop", "deploy_freeze_id": frozen.DeployFreeze.ID}), `"configure"`)
	})
}
