package queue

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"testing"
	"time"

	"launchbay/ent"
	"launchbay/ent/deploystep"
	"launchbay/ent/satellitejob"
	"launchbay/ent/secret"
	"launchbay/internal/repository"
	"launchbay/internal/secretref"
	"launchbay/internal/secrets"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// createTestSecret is a secret row as deploy creation would have resolved it,
// returning the reference the deploy pins.
func createTestSecret(t *testing.T, ctx context.Context, client *ent.Client, orgID int, appID int, name string) secretref.DeployReference {
	t.Helper()
	row, err := client.Secret.Create().
		SetName(name).
		SetScope(secret.ScopeApplication).
		SetBackend("database").
		SetBackendType("database").
		SetBackendKey("launchbay/test-org/applications/app/" + name + "/key").
		SetOrganizationID(orgID).
		SetApplicationID(appID).
		Save(ctx)
	require.NoError(t, err)

	token, err := secretref.NewToken()
	require.NoError(t, err)
	return secretref.DeployReference{
		Name: name, SecretID: row.PublicID, Scope: "application", Backend: "database", Token: token,
	}
}

// pinReferences records resolved references on the deploy, as creation does.
func pinReferences(t *testing.T, ctx context.Context, client *ent.Client, deployID int, refs ...secretref.DeployReference) *ent.Deploy {
	t.Helper()
	dep, err := client.Deploy.UpdateOneID(deployID).
		SetSecretReferences(refs).
		SetVariables(map[string]interface{}{"environment": "dev"}).
		Save(ctx)
	require.NoError(t, err)
	return dep
}

// TestExecuteStepWorker_SatelliteJobCarriesTokensNotValues covers the dispatch
// path: the payload and the satellite-job record carry the placeholder and a token
// map saying where the value lives, and never the value itself.
func TestExecuteStepWorker_SatelliteJobCarriesTokensNotValues(t *testing.T) {
	worker, client, ctx := setupTestWorker(t)
	defer client.Close()

	deploy, org := createTestOrganizationStructure(t, ctx, client)
	app, err := deploy.QueryApplication().Only(ctx)
	require.NoError(t, err)
	used := createTestSecret(t, ctx, client, org.ID, app.ID, "DB_PASSWORD")
	unused := createTestSecret(t, ctx, client, org.ID, app.ID, "OTHER")
	pinReferences(t, ctx, client, deploy.ID, used, unused)

	deploy, err = deploy.Update().SetStatus("running").SetCurrentHook("execute").Save(ctx)
	require.NoError(t, err)

	_, err = client.StepTypeRegistry.Create().
		SetPublicID(uuid.New()).
		SetName("registry.docker").
		SetVersion("v1").
		SetType("RunDockerContainerV1").
		SetInputDefinition([]map[string]interface{}{
			{"name": "database_url", "type": "string", "required": true},
		}).
		SetSpec(map[string]interface{}{"dockerImage": "alpine:3"}).
		SetOrganizationID(org.ID).
		Save(ctx)
	require.NoError(t, err)
	createTestSatellite(t, ctx, client, org.ID, "satellite", true, map[string][]string{"env": {"test"}})

	step := createTestDeployStep(t, ctx, client, deploy.ID, "execute", 0, "registry.docker")
	_, err = client.DeployStep.UpdateOneID(step.ID).
		SetStepConfig(map[string]interface{}{
			"database_url": "postgres://app:{{ secrets.DB_PASSWORD }}@db/app",
		}).
		Save(ctx)
	require.NoError(t, err)

	job := createMockJob(ExecuteStepJobArgs{
		DeployID: deploy.PublicID.String(), StepID: step.PublicID.String(), HookName: "execute", StepIndex: 0,
	})
	// Dispatch fails at the broadcast because there is no NATS in tests; the
	// satellite job row is written before that and is what this test is about.
	_ = worker.Work(ctx, job)

	// The worker tests share one in-memory database, so look only at this
	// deploy's jobs.
	satelliteJobs, err := client.SatelliteJob.Query().Where(satellitejob.DeployID(deploy.ID)).All(ctx)
	require.NoError(t, err)
	require.Len(t, satelliteJobs, 1, "the step was dispatched as a satellite job")
	satelliteJob := satelliteJobs[0]

	env, _ := satelliteJob.JobConfig["environment"].(map[string]interface{})
	assert.Equal(t, "postgres://app:"+used.Token+"@db/app", env["DATABASE_URL"],
		"the placeholder sits where the reference was, inside the longer value")

	require.Contains(t, satelliteJob.SecretTokens, used.Token)
	assert.Equal(t, secretref.TokenRef{
		Backend:     "database",
		BackendType: "database",
		BackendKey:  "launchbay/test-org/applications/app/DB_PASSWORD/key",
		SecretName:  "DB_PASSWORD",
		Scope:       "application",
	}, satelliteJob.SecretTokens[used.Token])
	assert.NotContains(t, satelliteJob.SecretTokens, unused.Token,
		"a job only learns about the secrets its own step uses")
}

// TestExecuteStepWorker_ASecretValuedTargetVariableReachesTheSatelliteAsAPlaceholder:
// a secret-valued target variable's recorded value is its pinned reference's
// placeholder, so rendering {{ vars.NAME }} puts the placeholder in the job,
// and the job's token map says where its value lives, as for {{ secrets.NAME }}.
func TestExecuteStepWorker_ASecretValuedTargetVariableReachesTheSatelliteAsAPlaceholder(t *testing.T) {
	worker, client, ctx := setupTestWorker(t)
	defer client.Close()

	deploy, org := createTestOrganizationStructure(t, ctx, client)
	app, err := deploy.QueryApplication().Only(ctx)
	require.NoError(t, err)
	viaVariable := createTestSecret(t, ctx, client, org.ID, app.ID, "DB_CREDS_2")
	viaVariable.TargetVariable = "db_creds"
	unread := createTestSecret(t, ctx, client, org.ID, app.ID, "API_TOKEN")
	unread.TargetVariable = "api_token"
	pinReferences(t, ctx, client, deploy.ID, viaVariable, unread)

	deploy, err = deploy.Update().
		SetStatus("running").SetCurrentHook("execute").
		SetVariables(map[string]interface{}{"vars": map[string]interface{}{
			"db_creds": viaVariable.Token, "api_token": unread.Token,
		}}).
		Save(ctx)
	require.NoError(t, err)

	_, err = client.StepTypeRegistry.Create().
		SetPublicID(uuid.New()).
		SetName("registry.docker").
		SetVersion("v1").
		SetType("RunDockerContainerV1").
		SetInputDefinition([]map[string]interface{}{
			{"name": "database_url", "type": "string", "required": true},
		}).
		SetSpec(map[string]interface{}{"dockerImage": "alpine:3"}).
		SetOrganizationID(org.ID).
		Save(ctx)
	require.NoError(t, err)
	createTestSatellite(t, ctx, client, org.ID, "satellite", true, map[string][]string{"env": {"test"}})

	step := createTestDeployStep(t, ctx, client, deploy.ID, "execute", 0, "registry.docker")
	_, err = client.DeployStep.UpdateOneID(step.ID).
		SetStepConfig(map[string]interface{}{"database_url": "postgres://{{ vars.db_creds }}@db/app"}).
		Save(ctx)
	require.NoError(t, err)

	_ = worker.Work(ctx, createMockJob(ExecuteStepJobArgs{
		DeployID: deploy.PublicID.String(), StepID: step.PublicID.String(), HookName: "execute", StepIndex: 0,
	}))

	satelliteJobs, err := client.SatelliteJob.Query().Where(satellitejob.DeployID(deploy.ID)).All(ctx)
	require.NoError(t, err)
	require.Len(t, satelliteJobs, 1, "the step was dispatched as a satellite job")
	satelliteJob := satelliteJobs[0]

	env, _ := satelliteJob.JobConfig["environment"].(map[string]interface{})
	assert.Equal(t, "postgres://"+viaVariable.Token+"@db/app", env["DATABASE_URL"],
		"rendering put the placeholder where the target variable was read")
	require.Contains(t, satelliteJob.SecretTokens, viaVariable.Token, "and the satellite is told how to resolve it")
	assert.Equal(t, "DB_CREDS_2", satelliteJob.SecretTokens[viaVariable.Token].SecretName)
	assert.NotContains(t, satelliteJob.SecretTokens, unread.Token, "a target variable the step does not read is not sent")
	assert.NotNil(t, satelliteJob.JobToken, "a job with secrets can pull the centralized ones")
}

// TestExecuteStepWorker_ADeletedSecretFailsBeforeDispatch: a reference pinned at
// deploy creation whose secret has since been removed is reported before any
// job exists, naming the secret rather than leaving the token unresolvable.
func TestExecuteStepWorker_ADeletedSecretFailsBeforeDispatch(t *testing.T) {
	worker, client, ctx := setupTestWorker(t)
	defer client.Close()

	deploy, org := createTestOrganizationStructure(t, ctx, client)
	app, err := deploy.QueryApplication().Only(ctx)
	require.NoError(t, err)
	ref := createTestSecret(t, ctx, client, org.ID, app.ID, "DB_PASSWORD")
	pinReferences(t, ctx, client, deploy.ID, ref)
	_, err = client.Secret.Delete().Where(secret.PublicID(ref.SecretID)).Exec(ctx)
	require.NoError(t, err)

	deploy, err = deploy.Update().SetStatus("running").SetCurrentHook("execute").Save(ctx)
	require.NoError(t, err)
	_, err = client.StepTypeRegistry.Create().
		SetPublicID(uuid.New()).
		SetName("registry.docker").
		SetVersion("v1").
		SetType("RunDockerContainerV1").
		SetInputDefinition([]map[string]interface{}{{"name": "database_url", "type": "string", "required": true}}).
		SetSpec(map[string]interface{}{"dockerImage": "alpine:3"}).
		SetOrganizationID(org.ID).
		Save(ctx)
	require.NoError(t, err)
	createTestSatellite(t, ctx, client, org.ID, "satellite", true, map[string][]string{"env": {"test"}})

	step := createTestDeployStep(t, ctx, client, deploy.ID, "execute", 0, "registry.docker")
	_, err = client.DeployStep.UpdateOneID(step.ID).
		SetStepConfig(map[string]interface{}{"database_url": "{{ secrets.DB_PASSWORD }}"}).
		Save(ctx)
	require.NoError(t, err)

	job := createMockJob(ExecuteStepJobArgs{
		DeployID: deploy.PublicID.String(), StepID: step.PublicID.String(), HookName: "execute", StepIndex: 0,
	})
	// A dispatch failure that is not "no satellites" is final: the worker marks the
	// step failed with the reason and moves the deploy on, returning nil.
	assertNoErrorExceptRiverNotInitialized(t, worker.Work(ctx, job))

	updated, err := client.DeployStep.Get(ctx, step.ID)
	require.NoError(t, err)
	assert.Equal(t, deploystep.StatusFailure, updated.Status)
	assert.Contains(t, updated.ErrorMessage, "DB_PASSWORD", "the failure names the secret")
	assert.Contains(t, updated.ErrorMessage, "removed")
	assert.NotContains(t, updated.ErrorMessage, "launchbay/", "but not its key")

	count, err := client.SatelliteJob.Query().Where(satellitejob.DeployID(deploy.ID)).Count(ctx)
	require.NoError(t, err)
	assert.Zero(t, count, "no job is dispatched for a step whose secret is gone")
}

// TestExecuteStepWorker_AnUnpinnedReferenceFailsTheStep: the deploy pins what
// the step sequence referenced when it was created. A reference that arrives
// with no placeholder, because the sequence changed since, must fail loudly
// rather than reach the renderer and vanish.
func TestExecuteStepWorker_AnUnpinnedReferenceFailsTheStep(t *testing.T) {
	worker, client, ctx := setupTestWorker(t)
	defer client.Close()

	deploy, _ := createTestOrganizationStructure(t, ctx, client)
	pinReferences(t, ctx, client, deploy.ID) // nothing pinned

	step := createTestDeployStep(t, ctx, client, deploy.ID, "pre", 0, "stdlib.log")
	_, err := client.DeployStep.UpdateOneID(step.ID).
		SetStepConfig(map[string]interface{}{"message": "pw={{ secrets.DB_PASSWORD }}"}).
		Save(ctx)
	require.NoError(t, err)

	job := createMockJob(ExecuteStepJobArgs{
		DeployID: deploy.PublicID.String(), StepID: step.PublicID.String(), HookName: "pre", StepIndex: 0,
	})
	err = worker.Work(ctx, job)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "DB_PASSWORD")
	assert.Contains(t, err.Error(), "not pinned")

	updated, err := client.DeployStep.Get(ctx, step.ID)
	require.NoError(t, err)
	assert.NotContains(t, updated.Output, "pw=", "the step did not run with the reference emptied")
}

// TestExecuteStepWorker_AJobWithSecretsCarriesAJobToken: the credential the
// satellite will present to fetch values is minted with the job and only then.
func TestExecuteStepWorker_AJobWithSecretsCarriesAJobToken(t *testing.T) {
	worker, client, ctx := setupTestWorker(t)
	defer client.Close()

	deploy, org := createTestOrganizationStructure(t, ctx, client)
	app, err := deploy.QueryApplication().Only(ctx)
	require.NoError(t, err)
	ref := createTestSecret(t, ctx, client, org.ID, app.ID, "DB_PASSWORD")
	pinReferences(t, ctx, client, deploy.ID, ref)
	deploy, err = deploy.Update().SetStatus("running").SetCurrentHook("execute").Save(ctx)
	require.NoError(t, err)

	_, err = client.StepTypeRegistry.Create().
		SetPublicID(uuid.New()).SetName("registry.docker").SetVersion("v1").SetType("RunDockerContainerV1").
		SetInputDefinition([]map[string]interface{}{{"name": "database_url", "type": "string", "required": true}}).
		SetSpec(map[string]interface{}{"dockerImage": "alpine:3"}).
		SetOrganizationID(org.ID).Save(ctx)
	require.NoError(t, err)
	createTestSatellite(t, ctx, client, org.ID, "satellite", true, map[string][]string{"env": {"test"}})

	step := createTestDeployStep(t, ctx, client, deploy.ID, "execute", 0, "registry.docker")
	_, err = client.DeployStep.UpdateOneID(step.ID).
		SetStepConfig(map[string]interface{}{"database_url": "{{ secrets.DB_PASSWORD }}"}).Save(ctx)
	require.NoError(t, err)

	_ = worker.Work(ctx, createMockJob(ExecuteStepJobArgs{
		DeployID: deploy.PublicID.String(), StepID: step.PublicID.String(), HookName: "execute", StepIndex: 0,
	}))

	satelliteJob, err := client.SatelliteJob.Query().Where(satellitejob.DeployID(deploy.ID)).Only(ctx)
	require.NoError(t, err)
	require.NotNil(t, satelliteJob.JobToken, "a job that carries secret tokens is issued a job token")
	require.NotNil(t, satelliteJob.JobTokenExpiresAt)
	assert.True(t, satelliteJob.JobTokenExpiresAt.After(time.Now()), "and it has not expired yet")
	assert.NotContains(t, satelliteJob.JobConfig, "job_token", "the token is not part of the config the satellite-jobs API returns")
}

// testSecretRegistry is the backend registry the worker resolves stdlib-step
// secrets through: the built-in database backend over this test's database.
func testSecretRegistry(t *testing.T, client *ent.Client) *secrets.Registry {
	t.Helper()
	key := make([]byte, 32)
	_, err := rand.Read(key)
	require.NoError(t, err)
	ring, err := secrets.NewKeyRing("v1:"+base64.StdEncoding.EncodeToString(key), "")
	require.NoError(t, err)

	registry, err := secrets.NewRegistryFromConfig(
		secrets.NewDatabaseBackend(repository.NewSecretValueRepository(client), ring), "")
	require.NoError(t, err)
	return registry
}

// createStoredSecret is a secret whose value really is in the database
// backend, so a worker-run step can resolve it for real.
func createStoredSecret(t *testing.T, ctx context.Context, client *ent.Client, registry *secrets.Registry,
	org *ent.Organization, appID int, name, value string) secretref.DeployReference {
	t.Helper()

	key := "launchbay/" + org.Name + "/applications/app/" + name + "/key"
	instance, err := registry.ForOrganization(org.Name, nil).Lookup("database")
	require.NoError(t, err)
	backend, err := instance.Backend()
	require.NoError(t, err)
	require.NoError(t, backend.Write(ctx, org.ID, key, value))

	row, err := client.Secret.Create().
		SetName(name).
		SetScope(secret.ScopeApplication).
		SetBackend("database").
		SetBackendType("database").
		SetBackendKey(key).
		SetOrganizationID(org.ID).
		SetApplicationID(appID).
		Save(ctx)
	require.NoError(t, err)

	token, err := secretref.NewToken()
	require.NoError(t, err)
	return secretref.DeployReference{
		Name: name, SecretID: row.PublicID, Scope: "application", Backend: "database", Token: token,
	}
}

// TestExecuteStepWorker_WorkerRunStepGetsTheValueAndTheLogDoesNot is the whole
// of the worker-run path: the step sees the real value, and every place the
// value could have surfaced shows *** instead.
func TestExecuteStepWorker_WorkerRunStepGetsTheValueAndTheLogDoesNot(t *testing.T) {
	worker, client, ctx := setupTestWorker(t)
	defer client.Close()

	registry := testSecretRegistry(t, client)
	worker.secretBackends = registry

	deploy, org := createTestOrganizationStructure(t, ctx, client)
	app, err := deploy.QueryApplication().Only(ctx)
	require.NoError(t, err)
	ref := createStoredSecret(t, ctx, client, registry, org, app.ID, "DB_PASSWORD", "hunter2")
	pinReferences(t, ctx, client, deploy.ID, ref)

	step := createTestDeployStep(t, ctx, client, deploy.ID, "pre", 0, "stdlib.log")
	_, err = client.DeployStep.UpdateOneID(step.ID).
		SetStepConfig(map[string]interface{}{"message": "connecting with {{ secrets.DB_PASSWORD }} now in {{ environment }}"}).
		Save(ctx)
	require.NoError(t, err)

	logs := captureLogs(t)
	job := createMockJob(ExecuteStepJobArgs{
		DeployID: deploy.PublicID.String(), StepID: step.PublicID.String(), HookName: "pre", StepIndex: 0,
	})
	assertNoErrorExceptRiverNotInitialized(t, worker.Work(ctx, job))

	updated, err := client.DeployStep.Get(ctx, step.ID)
	require.NoError(t, err)
	assert.Equal(t, deploystep.StatusSuccess, updated.Status)
	assert.Contains(t, updated.Output, "connecting with *** now in dev",
		"the step ran with the value, other expressions still rendered, and the record keeps only the mask")
	assert.NotContains(t, updated.Output, "hunter2")
	assert.NotContains(t, updated.Output, ref.Token, "the placeholder was replaced, not left behind")

	chunks, err := client.DeployLog.Query().All(ctx)
	require.NoError(t, err)
	for _, chunk := range chunks {
		assert.NotContains(t, chunk.LogData, "hunter2", "nor does the deploy log carry it")
	}
	assert.NotContains(t, logs.String(), "hunter2", "nor the process log")
}

// TestExecuteStepWorker_AWorkerRunStepCannotReadADecentralizedBackend: the
// save-time rule stops this reaching production, but the worker must not
// depend on that rule having run.
func TestExecuteStepWorker_AWorkerRunStepCannotReadADecentralizedBackend(t *testing.T) {
	worker, client, ctx := setupTestWorker(t)
	defer client.Close()

	deploy, org := createTestOrganizationStructure(t, ctx, client)
	app, err := deploy.QueryApplication().Only(ctx)
	require.NoError(t, err)

	row, err := client.Secret.Create().
		SetName("CLUSTER_KEY").
		SetScope(secret.ScopeApplication).
		SetBackend("tenant").
		SetBackendType("satellite-only").
		SetBackendKey("ns/name/key").
		SetOrganizationID(org.ID).
		SetApplicationID(app.ID).
		Save(ctx)
	require.NoError(t, err)
	token, err := secretref.NewToken()
	require.NoError(t, err)
	pinReferences(t, ctx, client, deploy.ID, secretref.DeployReference{
		Name: "CLUSTER_KEY", SecretID: row.PublicID, Scope: "application", Backend: "tenant", Token: token,
	})

	step := createTestDeployStep(t, ctx, client, deploy.ID, "pre", 0, "stdlib.log")
	_, err = client.DeployStep.UpdateOneID(step.ID).
		SetStepConfig(map[string]interface{}{"message": "{{ secrets.CLUSTER_KEY }}"}).
		Save(ctx)
	require.NoError(t, err)

	err = worker.Work(ctx, createMockJob(ExecuteStepJobArgs{
		DeployID: deploy.PublicID.String(), StepID: step.PublicID.String(), HookName: "pre", StepIndex: 0,
	}))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "CLUSTER_KEY")
	assert.NotContains(t, err.Error(), "ns/name/key", "the failure names the secret, not its key")
}

// TestExecuteStepWorker_AWorkerRunStepOnlyResolvesTheTargetVariablesItReads:
// a deploy keeps every secret-valued target variable, but a worker-run step
// resolves only those its config reads, so one living in a backend only an
// satellite can reach does not fail a step that never reads it.
func TestExecuteStepWorker_AWorkerRunStepOnlyResolvesTheTargetVariablesItReads(t *testing.T) {
	worker, client, ctx := setupTestWorker(t)
	defer client.Close()

	registry := testSecretRegistry(t, client)
	worker.secretBackends = registry

	deploy, org := createTestOrganizationStructure(t, ctx, client)
	app, err := deploy.QueryApplication().Only(ctx)
	require.NoError(t, err)
	read := createStoredSecret(t, ctx, client, registry, org, app.ID, "DB_CREDS", "hunter2")
	read.TargetVariable = "db_creds"

	row, err := client.Secret.Create().
		SetName("CLUSTER_KEY").
		SetScope(secret.ScopeApplication).
		SetBackend("tenant").
		SetBackendType("satellite-only").
		SetBackendKey("ns/name/key").
		SetOrganizationID(org.ID).
		SetApplicationID(app.ID).
		Save(ctx)
	require.NoError(t, err)
	unreadToken, err := secretref.NewToken()
	require.NoError(t, err)
	unread := secretref.DeployReference{
		Name: "CLUSTER_KEY", SecretID: row.PublicID, Scope: "application", Backend: "tenant", Token: unreadToken,
		TargetVariable: "cluster_key",
	}
	pinReferences(t, ctx, client, deploy.ID, read, unread)
	_, err = client.Deploy.UpdateOneID(deploy.ID).
		SetVariables(map[string]interface{}{"environment": "dev", "vars": map[string]interface{}{
			"db_creds": read.Token, "cluster_key": unread.Token,
		}}).
		Save(ctx)
	require.NoError(t, err)

	step := createTestDeployStep(t, ctx, client, deploy.ID, "pre", 0, "stdlib.log")
	_, err = client.DeployStep.UpdateOneID(step.ID).
		SetStepConfig(map[string]interface{}{"message": "connecting with {{ vars.db_creds }} in {{ environment }}"}).
		Save(ctx)
	require.NoError(t, err)

	assertNoErrorExceptRiverNotInitialized(t, worker.Work(ctx, createMockJob(ExecuteStepJobArgs{
		DeployID: deploy.PublicID.String(), StepID: step.PublicID.String(), HookName: "pre", StepIndex: 0,
	})))

	updated, err := client.DeployStep.Get(ctx, step.ID)
	require.NoError(t, err)
	assert.Equal(t, deploystep.StatusSuccess, updated.Status, updated.ErrorMessage)
	assert.Contains(t, updated.Output, "connecting with *** in dev")
	assert.NotContains(t, updated.Output, "hunter2")
}
