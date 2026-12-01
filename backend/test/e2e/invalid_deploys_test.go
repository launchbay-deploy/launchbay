package e2e

import (
	"context"
	"encoding/json"
	"launchbay/ent"
	"launchbay/ent/applicationcurrentversion"
	"launchbay/ent/deploy"
	"launchbay/ent/deploylog"
	"launchbay/ent/deploystep"
	"launchbay/ent/logline"
	"launchbay/ent/satellitejob"
	"launchbay/internal/dto"
	"launchbay/internal/repository"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The reassign fixture's application is on a group declaring env (dev, prod)
// and provider (aws, azure). Deploys to anything else are invalid
// combinations under it.

func (f *reassignFixture) invalidDeploys(t *testing.T) dto.InvalidDeploysResponseModel {
	t.Helper()
	w := f.do(t, http.MethodGet, f.appPath+"/invalid-deploys", nil)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var result dto.InvalidDeploysResponseModel
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &result))
	return result
}

func (f *reassignFixture) deleteInvalidDeploys(t *testing.T) dto.DeleteInvalidDeploysResponseModel {
	t.Helper()
	w := f.do(t, http.MethodDelete, f.appPath+"/invalid-deploys", nil)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var result dto.DeleteInvalidDeploysResponseModel
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &result))
	return result
}

// ownedRecords gives a deploy one of everything a deploy owns: a step, an
// satellite job and a log line for that step, a deploy log, and, when it
// succeeded, the current-version row for its target.
func (f *reassignFixture) ownedRecords(t *testing.T, dep *ent.Deploy) {
	t.Helper()
	ctx := context.Background()

	step := f.client.DeployStep.Create().
		SetDeployID(dep.ID).SetHookName("execute").SetStepIndex(0).
		SetStepName("run").SetStepType("stdlib.log").SetStepConfig(map[string]interface{}{}).
		SaveX(ctx)
	satellite := f.client.Satellite.Create().
		SetPublicID(uuid.New()).SetName("satellite-" + dep.PublicID.String()).SetIsActive(true).
		SetTargets(map[string][]string{}).SetLastSeen(time.Now()).SetOrganizationID(f.org.ID).
		SaveX(ctx)
	f.client.SatelliteJob.Create().
		SetPublicID(uuid.New()).SetSatelliteID(satellite.ID).SetDeployID(dep.ID).SetDeployStepID(step.ID).
		SetOrganizationID(f.org.ID).SetStatus("completed").
		SaveX(ctx)
	f.client.LogLine.Create().SetDeployID(dep.ID).SetDeployStepID(step.ID).SetLine("hello").SaveX(ctx)
	f.client.DeployLog.Create().SetPublicID(uuid.New()).SetDeployID(dep.ID).SetLogData("hello").SaveX(ctx)

	if dep.Status == deploy.StatusSuccess {
		f.client.ApplicationCurrentVersion.Create().
			SetApplicationID(f.app.ID).SetDimensionCombination(dep.Targets).
			SetCurrentVersionID(f.version.ID).SetCurrentDeployID(dep.ID).
			SaveX(ctx)
	}
}

// remaining counts what is left of a deploy and the records it owns.
func (f *reassignFixture) remaining(t *testing.T, dep *ent.Deploy) map[string]int {
	t.Helper()
	ctx := context.Background()
	return map[string]int{
		"deploy":          f.client.Deploy.Query().Where(deploy.ID(dep.ID)).CountX(ctx),
		"steps":           f.client.DeployStep.Query().Where(deploystep.HasDeployWith(deploy.ID(dep.ID))).CountX(ctx),
		"satellite_jobs":  f.client.SatelliteJob.Query().Where(satellitejob.DeployID(dep.ID)).CountX(ctx),
		"log_lines":       f.client.LogLine.Query().Where(logline.DeployID(dep.ID)).CountX(ctx),
		"deploy_logs":     f.client.DeployLog.Query().Where(deploylog.DeployID(dep.ID)).CountX(ctx),
		"current_version": f.client.ApplicationCurrentVersion.Query().Where(applicationcurrentversion.CurrentDeployID(dep.ID)).CountX(ctx),
	}
}

func TestInvalidDeploys_NoneWhenEveryDeployIsToAValidCombination(t *testing.T) {
	f := setupReassignFixture(t)
	f.deploy(t, deploy.StatusSuccess, map[string]string{"env": "prod", "provider": "azure"})
	f.deploy(t, deploy.StatusFailure, map[string]string{"env": "dev", "provider": "aws"})

	result := f.invalidDeploys(t)
	assert.Zero(t, result.InvalidDeployCount)
	assert.Empty(t, result.InvalidCombinations)
	assert.Zero(t, f.deleteInvalidDeploys(t).DeletedDeployCount)
}

func TestInvalidDeploys_CountsDeploysAndNamesTheirCombinations(t *testing.T) {
	f := setupReassignFixture(t)
	staging := map[string]string{"env": "staging", "provider": "azure"}
	undeclared := map[string]string{"env": "prod", "provider": "aws", "region": "eu"}
	f.deploy(t, deploy.StatusFailure, staging)
	f.deploy(t, deploy.StatusFailure, staging)
	f.deploy(t, deploy.StatusSuccess, undeclared)
	f.deploy(t, deploy.StatusSuccess, map[string]string{"env": "prod", "provider": "azure"})

	result := f.invalidDeploys(t)
	assert.Equal(t, 3, result.InvalidDeployCount)
	assert.ElementsMatch(t, []map[string]string{staging, undeclared}, result.InvalidCombinations)
}

func TestInvalidDeploys_DeleteRemovesTheDeploysAndEverythingTheyOwn(t *testing.T) {
	f := setupReassignFixture(t)
	ctx := context.Background()

	valid := f.deploy(t, deploy.StatusSuccess, map[string]string{"env": "prod", "provider": "azure"})
	f.ownedRecords(t, valid)
	failed := f.deploy(t, deploy.StatusFailure, map[string]string{"env": "staging", "provider": "azure"})
	f.ownedRecords(t, failed)
	// Once deployed successfully, so it has a live version on a target the
	// application no longer has.
	succeeded := f.deploy(t, deploy.StatusSuccess, map[string]string{"env": "staging", "provider": "aws"})
	f.ownedRecords(t, succeeded)

	result := f.deleteInvalidDeploys(t)
	assert.Equal(t, 2, result.DeletedDeployCount)

	gone := map[string]int{"deploy": 0, "steps": 0, "satellite_jobs": 0, "log_lines": 0, "deploy_logs": 0, "current_version": 0}
	assert.Equal(t, gone, f.remaining(t, failed))
	assert.Equal(t, gone, f.remaining(t, succeeded))
	assert.Equal(t,
		map[string]int{"deploy": 1, "steps": 1, "satellite_jobs": 1, "log_lines": 1, "deploy_logs": 1, "current_version": 1},
		f.remaining(t, valid))

	// Versions are not owned by a deploy.
	_, err := f.client.Version.Get(ctx, f.version.ID)
	assert.NoError(t, err)

	assert.Zero(t, f.invalidDeploys(t).InvalidDeployCount)
}

// A deploy that has not finished is still being worked on, so it is left
// alone even when its target is no longer valid.
func TestInvalidDeploys_LeavesDeploysThatHaveNotFinished(t *testing.T) {
	f := setupReassignFixture(t)
	staging := map[string]string{"env": "staging", "provider": "azure"}
	running := f.deploy(t, deploy.StatusRunning, staging)
	f.deploy(t, deploy.StatusFailure, staging)

	assert.Equal(t, 1, f.invalidDeploys(t).InvalidDeployCount)
	assert.Equal(t, 1, f.deleteInvalidDeploys(t).DeletedDeployCount)
	assert.Equal(t, 1, f.remaining(t, running)["deploy"])
}

// Nothing is stored about which deploys are invalid: the count follows the
// dimension group as it is now.
func TestInvalidDeploys_FollowsTheDimensionGroupWhenItChanges(t *testing.T) {
	f := setupReassignFixture(t)
	ctx := context.Background()
	aws := map[string]string{"env": "dev", "provider": "aws"}
	f.deploy(t, deploy.StatusFailure, aws)
	assert.Zero(t, f.invalidDeploys(t).InvalidDeployCount)

	f.client.DimensionGroup.UpdateOneID(f.withProv.ID).
		SetConfig(map[string]interface{}{"dimensions": map[string][]string{"env": {"dev", "prod"}, "provider": {"azure"}}}).
		ExecX(ctx)
	result := f.invalidDeploys(t)
	assert.Equal(t, 1, result.InvalidDeployCount)
	assert.Equal(t, []map[string]string{aws}, result.InvalidCombinations)

	require.Equal(t, http.StatusOK, f.reassign(t, f.envOnly).Code)
	assert.Equal(t, 1, f.invalidDeploys(t).InvalidDeployCount)
}

// The delete removes what was invalid when it was worked out. If the
// dimension group changed in between, it deletes nothing.
func TestInvalidDeploys_DeleteRefusedWhenTheGroupChangedSinceItWasRead(t *testing.T) {
	f := setupReassignFixture(t)
	ctx := context.Background()
	staging := map[string]string{"env": "staging", "provider": "azure"}
	dep := f.deploy(t, deploy.StatusFailure, staging)
	repo := repository.NewDeployRepository(f.client)

	stale, err := f.client.DimensionGroup.Get(ctx, f.withProv.ID)
	require.NoError(t, err)
	f.client.DimensionGroup.UpdateOneID(f.withProv.ID).
		SetConfig(map[string]interface{}{"dimensions": map[string][]string{"env": {"dev", "prod", "staging"}, "provider": {"aws", "azure"}}}).
		ExecX(ctx)

	_, err = repo.DeleteFinishedByTargets(ctx, f.app.ID, stale, []map[string]string{staging})
	assert.ErrorIs(t, err, repository.ErrDimensionGroupChanged)

	_, err = repo.DeleteFinishedByTargets(ctx, f.app.ID, f.envOnly, []map[string]string{staging})
	assert.ErrorIs(t, err, repository.ErrDimensionGroupChanged)

	assert.Equal(t, 1, f.remaining(t, dep)["deploy"])
}
