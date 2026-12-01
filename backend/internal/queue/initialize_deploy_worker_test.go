package queue

import (
	"context"
	"encoding/json"
	"fmt"
	"launchbay/ent"
	edeploy "launchbay/ent/deploy"
	"launchbay/ent/deploystep"
	"launchbay/ent/enttest"
	"launchbay/internal/repository"
	"regexp"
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

// mockStepSequenceValidator is a mock validator for testing
type mockStepSequenceValidator struct {
	shouldFail bool
	failError  error
}

func (m *mockStepSequenceValidator) ValidateStepSequenceDefinition(ctx context.Context, orgPublicID uuid.UUID, stepSeqDef map[string]interface{}) error {
	if m.shouldFail {
		return m.failError
	}
	return nil
}

// mockJobInserter is a mock job inserter for testing
type mockJobInserter struct {
	insertedJobs []struct {
		deployID  string
		stepID    string
		hookName  string
		stepIndex int
	}
}

func (m *mockJobInserter) InsertExecuteStepJob(ctx context.Context, deployID, stepID, hookName string, stepIndex int) error {
	m.insertedJobs = append(m.insertedJobs, struct {
		deployID  string
		stepID    string
		hookName  string
		stepIndex int
	}{deployID, stepID, hookName, stepIndex})
	return nil
}

// setupInitializeWorker creates a test worker with in-memory database
func setupInitializeWorker(t *testing.T) (*InitializeDeployWorker, *ent.Client, context.Context) {
	client := enttest.Open(t, "sqlite3", "file:ent?mode=memory&cache=shared&_fk=1")
	ctx := context.Background()

	deployRepo := repository.NewDeployRepository(client)
	deployStepRepo := repository.NewDeployStepRepository(client)
	stepTypeRegistryRepo := repository.NewStepTypeRegistryRepository(client)
	validator := &mockStepSequenceValidator{}
	jobInserter := &mockJobInserter{}
	currentVersionRepo := repository.NewApplicationCurrentVersionRepository(client)

	// Create mock deploy completion service
	deployCompletion := &MockDeployCompletion{
		client:             client,
		deployRepo:         deployRepo,
		currentVersionRepo: currentVersionRepo,
	}

	// Create deploy log repositories
	deployLogRepo := repository.NewDeployLogRepository(client)
	logLineRepo := repository.NewLogLineRepository(client)

	worker := NewInitializeDeployWorker(
		deployRepo,
		deployStepRepo,
		stepTypeRegistryRepo,
		deployLogRepo,
		logLineRepo,
		deployCompletion,
		validator,
		jobInserter,
	)

	return worker, client, ctx
}

// createInitializeTestOrganizationStructure creates org -> appgroup -> app -> version -> deploy
func createInitializeTestOrganizationStructure(t *testing.T, ctx context.Context, client *ent.Client, stepSequenceDef map[string]interface{}) (*ent.Deploy, *ent.Organization) {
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

	// Create application with step sequence definition
	app, err := client.Application.Create().
		SetPublicID(uuid.New()).
		SetName("Test App").
		SetApplicationgroupID(appGroup.ID).
		SetDimensiongroupID(dimGroup.ID).
		SetStepSequenceDefinition(stepSequenceDef).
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
		SetCurrentHook("").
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

// createMockInitializeJob creates a mock River job for testing
func createMockInitializeJob(args InitializeDeployJobArgs) *river.Job[InitializeDeployJobArgs] {
	return &river.Job[InitializeDeployJobArgs]{
		JobRow: &rivertype.JobRow{
			ID:        1,
			Attempt:   1,
			CreatedAt: time.Now(),
			State:     rivertype.JobStateAvailable,
		},
		Args: args,
	}
}

func TestInitializeDeployWorker_InvalidDeployID(t *testing.T) {
	worker, client, ctx := setupInitializeWorker(t)
	defer client.Close()

	job := createMockInitializeJob(InitializeDeployJobArgs{
		DeployID: "invalid-uuid",
	})

	err := worker.Work(ctx, job)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "failed to parse deploy ID")
}

func TestInitializeDeployWorker_DeployNotFound(t *testing.T) {
	worker, client, ctx := setupInitializeWorker(t)
	defer client.Close()

	nonExistentID := uuid.New()
	job := createMockInitializeJob(InitializeDeployJobArgs{
		DeployID: nonExistentID.String(),
	})

	err := worker.Work(ctx, job)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "failed to get deploy")
}

func TestInitializeDeployWorker_NoStepSequenceDefinition(t *testing.T) {
	worker, client, ctx := setupInitializeWorker(t)
	defer client.Close()

	// Create deploy with no step sequence definition
	deploy, _ := createInitializeTestOrganizationStructure(t, ctx, client, nil)

	job := createMockInitializeJob(InitializeDeployJobArgs{
		DeployID: deploy.PublicID.String(),
	})

	err := worker.Work(ctx, job)
	require.NoError(t, err)

	assertDeployFailedForMissingStepSequence(t, ctx, client, deploy.ID)

	// Verify no steps were created
	steps, err := client.DeployStep.Query().Where(deploystep.HasDeployWith(edeploy.ID(deploy.ID))).All(ctx)
	require.NoError(t, err)
	assert.Empty(t, steps)
}

func TestInitializeDeployWorker_EmptyStepSequenceDefinition(t *testing.T) {
	worker, client, ctx := setupInitializeWorker(t)
	defer client.Close()

	// Create deploy with empty step sequence definition
	deploy, _ := createInitializeTestOrganizationStructure(t, ctx, client, map[string]interface{}{})

	job := createMockInitializeJob(InitializeDeployJobArgs{
		DeployID: deploy.PublicID.String(),
	})

	err := worker.Work(ctx, job)
	require.NoError(t, err)

	assertDeployFailedForMissingStepSequence(t, ctx, client, deploy.ID)

	// Verify no steps were created
	steps, err := client.DeployStep.Query().Where(deploystep.HasDeployWith(edeploy.ID(deploy.ID))).All(ctx)
	require.NoError(t, err)
	assert.Empty(t, steps)
}

func TestInitializeDeployWorker_InvalidStepSequenceJSON(t *testing.T) {
	worker, client, ctx := setupInitializeWorker(t)
	defer client.Close()

	// Create deploy with invalid step sequence (missing required fields)
	invalidStepSeq := map[string]interface{}{
		"type": "StepSequence/v1",
		"name": "test",
		// Missing spec
	}
	deploy, _ := createInitializeTestOrganizationStructure(t, ctx, client, invalidStepSeq)

	job := createMockInitializeJob(InitializeDeployJobArgs{
		DeployID: deploy.PublicID.String(),
	})

	err := worker.Work(ctx, job)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "failed to parse step sequence")
}

func TestInitializeDeployWorker_ValidationFails(t *testing.T) {
	worker, client, ctx := setupInitializeWorker(t)
	defer client.Close()

	// Set validator to fail
	validator := worker.validator.(*mockStepSequenceValidator)
	validator.shouldFail = true
	validator.failError = fmt.Errorf("validation failed: unknown step type")

	stepSeq := map[string]interface{}{
		"type": "StepSequence/v1",
		"name": "test",
		"spec": map[string]interface{}{
			"deploy": map[string]interface{}{
				"hooks": map[string]interface{}{
					"execute": map[string]interface{}{
						"steps": []map[string]interface{}{
							{
								"name": "log-test",
								"type": "stdlib.log",
								"spec": map[string]interface{}{
									"message": "Test",
								},
							},
						},
					},
				},
			},
		},
	}

	deploy, _ := createInitializeTestOrganizationStructure(t, ctx, client, stepSeq)

	job := createMockInitializeJob(InitializeDeployJobArgs{
		DeployID: deploy.PublicID.String(),
	})

	err := worker.Work(ctx, job)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "invalid step sequence definition")
	assert.Contains(t, err.Error(), "validation failed")
}

func TestInitializeDeployWorker_SingleHook_ExecuteOnly(t *testing.T) {
	worker, client, ctx := setupInitializeWorker(t)
	defer client.Close()

	stepSeq := map[string]interface{}{
		"type": "StepSequence/v1",
		"name": "test",
		"spec": map[string]interface{}{
			"deploy": map[string]interface{}{
				"hooks": map[string]interface{}{
					"execute": map[string]interface{}{
						"steps": []map[string]interface{}{
							{
								"name": "log-test",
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

	deploy, _ := createInitializeTestOrganizationStructure(t, ctx, client, stepSeq)

	job := createMockInitializeJob(InitializeDeployJobArgs{
		DeployID: deploy.PublicID.String(),
	})

	err := worker.Work(ctx, job)
	require.NoError(t, err)

	// Verify deploy was updated with step sequence definition
	reloadedDeploy, err := client.Deploy.Get(ctx, deploy.ID)
	require.NoError(t, err)
	assert.NotEmpty(t, reloadedDeploy.StepSequenceDefinition)

	// Verify hook statuses were set correctly
	assert.Equal(t, "skipped", reloadedDeploy.HookStatuses["pre"])
	assert.Equal(t, "pending", reloadedDeploy.HookStatuses["execute"])
	assert.Equal(t, "skipped", reloadedDeploy.HookStatuses["post"])
	assert.Equal(t, "skipped", reloadedDeploy.HookStatuses["onFailure"])

	// Verify deploy step was created
	steps, err := client.DeployStep.Query().
		Where(deploystep.HasDeployWith(edeploy.ID(deploy.ID))).
		Order(deploystep.ByStepIndex()).
		All(ctx)
	require.NoError(t, err)
	assert.Len(t, steps, 1)

	step := steps[0]
	assert.Equal(t, "execute", step.HookName)
	assert.Equal(t, 0, step.StepIndex)
	assert.Equal(t, "stdlib.log", step.StepType)
	assert.Equal(t, deploystep.StatusPending, step.Status)
	assert.Equal(t, "Test message", step.StepConfig["message"])
}

func TestInitializeDeployWorker_MultipleHooks_AllDefined(t *testing.T) {
	worker, client, ctx := setupInitializeWorker(t)
	defer client.Close()

	stepSeq := map[string]interface{}{
		"type": "StepSequence/v1",
		"name": "test",
		"spec": map[string]interface{}{
			"deploy": map[string]interface{}{
				"hooks": map[string]interface{}{
					"pre": map[string]interface{}{
						"steps": []map[string]interface{}{
							{
								"name": "pre-step-1",
								"type": "stdlib.log",
								"spec": map[string]interface{}{
									"message": "Pre step 1",
								},
							},
							{
								"name": "pre-step-2",
								"type": "stdlib.wait",
								"spec": map[string]interface{}{
									"waitTimeSecs": 5.0,
								},
							},
						},
					},
					"execute": map[string]interface{}{
						"steps": []map[string]interface{}{
							{
								"name": "execute-step",
								"type": "stdlib.log",
								"spec": map[string]interface{}{
									"message": "Execute step",
								},
							},
						},
					},
					"post": map[string]interface{}{
						"steps": []map[string]interface{}{
							{
								"name": "post-step",
								"type": "stdlib.log",
								"spec": map[string]interface{}{
									"message": "Post step",
								},
							},
						},
					},
				},
			},
		},
	}

	deploy, _ := createInitializeTestOrganizationStructure(t, ctx, client, stepSeq)

	job := createMockInitializeJob(InitializeDeployJobArgs{
		DeployID: deploy.PublicID.String(),
	})

	err := worker.Work(ctx, job)
	require.NoError(t, err)

	// Verify hook statuses
	reloadedDeploy, err := client.Deploy.Get(ctx, deploy.ID)
	require.NoError(t, err)
	assert.Equal(t, "pending", reloadedDeploy.HookStatuses["pre"])
	assert.Equal(t, "pending", reloadedDeploy.HookStatuses["execute"])
	assert.Equal(t, "pending", reloadedDeploy.HookStatuses["post"])
	assert.Equal(t, "skipped", reloadedDeploy.HookStatuses["onFailure"])

	// Verify all steps were created
	steps, err := client.DeployStep.Query().
		Where(deploystep.HasDeployWith(edeploy.ID(deploy.ID))).
		Order(deploystep.ByHookName(), deploystep.ByStepIndex()).
		All(ctx)
	require.NoError(t, err)
	assert.Len(t, steps, 4) // 2 pre + 1 execute + 1 post

	// Verify pre steps
	preSteps := filterStepsByHook(steps, "pre")
	assert.Len(t, preSteps, 2)
	assert.Equal(t, 0, preSteps[0].StepIndex)
	assert.Equal(t, "stdlib.log", preSteps[0].StepType)
	assert.Equal(t, 1, preSteps[1].StepIndex)
	assert.Equal(t, "stdlib.wait", preSteps[1].StepType)

	// Verify execute steps
	executeSteps := filterStepsByHook(steps, "execute")
	assert.Len(t, executeSteps, 1)
	assert.Equal(t, 0, executeSteps[0].StepIndex)
	assert.Equal(t, "stdlib.log", executeSteps[0].StepType)

	// Verify post steps
	postSteps := filterStepsByHook(steps, "post")
	assert.Len(t, postSteps, 1)
	assert.Equal(t, 0, postSteps[0].StepIndex)
	assert.Equal(t, "stdlib.log", postSteps[0].StepType)
}

func TestInitializeDeployWorker_WithOnFailureHook(t *testing.T) {
	worker, client, ctx := setupInitializeWorker(t)
	defer client.Close()

	stepSeq := map[string]interface{}{
		"type": "StepSequence/v1",
		"name": "test",
		"spec": map[string]interface{}{
			"deploy": map[string]interface{}{
				"hooks": map[string]interface{}{
					"execute": map[string]interface{}{
						"steps": []map[string]interface{}{
							{
								"name": "execute-step",
								"type": "stdlib.log",
								"spec": map[string]interface{}{
									"message": "Execute",
								},
							},
						},
					},
					"onFailure": map[string]interface{}{
						"steps": []map[string]interface{}{
							{
								"name": "failure-step-1",
								"type": "stdlib.log",
								"spec": map[string]interface{}{
									"message": "Handling failure",
								},
							},
							{
								"name": "failure-step-2",
								"type": "stdlib.log",
								"spec": map[string]interface{}{
									"message": "Cleanup",
								},
							},
						},
					},
				},
			},
		},
	}

	deploy, _ := createInitializeTestOrganizationStructure(t, ctx, client, stepSeq)

	job := createMockInitializeJob(InitializeDeployJobArgs{
		DeployID: deploy.PublicID.String(),
	})

	err := worker.Work(ctx, job)
	require.NoError(t, err)

	// Verify hook statuses - onFailure should be pending (available for use)
	reloadedDeploy, err := client.Deploy.Get(ctx, deploy.ID)
	require.NoError(t, err)
	assert.Equal(t, "pending", reloadedDeploy.HookStatuses["onFailure"])

	// Verify onFailure steps were created
	steps, err := client.DeployStep.Query().
		Where(deploystep.HasDeployWith(edeploy.ID(deploy.ID))).
		Where(deploystep.HookNameEQ("onFailure")).
		Order(deploystep.ByStepIndex()).
		All(ctx)
	require.NoError(t, err)
	assert.Len(t, steps, 2)

	assert.Equal(t, 0, steps[0].StepIndex)
	assert.Equal(t, "Handling failure", steps[0].StepConfig["message"])
	assert.Equal(t, 1, steps[1].StepIndex)
	assert.Equal(t, "Cleanup", steps[1].StepConfig["message"])
}

func TestInitializeDeployWorker_NoExecutableHooks(t *testing.T) {
	worker, client, ctx := setupInitializeWorker(t)
	defer client.Close()

	// Create a step sequence with no hooks defined
	stepSeq := map[string]interface{}{
		"type": "StepSequence/v1",
		"name": "test",
		"spec": map[string]interface{}{
			"deploy": map[string]interface{}{
				"hooks": map[string]interface{}{},
			},
		},
	}

	deploy, _ := createInitializeTestOrganizationStructure(t, ctx, client, stepSeq)

	job := createMockInitializeJob(InitializeDeployJobArgs{
		DeployID: deploy.PublicID.String(),
	})

	err := worker.Work(ctx, job)
	require.NoError(t, err)

	// Verify deploy was marked as success
	reloadedDeploy, err := client.Deploy.Get(ctx, deploy.ID)
	require.NoError(t, err)
	assert.Equal(t, edeploy.StatusSuccess, reloadedDeploy.Status)

	// Verify no steps were created
	steps, err := client.DeployStep.Query().
		Where(deploystep.HasDeployWith(edeploy.ID(deploy.ID))).
		All(ctx)
	require.NoError(t, err)
	assert.Empty(t, steps)
}

func TestInitializeDeployWorker_FirstStepEnqueued(t *testing.T) {
	worker, client, ctx := setupInitializeWorker(t)
	defer client.Close()

	stepSeq := map[string]interface{}{
		"type": "StepSequence/v1",
		"name": "test",
		"spec": map[string]interface{}{
			"deploy": map[string]interface{}{
				"hooks": map[string]interface{}{
					"pre": map[string]interface{}{
						"steps": []map[string]interface{}{
							{
								"name": "pre-step",
								"type": "stdlib.log",
								"spec": map[string]interface{}{
									"message": "First step",
								},
							},
						},
					},
					"execute": map[string]interface{}{
						"steps": []map[string]interface{}{
							{
								"name": "execute-step",
								"type": "stdlib.log",
								"spec": map[string]interface{}{
									"message": "Execute",
								},
							},
						},
					},
				},
			},
		},
	}

	deploy, _ := createInitializeTestOrganizationStructure(t, ctx, client, stepSeq)

	job := createMockInitializeJob(InitializeDeployJobArgs{
		DeployID: deploy.PublicID.String(),
	})

	err := worker.Work(ctx, job)
	require.NoError(t, err)

	// Verify the first step exists and is correct
	steps, err := client.DeployStep.Query().
		Where(deploystep.HasDeployWith(edeploy.ID(deploy.ID))).
		Where(deploystep.HookNameEQ("pre")).
		Order(deploystep.ByStepIndex()).
		All(ctx)
	require.NoError(t, err)
	assert.Len(t, steps, 1)
	assert.Equal(t, 0, steps[0].StepIndex)
	assert.Equal(t, "stdlib.log", steps[0].StepType)
}

func TestInitializeDeployWorker_StepIndicesCorrect(t *testing.T) {
	worker, client, ctx := setupInitializeWorker(t)
	defer client.Close()

	stepSeq := map[string]interface{}{
		"type": "StepSequence/v1",
		"name": "test",
		"spec": map[string]interface{}{
			"deploy": map[string]interface{}{
				"hooks": map[string]interface{}{
					"execute": map[string]interface{}{
						"steps": []map[string]interface{}{
							{
								"name": "step-1",
								"type": "stdlib.log",
								"spec": map[string]interface{}{"message": "Step 1"},
							},
							{
								"name": "step-2",
								"type": "stdlib.log",
								"spec": map[string]interface{}{"message": "Step 2"},
							},
							{
								"name": "step-3",
								"type": "stdlib.log",
								"spec": map[string]interface{}{"message": "Step 3"},
							},
						},
					},
				},
			},
		},
	}

	deploy, _ := createInitializeTestOrganizationStructure(t, ctx, client, stepSeq)

	job := createMockInitializeJob(InitializeDeployJobArgs{
		DeployID: deploy.PublicID.String(),
	})

	err := worker.Work(ctx, job)
	require.NoError(t, err)

	// Verify steps have correct indices
	steps, err := client.DeployStep.Query().
		Where(deploystep.HasDeployWith(edeploy.ID(deploy.ID))).
		Order(deploystep.ByStepIndex()).
		All(ctx)
	require.NoError(t, err)
	assert.Len(t, steps, 3)

	for i, step := range steps {
		assert.Equal(t, i, step.StepIndex)
		assert.Equal(t, fmt.Sprintf("Step %d", i+1), step.StepConfig["message"])
	}
}

func TestInitializeDeployWorker_StepConfigPreserved(t *testing.T) {
	worker, client, ctx := setupInitializeWorker(t)
	defer client.Close()

	stepSeq := map[string]interface{}{
		"type": "StepSequence/v1",
		"name": "test",
		"spec": map[string]interface{}{
			"deploy": map[string]interface{}{
				"hooks": map[string]interface{}{
					"execute": map[string]interface{}{
						"steps": []map[string]interface{}{
							{
								"name": "complex-step",
								"type": "stdlib.log",
								"spec": map[string]interface{}{
									"message": "Complex message",
									"level":   "info",
									"tags":    []string{"tag1", "tag2"},
									"metadata": map[string]interface{}{
										"key1": "value1",
										"key2": 123,
									},
								},
							},
						},
					},
				},
			},
		},
	}

	deploy, _ := createInitializeTestOrganizationStructure(t, ctx, client, stepSeq)

	job := createMockInitializeJob(InitializeDeployJobArgs{
		DeployID: deploy.PublicID.String(),
	})

	err := worker.Work(ctx, job)
	require.NoError(t, err)

	// Verify step config was preserved correctly
	steps, err := client.DeployStep.Query().
		Where(deploystep.HasDeployWith(edeploy.ID(deploy.ID))).
		All(ctx)
	require.NoError(t, err)
	require.Len(t, steps, 1)

	step := steps[0]
	assert.Equal(t, "Complex message", step.StepConfig["message"])
	assert.Equal(t, "info", step.StepConfig["level"])

	// Verify tags array
	tags, ok := step.StepConfig["tags"].([]interface{})
	require.True(t, ok)
	assert.Len(t, tags, 2)

	// Verify nested metadata
	metadata, ok := step.StepConfig["metadata"].(map[string]interface{})
	require.True(t, ok)
	assert.Equal(t, "value1", metadata["key1"])

	// JSON numbers come back as float64
	assert.Equal(t, float64(123), metadata["key2"])
}

func TestInitializeDeployWorker_StepSequenceStoredInDeploy(t *testing.T) {
	worker, client, ctx := setupInitializeWorker(t)
	defer client.Close()

	stepSeq := map[string]interface{}{
		"type": "StepSequence/v1",
		"name": "test-sequence",
		"spec": map[string]interface{}{
			"deploy": map[string]interface{}{
				"hooks": map[string]interface{}{
					"execute": map[string]interface{}{
						"steps": []map[string]interface{}{
							{
								"name": "test-step",
								"type": "stdlib.log",
								"spec": map[string]interface{}{"message": "Test"},
							},
						},
					},
				},
			},
		},
	}

	deploy, _ := createInitializeTestOrganizationStructure(t, ctx, client, stepSeq)

	job := createMockInitializeJob(InitializeDeployJobArgs{
		DeployID: deploy.PublicID.String(),
	})

	err := worker.Work(ctx, job)
	require.NoError(t, err)

	// Verify step sequence was stored in deploy
	reloadedDeploy, err := client.Deploy.Get(ctx, deploy.ID)
	require.NoError(t, err)
	assert.NotEmpty(t, reloadedDeploy.StepSequenceDefinition)

	// Parse and verify the stored sequence
	var storedSeq map[string]interface{}
	err = json.Unmarshal([]byte(reloadedDeploy.StepSequenceDefinition), &storedSeq)
	require.NoError(t, err)
	assert.Equal(t, "StepSequence/v1", storedSeq["type"])
	assert.Equal(t, "test-sequence", storedSeq["name"])
}

// Helper function to filter steps by hook name
func filterStepsByHook(steps []*ent.DeployStep, hookName string) []*ent.DeployStep {
	var filtered []*ent.DeployStep
	for _, step := range steps {
		if step.HookName == hookName {
			filtered = append(filtered, step)
		}
	}
	return filtered
}

// testOrgSlug derives a unique, URL-safe organization name from the test name.
// Organization names are globally unique now, so a fixture reused across tests
// in one database cannot use a fixed value.
func testOrgSlug(t *testing.T) string {
	slug := strings.ToLower(t.Name())
	slug = regexp.MustCompile(`[^a-z0-9]+`).ReplaceAllString(slug, "-")
	slug = strings.Trim(slug, "-")
	if len(slug) > 63 {
		slug = strings.Trim(slug[:63], "-")
	}
	return slug
}

// assertDeployFailedForMissingStepSequence checks that a deploy whose
// application has no step sequence ends as failed. Creating a deploy refuses
// such an application, but one that reaches the worker anyway must end rather
// than wait forever, and must not be recorded as a release.
func assertDeployFailedForMissingStepSequence(t *testing.T, ctx context.Context, client *ent.Client, deployID int) {
	t.Helper()
	reloaded, err := client.Deploy.Get(ctx, deployID)
	require.NoError(t, err)
	assert.Equal(t, edeploy.StatusFailure, reloaded.Status)
	assert.False(t, reloaded.Finished.IsZero(), "it is finished")
}
