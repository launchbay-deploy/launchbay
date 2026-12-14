package e2e

import (
	"context"
	"net/http"
	"testing"

	"launchbay/ent/application"
	"launchbay/internal/dto"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// noDowngradeIn is deployment requirements with one rule, named after env,
// refusing downgrades there, with an optional compatibility key.
func noDowngradeIn(env, compatibilityKey string) map[string]any {
	req := map[string]any{"type": "no_downgrade"}
	if compatibilityKey != "" {
		req["config"] = map[string]any{"compatibility_key": compatibilityKey}
	}
	return map[string]any{"rules": []any{map[string]any{
		"name":         "No downgrades in " + env,
		"match":        map[string]any{"dimensions": map[string]any{"env": []string{env}}},
		"requirements": []any{req},
	}}}
}

// creationOrdered makes the application order its versions by creation time
// rather than by semver, the default. The API does not offer it.
func (f *requirementsFixture) creationOrdered(t *testing.T, appID uuid.UUID) {
	t.Helper()
	f.client.Application.Update().Where(application.PublicID(appID)).SetSemverVersioning(false).ExecX(context.Background())
}

func TestNoDowngradeRefusesADeployOfAnOlderVersionBySemver(t *testing.T) {
	f := setupRequirementsFixture(t)
	app := f.mustCreateApp(t, semverType(""), noDowngradeIn("prod", ""))
	// Created after 1.0.11, but older by semver.
	v1011 := f.addVersion(t, app.ID, "1.0.11")
	v1010 := f.addVersion(t, app.ID, "1.0.10")
	f.live(t, app.ID, v1011, "prod")

	w := f.deploy(t, app.ID, v1010, "prod")

	require.Equal(t, http.StatusBadRequest, w.Code, w.Body.String())
	assert.Equal(t, "Deployment rule 'No downgrades in prod' refuses 1.0.10: a downgrade from 1.0.11, the current version", readProblem(t, w).Detail)
}

func TestNoDowngradeStripsTheConfiguredPrefixBeforeOrdering(t *testing.T) {
	f := setupRequirementsFixture(t)
	app := f.mustCreateApp(t, semverType("app-"), noDowngradeIn("prod", ""))
	// As strings "app-1.9.0" sorts above "app-1.10.0"; by semver it is older.
	v1100 := f.addVersion(t, app.ID, "app-1.10.0")
	v190 := f.addVersion(t, app.ID, "app-1.9.0")
	f.live(t, app.ID, v1100, "prod")

	w := f.deploy(t, app.ID, v190, "prod")

	require.Equal(t, http.StatusBadRequest, w.Code, w.Body.String())
	assert.Equal(t, "Deployment rule 'No downgrades in prod' refuses app-1.9.0: a downgrade from app-1.10.0, the current version", readProblem(t, w).Detail)
}

func TestNoDowngradeFollowsCreationOrderOnAnApplicationThatIsNotSemver(t *testing.T) {
	f := setupRequirementsFixture(t)
	app := f.mustCreateApp(t, nil, noDowngradeIn("prod", ""))
	f.creationOrdered(t, app.ID)
	// Created first, so older, whatever the strings say.
	older := f.addVersion(t, app.ID, "zebra")
	newer := f.addVersion(t, app.ID, "apple")
	f.live(t, app.ID, newer, "prod")

	w := f.deploy(t, app.ID, older, "prod")

	require.Equal(t, http.StatusBadRequest, w.Code, w.Body.String())
	assert.Equal(t, "Deployment rule 'No downgrades in prod' refuses zebra: a downgrade from apple, the current version", readProblem(t, w).Detail)
}

func TestNoDowngradeAllowsARedeployAnUpgradeAndADeployToATargetWithNothingLive(t *testing.T) {
	f := setupRequirementsFixture(t)
	app := f.mustCreateApp(t, semverType(""), map[string]any{"rules": []any{
		noDowngradeIn("prod", "")["rules"].([]any)[0],
		map[string]any{
			"name":         "No downgrades in staging",
			"match":        map[string]any{"dimensions": map[string]any{"env": []string{"staging"}}},
			"requirements": []any{map[string]any{"type": "no_downgrade"}},
		},
	}})
	v1010 := f.addVersion(t, app.ID, "1.0.10")
	v1011 := f.addVersion(t, app.ID, "1.0.11")
	f.live(t, app.ID, v1010, "prod")

	assert.True(t, f.preflight(t, app.ID, v1010, "prod").Valid, "a redeploy")
	assert.True(t, f.preflight(t, app.ID, v1011, "prod").Valid, "an upgrade")
	assert.True(t, f.preflight(t, app.ID, v1010, "staging").Valid, "nothing live")
}

func TestNoDowngradeWithACompatibilityKey(t *testing.T) {
	f := setupRequirementsFixture(t)
	// The key need not be a required version metadata key to be saved.
	app := f.mustCreateApp(t, semverType(""), noDowngradeIn("prod", "migrationHash"))
	v1010 := f.addVersionWithMetadata(t, app.ID, "1.0.10", map[string]any{"migrationHash": "xyz"})
	pre := f.addVersionWithMetadata(t, app.ID, "1.0.11-pre1", map[string]any{"migrationHash": "xxx"})
	v1011 := f.addVersionWithMetadata(t, app.ID, "1.0.11", map[string]any{"migrationHash": "xxx"})
	unhashed := f.addVersion(t, app.ID, "1.0.8")
	f.live(t, app.ID, v1011, "prod")

	assert.True(t, f.preflight(t, app.ID, pre, "prod").Valid, "the same value")

	refused := f.preflight(t, app.ID, v1010, "prod")
	assert.False(t, refused.Valid)
	require.Len(t, refused.Refusals, 1)
	assert.Equal(t, `a downgrade from 1.0.11, the current version, whose migrationHash differs: "xxx" on 1.0.11, "xyz" on 1.0.10`, refused.Refusals[0].Reason)

	missing := f.preflight(t, app.ID, unhashed, "prod")
	require.Len(t, missing.Refusals, 1)
	assert.Equal(t, "a downgrade from 1.0.11, the current version, and 1.0.8 has no migrationHash to compare", missing.Refusals[0].Reason)

	t.Run("only the two versions are compared", func(t *testing.T) {
		app2 := f.mustCreateApp(t, semverType(""), noDowngradeIn("prod", "migrationHash"))
		a := f.addVersionWithMetadata(t, app2.ID, "1.0.9", map[string]any{"migrationHash": "xyz"})
		f.addVersionWithMetadata(t, app2.ID, "1.0.11", map[string]any{"migrationHash": "xxx"})
		reverted := f.addVersionWithMetadata(t, app2.ID, "1.0.12", map[string]any{"migrationHash": "xyz"})
		f.live(t, app2.ID, reverted, "prod")

		assert.True(t, f.preflight(t, app2.ID, a, "prod").Valid)
	})
}

func TestADowngradeCanBeForced(t *testing.T) {
	f := setupRequirementsFixture(t)
	app := f.mustCreateApp(t, semverType(""), noDowngradeIn("prod", ""))
	f.allowForcedDeploys(t, app.ID)
	v1010 := f.addVersion(t, app.ID, "1.0.10")
	v1011 := f.addVersion(t, app.ID, "1.0.11")
	f.live(t, app.ID, v1011, "prod")

	dep := createdDeploy(t, f.forceDeploy(t, app.ID, v1010, "prod", "1.0.11 is broken"))

	require.NotNil(t, dep.Forced)
	assert.Equal(t, []string{"No downgrades in prod"}, dep.Forced.DeploymentRules)
}

func TestDeploymentRequirementsCheckJudgesEachTargetAgainstItsOwnCurrentVersion(t *testing.T) {
	f := setupRequirementsFixture(t)
	app := f.mustCreateApp(t, semverType(""), map[string]any{"rules": []any{map[string]any{
		"name":         "No downgrades",
		"match":        map[string]any{"dimensions": map[string]any{"env": []string{"prod", "staging", "dev"}}},
		"requirements": []any{map[string]any{"type": "no_downgrade"}},
	}}})
	v1 := f.addVersion(t, app.ID, "1.0.0")
	v2 := f.addVersion(t, app.ID, "2.0.0")
	v3 := f.addVersion(t, app.ID, "3.0.0")
	f.live(t, app.ID, v3, "prod")
	f.live(t, app.ID, v1, "staging")

	var got dto.DeploymentRequirementsCheckResponseModel
	f.decode(t, f.do(t, http.MethodPost, f.appsPath()+"/"+app.ID.String()+"/versions/"+v2.String()+"/deployment-requirements-check",
		map[string]any{"targets": []map[string]string{{"env": "prod"}, {"env": "staging"}, {"env": "dev"}}}), http.StatusOK, &got)

	require.Len(t, got.Targets, 3)
	require.Len(t, got.Targets[0].Refusals, 1, "a downgrade on prod")
	assert.Equal(t, "Deployment rule 'No downgrades' refuses 2.0.0: a downgrade from 3.0.0, the current version", got.Targets[0].Refusals[0].Message)
	assert.Equal(t, "no_downgrade", got.Targets[0].Refusals[0].Requirement)
	assert.Empty(t, got.Targets[1].Refusals, "an upgrade on staging")
	assert.Empty(t, got.Targets[2].Refusals, "nothing live on dev")
}

func TestNoDowngradeLeavesAvailableUpgradesAlone(t *testing.T) {
	f := setupRequirementsFixture(t)
	app := f.mustCreateApp(t, semverType(""), noDowngradeIn("prod", "migrationHash"))
	v1 := f.addVersion(t, app.ID, "1.0.0")
	f.addVersion(t, app.ID, "1.1.0")
	f.live(t, app.ID, v1, "prod")

	assert.Equal(t, map[string][]string{"1.1.0": {"prod"}}, upgradeTargets(f.detail(t, app.ID)))
}
