package e2e

import (
	"context"
	"net/http"
	"testing"
	"time"

	"launchbay/ent"
	"launchbay/ent/application"
	"launchbay/ent/applicationcurrentversion"
	"launchbay/ent/artifact"
	"launchbay/ent/deploy"
	"launchbay/ent/deploylog"
	"launchbay/ent/deploystep"
	"launchbay/ent/logline"
	"launchbay/ent/openvalue"
	"launchbay/ent/satellitejob"
	entsecret "launchbay/ent/secret"
	"launchbay/ent/secretvalue"
	"launchbay/ent/version"
	"launchbay/internal/dto"
	"launchbay/internal/service"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Deleting an application deletes everything it owns: its versions and their
// artifacts, its deploys and everything they own, what is live where, its
// open values and its secrets, with what was stored for them outside the
// database.

// history gives app a finished deploy with everything a deploy owns, an
// artifact on its version, an open value and a managed secret, and returns
// the secret.
func (f *reassignFixture) history(t *testing.T, app *ent.Application, ver *ent.Version) *ent.Secret {
	t.Helper()
	ctx := context.Background()

	dep := f.client.Deploy.Create().
		SetApplicationID(app.ID).SetVersionID(ver.ID).
		SetStatus(deploy.StatusSuccess).SetTargets(map[string]string{"env": "dev", "provider": "aws"}).
		SaveX(ctx)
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
	f.client.ApplicationCurrentVersion.Create().
		SetApplicationID(app.ID).SetDimensionCombination(dep.Targets).
		SetCurrentVersionID(ver.ID).SetCurrentDeployID(dep.ID).
		SaveX(ctx)
	f.client.Artifact.Create().
		SetPublicID(uuid.New()).SetName("bundle").SetSize(1).SetChecksum("sum").
		SetStatus(artifact.StatusReady).SetStoragePath("store/" + app.Name + "/bundle").
		SetVersionID(ver.ID).
		SaveX(ctx)
	// Never uploaded, so it has no object in storage to delete.
	f.client.Artifact.Create().
		SetPublicID(uuid.New()).SetName("unfinished").SetSize(1).SetChecksum("sum").
		SetStatus(artifact.StatusPending).
		SetVersionID(ver.ID).
		SaveX(ctx)
	f.client.OpenValue.Create().
		SetPublicID(uuid.New()).SetOrganizationID(f.org.ID).SetApplicationID(app.ID).
		SetDimension("branch").SetValue("main").
		SaveX(ctx)

	created, err := f.secrets.Create(ctx, service.ApplicationScope(f.org.PublicID, f.appGroup.PublicID, app.PublicID), "admin",
		dto.CreateSecretRequestModel{Name: "TOKEN", Value: "s3cr3t"})
	require.NoError(t, err)
	return f.client.Secret.Query().Where(entsecret.PublicID(created.ID)).OnlyX(ctx)
}

// owned counts what is left that app owned.
func (f *reassignFixture) owned(t *testing.T, appID int, secret *ent.Secret) map[string]int {
	t.Helper()
	ctx := context.Background()
	deploys := deploy.HasApplicationWith(application.ID(appID))
	return map[string]int{
		"application":      f.client.Application.Query().Where(application.ID(appID)).CountX(ctx),
		"versions":         f.client.Version.Query().Where(version.HasApplicationWith(application.ID(appID))).CountX(ctx),
		"artifacts":        f.client.Artifact.Query().Where(artifact.HasVersionWith(version.HasApplicationWith(application.ID(appID))), artifact.StatusEQ(artifact.StatusReady)).CountX(ctx),
		"deploys":          f.client.Deploy.Query().Where(deploys).CountX(ctx),
		"steps":            f.client.DeployStep.Query().Where(deploystep.HasDeployWith(deploys)).CountX(ctx),
		"satellite_jobs":   f.client.SatelliteJob.Query().Where(satellitejob.HasDeployWith(deploys)).CountX(ctx),
		"log_lines":        f.client.LogLine.Query().Where(logline.HasDeployWith(deploys)).CountX(ctx),
		"deploy_logs":      f.client.DeployLog.Query().Where(deploylog.HasDeployWith(deploys)).CountX(ctx),
		"current_versions": f.client.ApplicationCurrentVersion.Query().Where(applicationcurrentversion.ApplicationID(appID)).CountX(ctx),
		"open_values":      f.client.OpenValue.Query().Where(openvalue.ApplicationID(appID)).CountX(ctx),
		"secrets":          f.client.Secret.Query().Where(entsecret.ID(secret.ID)).CountX(ctx),
		"secret_values":    f.client.SecretValue.Query().Where(secretvalue.BackendKey(secret.BackendKey)).CountX(ctx),
	}
}

// eachOwned is n of everything an application owns.
func eachOwned(n int) map[string]int {
	return map[string]int{
		"application": n, "versions": n, "artifacts": n, "deploys": n, "steps": n, "satellite_jobs": n,
		"log_lines": n, "deploy_logs": n, "current_versions": n, "open_values": n, "secrets": n, "secret_values": n,
	}
}

func (f *reassignFixture) siblingVersion(t *testing.T) *ent.Version {
	t.Helper()
	return f.client.Version.Create().
		SetPublicID(uuid.New()).SetVersion("1.0.0").SetApplicationID(f.sibling.ID).
		SetMetadata(map[string]interface{}{}).SaveX(context.Background())
}

func TestApplicationDelete_DeletesEverythingItOwns(t *testing.T) {
	f := setupReassignFixture(t)
	secret := f.history(t, f.app, f.version)
	siblingSecret := f.history(t, f.sibling, f.siblingVersion(t))
	orgSecret, err := f.secrets.Create(context.Background(), service.OrganizationScope(f.org.PublicID), "admin",
		dto.CreateSecretRequestModel{Name: "SHARED", Value: "kept"})
	require.NoError(t, err)
	groupSecret, err := f.secrets.Create(context.Background(), service.ApplicationGroupScope(f.org.PublicID, f.appGroup.PublicID), "admin",
		dto.CreateSecretRequestModel{Name: "GROUP_SHARED", Value: "kept"})
	require.NoError(t, err)
	require.Equal(t, eachOwned(1), f.owned(t, f.app.ID, secret))

	t.Run("a dry run deletes nothing", func(t *testing.T) {
		dry := f.do(t, http.MethodDelete, f.appPath+"?dry_run=true", nil)
		assert.Equal(t, http.StatusNoContent, dry.Code, dry.Body.String())
		assert.Equal(t, eachOwned(1), f.owned(t, f.app.ID, secret))
		assert.Empty(t, f.objects.deleted)
	})

	deleted := f.do(t, http.MethodDelete, f.appPath, nil)
	require.Equal(t, http.StatusNoContent, deleted.Code, deleted.Body.String())
	assert.Equal(t, eachOwned(0), f.owned(t, f.app.ID, secret))
	assert.Equal(t, []string{"store/App/bundle"}, f.objects.deleted, "its artifact objects are deleted from storage")

	t.Run("nothing anyone else owns goes with it", func(t *testing.T) {
		assert.Equal(t, eachOwned(1), f.owned(t, f.sibling.ID, siblingSecret))
		for _, kept := range []uuid.UUID{orgSecret.ID, groupSecret.ID} {
			stored := f.client.Secret.Query().Where(entsecret.PublicID(kept)).OnlyX(context.Background())
			assert.Equal(t, 1, f.client.SecretValue.Query().Where(secretvalue.BackendKey(stored.BackendKey)).CountX(context.Background()))
		}
	})
}

func TestApplicationDelete_RefusedWhileADeployHasNotFinished(t *testing.T) {
	f := setupReassignFixture(t)
	secret := f.history(t, f.app, f.version)
	running := f.deploy(t, deploy.StatusRunning, map[string]string{"env": "prod", "provider": "aws"})

	for _, query := range []string{"?dry_run=true", ""} {
		refused := f.do(t, http.MethodDelete, f.appPath+query, nil)
		assert.Equal(t, http.StatusConflict, refused.Code, refused.Body.String())
		assert.Contains(t, refused.Body.String(), running.PublicID.String())
	}
	kept := eachOwned(1)
	kept["deploys"] = 2
	assert.Equal(t, kept, f.owned(t, f.app.ID, secret), "nothing is deleted")
	assert.Empty(t, f.objects.deleted)
}
