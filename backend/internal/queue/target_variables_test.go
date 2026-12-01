package queue

import (
	"testing"

	"launchbay/ent/deploystep"
	"launchbay/ent/satellitejob"
	"launchbay/internal/targetvar"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Target variables are resolved when a deploy is created and kept in its
// variables under targetvar.Namespace. These check that both ways a step runs
// read them from there, after the deploy has been through the database.

func TestExecuteStepWorker_AWorkerRunStepReadsTargetVariables(t *testing.T) {
	worker, client, ctx := setupTestWorker(t)
	defer client.Close()

	deploy, _ := createTestOrganizationStructure(t, ctx, client)
	deploy, err := deploy.Update().
		SetVariables(map[string]interface{}{
			"environment":       "production",
			targetvar.Namespace: map[string]string{"target_server": "prod-server"},
		}).
		Save(ctx)
	require.NoError(t, err)

	step := createTestDeployStep(t, ctx, client, deploy.ID, "pre", 0, "stdlib.log")
	_, err = step.Update().
		SetStepConfig(map[string]interface{}{
			"message": "Deploying to {{ vars.target_server }} in {{ environment }}",
		}).
		Save(ctx)
	require.NoError(t, err)

	job := createMockJob(ExecuteStepJobArgs{
		DeployID: deploy.PublicID.String(), StepID: step.PublicID.String(), HookName: "pre", StepIndex: 0,
	})
	assertNoErrorExceptRiverNotInitialized(t, worker.Work(ctx, job))

	updated, err := client.DeployStep.Get(ctx, step.ID)
	require.NoError(t, err)
	assert.Equal(t, deploystep.StatusSuccess, updated.Status)
	assert.Contains(t, updated.Output, "Deploying to prod-server in production")
}

func TestExecuteStepWorker_AnSatelliteRunStepReadsTargetVariables(t *testing.T) {
	worker, client, ctx := setupTestWorker(t)
	defer client.Close()

	deploy, org := createTestOrganizationStructure(t, ctx, client)
	deploy, err := deploy.Update().
		SetVariables(map[string]interface{}{
			targetvar.Namespace: map[string]string{"target_server": "prod-server"},
		}).
		SetStatus("running").SetCurrentHook("execute").
		Save(ctx)
	require.NoError(t, err)

	_, err = client.StepTypeRegistry.Create().
		SetPublicID(uuid.New()).
		SetName("registry.docker").
		SetVersion("v1").
		SetType("RunDockerContainerV1").
		SetInputDefinition([]map[string]interface{}{
			{"name": "server", "type": "string", "required": true},
		}).
		SetSpec(map[string]interface{}{"dockerImage": "alpine:3"}).
		SetOrganizationID(org.ID).
		Save(ctx)
	require.NoError(t, err)
	createTestSatellite(t, ctx, client, org.ID, "satellite", true, map[string][]string{"env": {"test"}})

	step := createTestDeployStep(t, ctx, client, deploy.ID, "execute", 0, "registry.docker")
	_, err = client.DeployStep.UpdateOneID(step.ID).
		SetStepConfig(map[string]interface{}{"server": "{{ vars.target_server }}"}).
		Save(ctx)
	require.NoError(t, err)

	job := createMockJob(ExecuteStepJobArgs{
		DeployID: deploy.PublicID.String(), StepID: step.PublicID.String(), HookName: "execute", StepIndex: 0,
	})
	// Dispatch fails at the broadcast because there is no NATS in tests; the
	// satellite job row, carrying what the satellite is sent, is written before that.
	_ = worker.Work(ctx, job)

	satelliteJobs, err := client.SatelliteJob.Query().Where(satellitejob.DeployID(deploy.ID)).All(ctx)
	require.NoError(t, err)
	require.Len(t, satelliteJobs, 1, "the step was dispatched as a satellite job")

	env, _ := satelliteJobs[0].JobConfig["environment"].(map[string]interface{})
	assert.Equal(t, "prod-server", env["SERVER"], "the value is rendered before the satellite gets the job")
}
