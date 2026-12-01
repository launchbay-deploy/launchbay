package e2e

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"launchbay/ent/application"
	"launchbay/ent/deploy"
	"launchbay/ent/version"
	"launchbay/internal/dto"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// live makes version the one running on env: deployed through the API, then
// marked successful as the worker would.
func (f *requirementsFixture) live(t *testing.T, appID, versionID uuid.UUID, env string) {
	t.Helper()
	ctx := context.Background()
	var created struct {
		Deploy dto.DeployDetailResponseModel `json:"deploy"`
	}
	f.decode(t, f.deploy(t, appID, versionID, env), http.StatusCreated, &created)
	dep := f.client.Deploy.Query().Where(deploy.PublicID(created.Deploy.ID)).OnlyX(ctx)
	dep = dep.Update().SetStatus(deploy.StatusSuccess).SaveX(ctx)
	app := f.client.Application.Query().Where(application.PublicID(appID)).OnlyX(ctx)
	f.client.ApplicationCurrentVersion.Create().
		SetApplicationID(app.ID).SetDimensionCombination(dep.Targets).
		SetCurrentVersionID(f.client.Version.Query().Where(version.PublicID(versionID)).OnlyX(ctx).ID).SetCurrentDeployID(dep.ID).
		SaveX(ctx)
}

func (f *requirementsFixture) detail(t *testing.T, appID uuid.UUID) dto.ApplicationDetailResponseModel {
	t.Helper()
	var app dto.ApplicationDetailResponseModel
	f.decode(t, f.do(t, http.MethodGet, f.appsPath()+"/"+appID.String(), nil), http.StatusOK, &app)
	return app
}

// upgradeTargets is, per upgrade version, the envs it is an upgrade for.
func upgradeTargets(app dto.ApplicationDetailResponseModel) map[string][]string {
	out := map[string][]string{}
	for _, upgrade := range app.AvailableUpgrades {
		for _, combination := range upgrade.DimensionCombinations {
			out[upgrade.Version] = append(out[upgrade.Version], combination["env"])
		}
	}
	return out
}

func TestRefusedVersionsAreNotAvailableUpgrades(t *testing.T) {
	cases := []struct {
		name         string
		versionReqs  any
		requirements map[string]any
		live         string
		candidates   []string
		want         map[string][]string
	}{
		{
			name:         "release-only",
			versionReqs:  semverType(""),
			requirements: releaseOnlyIn("prod", "Prod releases only"),
			live:         "1.0.0",
			candidates:   []string{"1.1.0", "2.0.0-rc1"},
			want:         map[string][]string{"1.1.0": {"dev", "prod"}, "2.0.0-rc1": {"dev"}},
		},
		{
			name:         "version pattern",
			requirements: versionPatternIn("prod", `\d+\.\d+\.\d+`),
			live:         "1.0.0",
			candidates:   []string{"1.1.0", "1.1.0-nightly"},
			want:         map[string][]string{"1.1.0": {"dev", "prod"}, "1.1.0-nightly": {"dev"}},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := setupRequirementsFixture(t)
			app := f.mustCreateApp(t, c.versionReqs, c.requirements)
			current := f.addVersion(t, app.ID, c.live)
			f.live(t, app.ID, current, "dev")
			f.live(t, app.ID, current, "prod")
			for _, candidate := range c.candidates {
				f.addVersion(t, app.ID, candidate)
			}

			got := upgradeTargets(f.detail(t, app.ID))
			for version := range got {
				assert.ElementsMatch(t, c.want[version], got[version], version)
			}
			assert.Len(t, got, len(c.want))
		})
	}

	t.Run("a requirement that cannot be evaluated leaves the target no upgrades", func(t *testing.T) {
		f := setupRequirementsFixture(t)
		app := f.mustCreateApp(t, semverType(""), nil)
		current := f.addVersion(t, app.ID, "1.0.0")
		f.live(t, app.ID, current, "dev")
		f.live(t, app.ID, current, "prod")
		f.addVersion(t, app.ID, "1.1.0")
		// Written straight to the database, keeping what is live.
		f.client.Application.Update().Where(application.PublicID(app.ID)).SetDeploymentRequirements(map[string]any{"rules": []any{map[string]any{
			"name":         "Future",
			"match":        map[string]any{"dimensions": map[string]any{"env": []any{"prod"}}},
			"requirements": []any{map[string]any{"type": "require_approval"}},
		}}}).ExecX(context.Background())

		assert.Equal(t, map[string][]string{"1.1.0": {"dev"}}, upgradeTargets(f.detail(t, app.ID)))
	})
}

func TestDeploymentRequirementsCheck(t *testing.T) {
	f := setupRequirementsFixture(t)
	app := f.mustCreateApp(t, semverType(""), releaseOnlyIn("prod", "Prod releases only"))
	rc := f.addVersion(t, app.ID, "2.0.0-rc1")

	w := f.do(t, http.MethodPost, f.appsPath()+"/"+app.ID.String()+"/versions/"+rc.String()+"/deployment-requirements-check",
		map[string]any{"targets": []map[string]string{{"env": "prod"}, {"env": "dev"}}})
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var got dto.DeploymentRequirementsCheckResponseModel
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &got))

	require.Len(t, got.Targets, 2)
	assert.Equal(t, map[string]string{"env": "prod"}, got.Targets[0].Targets)
	assert.Equal(t, []dto.DeploymentRefusal{{
		DeploymentRule:         "Prod releases only",
		DeploymentRulePosition: 1,
		Requirement:            "semver_release_only",
		Reason:                 "not a release version",
		Message:                "Deployment rule 'Prod releases only' refuses 2.0.0-rc1: not a release version",
	}}, got.Targets[0].Refusals)
	assert.Equal(t, map[string]string{"env": "dev"}, got.Targets[1].Targets)
	assert.Empty(t, got.Targets[1].Refusals)
}

func TestDeploymentRequirementsCheckWithPatternsAndUnevaluableRequirements(t *testing.T) {
	f := setupRequirementsFixture(t)
	check := func(appID, versionID uuid.UUID) dto.DeploymentRequirementsCheckResponseModel {
		var got dto.DeploymentRequirementsCheckResponseModel
		f.decode(t, f.do(t, http.MethodPost, f.appsPath()+"/"+appID.String()+"/versions/"+versionID.String()+"/deployment-requirements-check",
			map[string]any{"targets": []map[string]string{{"env": "prod"}, {"env": "dev"}}}), http.StatusOK, &got)
		return got
	}

	t.Run("version pattern", func(t *testing.T) {
		app := f.mustCreateApp(t, nil, versionPatternIn("prod", `\d+\.\d+\.\d+`))

		got := check(app.ID, f.addVersion(t, app.ID, "1.0.0-nightly"))
		require.Len(t, got.Targets[0].Refusals, 1)
		assert.Equal(t, `does not match version pattern '\d+\.\d+\.\d+'`, got.Targets[0].Refusals[0].Reason)
		assert.Empty(t, got.Targets[1].Refusals)

		got = check(app.ID, f.addVersion(t, app.ID, "1.0.0"))
		assert.Empty(t, got.Targets[0].Refusals)
	})

	t.Run("a requirement that cannot be evaluated refuses with that reason", func(t *testing.T) {
		app := f.mustCreateApp(t, semverType(""), nil)
		f.setStoredDeploymentRequirements(t, app.ID, map[string]any{"rules": []any{map[string]any{
			"name":         "Future",
			"match":        map[string]any{"dimensions": map[string]any{"env": []any{"prod"}}},
			"requirements": []any{map[string]any{"type": "require_approval"}},
		}}})

		got := check(app.ID, f.addVersion(t, app.ID, "1.0.0"))
		require.Len(t, got.Targets[0].Refusals, 1)
		assert.Equal(t, "Future", got.Targets[0].Refusals[0].DeploymentRule)
		assert.Equal(t, "unknown requirement type 'require_approval'", got.Targets[0].Refusals[0].Reason)
	})
}
