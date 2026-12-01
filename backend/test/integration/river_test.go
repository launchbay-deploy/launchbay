package integration

import (
	"context"
	"launchbay/ent"
	"launchbay/ent/deploy"
	"launchbay/ent/deploystep"
	"launchbay/internal/execution"
	"launchbay/internal/queue"
	"launchbay/internal/repository"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// mockStepSequenceValidator is a mock validator for tests
type mockStepSequenceValidator struct{}

func (m *mockStepSequenceValidator) ValidateStepSequenceDefinition(ctx context.Context, orgPublicID uuid.UUID, stepSeqDef map[string]interface{}) error {
	// Always return success in tests
	return nil
}

// waitForDeployToFinish polls until the deploy reaches a final status and
// returns it, failing the test if it has not within timeout. The workers write
// hook and step statuses before the final deploy status, so everything a test
// asserts on is in place once this returns.
func waitForDeployToFinish(t *testing.T, ctx context.Context, client *ent.Client, publicID uuid.UUID, timeout time.Duration) *ent.Deploy {
	t.Helper()

	deadline := time.Now().Add(timeout)
	for {
		d, err := client.Deploy.Query().Where(deploy.PublicIDEQ(publicID)).Only(ctx)
		require.NoError(t, err)

		switch d.Status {
		case deploy.StatusSuccess, deploy.StatusFailure, deploy.StatusCancelled:
			return d
		}

		if time.Now().After(deadline) {
			t.Fatalf("timeout waiting for deploy to finish: still %q after %s", d.Status, timeout)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func TestRiverJobInsertion(t *testing.T) {
	// Setup test databases (both Ent and River)
	entClient, riverCleanup := SetupTestDatabases(t)
	defer riverCleanup()

	ctx := context.Background()

	// Create test organization
	org, err := entClient.Organization.Create().
		SetPublicID(uuid.New()).
		SetName("test-org").
		SetDisplayName("Test Org").
		Save(ctx)
	require.NoError(t, err)

	// Create dimension group
	dimGroup, err := entClient.DimensionGroup.Create().
		SetPublicID(uuid.New()).
		SetName("test-dims").
		SetDescription("Test dimensions").
		SetConfig(map[string]interface{}{}).
		SetOrganizationID(org.ID).
		Save(ctx)
	require.NoError(t, err)

	// Create application group
	appGroup, err := entClient.ApplicationGroup.Create().
		SetPublicID(uuid.New()).
		SetName("test-app-group").
		SetOrganizationID(org.ID).
		Save(ctx)
	require.NoError(t, err)

	// Create application with step sequence (new format)
	stepSeq := map[string]interface{}{
		"type": "StepSequence/v1",
		"name": "test-deploy",
		"spec": map[string]interface{}{
			"deploy": map[string]interface{}{
				"hooks": map[string]interface{}{
					"execute": map[string]interface{}{
						"steps": []map[string]interface{}{
							{
								"name": "log message",
								"type": "stdlib.log",
								"spec": map[string]interface{}{
									"message": "Test deploy",
								},
							},
						},
					},
				},
			},
		},
	}

	app, err := entClient.Application.Create().
		SetPublicID(uuid.New()).
		SetName("test-app").
		SetApplicationgroupID(appGroup.ID).
		SetDimensiongroupID(dimGroup.ID).
		SetStepSequenceDefinition(stepSeq).
		Save(ctx)
	require.NoError(t, err)

	// Create version
	version, err := entClient.Version.Create().
		SetPublicID(uuid.New()).
		SetVersion("1.0.0").
		SetApplicationID(app.ID).
		SetMetadata(map[string]interface{}{}).
		Save(ctx)
	require.NoError(t, err)

	// Create deploy
	deployRepo := repository.NewDeployRepository(entClient)
	targets := map[string]string{"env": "test"}
	variables := map[string]any{"env": "test"}
	dep, err := deployRepo.Create(ctx, app.QueryDimensiongroup().OnlyX(ctx), targets, nil, variables, nil, version.ID, app.ID, repository.DeployCreatedBy{}, nil, nil)
	require.NoError(t, err)

	t.Run("Insert InitializeDeployJob", func(t *testing.T) {
		// Insert job using client-only River client
		err := queue.InsertInitializeDeployJob(ctx, dep.PublicID.String())
		require.NoError(t, err, "should insert initialize deploy job")

		// Verify job was inserted by querying River database
		stats, err := queue.GetDeployJobStats(ctx)
		require.NoError(t, err)
		assert.Greater(t, stats.Pending, int64(0), "should have at least one pending job")
	})
}

func TestRiverWorkerProcessing(t *testing.T) {
	// Setup test databases (both Ent and River)
	entClient, riverCleanup := SetupTestDatabases(t)
	defer riverCleanup()

	ctx := context.Background()

	// Create test organization
	org, err := entClient.Organization.Create().
		SetPublicID(uuid.New()).
		SetName("test-org").
		SetDisplayName("Test Org").
		Save(ctx)
	require.NoError(t, err)

	// Create dimension group
	dimGroup, err := entClient.DimensionGroup.Create().
		SetPublicID(uuid.New()).
		SetName("test-dims").
		SetDescription("Test dimensions").
		SetConfig(map[string]interface{}{}).
		SetOrganizationID(org.ID).
		Save(ctx)
	require.NoError(t, err)

	// Create application group
	appGroup, err := entClient.ApplicationGroup.Create().
		SetPublicID(uuid.New()).
		SetName("test-app-group").
		SetOrganizationID(org.ID).
		Save(ctx)
	require.NoError(t, err)

	// Create application with simple step sequence
	stepSeq := map[string]interface{}{
		"type": "StepSequence/v1",
		"name": "test-deploy",
		"spec": map[string]interface{}{
			"deploy": map[string]interface{}{
				"hooks": map[string]interface{}{
					"execute": map[string]interface{}{
						"steps": []map[string]interface{}{
							{
								"name": "log deploy started",
								"type": "stdlib.log",
								"spec": map[string]interface{}{
									"message": "Deploy started",
								},
							},
							{
								"name": "wait 1 second",
								"type": "stdlib.wait",
								"spec": map[string]interface{}{
									"waitTimeSecs": 1,
								},
							},
							{
								"name": "log deploy completed",
								"type": "stdlib.log",
								"spec": map[string]interface{}{
									"message": "Deploy completed",
								},
							},
						},
					},
				},
			},
		},
	}

	app, err := entClient.Application.Create().
		SetPublicID(uuid.New()).
		SetName("test-app").
		SetApplicationgroupID(appGroup.ID).
		SetDimensiongroupID(dimGroup.ID).
		SetStepSequenceDefinition(stepSeq).
		Save(ctx)
	require.NoError(t, err)

	// Create version
	version, err := entClient.Version.Create().
		SetPublicID(uuid.New()).
		SetVersion("1.0.0").
		SetApplicationID(app.ID).
		SetMetadata(map[string]interface{}{}).
		Save(ctx)
	require.NoError(t, err)

	// Create deploy
	deployRepo := repository.NewDeployRepository(entClient)
	deployStepRepo := repository.NewDeployStepRepository(entClient)
	stepTypeRegistryRepo := repository.NewStepTypeRegistryRepository(entClient)
	currentVersionRepo := repository.NewApplicationCurrentVersionRepository(entClient)
	deployLogRepo := repository.NewDeployLogRepository(entClient)
	logLineRepo := repository.NewLogLineRepository(entClient)
	satelliteRepo := repository.NewSatelliteRepository(entClient)
	satelliteJobRepo := repository.NewSatelliteJobRepository(entClient)
	connectionRepo := repository.NewConnectionRepository(entClient)

	targets := map[string]string{"env": "test"}
	variables := map[string]any{"env": "test"}
	dep, err := deployRepo.Create(ctx, app.QueryDimensiongroup().OnlyX(ctx), targets, nil, variables, nil, version.ID, app.ID, repository.DeployCreatedBy{}, nil, nil)
	require.NoError(t, err)

	t.Run("Process InitializeDeployJob", func(t *testing.T) {
		// Create mock deploy completion service
		mockDeployCompletion := queue.NewMockDeployCompletion(deployRepo, currentVersionRepo)

		// Create and register workers
		deployWorker := queue.NewDeployWorker(deployRepo, nil)
		initDeployWorker := queue.NewInitializeDeployWorker(deployRepo, deployStepRepo, stepTypeRegistryRepo, deployLogRepo, logLineRepo, mockDeployCompletion, &mockStepSequenceValidator{}, &queue.RiverJobInserter{})
		executeStepWorker := queue.NewExecuteStepWorker(deployRepo, deployStepRepo, stepTypeRegistryRepo, satelliteRepo, satelliteJobRepo, connectionRepo, deployLogRepo, logLineRepo, repository.NewSecretRepository(entClient), nil, repository.NewOrganizationBackendRepository(entClient), mockDeployCompletion, "", "")
		cleanupStaleSatellitesWorker := queue.NewCleanupStaleSatellitesWorker(satelliteRepo)

		// Initialize River with workers (will use the test River DB)
		err := queue.InitializeRiverWithWorkers(ctx, deployRepo, deployWorker, initDeployWorker, executeStepWorker, cleanupStaleSatellitesWorker)
		require.NoError(t, err)
		defer queue.StopRiverWorkers(ctx)

		// Start workers
		err = queue.StartRiverWorkers(ctx)
		require.NoError(t, err)

		// Insert job
		err = queue.InsertInitializeDeployJob(ctx, dep.PublicID.String())
		require.NoError(t, err)

		// Wait for job processing (with timeout)
		finalDeploy := waitForDeployToFinish(t, ctx, entClient, dep.PublicID, 10*time.Second)

		// Verify final state
		assert.Equal(t, deploy.StatusSuccess, finalDeploy.Status, "deploy should complete successfully")

		// Verify steps were created
		steps, err := deployStepRepo.GetAllByDeployID(ctx, finalDeploy.ID)
		require.NoError(t, err)
		assert.Equal(t, 3, len(steps), "should have 3 steps created")

		// Verify all steps completed successfully
		for i, step := range steps {
			assert.Equal(t, deploystep.StatusSuccess, step.Status, "step %d should be successful", i)
			assert.NotEmpty(t, step.Output, "step %d should have output", i)
		}
	})
}

func TestRiverStepExecution(t *testing.T) {
	// Setup test databases
	entClient, riverCleanup := SetupTestDatabases(t)
	defer riverCleanup()

	ctx := context.Background()

	// Create minimal test data
	org, _ := entClient.Organization.Create().
		SetPublicID(uuid.New()).
		SetName("test-org").
		SetDisplayName("Test Org").
		Save(ctx)

	dimGroup, _ := entClient.DimensionGroup.Create().
		SetPublicID(uuid.New()).
		SetName("test-dims").
		SetDescription("Test").
		SetConfig(map[string]interface{}{}).
		SetOrganizationID(org.ID).
		Save(ctx)

	appGroup, _ := entClient.ApplicationGroup.Create().
		SetPublicID(uuid.New()).
		SetName("test-group").
		SetOrganizationID(org.ID).
		Save(ctx)

	t.Run("Execute stdlib.log step", func(t *testing.T) {
		stepSeq := map[string]interface{}{
			"type": "StepSequence/v1",
			"name": "log-test",
			"spec": map[string]interface{}{
				"deploy": map[string]interface{}{
					"hooks": map[string]interface{}{
						"execute": map[string]interface{}{
							"steps": []map[string]interface{}{
								{
									"name": "log test message",
									"type": "stdlib.log",
									"spec": map[string]interface{}{
										"message": "Test message",
									},
								},
							},
						},
					},
				},
			},
		}

		app, _ := entClient.Application.Create().
			SetPublicID(uuid.New()).
			SetName("log-test-app").
			SetApplicationgroupID(appGroup.ID).
			SetDimensiongroupID(dimGroup.ID).
			SetStepSequenceDefinition(stepSeq).
			Save(ctx)

		version, _ := entClient.Version.Create().
			SetPublicID(uuid.New()).
			SetVersion("1.0.0").
			SetApplicationID(app.ID).
			SetMetadata(map[string]interface{}{}).
			Save(ctx)

		deployRepo := repository.NewDeployRepository(entClient)
		deployStepRepo := repository.NewDeployStepRepository(entClient)
		stepTypeRegistryRepo := repository.NewStepTypeRegistryRepository(entClient)
		currentVersionRepo := repository.NewApplicationCurrentVersionRepository(entClient)

		targets := map[string]string{"env": "test"}
		variables := map[string]any{"env": "test"}
		dep, _ := deployRepo.Create(ctx, app.QueryDimensiongroup().OnlyX(ctx), targets, nil, variables, nil, version.ID, app.ID, repository.DeployCreatedBy{}, nil, nil)

		// Create mock deploy completion service
		mockDeployCompletion := queue.NewMockDeployCompletion(deployRepo, currentVersionRepo)

		// Setup workers
		deployLogRepo := repository.NewDeployLogRepository(entClient)
		logLineRepo := repository.NewLogLineRepository(entClient)
		satelliteRepo := repository.NewSatelliteRepository(entClient)
		satelliteJobRepo := repository.NewSatelliteJobRepository(entClient)
		connectionRepo := repository.NewConnectionRepository(entClient)
		initDeployWorker := queue.NewInitializeDeployWorker(deployRepo, deployStepRepo, stepTypeRegistryRepo, deployLogRepo, logLineRepo, mockDeployCompletion, &mockStepSequenceValidator{}, &queue.RiverJobInserter{})
		executeStepWorker := queue.NewExecuteStepWorker(deployRepo, deployStepRepo, stepTypeRegistryRepo, satelliteRepo, satelliteJobRepo, connectionRepo, deployLogRepo, logLineRepo, repository.NewSecretRepository(entClient), nil, repository.NewOrganizationBackendRepository(entClient), mockDeployCompletion, "", "")
		cleanupStaleSatellitesWorker := queue.NewCleanupStaleSatellitesWorker(satelliteRepo)

		err := queue.InitializeRiverWithWorkers(ctx, deployRepo, nil, initDeployWorker, executeStepWorker, cleanupStaleSatellitesWorker)
		require.NoError(t, err)
		defer queue.StopRiverWorkers(ctx)

		err = queue.StartRiverWorkers(ctx)
		require.NoError(t, err)

		// Insert and wait
		err = queue.InsertInitializeDeployJob(ctx, dep.PublicID.String())
		require.NoError(t, err)

		// Wait for completion
		finalDeploy := waitForDeployToFinish(t, ctx, entClient, dep.PublicID, 10*time.Second)

		// Verify
		assert.Equal(t, deploy.StatusSuccess, finalDeploy.Status)

		steps, _ := deployStepRepo.GetAllByDeployID(ctx, finalDeploy.ID)
		require.Len(t, steps, 1)
		assert.Contains(t, steps[0].Output, "Test message")
	})

	t.Run("Execute stdlib.wait step", func(t *testing.T) {
		stepSeq := map[string]interface{}{
			"type": "StepSequence/v1",
			"name": "wait-test",
			"spec": map[string]interface{}{
				"deploy": map[string]interface{}{
					"hooks": map[string]interface{}{
						"execute": map[string]interface{}{
							"steps": []map[string]interface{}{
								{
									"name": "wait 1 second",
									"type": "stdlib.wait",
									"spec": map[string]interface{}{
										"waitTimeSecs": 1,
									},
								},
							},
						},
					},
				},
			},
		}

		app, _ := entClient.Application.Create().
			SetPublicID(uuid.New()).
			SetName("wait-test-app").
			SetApplicationgroupID(appGroup.ID).
			SetDimensiongroupID(dimGroup.ID).
			SetStepSequenceDefinition(stepSeq).
			Save(ctx)

		version, _ := entClient.Version.Create().
			SetPublicID(uuid.New()).
			SetVersion("1.0.0").
			SetApplicationID(app.ID).
			SetMetadata(map[string]interface{}{}).
			Save(ctx)

		deployRepo := repository.NewDeployRepository(entClient)
		deployStepRepo := repository.NewDeployStepRepository(entClient)
		stepTypeRegistryRepo := repository.NewStepTypeRegistryRepository(entClient)
		currentVersionRepo := repository.NewApplicationCurrentVersionRepository(entClient)

		targets := map[string]string{"env": "test"}
		variables := map[string]any{"env": "test"}
		dep, _ := deployRepo.Create(ctx, app.QueryDimensiongroup().OnlyX(ctx), targets, nil, variables, nil, version.ID, app.ID, repository.DeployCreatedBy{}, nil, nil)

		// Create mock deploy completion service
		mockDeployCompletion := queue.NewMockDeployCompletion(deployRepo, currentVersionRepo)

		// Setup workers
		deployLogRepo := repository.NewDeployLogRepository(entClient)
		logLineRepo := repository.NewLogLineRepository(entClient)
		satelliteRepo := repository.NewSatelliteRepository(entClient)
		satelliteJobRepo := repository.NewSatelliteJobRepository(entClient)
		connectionRepo := repository.NewConnectionRepository(entClient)
		initDeployWorker := queue.NewInitializeDeployWorker(deployRepo, deployStepRepo, stepTypeRegistryRepo, deployLogRepo, logLineRepo, mockDeployCompletion, &mockStepSequenceValidator{}, &queue.RiverJobInserter{})
		executeStepWorker := queue.NewExecuteStepWorker(deployRepo, deployStepRepo, stepTypeRegistryRepo, satelliteRepo, satelliteJobRepo, connectionRepo, deployLogRepo, logLineRepo, repository.NewSecretRepository(entClient), nil, repository.NewOrganizationBackendRepository(entClient), mockDeployCompletion, "", "")
		cleanupStaleSatellitesWorker := queue.NewCleanupStaleSatellitesWorker(satelliteRepo)

		err := queue.InitializeRiverWithWorkers(ctx, deployRepo, nil, initDeployWorker, executeStepWorker, cleanupStaleSatellitesWorker)
		require.NoError(t, err)
		defer queue.StopRiverWorkers(ctx)

		err = queue.StartRiverWorkers(ctx)
		require.NoError(t, err)

		// Insert job
		err = queue.InsertInitializeDeployJob(ctx, dep.PublicID.String())
		require.NoError(t, err)

		// Measure execution time
		start := time.Now()

		// Wait for completion
		// Note: River's scheduler polls every 5 seconds (not configurable)
		// So a 1-second wait step will take: ~1 second (wait) + up to 5 seconds (scheduler latency)
		// The timeout leaves room for that latency on a slow runner
		finalDeploy := waitForDeployToFinish(t, ctx, entClient, dep.PublicID, 15*time.Second)

		elapsed := time.Since(start)

		// Verify
		assert.Equal(t, deploy.StatusSuccess, finalDeploy.Status)

		// Total time should be at least the wait duration (1 second)
		// In practice it will be 1 second + scheduler latency (up to 5 seconds)
		assert.GreaterOrEqual(t, elapsed.Seconds(), 1.0)
	})
}

func TestRiverOnFailureSkipped(t *testing.T) {
	// Setup test databases
	entClient, riverCleanup := SetupTestDatabases(t)
	defer riverCleanup()

	ctx := context.Background()

	// Create test data
	org, _ := entClient.Organization.Create().
		SetPublicID(uuid.New()).
		SetName("test-org").
		SetDisplayName("Test Org").
		Save(ctx)

	dimGroup, _ := entClient.DimensionGroup.Create().
		SetPublicID(uuid.New()).
		SetName("test-dims").
		SetDescription("Test").
		SetConfig(map[string]interface{}{}).
		SetOrganizationID(org.ID).
		Save(ctx)

	appGroup, _ := entClient.ApplicationGroup.Create().
		SetPublicID(uuid.New()).
		SetName("test-group").
		SetOrganizationID(org.ID).
		Save(ctx)

	t.Run("onFailure marked as skipped when execute succeeds", func(t *testing.T) {
		// Step sequence with onFailure hook that should be skipped
		stepSeq := map[string]interface{}{
			"type": "StepSequence/v1",
			"name": "onfailure-test",
			"spec": map[string]interface{}{
				"deploy": map[string]interface{}{
					"hooks": map[string]interface{}{
						"execute": map[string]interface{}{
							"steps": []map[string]interface{}{
								{
									"name": "execute step",
									"type": "stdlib.log",
									"spec": map[string]interface{}{
										"message": "Execute step",
									},
								},
							},
						},
						"onFailure": map[string]interface{}{
							"steps": []map[string]interface{}{
								{
									"name": "onfailure step",
									"type": "stdlib.log",
									"spec": map[string]interface{}{
										"message": "This should not run",
									},
								},
							},
						},
					},
				},
			},
		}

		app, _ := entClient.Application.Create().
			SetPublicID(uuid.New()).
			SetName("skip-test-app").
			SetApplicationgroupID(appGroup.ID).
			SetDimensiongroupID(dimGroup.ID).
			SetStepSequenceDefinition(stepSeq).
			Save(ctx)

		version, _ := entClient.Version.Create().
			SetPublicID(uuid.New()).
			SetVersion("1.0.0").
			SetApplicationID(app.ID).
			SetMetadata(map[string]interface{}{}).
			Save(ctx)

		deployRepo := repository.NewDeployRepository(entClient)
		deployStepRepo := repository.NewDeployStepRepository(entClient)
		stepTypeRegistryRepo := repository.NewStepTypeRegistryRepository(entClient)
		currentVersionRepo := repository.NewApplicationCurrentVersionRepository(entClient)

		targets := map[string]string{"env": "test"}
		variables := map[string]any{"env": "test"}
		dep, _ := deployRepo.Create(ctx, app.QueryDimensiongroup().OnlyX(ctx), targets, nil, variables, nil, version.ID, app.ID, repository.DeployCreatedBy{}, nil, nil)

		// Create mock deploy completion service
		mockDeployCompletion := queue.NewMockDeployCompletion(deployRepo, currentVersionRepo)

		// Setup workers
		deployLogRepo := repository.NewDeployLogRepository(entClient)
		logLineRepo := repository.NewLogLineRepository(entClient)
		satelliteRepo := repository.NewSatelliteRepository(entClient)
		satelliteJobRepo := repository.NewSatelliteJobRepository(entClient)
		connectionRepo := repository.NewConnectionRepository(entClient)
		initDeployWorker := queue.NewInitializeDeployWorker(deployRepo, deployStepRepo, stepTypeRegistryRepo, deployLogRepo, logLineRepo, mockDeployCompletion, &mockStepSequenceValidator{}, &queue.RiverJobInserter{})
		executeStepWorker := queue.NewExecuteStepWorker(deployRepo, deployStepRepo, stepTypeRegistryRepo, satelliteRepo, satelliteJobRepo, connectionRepo, deployLogRepo, logLineRepo, repository.NewSecretRepository(entClient), nil, repository.NewOrganizationBackendRepository(entClient), mockDeployCompletion, "", "")
		cleanupStaleSatellitesWorker := queue.NewCleanupStaleSatellitesWorker(satelliteRepo)

		err := queue.InitializeRiverWithWorkers(ctx, deployRepo, nil, initDeployWorker, executeStepWorker, cleanupStaleSatellitesWorker)
		require.NoError(t, err)
		defer queue.StopRiverWorkers(ctx)

		err = queue.StartRiverWorkers(ctx)
		require.NoError(t, err)

		// Insert job
		err = queue.InsertInitializeDeployJob(ctx, dep.PublicID.String())
		require.NoError(t, err)

		// Wait for completion
		finalDeploy := waitForDeployToFinish(t, ctx, entClient, dep.PublicID, 10*time.Second)

		// Verify deploy succeeded
		assert.Equal(t, deploy.StatusSuccess, finalDeploy.Status)

		// Verify onFailure hook is marked as "skipped"
		assert.NotNil(t, finalDeploy.HookStatuses)
		assert.Equal(t, "skipped", finalDeploy.HookStatuses["onFailure"],
			"onFailure hook should be marked as skipped when execute succeeds")

		// Verify execute hook succeeded
		assert.Equal(t, "success", finalDeploy.HookStatuses["execute"])

		// Verify onFailure steps were marked as skipped
		onFailureSteps, _ := deployStepRepo.GetByDeployAndHook(ctx, finalDeploy.ID, "onFailure")
		require.Len(t, onFailureSteps, 1, "onFailure step should be created during initialization")
		assert.Equal(t, deploystep.StatusSkipped, onFailureSteps[0].Status, "onFailure step should be skipped when not executed")
	})

	t.Run("onFailure marked as skipped when no onFailure steps defined", func(t *testing.T) {
		// Step sequence WITHOUT onFailure hook
		stepSeq := map[string]interface{}{
			"type": "StepSequence/v1",
			"name": "no-onfailure-test",
			"spec": map[string]interface{}{
				"deploy": map[string]interface{}{
					"hooks": map[string]interface{}{
						"execute": map[string]interface{}{
							"steps": []map[string]interface{}{
								{
									"name": "execute step",
									"type": "stdlib.log",
									"spec": map[string]interface{}{
										"message": "Execute step without onFailure",
									},
								},
							},
						},
						// No onFailure defined
					},
				},
			},
		}

		app, _ := entClient.Application.Create().
			SetPublicID(uuid.New()).
			SetName("no-onfailure-app").
			SetApplicationgroupID(appGroup.ID).
			SetDimensiongroupID(dimGroup.ID).
			SetStepSequenceDefinition(stepSeq).
			Save(ctx)

		version, _ := entClient.Version.Create().
			SetPublicID(uuid.New()).
			SetVersion("1.0.0").
			SetApplicationID(app.ID).
			SetMetadata(map[string]interface{}{}).
			Save(ctx)

		deployRepo := repository.NewDeployRepository(entClient)
		deployStepRepo := repository.NewDeployStepRepository(entClient)
		stepTypeRegistryRepo := repository.NewStepTypeRegistryRepository(entClient)
		currentVersionRepo := repository.NewApplicationCurrentVersionRepository(entClient)

		targets := map[string]string{"env": "test"}
		variables := map[string]any{"env": "test"}
		dep, _ := deployRepo.Create(ctx, app.QueryDimensiongroup().OnlyX(ctx), targets, nil, variables, nil, version.ID, app.ID, repository.DeployCreatedBy{}, nil, nil)

		// Create mock deploy completion service
		mockDeployCompletion := queue.NewMockDeployCompletion(deployRepo, currentVersionRepo)

		// Setup workers
		deployLogRepo := repository.NewDeployLogRepository(entClient)
		logLineRepo := repository.NewLogLineRepository(entClient)
		satelliteRepo := repository.NewSatelliteRepository(entClient)
		satelliteJobRepo := repository.NewSatelliteJobRepository(entClient)
		connectionRepo := repository.NewConnectionRepository(entClient)
		initDeployWorker := queue.NewInitializeDeployWorker(deployRepo, deployStepRepo, stepTypeRegistryRepo, deployLogRepo, logLineRepo, mockDeployCompletion, &mockStepSequenceValidator{}, &queue.RiverJobInserter{})
		executeStepWorker := queue.NewExecuteStepWorker(deployRepo, deployStepRepo, stepTypeRegistryRepo, satelliteRepo, satelliteJobRepo, connectionRepo, deployLogRepo, logLineRepo, repository.NewSecretRepository(entClient), nil, repository.NewOrganizationBackendRepository(entClient), mockDeployCompletion, "", "")
		cleanupStaleSatellitesWorker := queue.NewCleanupStaleSatellitesWorker(satelliteRepo)

		err := queue.InitializeRiverWithWorkers(ctx, deployRepo, nil, initDeployWorker, executeStepWorker, cleanupStaleSatellitesWorker)
		require.NoError(t, err)
		defer queue.StopRiverWorkers(ctx)

		err = queue.StartRiverWorkers(ctx)
		require.NoError(t, err)

		// Insert job
		err = queue.InsertInitializeDeployJob(ctx, dep.PublicID.String())
		require.NoError(t, err)

		// Wait for completion
		finalDeploy := waitForDeployToFinish(t, ctx, entClient, dep.PublicID, 10*time.Second)

		// Verify deploy succeeded
		assert.Equal(t, deploy.StatusSuccess, finalDeploy.Status)

		// Verify onFailure hook is marked as "skipped" from the start
		assert.NotNil(t, finalDeploy.HookStatuses)
		assert.Equal(t, "skipped", finalDeploy.HookStatuses["onFailure"],
			"onFailure hook should be marked as skipped when no onFailure steps are defined")

		// Verify no onFailure steps were created
		onFailureSteps, _ := deployStepRepo.GetByDeployAndHook(ctx, finalDeploy.ID, "onFailure")
		assert.Len(t, onFailureSteps, 0, "no onFailure steps should be created when onFailure hook is not defined")
	})
}

func TestRiverFailureHandling(t *testing.T) {
	// Setup test databases
	entClient, riverCleanup := SetupTestDatabases(t)
	defer riverCleanup()

	ctx := context.Background()

	// Create test data
	org, _ := entClient.Organization.Create().
		SetPublicID(uuid.New()).
		SetName("test-org").
		SetDisplayName("Test Org").
		Save(ctx)

	dimGroup, _ := entClient.DimensionGroup.Create().
		SetPublicID(uuid.New()).
		SetName("test-dims").
		SetDescription("Test").
		SetConfig(map[string]interface{}{}).
		SetOrganizationID(org.ID).
		Save(ctx)

	appGroup, _ := entClient.ApplicationGroup.Create().
		SetPublicID(uuid.New()).
		SetName("test-group").
		SetOrganizationID(org.ID).
		Save(ctx)

	t.Run("Handle invalid step type", func(t *testing.T) {
		stepSeq := map[string]interface{}{
			"type": "StepSequence/v1",
			"name": "invalid-step-test",
			"spec": map[string]interface{}{
				"deploy": map[string]interface{}{
					"hooks": map[string]interface{}{
						"execute": map[string]interface{}{
							"steps": []map[string]interface{}{
								{
									"name": "invalid step",
									"type": "invalid.step",
									"spec": map[string]interface{}{
										"foo": "bar",
									},
								},
							},
						},
					},
				},
			},
		}

		app, _ := entClient.Application.Create().
			SetPublicID(uuid.New()).
			SetName("invalid-app").
			SetApplicationgroupID(appGroup.ID).
			SetDimensiongroupID(dimGroup.ID).
			SetStepSequenceDefinition(stepSeq).
			Save(ctx)

		version, _ := entClient.Version.Create().
			SetPublicID(uuid.New()).
			SetVersion("1.0.0").
			SetApplicationID(app.ID).
			SetMetadata(map[string]interface{}{}).
			Save(ctx)

		deployRepo := repository.NewDeployRepository(entClient)
		deployStepRepo := repository.NewDeployStepRepository(entClient)
		stepTypeRegistryRepo := repository.NewStepTypeRegistryRepository(entClient)
		currentVersionRepo := repository.NewApplicationCurrentVersionRepository(entClient)

		targets := map[string]string{"env": "test"}
		variables := map[string]any{"env": "test"}
		dep, _ := deployRepo.Create(ctx, app.QueryDimensiongroup().OnlyX(ctx), targets, nil, variables, nil, version.ID, app.ID, repository.DeployCreatedBy{}, nil, nil)

		// Create mock deploy completion service
		mockDeployCompletion := queue.NewMockDeployCompletion(deployRepo, currentVersionRepo)

		// Setup workers
		deployLogRepo := repository.NewDeployLogRepository(entClient)
		logLineRepo := repository.NewLogLineRepository(entClient)
		satelliteRepo := repository.NewSatelliteRepository(entClient)
		satelliteJobRepo := repository.NewSatelliteJobRepository(entClient)
		connectionRepo := repository.NewConnectionRepository(entClient)
		initDeployWorker := queue.NewInitializeDeployWorker(deployRepo, deployStepRepo, stepTypeRegistryRepo, deployLogRepo, logLineRepo, mockDeployCompletion, &mockStepSequenceValidator{}, &queue.RiverJobInserter{})
		executeStepWorker := queue.NewExecuteStepWorker(deployRepo, deployStepRepo, stepTypeRegistryRepo, satelliteRepo, satelliteJobRepo, connectionRepo, deployLogRepo, logLineRepo, repository.NewSecretRepository(entClient), nil, repository.NewOrganizationBackendRepository(entClient), mockDeployCompletion, "", "")
		cleanupStaleSatellitesWorker := queue.NewCleanupStaleSatellitesWorker(satelliteRepo)

		err := queue.InitializeRiverWithWorkers(ctx, deployRepo, nil, initDeployWorker, executeStepWorker, cleanupStaleSatellitesWorker)
		require.NoError(t, err)
		defer queue.StopRiverWorkers(ctx)

		err = queue.StartRiverWorkers(ctx)
		require.NoError(t, err)

		// Insert job
		err = queue.InsertInitializeDeployJob(ctx, dep.PublicID.String())
		require.NoError(t, err)

		// Wait for processing
		finalDeploy := waitForDeployToFinish(t, ctx, entClient, dep.PublicID, 10*time.Second)

		// Verify deploy failed
		assert.Equal(t, deploy.StatusFailure, finalDeploy.Status, "deploy with invalid step should fail")

		// When initialization fails with validation error, no steps are created
		// (the error happens during step sequence parsing, before steps can be created)
		steps, _ := deployStepRepo.GetAllByDeployID(ctx, finalDeploy.ID)
		assert.Len(t, steps, 0, "no steps should be created when initialization fails")
	})

	t.Run("Parse invalid step sequence", func(t *testing.T) {
		// Invalid step sequence - missing required config
		stepSeqJSON := `{
			"type": "StepSequence/v1",
			"name": "invalid-config-test",
			"spec": {
				"deploy": {
					"hooks": {
						"execute": {
							"steps": [
								{
									"name": "invalid config step",
									"type": "stdlib.log",
									"spec": {}
								}
							]
						}
					}
				}
			}
		}`

		// Test parser validation
		parser := execution.NewParser(nil)
		_, err := parser.ParseStepSequence(context.Background(), 0, stepSeqJSON)
		assert.Error(t, err, "parser should reject invalid config")
		assert.Contains(t, err.Error(), "message", "error should mention missing field")
	})
}
