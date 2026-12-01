package e2e

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"launchbay/internal/dto"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func (f *requirementsFixture) forceDeploy(t *testing.T, appID, versionID uuid.UUID, env, reason string) *httptest.ResponseRecorder {
	t.Helper()
	return f.do(t, http.MethodPost, f.appsPath()+"/"+appID.String()+"/deploys", map[string]any{
		"version_id": versionID,
		"targets":    map[string]string{"env": env},
		"force":      map[string]any{"reason": reason},
	})
}

func (f *requirementsFixture) allowForcedDeploys(t *testing.T, appID uuid.UUID) {
	t.Helper()
	w := f.updateApp(t, appID, map[string]any{"allow_forced_deploys": true})
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
}

func createdDeploy(t *testing.T, w *httptest.ResponseRecorder) dto.DeployDetailResponseModel {
	t.Helper()
	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	var created struct {
		Deploy dto.DeployDetailResponseModel `json:"deploy"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &created))
	return created.Deploy
}

func TestForcedDeploysAreOffByDefaultAndSettableWithTheRequirements(t *testing.T) {
	f := setupRequirementsFixture(t)
	app := f.mustCreateApp(t, semverType(""), releaseOnlyIn("prod", "Prod releases only"))
	assert.False(t, app.AllowForcedDeploys)

	var updated dto.ApplicationDetailResponseModel
	f.decode(t, f.updateApp(t, app.ID, map[string]any{
		"allow_forced_deploys":    true,
		"deployment_requirements": releaseOnlyIn("prod", "Prod releases only"),
	}), http.StatusOK, &updated)
	assert.True(t, updated.AllowForcedDeploys)

	// Leaving it out of an update keeps it.
	f.decode(t, f.updateApp(t, app.ID, map[string]any{"name": "renamed-" + uuid.NewString()[:8]}), http.StatusOK, &updated)
	assert.True(t, updated.AllowForcedDeploys)
}

func TestForceIsRefusedOnAnApplicationThatDoesNotAllowIt(t *testing.T) {
	f := setupRequirementsFixture(t)
	app := f.mustCreateApp(t, semverType(""), releaseOnlyIn("prod", "Prod releases only"))

	for name, version := range map[string]string{"refused version": "2.0.0-rc1", "allowed version": "2.0.0"} {
		t.Run(name, func(t *testing.T) {
			w := f.forceDeploy(t, app.ID, f.addVersion(t, app.ID, version), "prod", "hotfix")
			require.Equal(t, http.StatusBadRequest, w.Code, w.Body.String())
			assert.Contains(t, readProblem(t, w).Detail, "does not allow forced deploys")
		})
	}
}

func TestForceNeedsAReason(t *testing.T) {
	f := setupRequirementsFixture(t)
	app := f.mustCreateApp(t, semverType(""), releaseOnlyIn("prod", "Prod releases only"))
	f.allowForcedDeploys(t, app.ID)

	for _, reason := range []string{"", "   "} {
		w := f.forceDeploy(t, app.ID, f.addVersion(t, app.ID, "2.0.0-rc"+uuid.NewString()[:4]), "prod", reason)
		assert.Contains(t, []int{http.StatusBadRequest, http.StatusUnprocessableEntity}, w.Code, w.Body.String())
	}
}

func TestForcedDeploySetsAsideEveryRequirementAndRecordsIt(t *testing.T) {
	f := setupRequirementsFixture(t)
	app := f.mustCreateApp(t, semverType(""), map[string]any{"rules": []any{
		releaseOnlyIn("prod", "Prod releases only")["rules"].([]any)[0],
		versionPatternIn("prod", `\d+\.\d+\.\d+`)["rules"].([]any)[0],
	}})
	f.allowForcedDeploys(t, app.ID)
	rc := f.addVersion(t, app.ID, "2.0.0-rc1")

	dep := createdDeploy(t, f.forceDeploy(t, app.ID, rc, "prod", "  prod is down, rc1 has the fix  "))
	require.NotNil(t, dep.Forced, "the deploy is marked forced")
	assert.Equal(t, "prod is down, rc1 has the fix", dep.Forced.Reason)
	assert.Equal(t, []string{"Prod releases only", "Dated releases"}, dep.Forced.DeploymentRules)
	assert.Equal(t, "testuser", dep.Forced.ForcedBy, "the user who forced it, by username")

	var detail dto.DeployDetailResponseModel
	f.decode(t, f.do(t, http.MethodGet, f.appsPath()+"/"+app.ID.String()+"/deploys/"+dep.ID.String(), nil), http.StatusOK, &detail)
	assert.Equal(t, dep.Forced, detail.Forced)

	var list struct {
		Data []dto.DeployListResponseModel `json:"data"`
	}
	f.decode(t, f.do(t, http.MethodGet, f.appsPath()+"/"+app.ID.String()+"/deploys", nil), http.StatusOK, &list)
	require.Len(t, list.Data, 1)
	assert.Equal(t, dep.Forced, list.Data[0].Forced)

	t.Run("including a requirement that cannot be evaluated", func(t *testing.T) {
		f.setStoredDeploymentRequirements(t, app.ID, map[string]any{"rules": []any{map[string]any{
			"name":         "Future",
			"match":        map[string]any{"dimensions": map[string]any{"env": []any{"prod"}}},
			"requirements": []any{map[string]any{"type": "require_approval"}},
		}}})

		dep := createdDeploy(t, f.forceDeploy(t, app.ID, rc, "prod", "approvals are down"))
		require.NotNil(t, dep.Forced)
		assert.Equal(t, []string{"Future"}, dep.Forced.DeploymentRules)
	})
}

func TestForceWhereNothingRefusesLeavesNoMark(t *testing.T) {
	f := setupRequirementsFixture(t)
	app := f.mustCreateApp(t, semverType(""), releaseOnlyIn("prod", "Prod releases only"))
	f.allowForcedDeploys(t, app.ID)

	// A release to prod, and a pre-release to dev, which no rule names: as
	// for the per-target deploys of a request covering several targets.
	assert.Nil(t, createdDeploy(t, f.forceDeploy(t, app.ID, f.addVersion(t, app.ID, "2.0.0"), "prod", "just in case")).Forced)
	assert.Nil(t, createdDeploy(t, f.forceDeploy(t, app.ID, f.addVersion(t, app.ID, "2.1.0-rc1"), "dev", "just in case")).Forced)
}

func TestForceSetsAsideNothingButRequirements(t *testing.T) {
	f := setupRequirementsFixture(t)
	app := f.mustCreateApp(t, semverType(""), releaseOnlyIn("prod", "Prod releases only"))
	f.allowForcedDeploys(t, app.ID)
	rc := f.addVersion(t, app.ID, "2.0.0-rc1")

	t.Run("an invalid combination", func(t *testing.T) {
		assert.Equal(t, http.StatusBadRequest, f.forceDeploy(t, app.ID, rc, "qa", "hotfix").Code)
	})

	t.Run("a deploy in flight", func(t *testing.T) {
		createdDeploy(t, f.forceDeploy(t, app.ID, rc, "prod", "hotfix"))
		w := f.forceDeploy(t, app.ID, rc, "prod", "hotfix again")
		require.Equal(t, http.StatusBadRequest, w.Code, w.Body.String())
		assert.Contains(t, readProblem(t, w).Detail, "already in progress")
	})
}

func TestPreflightReportsTheRulesAForceWouldBreak(t *testing.T) {
	f := setupRequirementsFixture(t)
	app := f.mustCreateApp(t, semverType(""), releaseOnlyIn("prod", "Prod releases only"))
	rc := f.addVersion(t, app.ID, "2.0.0-rc1")
	preflight := func(force bool) dto.DeployPreflightResponseModel {
		body := map[string]any{"version_id": rc, "targets": map[string]string{"env": "prod"}}
		if force {
			body["force"] = map[string]any{"reason": "hotfix"}
		}
		var response struct {
			Preflight dto.DeployPreflightResponseModel `json:"preflight"`
		}
		f.decode(t, f.do(t, http.MethodPost, f.appsPath()+"/"+app.ID.String()+"/deploys?preflight=true", body), http.StatusOK, &response)
		return response.Preflight
	}

	got := preflight(true)
	assert.False(t, got.Valid, "a force the application does not allow")
	assert.Contains(t, got.ValidationMessage, "does not allow forced deploys")

	got = preflight(false)
	assert.False(t, got.Valid)
	assert.False(t, got.AllowForcedDeploys)
	require.Len(t, got.Refusals, 1)
	assert.Equal(t, "Prod releases only", got.Refusals[0].DeploymentRule)

	f.allowForcedDeploys(t, app.ID)
	got = preflight(false)
	assert.False(t, got.Valid, "still refused without a force")
	assert.True(t, got.AllowForcedDeploys)

	got = preflight(true)
	assert.True(t, got.Valid, "a force would set the refusal aside")
	assert.True(t, got.WouldBeForced)
	require.Len(t, got.Refusals, 1)
}

// The application in deployFixture deploys 1.0.0, which a pattern rule on
// prod refuses; forcing that deploy still refuses what is not a deployment
// requirement.
func TestForceDoesNotSetAsideTargetVariablesOrSecrets(t *testing.T) {
	forcible := func(t *testing.T) *deployFixture {
		fixture, cleanup := setupSecretDeployFixture(t)
		t.Cleanup(cleanup)
		_, err := fixture.client.Application.UpdateOneID(fixture.app.ID).
			SetAllowForcedDeploys(true).
			SetDeploymentRequirements(map[string]any{"rules": []any{map[string]any{
				"name":         "Two-dot-anything in prod",
				"match":        map[string]any{"dimensions": map[string]any{"environment": []any{"prod"}}},
				"requirements": []any{map[string]any{"type": "version_pattern", "config": map[string]any{"pattern": `2\..*`}}},
			}}}).
			Save(context.Background())
		require.NoError(t, err)
		return fixture
	}
	forced := func(t *testing.T, f *deployFixture) *httptest.ResponseRecorder {
		return f.do(t, http.MethodPost, f.deploysPath, map[string]any{
			"version_id": f.version.PublicID,
			"targets":    prodTarget(),
			"force":      map[string]any{"reason": "hotfix"},
		})
	}

	t.Run("a missing target variable", func(t *testing.T) {
		f := forcible(t)
		f.replaceTargetVariables(t, targetServerByEnvironment())
		f.setStepSequence(t, "deploying to {{ vars.db_host }}")
		w := forced(t, f)
		require.Equal(t, http.StatusBadRequest, w.Code, w.Body.String())
		assert.Contains(t, w.Body.String(), "db_host")
	})

	t.Run("an unresolvable secret", func(t *testing.T) {
		f := forcible(t)
		f.setStepSequence(t, "hello {{ secrets.MISSING }}")
		w := forced(t, f)
		require.Equal(t, http.StatusBadRequest, w.Code, w.Body.String())
		assert.Contains(t, w.Body.String(), "MISSING")
	})

	t.Run("and with neither, the force goes through", func(t *testing.T) {
		f := forcible(t)
		f.setStepSequence(t, "hello")
		w := forced(t, f)
		require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	})

	t.Run("an API key's force names the key", func(t *testing.T) {
		f := forcible(t)
		f.setStepSequence(t, "hello")
		w := f.doAs(t, "api_key", http.MethodPost, f.deploysPath, map[string]any{
			"version_id": f.version.PublicID,
			"targets":    prodTarget(),
			"force":      map[string]any{"reason": "hotfix"},
		})
		dep := createdDeploy(t, w)
		require.NotNil(t, dep.Forced)
		assert.Equal(t, "API key test", dep.Forced.ForcedBy)
	})
}
