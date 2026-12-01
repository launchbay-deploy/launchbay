package queue

import (
	"context"
	"fmt"
	"launchbay/ent"
	edeploy "launchbay/ent/deploy"
	"launchbay/ent/deploystep"
	"launchbay/ent/enttest"
	"launchbay/internal/repository"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	_ "github.com/mattn/go-sqlite3"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// setupTestWorker creates a test worker with in-memory database
func setupTestWorker(t *testing.T) (*ExecuteStepWorker, *ent.Client, context.Context) {
	client := enttest.Open(t, "sqlite3", "file:ent?mode=memory&cache=shared&_fk=1")
	ctx := context.Background()

	deployRepo := repository.NewDeployRepository(client)
	deployStepRepo := repository.NewDeployStepRepository(client)
	stepTypeRegistryRepo := repository.NewStepTypeRegistryRepository(client)
	satelliteRepo := repository.NewSatelliteRepository(client)
	satelliteJobRepo := repository.NewSatelliteJobRepository(client)
	connectionRepo := repository.NewConnectionRepository(client)
	currentVersionRepo := repository.NewApplicationCurrentVersionRepository(client)

	// Create a minimal deploy completion service for tests
	deployCompletion := &MockDeployCompletion{
		client:             client,
		deployRepo:         deployRepo,
		currentVersionRepo: currentVersionRepo,
	}

	// Create deploy log repositories
	deployLogRepo := repository.NewDeployLogRepository(client)
	logLineRepo := repository.NewLogLineRepository(client)

	worker := NewExecuteStepWorker(
		deployRepo,
		deployStepRepo,
		stepTypeRegistryRepo,
		satelliteRepo,
		satelliteJobRepo,
		connectionRepo,
		deployLogRepo,
		logLineRepo,
		repository.NewSecretRepository(client),
		testSecretRegistry(t, client),
		repository.NewOrganizationBackendRepository(client),
		deployCompletion,
		"",
		"",
	)

	return worker, client, ctx
}

// createTestOrganizationStructure creates org -> appgroup -> app -> version -> deploy
func createTestOrganizationStructure(t *testing.T, ctx context.Context, client *ent.Client) (*ent.Deploy, *ent.Organization) {
	// Create organization
	org, err := client.Organization.Create().
		SetPublicID(uuid.New()).
		SetName(testOrgSlug(t)).
		SetDisplayName("Test Org").
		Save(ctx)
	require.NoError(t, err)

	// Create dimension group
	dimGroup, err := client.DimensionGroup.Create().
		SetPublicID(uuid.New()).
		SetName("test-dims").
		SetDescription("Test dimensions").
		SetConfig(map[string]interface{}{}).
		SetOrganizationID(org.ID).
		Save(ctx)
	require.NoError(t, err)

	// Create application group
	appGroup, err := client.ApplicationGroup.Create().
		SetPublicID(uuid.New()).
		SetName("Test Group").
		SetOrganizationID(org.ID).
		Save(ctx)
	require.NoError(t, err)

	// Create application
	app, err := client.Application.Create().
		SetPublicID(uuid.New()).
		SetName("Test App").
		SetApplicationgroupID(appGroup.ID).
		SetDimensiongroupID(dimGroup.ID).
		SetStepSequenceDefinition(map[string]interface{}{}).
		Save(ctx)
	require.NoError(t, err)

	// Create version
	version, err := client.Version.Create().
		SetPublicID(uuid.New()).
		SetVersion("1.0.0").
		SetApplicationID(app.ID).
		SetMetadata(map[string]interface{}{}).
		Save(ctx)
	require.NoError(t, err)

	// Create deploy
	dep, err := client.Deploy.Create().
		SetPublicID(uuid.New()).
		SetStatus("pending").
		SetTargets(map[string]string{"env": "test"}).
		SetVersionID(version.ID).
		SetApplicationID(app.ID).
		SetHookStatuses(map[string]string{}).
		SetCurrentHook("pre").
		SetCurrentStepIndex(0).
		Save(ctx)
	require.NoError(t, err)

	// Reload deploy with edges
	deployID := dep.ID
	dep, err = client.Deploy.Query().
		Where(edeploy.IDEQ(deployID)).
		WithVersion(func(vq *ent.VersionQuery) {
			vq.WithApplication(func(aq *ent.ApplicationQuery) {
				aq.WithApplicationgroup(func(agq *ent.ApplicationGroupQuery) {
					agq.WithOrganization()
				})
			})
		}).
		Only(ctx)
	require.NoError(t, err)

	return dep, org
}

// createTestDeployStep creates a deploy step for testing
func createTestDeployStep(t *testing.T, ctx context.Context, client *ent.Client, deployID int, hookName string, stepIndex int, stepType string) *ent.DeployStep {
	step, err := client.DeployStep.Create().
		SetPublicID(uuid.New()).
		SetDeployID(deployID).
		SetHookName(hookName).
		SetStepIndex(stepIndex).
		SetStepType(stepType).
		SetStepConfig(map[string]interface{}{
			"message": fmt.Sprintf("Test step %d", stepIndex),
		}).
		SetStatus(deploystep.StatusPending).
		Save(ctx)
	require.NoError(t, err)
	return step
}

// createMockJob creates a mock River job for testing
// River's Job struct embeds *rivertype.JobRow, so we need to initialize it
// to avoid nil pointer dereferences when the worker accesses fields like ID and Attempt
func createMockJob(args ExecuteStepJobArgs) *river.Job[ExecuteStepJobArgs] {
	return &river.Job[ExecuteStepJobArgs]{
		JobRow: &rivertype.JobRow{
			ID:        1,
			Attempt:   1,
			Kind:      "execute_step",
			CreatedAt: time.Now(),
		},
		Args: args,
	}
}

// assertNoErrorExceptRiverNotInitialized is a helper that allows errors about River client
// not being initialized (which is expected in unit tests), but fails on other errors
func assertNoErrorExceptRiverNotInitialized(t *testing.T, err error) {
	if err != nil && !strings.Contains(err.Error(), "river client not initialized") {
		require.NoError(t, err)
	}
}

// TestExecuteStepWorker_FirstStep_UpdatesDeployToRunning tests that the very first step
// updates the deploy status to "running" and completes the deployment
func TestExecuteStepWorker_FirstStep_UpdatesDeployToRunning(t *testing.T) {
	worker, client, ctx := setupTestWorker(t)
	defer client.Close()

	deploy, _ := createTestOrganizationStructure(t, ctx, client)
	// Create only one step so the deployment completes in this test
	step := createTestDeployStep(t, ctx, client, deploy.ID, "pre", 0, "stdlib.log")

	// Verify initial status is pending
	assert.Equal(t, edeploy.StatusPending, deploy.Status)

	job := createMockJob(ExecuteStepJobArgs{
		DeployID:  deploy.PublicID.String(),
		StepID:    step.PublicID.String(),
		HookName:  "pre",
		StepIndex: 0,
	})

	// Execute - this will process the entire deployment since there's only one step
	err := worker.Work(ctx, job)
	// Allow River client not initialized errors (expected in unit tests)
	assertNoErrorExceptRiverNotInitialized(t, err)

	// Since this is the only step and there are no execute/post steps,
	// the deployment will complete successfully
	updatedDeploy, err := client.Deploy.Get(ctx, deploy.ID)
	require.NoError(t, err)

	// The deploy should have progressed through running to success
	// because all hooks complete successfully
	assert.Equal(t, edeploy.StatusSuccess, updatedDeploy.Status)

	// Verify the step was executed successfully
	updatedStep, err := client.DeployStep.Get(ctx, step.ID)
	require.NoError(t, err)
	assert.Equal(t, deploystep.StatusSuccess, updatedStep.Status)
}

// TestExecuteStepWorker_FirstStepInHook_UpdatesHookStatus tests that the first step
// in any hook updates the hook status to "running"
func TestExecuteStepWorker_FirstStepInHook_UpdatesHookStatus(t *testing.T) {
	worker, client, ctx := setupTestWorker(t)
	defer client.Close()

	deploy, _ := createTestOrganizationStructure(t, ctx, client)

	// Set deploy to running state (not first step overall, but first in execute hook)
	deploy, err := deploy.Update().
		SetStatus("running").
		SetCurrentHook("execute").
		Save(ctx)
	require.NoError(t, err)

	// Create TWO steps so the hook doesn't complete immediately
	step1 := createTestDeployStep(t, ctx, client, deploy.ID, "execute", 0, "stdlib.log")
	step2 := createTestDeployStep(t, ctx, client, deploy.ID, "execute", 1, "stdlib.log")

	job := createMockJob(ExecuteStepJobArgs{
		DeployID:  deploy.PublicID.String(),
		StepID:    step1.PublicID.String(),
		HookName:  "execute",
		StepIndex: 0,
	})

	err = worker.Work(ctx, job)
	// This will fail with "river client not initialized" when trying to enqueue step2,
	// but that's expected and the hook status will still be set to running
	assertNoErrorExceptRiverNotInitialized(t, err)

	// Verify hook status - should be "running" because step2 hasn't been executed yet
	updatedDeploy, err := client.Deploy.Get(ctx, deploy.ID)
	require.NoError(t, err)
	assert.Equal(t, "running", updatedDeploy.HookStatuses["execute"])

	// Verify step1 completed
	updatedStep1, err := client.DeployStep.Get(ctx, step1.ID)
	require.NoError(t, err)
	assert.Equal(t, deploystep.StatusSuccess, updatedStep1.Status)

	// Verify step2 is still pending
	updatedStep2, err := client.DeployStep.Get(ctx, step2.ID)
	require.NoError(t, err)
	assert.Equal(t, deploystep.StatusPending, updatedStep2.Status)
}

// TestExecuteStepWorker_StepMarkedAsStarted tests that a step is marked as started
// when it begins execution
func TestExecuteStepWorker_StepMarkedAsStarted(t *testing.T) {
	worker, client, ctx := setupTestWorker(t)
	defer client.Close()

	deploy, _ := createTestOrganizationStructure(t, ctx, client)
	step := createTestDeployStep(t, ctx, client, deploy.ID, "pre", 0, "stdlib.log")

	job := createMockJob(ExecuteStepJobArgs{
		DeployID:  deploy.PublicID.String(),
		StepID:    step.PublicID.String(),
		HookName:  "pre",
		StepIndex: 0,
	})

	err := worker.Work(ctx, job)
	assertNoErrorExceptRiverNotInitialized(t, err)

	// Verify step is marked as success (stdlib.log completes immediately)
	updatedStep, err := client.DeployStep.Get(ctx, step.ID)
	require.NoError(t, err)
	assert.Equal(t, deploystep.StatusSuccess, updatedStep.Status)
	assert.NotNil(t, updatedStep.StartedAt)
	assert.NotNil(t, updatedStep.CompletedAt)
}

// TestExecuteStepWorker_StepSuccess_EnqueuesNextStep tests that when a step succeeds,
// the next step in the same hook is enqueued
func TestExecuteStepWorker_StepSuccess_EnqueuesNextStep(t *testing.T) {
	worker, client, ctx := setupTestWorker(t)
	defer client.Close()

	deploy, _ := createTestOrganizationStructure(t, ctx, client)

	// Create two steps in the same hook
	step1 := createTestDeployStep(t, ctx, client, deploy.ID, "pre", 0, "stdlib.log")
	step2 := createTestDeployStep(t, ctx, client, deploy.ID, "pre", 1, "stdlib.log")

	job := createMockJob(ExecuteStepJobArgs{
		DeployID:  deploy.PublicID.String(),
		StepID:    step1.PublicID.String(),
		HookName:  "pre",
		StepIndex: 0,
	})

	err := worker.Work(ctx, job)
	assertNoErrorExceptRiverNotInitialized(t, err)

	// Verify first step completed
	updatedStep1, err := client.DeployStep.Get(ctx, step1.ID)
	require.NoError(t, err)
	assert.Equal(t, deploystep.StatusSuccess, updatedStep1.Status)

	// Verify deploy's current step index was updated
	updatedDeploy, err := client.Deploy.Get(ctx, deploy.ID)
	require.NoError(t, err)
	assert.Equal(t, 1, updatedDeploy.CurrentStepIndex)

	// Note: We can't directly verify the job was enqueued without River integration,
	// but we verified the logic would trigger it
	_ = step2 // Suppress unused warning
}

// TestExecuteStepWorker_HookComplete_EnqueuesNextHook tests that when a hook completes,
// the first step of the next hook is enqueued
func TestExecuteStepWorker_HookComplete_EnqueuesNextHook(t *testing.T) {
	worker, client, ctx := setupTestWorker(t)
	defer client.Close()

	deploy, _ := createTestOrganizationStructure(t, ctx, client)

	// Create last step in pre hook
	preStep := createTestDeployStep(t, ctx, client, deploy.ID, "pre", 0, "stdlib.log")

	// Create first step in execute hook
	executeStep := createTestDeployStep(t, ctx, client, deploy.ID, "execute", 0, "stdlib.log")

	job := createMockJob(ExecuteStepJobArgs{
		DeployID:  deploy.PublicID.String(),
		StepID:    preStep.PublicID.String(),
		HookName:  "pre",
		StepIndex: 0,
	})

	err := worker.Work(ctx, job)
	assertNoErrorExceptRiverNotInitialized(t, err)

	// Verify pre hook marked as success
	updatedDeploy, err := client.Deploy.Get(ctx, deploy.ID)
	require.NoError(t, err)
	assert.Equal(t, string(edeploy.StatusSuccess), updatedDeploy.HookStatuses["pre"])
	assert.Equal(t, string(edeploy.StatusRunning), updatedDeploy.HookStatuses["execute"])
	assert.Equal(t, "execute", updatedDeploy.CurrentHook)
	assert.Equal(t, 0, updatedDeploy.CurrentStepIndex)

	_ = executeStep // Suppress unused warning
}

// TestExecuteStepWorker_StepFailure_EnqueuesOnFailureHook tests that when a step fails,
// the onFailure hook is enqueued
func TestExecuteStepWorker_StepFailure_EnqueuesOnFailureHook(t *testing.T) {
	worker, client, ctx := setupTestWorker(t)
	defer client.Close()

	deploy, _ := createTestOrganizationStructure(t, ctx, client)

	// Create a step that will fail (missing required config)
	failingStep := createTestDeployStep(t, ctx, client, deploy.ID, "pre", 0, "stdlib.log")
	failingStep, err := failingStep.Update().
		SetStepConfig(map[string]interface{}{}).
		Save(ctx)
	require.NoError(t, err)

	// Create onFailure step
	onFailureStep := createTestDeployStep(t, ctx, client, deploy.ID, "onFailure", 0, "stdlib.log")

	job := createMockJob(ExecuteStepJobArgs{
		DeployID:  deploy.PublicID.String(),
		StepID:    failingStep.PublicID.String(),
		HookName:  "pre",
		StepIndex: 0,
	})

	err = worker.Work(ctx, job)
	assertNoErrorExceptRiverNotInitialized(t, err)

	// Verify step failed
	updatedStep, err := client.DeployStep.Get(ctx, failingStep.ID)
	require.NoError(t, err)
	assert.Equal(t, deploystep.StatusFailure, updatedStep.Status)

	// Verify hook status
	updatedDeploy, err := client.Deploy.Get(ctx, deploy.ID)
	require.NoError(t, err)
	assert.Equal(t, string(edeploy.StatusFailure), updatedDeploy.HookStatuses["pre"])
	assert.Equal(t, string(edeploy.StatusRunning), updatedDeploy.HookStatuses["onFailure"])
	assert.Equal(t, "onFailure", updatedDeploy.CurrentHook)

	_ = onFailureStep // Suppress unused warning
}

// TestExecuteStepWorker_StepFailure_NoOnFailureHook tests that when a step fails
// and there's no onFailure hook, the deploy is marked as failed
func TestExecuteStepWorker_StepFailure_NoOnFailureHook(t *testing.T) {
	worker, client, ctx := setupTestWorker(t)
	defer client.Close()

	deploy, _ := createTestOrganizationStructure(t, ctx, client)

	// Create a step that will fail (stdlib.log without message config will fail)
	failingStep := createTestDeployStep(t, ctx, client, deploy.ID, "pre", 0, "stdlib.log")
	failingStep, err := failingStep.Update().
		SetStepConfig(map[string]interface{}{}).
		Save(ctx)
	require.NoError(t, err)

	// No onFailure steps - this is the key to this test

	job := createMockJob(ExecuteStepJobArgs{
		DeployID:  deploy.PublicID.String(),
		StepID:    failingStep.PublicID.String(),
		HookName:  "pre",
		StepIndex: 0,
	})

	err = worker.Work(ctx, job)
	// When there's no onFailure hook, the worker completes synchronously
	// and marks the deploy as failed
	assertNoErrorExceptRiverNotInitialized(t, err)

	// Verify step marked as failure
	updatedStep, err := client.DeployStep.Get(ctx, failingStep.ID)
	require.NoError(t, err)
	assert.Equal(t, deploystep.StatusFailure, updatedStep.Status)

	// Verify deploy marked as failure
	updatedDeploy, err := client.Deploy.Get(ctx, deploy.ID)
	require.NoError(t, err)
	assert.Equal(t, edeploy.StatusFailure, updatedDeploy.Status)
	assert.Equal(t, "skipped", updatedDeploy.HookStatuses["onFailure"])
	// A deploy that has ended has a finish time, or its duration never stops.
	assert.False(t, updatedDeploy.Finished.IsZero(), "a failed deploy must record when it finished")
}

// TestExecuteStepWorker_ExecuteSucceeds_SkipsOnFailure tests that when the execute
// hook completes successfully, onFailure is skipped
func TestExecuteStepWorker_ExecuteSucceeds_SkipsOnFailure(t *testing.T) {
	worker, client, ctx := setupTestWorker(t)
	defer client.Close()

	deploy, _ := createTestOrganizationStructure(t, ctx, client)

	// Create execute step
	executeStep := createTestDeployStep(t, ctx, client, deploy.ID, "execute", 0, "stdlib.log")

	// Create onFailure step
	onFailureStep := createTestDeployStep(t, ctx, client, deploy.ID, "onFailure", 0, "stdlib.log")

	// Create post step
	postStep := createTestDeployStep(t, ctx, client, deploy.ID, "post", 0, "stdlib.log")

	// Set deploy to running with execute hook
	deploy, err := deploy.Update().
		SetStatus("running").
		SetCurrentHook("execute").
		SetHookStatuses(map[string]string{"pre": "success"}).
		Save(ctx)
	require.NoError(t, err)

	job := createMockJob(ExecuteStepJobArgs{
		DeployID:  deploy.PublicID.String(),
		StepID:    executeStep.PublicID.String(),
		HookName:  "execute",
		StepIndex: 0,
	})

	err = worker.Work(ctx, job)
	assertNoErrorExceptRiverNotInitialized(t, err)

	// Verify onFailure marked as skipped
	updatedDeploy, err := client.Deploy.Get(ctx, deploy.ID)
	require.NoError(t, err)
	assert.Equal(t, string(edeploy.StatusSuccess), updatedDeploy.HookStatuses["execute"])
	assert.Equal(t, "skipped", updatedDeploy.HookStatuses["onFailure"])

	// Verify onFailure step marked as skipped
	updatedOnFailureStep, err := client.DeployStep.Get(ctx, onFailureStep.ID)
	require.NoError(t, err)
	assert.Equal(t, deploystep.StatusSkipped, updatedOnFailureStep.Status)

	// Verify post hook is running
	assert.Equal(t, string(edeploy.StatusRunning), updatedDeploy.HookStatuses["post"])

	_ = postStep // Suppress unused warning
}

// TestExecuteStepWorker_PostCompletes_MarksDeploySuccess tests that when the post
// hook completes, the deploy is marked as successful
func TestExecuteStepWorker_PostCompletes_MarksDeploySuccess(t *testing.T) {
	worker, client, ctx := setupTestWorker(t)
	defer client.Close()

	deploy, _ := createTestOrganizationStructure(t, ctx, client)

	// Create ONLY ONE post step - when it completes, the entire deploy completes
	postStep := createTestDeployStep(t, ctx, client, deploy.ID, "post", 0, "stdlib.log")

	// Set deploy to running with post hook as the current hook
	deploy, err := deploy.Update().
		SetStatus("running").
		SetCurrentHook("post").
		SetHookStatuses(map[string]string{
			"pre":       "success",
			"execute":   "success",
			"onFailure": "skipped",
		}).
		Save(ctx)
	require.NoError(t, err)

	job := createMockJob(ExecuteStepJobArgs{
		DeployID:  deploy.PublicID.String(),
		StepID:    postStep.PublicID.String(),
		HookName:  "post",
		StepIndex: 0,
	})

	err = worker.Work(ctx, job)
	// This will complete synchronously since it's the last step in the last hook
	assertNoErrorExceptRiverNotInitialized(t, err)

	// Verify step completed
	updatedStep, err := client.DeployStep.Get(ctx, postStep.ID)
	require.NoError(t, err)
	assert.Equal(t, deploystep.StatusSuccess, updatedStep.Status)

	// Verify deploy marked as success
	updatedDeploy, err := client.Deploy.Get(ctx, deploy.ID)
	require.NoError(t, err)
	assert.Equal(t, edeploy.StatusSuccess, updatedDeploy.Status)
	assert.Equal(t, string(edeploy.StatusSuccess), updatedDeploy.HookStatuses["post"])
}

// TestExecuteStepWorker_OnFailureCompletes_MarksDeployFailure tests that when the
// onFailure hook completes, the deploy is marked as failed (even though onFailure succeeded)
func TestExecuteStepWorker_OnFailureCompletes_MarksDeployFailure(t *testing.T) {
	worker, client, ctx := setupTestWorker(t)
	defer client.Close()

	deploy, _ := createTestOrganizationStructure(t, ctx, client)

	// Create ONLY ONE onFailure step - when it completes, the deploy completes as failed
	onFailureStep := createTestDeployStep(t, ctx, client, deploy.ID, "onFailure", 0, "stdlib.log")

	// Set deploy to running with onFailure hook as the current hook
	deploy, err := deploy.Update().
		SetStatus("running").
		SetCurrentHook("onFailure").
		SetHookStatuses(map[string]string{
			"pre": "failure",
		}).
		Save(ctx)
	require.NoError(t, err)

	job := createMockJob(ExecuteStepJobArgs{
		DeployID:  deploy.PublicID.String(),
		StepID:    onFailureStep.PublicID.String(),
		HookName:  "onFailure",
		StepIndex: 0,
	})

	err = worker.Work(ctx, job)
	// This will complete synchronously since it's the last step in the onFailure hook
	assertNoErrorExceptRiverNotInitialized(t, err)

	// Verify step completed successfully
	updatedStep, err := client.DeployStep.Get(ctx, onFailureStep.ID)
	require.NoError(t, err)
	assert.Equal(t, deploystep.StatusSuccess, updatedStep.Status)

	// Verify deploy marked as failure (onFailure succeeded, but deploy still failed)
	updatedDeploy, err := client.Deploy.Get(ctx, deploy.ID)
	require.NoError(t, err)
	assert.Equal(t, edeploy.StatusFailure, updatedDeploy.Status)
	assert.Equal(t, string(edeploy.StatusSuccess), updatedDeploy.HookStatuses["onFailure"])
	assert.False(t, updatedDeploy.Finished.IsZero(), "a failed deploy must record when it finished")
}

// TestExecuteStepWorker_EmptyHook_SkipsToNext tests that when a hook has no steps,
// it's skipped and the next hook is processed
func TestExecuteStepWorker_EmptyHook_SkipsToNext(t *testing.T) {
	worker, client, ctx := setupTestWorker(t)
	defer client.Close()

	deploy, _ := createTestOrganizationStructure(t, ctx, client)

	// Create only pre and post steps (execute is empty)
	// Create TWO post steps so we can observe the intermediate state
	preStep := createTestDeployStep(t, ctx, client, deploy.ID, "pre", 0, "stdlib.log")
	postStep1 := createTestDeployStep(t, ctx, client, deploy.ID, "post", 0, "stdlib.log")
	postStep2 := createTestDeployStep(t, ctx, client, deploy.ID, "post", 1, "stdlib.log")

	job := createMockJob(ExecuteStepJobArgs{
		DeployID:  deploy.PublicID.String(),
		StepID:    preStep.PublicID.String(),
		HookName:  "pre",
		StepIndex: 0,
	})

	err := worker.Work(ctx, job)
	// Will fail when trying to enqueue postStep1 due to River not initialized
	assertNoErrorExceptRiverNotInitialized(t, err)

	// Verify pre step completed
	updatedPreStep, err := client.DeployStep.Get(ctx, preStep.ID)
	require.NoError(t, err)
	assert.Equal(t, deploystep.StatusSuccess, updatedPreStep.Status)

	// Verify execute was transitioned through (marked as skipped since it had 0 steps)
	// An empty hook gets marked as "skipped" because it has no steps to execute
	updatedDeploy, err := client.Deploy.Get(ctx, deploy.ID)
	require.NoError(t, err)
	assert.Equal(t, string(edeploy.StatusSuccess), updatedDeploy.HookStatuses["pre"])
	assert.Equal(t, "skipped", updatedDeploy.HookStatuses["execute"])
	assert.Equal(t, string(edeploy.StatusRunning), updatedDeploy.HookStatuses["post"])
	assert.Equal(t, "post", updatedDeploy.CurrentHook)

	_ = postStep1 // Suppress unused warning
	_ = postStep2 // Suppress unused warning
}

// TestExecuteStepWorker_WaitStep_UsesJobSnooze tests that wait steps use JobSnooze
// to reschedule execution
func TestExecuteStepWorker_WaitStep_UsesJobSnooze(t *testing.T) {
	worker, client, ctx := setupTestWorker(t)
	defer client.Close()

	deploy, _ := createTestOrganizationStructure(t, ctx, client)

	// Create wait step
	waitStep := createTestDeployStep(t, ctx, client, deploy.ID, "pre", 0, "stdlib.wait")
	waitStep, err := waitStep.Update().
		SetStepConfig(map[string]interface{}{
			"waitTimeSecs": 5,
		}).
		Save(ctx)
	require.NoError(t, err)

	job := createMockJob(ExecuteStepJobArgs{
		DeployID:  deploy.PublicID.String(),
		StepID:    waitStep.PublicID.String(),
		HookName:  "pre",
		StepIndex: 0,
	})

	err = worker.Work(ctx, job)

	// Should return JobSnooze error
	require.Error(t, err)
	// Check if the error is a JobSnooze error by checking the error message
	// river.JobSnoozeError is a struct, not an error interface type
	assert.Contains(t, err.Error(), "Snooze")

	// Verify step is still running
	updatedStep, err := client.DeployStep.Get(ctx, waitStep.ID)
	require.NoError(t, err)
	assert.Equal(t, deploystep.StatusRunning, updatedStep.Status)
}

// TestExecuteStepWorker_WaitStep_RetryAfterSnooze tests that when a wait step
// is retried after snoozing, it completes successfully
func TestExecuteStepWorker_WaitStep_RetryAfterSnooze(t *testing.T) {
	worker, client, ctx := setupTestWorker(t)
	defer client.Close()

	deploy, _ := createTestOrganizationStructure(t, ctx, client)

	// Create wait step that's already running (simulating retry)
	waitStep := createTestDeployStep(t, ctx, client, deploy.ID, "pre", 0, "stdlib.wait")
	waitStep, err := waitStep.Update().
		SetStepConfig(map[string]interface{}{
			"waitTimeSecs": 5,
		}).
		SetStatus(deploystep.StatusRunning).
		SetStartedAt(time.Now()).
		Save(ctx)
	require.NoError(t, err)

	job := createMockJob(ExecuteStepJobArgs{
		DeployID:  deploy.PublicID.String(),
		StepID:    waitStep.PublicID.String(),
		HookName:  "pre",
		StepIndex: 0,
	})

	err = worker.Work(ctx, job)
	assertNoErrorExceptRiverNotInitialized(t, err)

	// Verify step completed
	updatedStep, err := client.DeployStep.Get(ctx, waitStep.ID)
	require.NoError(t, err)
	assert.Equal(t, deploystep.StatusSuccess, updatedStep.Status)
	assert.Contains(t, updatedStep.Output, "Waited for 5 seconds")
}

// TestExecuteStepWorker_InvalidDeployID tests error handling for invalid deploy ID
func TestExecuteStepWorker_InvalidDeployID(t *testing.T) {
	worker, client, ctx := setupTestWorker(t)
	defer client.Close()

	job := createMockJob(ExecuteStepJobArgs{
		DeployID:  "invalid-uuid",
		StepID:    uuid.New().String(),
		HookName:  "pre",
		StepIndex: 0,
	})

	err := worker.Work(ctx, job)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "failed to parse deploy ID")
}

// TestExecuteStepWorker_InvalidStepID tests error handling for invalid step ID
func TestExecuteStepWorker_InvalidStepID(t *testing.T) {
	worker, client, ctx := setupTestWorker(t)
	defer client.Close()

	deploy, _ := createTestOrganizationStructure(t, ctx, client)

	job := createMockJob(ExecuteStepJobArgs{
		DeployID:  deploy.PublicID.String(),
		StepID:    "invalid-uuid",
		HookName:  "pre",
		StepIndex: 0,
	})

	err := worker.Work(ctx, job)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "failed to parse step ID")
}

// TestExecuteStepWorker_DeployNotFound tests error handling when deploy doesn't exist
func TestExecuteStepWorker_DeployNotFound(t *testing.T) {
	worker, client, ctx := setupTestWorker(t)
	defer client.Close()

	job := createMockJob(ExecuteStepJobArgs{
		DeployID:  uuid.New().String(),
		StepID:    uuid.New().String(),
		HookName:  "pre",
		StepIndex: 0,
	})

	err := worker.Work(ctx, job)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "failed to get deploy")
}

// TestExecuteStepWorker_StepNotFound tests error handling when step doesn't exist
func TestExecuteStepWorker_StepNotFound(t *testing.T) {
	worker, client, ctx := setupTestWorker(t)
	defer client.Close()

	deploy, _ := createTestOrganizationStructure(t, ctx, client)

	job := createMockJob(ExecuteStepJobArgs{
		DeployID:  deploy.PublicID.String(),
		StepID:    uuid.New().String(),
		HookName:  "pre",
		StepIndex: 0,
	})

	err := worker.Work(ctx, job)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "failed to get step")
}

// createTestSatelliteJob creates a satellite job for testing
func createTestSatelliteJob(t *testing.T, ctx context.Context, client *ent.Client, satelliteID, deployID, stepID, orgID int, status string) *ent.SatelliteJob {
	job, err := client.SatelliteJob.Create().
		SetPublicID(uuid.New()).
		SetSatelliteID(satelliteID).
		SetDeployID(deployID).
		SetDeployStepID(stepID).
		SetOrganizationID(orgID).
		SetStatus(status).
		SetJobType("kubernetes_pod").
		SetJobConfig(map[string]interface{}{}).
		Save(ctx)
	require.NoError(t, err)
	return job
}

// createTestExternalStepType creates a step type registry entry for external execution
func createTestExternalStepType(t *testing.T, ctx context.Context, client *ent.Client, orgID int) {
	_, err := client.StepTypeRegistry.Create().
		SetPublicID(uuid.New()).
		SetName("external.step").
		SetVersion("v1").
		SetType("run_kubernetes_pod_v1").
		SetInputDefinition([]map[string]interface{}{}).
		SetSpec(map[string]interface{}{
			"pod_spec": map[string]interface{}{
				"containers": []map[string]interface{}{
					{
						"name":  "test",
						"image": "alpine:latest",
					},
				},
			},
		}).
		SetOrganizationID(orgID).
		Save(ctx)
	require.NoError(t, err)
}

// TestExecuteStepWorker_SatelliteJobTimeout_MarksStepAsFailed tests that when a satellite job
// times out, the step is marked as failed and the deploy failure is handled properly
func TestExecuteStepWorker_SatelliteJobTimeout_MarksStepAsFailed(t *testing.T) {
	worker, client, ctx := setupTestWorker(t)
	defer client.Close()

	deploy, org := createTestOrganizationStructure(t, ctx, client)

	// Create step type registry entry for external step
	createTestExternalStepType(t, ctx, client, org.ID)

	// Set deploy to running
	deploy, err := deploy.Update().
		SetStatus("running").
		SetCurrentHook("execute").
		SetHookStatuses(map[string]string{"pre": "success"}).
		Save(ctx)
	require.NoError(t, err)

	// Create an execute step that is already running (simulating satellite execution in progress)
	step := createTestDeployStep(t, ctx, client, deploy.ID, "execute", 0, "external.step")
	step, err = step.Update().
		SetStatus(deploystep.StatusRunning).
		SetStartedAt(time.Now()).
		Save(ctx)
	require.NoError(t, err)

	// Create satellite with matching targets
	satellite := createTestSatellite(t, ctx, client, org.ID, "test-satellite", true, map[string][]string{"env": {"test"}})

	// Create satellite job with "timeout" status (simulating a timed out pod execution)
	satelliteJob := createTestSatelliteJob(t, ctx, client, satellite.ID, deploy.ID, step.ID, org.ID, "timeout")
	_, err = satelliteJob.Update().
		SetResultError("pod execution timed out after 5m0s").
		Save(ctx)
	require.NoError(t, err)

	job := createMockJob(ExecuteStepJobArgs{
		DeployID:  deploy.PublicID.String(),
		StepID:    step.PublicID.String(),
		HookName:  "execute",
		StepIndex: 0,
	})

	// Execute the worker - it should detect the timeout status and handle it as a failure
	err = worker.Work(ctx, job)
	assertNoErrorExceptRiverNotInitialized(t, err)

	// Verify the step is marked as failed
	updatedStep, err := client.DeployStep.Get(ctx, step.ID)
	require.NoError(t, err)
	assert.Equal(t, deploystep.StatusFailure, updatedStep.Status, "step should be marked as failure when satellite job times out")

	// Verify deploy hook status is set to failure
	updatedDeploy, err := client.Deploy.Get(ctx, deploy.ID)
	require.NoError(t, err)
	assert.Equal(t, "failure", updatedDeploy.HookStatuses["execute"], "execute hook should be marked as failure")
}

// TestExecuteStepWorker_SatelliteJobFailed_MarksStepAsFailed tests that when a satellite job
// fails, the step is marked as failed (baseline test to compare with timeout)
func TestExecuteStepWorker_SatelliteJobFailed_MarksStepAsFailed(t *testing.T) {
	worker, client, ctx := setupTestWorker(t)
	defer client.Close()

	deploy, org := createTestOrganizationStructure(t, ctx, client)

	// Create step type registry entry for external step
	createTestExternalStepType(t, ctx, client, org.ID)

	// Set deploy to running
	deploy, err := deploy.Update().
		SetStatus("running").
		SetCurrentHook("execute").
		SetHookStatuses(map[string]string{"pre": "success"}).
		Save(ctx)
	require.NoError(t, err)

	// Create an execute step that is already running
	step := createTestDeployStep(t, ctx, client, deploy.ID, "execute", 0, "external.step")
	step, err = step.Update().
		SetStatus(deploystep.StatusRunning).
		SetStartedAt(time.Now()).
		Save(ctx)
	require.NoError(t, err)

	// Create satellite with matching targets
	satellite := createTestSatellite(t, ctx, client, org.ID, "test-satellite", true, map[string][]string{"env": {"test"}})

	// Create satellite job with "failed" status
	satelliteJob := createTestSatelliteJob(t, ctx, client, satellite.ID, deploy.ID, step.ID, org.ID, "failed")
	_, err = satelliteJob.Update().
		SetResultError("container exited with code 1").
		Save(ctx)
	require.NoError(t, err)

	job := createMockJob(ExecuteStepJobArgs{
		DeployID:  deploy.PublicID.String(),
		StepID:    step.PublicID.String(),
		HookName:  "execute",
		StepIndex: 0,
	})

	err = worker.Work(ctx, job)
	assertNoErrorExceptRiverNotInitialized(t, err)

	// Verify the step is marked as failed
	updatedStep, err := client.DeployStep.Get(ctx, step.ID)
	require.NoError(t, err)
	assert.Equal(t, deploystep.StatusFailure, updatedStep.Status, "step should be marked as failure when satellite job fails")
}

// TestExecuteStepWorker_SatelliteJobCompleted_MarksStepAsSuccess tests that when a satellite job
// completes successfully, the step is marked as success
func TestExecuteStepWorker_SatelliteJobCompleted_MarksStepAsSuccess(t *testing.T) {
	worker, client, ctx := setupTestWorker(t)
	defer client.Close()

	deploy, org := createTestOrganizationStructure(t, ctx, client)

	// Create step type registry entry for external step
	createTestExternalStepType(t, ctx, client, org.ID)

	// Set deploy to running
	deploy, err := deploy.Update().
		SetStatus("running").
		SetCurrentHook("execute").
		SetHookStatuses(map[string]string{"pre": "success"}).
		Save(ctx)
	require.NoError(t, err)

	// Create an execute step that is already running
	step := createTestDeployStep(t, ctx, client, deploy.ID, "execute", 0, "external.step")
	step, err = step.Update().
		SetStatus(deploystep.StatusRunning).
		SetStartedAt(time.Now()).
		Save(ctx)
	require.NoError(t, err)

	// Create satellite with matching targets
	satellite := createTestSatellite(t, ctx, client, org.ID, "test-satellite", true, map[string][]string{"env": {"test"}})

	// Create satellite job with "completed" status
	satelliteJob := createTestSatelliteJob(t, ctx, client, satellite.ID, deploy.ID, step.ID, org.ID, "completed")
	_, err = satelliteJob.Update().
		SetResultOutput("Job completed successfully").
		Save(ctx)
	require.NoError(t, err)

	job := createMockJob(ExecuteStepJobArgs{
		DeployID:  deploy.PublicID.String(),
		StepID:    step.PublicID.String(),
		HookName:  "execute",
		StepIndex: 0,
	})

	err = worker.Work(ctx, job)
	assertNoErrorExceptRiverNotInitialized(t, err)

	// Verify the step is marked as success
	updatedStep, err := client.DeployStep.Get(ctx, step.ID)
	require.NoError(t, err)
	assert.Equal(t, deploystep.StatusSuccess, updatedStep.Status, "step should be marked as success when satellite job completes")
}

// TestExecuteStepWorker_TemplateVariables tests that template variables are passed
// to the step executor
func TestExecuteStepWorker_TemplateVariables(t *testing.T) {
	worker, client, ctx := setupTestWorker(t)
	defer client.Close()

	deploy, _ := createTestOrganizationStructure(t, ctx, client)

	// Add variables to deploy
	variables := map[string]interface{}{
		"environment": "production",
		"version":     "1.0.0",
	}
	deploy, err := deploy.Update().
		SetVariables(variables).
		Save(ctx)
	require.NoError(t, err)

	// Create step with template in config
	step := createTestDeployStep(t, ctx, client, deploy.ID, "pre", 0, "stdlib.log")
	step, err = step.Update().
		SetStepConfig(map[string]interface{}{
			"message": "Deploying {{ version }} to {{ environment }}",
		}).
		Save(ctx)
	require.NoError(t, err)

	job := createMockJob(ExecuteStepJobArgs{
		DeployID:  deploy.PublicID.String(),
		StepID:    step.PublicID.String(),
		HookName:  "pre",
		StepIndex: 0,
	})

	err = worker.Work(ctx, job)
	assertNoErrorExceptRiverNotInitialized(t, err)

	// Verify step completed with rendered template
	updatedStep, err := client.DeployStep.Get(ctx, step.ID)
	require.NoError(t, err)
	assert.Equal(t, deploystep.StatusSuccess, updatedStep.Status)
	assert.Contains(t, updatedStep.Output, "1.0.0")
	assert.Contains(t, updatedStep.Output, "production")
}
