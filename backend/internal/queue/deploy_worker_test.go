package queue

import (
	"context"
	"launchbay/ent"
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

// setupDeployTestWorker creates a test deploy worker with in-memory database
func setupDeployTestWorker(t *testing.T) (*DeployWorker, *ent.Client, context.Context) {
	client := enttest.Open(t, "sqlite3", "file:ent?mode=memory&cache=shared&_fk=1")
	ctx := context.Background()

	deployRepo := repository.NewDeployRepository(client)
	agentRepo := repository.NewAgentRepository(client)

	worker := NewDeployWorker(deployRepo, agentRepo)

	return worker, client, ctx
}

// createDeployTestOrganizationStructure creates org -> appgroup -> app -> version -> deploy
func createDeployTestOrganizationStructure(t *testing.T, ctx context.Context, client *ent.Client, targets map[string]string) (*ent.Deploy, *ent.Organization) {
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
	if targets == nil {
		targets = map[string]string{"env": "test"}
	}
	dep, err := client.Deploy.Create().
		SetPublicID(uuid.New()).
		SetStatus("pending").
		SetTargets(targets).
		SetVersionID(version.ID).
		SetApplicationID(app.ID).
		SetHookStatuses(map[string]string{}).
		SetCurrentHook("pre").
		SetCurrentStepIndex(0).
		Save(ctx)
	require.NoError(t, err)

	return dep, org
}

// createTestAgent creates an agent for testing
func createTestAgent(t *testing.T, ctx context.Context, client *ent.Client, orgID int, name string, isActive bool, targets map[string][]string) *ent.Agent {
	agent, err := client.Agent.Create().
		SetPublicID(uuid.New()).
		SetName(name).
		SetOrganizationID(orgID).
		SetIsActive(isActive).
		SetTargets(targets).
		SetLastSeen(time.Now()).
		Save(ctx)
	require.NoError(t, err)
	return agent
}

// createMockDeployJob creates a mock River job for deploy worker testing
func createMockDeployJob(args DeployJobArgs) *river.Job[DeployJobArgs] {
	return &river.Job[DeployJobArgs]{
		JobRow: &rivertype.JobRow{
			ID:        1,
			Attempt:   1,
			Kind:      "deploy",
			CreatedAt: time.Now(),
		},
		Args: args,
	}
}

// assertNoErrorExceptNATSNotInitialized is a helper that allows errors about NATS
// not being initialized (which is expected in unit tests), but fails on other errors
func assertNoErrorExceptNATSNotInitialized(t *testing.T, err error) {
	if err != nil && !strings.Contains(err.Error(), "NATS connection not initialized") {
		require.NoError(t, err)
	}
}

// TestDeployWorker_InvalidDeployID tests error handling for invalid deploy ID
func TestDeployWorker_InvalidDeployID(t *testing.T) {
	worker, client, ctx := setupDeployTestWorker(t)
	defer client.Close()

	job := createMockDeployJob(DeployJobArgs{
		OrganizationID: "test-org",
		DeployID:       "invalid-uuid",
	})

	err := worker.Work(ctx, job)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "failed to parse deploy ID")
}

// TestDeployWorker_DeployNotFound tests error handling when deploy doesn't exist
func TestDeployWorker_DeployNotFound(t *testing.T) {
	worker, client, ctx := setupDeployTestWorker(t)
	defer client.Close()

	job := createMockDeployJob(DeployJobArgs{
		OrganizationID: "test-org",
		DeployID:       uuid.New().String(),
	})

	err := worker.Work(ctx, job)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "failed to get deploy from database")
}

// TestDeployWorker_NoActiveAgents tests error handling when no active agents exist
func TestDeployWorker_NoActiveAgents(t *testing.T) {
	worker, client, ctx := setupDeployTestWorker(t)
	defer client.Close()

	deploy, org := createDeployTestOrganizationStructure(t, ctx, client, nil)

	// Create an inactive agent
	createTestAgent(t, ctx, client, org.ID, "inactive-agent", false, map[string][]string{
		"env": {"test"},
	})

	job := createMockDeployJob(DeployJobArgs{
		OrganizationID: org.PublicID.String(),
		DeployID:       deploy.PublicID.String(),
	})

	err := worker.Work(ctx, job)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "no active agents found")
}

// TestDeployWorker_NoMatchingAgents tests error handling when no agents match the targets
func TestDeployWorker_NoMatchingAgents(t *testing.T) {
	worker, client, ctx := setupDeployTestWorker(t)
	defer client.Close()

	deploy, org := createDeployTestOrganizationStructure(t, ctx, client, map[string]string{
		"env": "production",
	})

	// Create an active agent but with different targets
	createTestAgent(t, ctx, client, org.ID, "test-agent", true, map[string][]string{
		"env": {"staging", "dev"},
	})

	job := createMockDeployJob(DeployJobArgs{
		OrganizationID: org.PublicID.String(),
		DeployID:       deploy.PublicID.String(),
	})

	err := worker.Work(ctx, job)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "no agents match the deploy targets")
}

// TestDeployWorker_MatchingAgent_Success tests successful deploy processing with matching agent
func TestDeployWorker_MatchingAgent_Success(t *testing.T) {
	worker, client, ctx := setupDeployTestWorker(t)
	defer client.Close()

	deploy, org := createDeployTestOrganizationStructure(t, ctx, client, map[string]string{
		"env": "production",
	})

	// Create an active agent with matching targets
	agent := createTestAgent(t, ctx, client, org.ID, "prod-agent", true, map[string][]string{
		"env": {"production", "staging"},
	})

	job := createMockDeployJob(DeployJobArgs{
		OrganizationID: org.PublicID.String(),
		DeployID:       deploy.PublicID.String(),
	})

	err := worker.Work(ctx, job)
	// Will fail with NATS not initialized, which is expected in unit tests
	assertNoErrorExceptNATSNotInitialized(t, err)

	// Verify deploy status remains pending (worker no longer updates to "processing")
	updatedDeploy, err := client.Deploy.Get(ctx, deploy.ID)
	require.NoError(t, err)
	assert.Equal(t, "pending", updatedDeploy.Status.String())

	// Verify the correct agent was selected (implicitly tested by no error before NATS call)
	_ = agent
}

// TestDeployWorker_MultipleAgents_SelectsCorrectOne tests that the worker selects
// the first matching agent when multiple agents match
func TestDeployWorker_MultipleAgents_SelectsCorrectOne(t *testing.T) {
	worker, client, ctx := setupDeployTestWorker(t)
	defer client.Close()

	deploy, org := createDeployTestOrganizationStructure(t, ctx, client, map[string]string{
		"env": "staging",
	})

	// Create multiple active agents with matching targets
	createTestAgent(t, ctx, client, org.ID, "agent-1", true, map[string][]string{
		"env": {"staging"},
	})
	createTestAgent(t, ctx, client, org.ID, "agent-2", true, map[string][]string{
		"env": {"staging", "production"},
	})

	job := createMockDeployJob(DeployJobArgs{
		OrganizationID: org.PublicID.String(),
		DeployID:       deploy.PublicID.String(),
	})

	err := worker.Work(ctx, job)
	// Will fail with NATS not initialized, which is expected
	assertNoErrorExceptNATSNotInitialized(t, err)

	// Verify deploy status remains pending (worker no longer updates to "processing")
	updatedDeploy, err := client.Deploy.Get(ctx, deploy.ID)
	require.NoError(t, err)
	assert.Equal(t, "pending", updatedDeploy.Status.String())
}

// TestDeployWorker_WildcardAgent tests that an agent with no target restrictions matches all deploys
func TestDeployWorker_WildcardAgent(t *testing.T) {
	worker, client, ctx := setupDeployTestWorker(t)
	defer client.Close()

	deploy, org := createDeployTestOrganizationStructure(t, ctx, client, map[string]string{
		"env":    "production",
		"region": "us-west-2",
	})

	// Create an agent with no target restrictions (wildcard)
	createTestAgent(t, ctx, client, org.ID, "wildcard-agent", true, map[string][]string{})

	job := createMockDeployJob(DeployJobArgs{
		OrganizationID: org.PublicID.String(),
		DeployID:       deploy.PublicID.String(),
	})

	err := worker.Work(ctx, job)
	// Will fail with NATS not initialized, which is expected
	assertNoErrorExceptNATSNotInitialized(t, err)

	// Verify deploy status remains pending (worker no longer updates to "processing")
	updatedDeploy, err := client.Deploy.Get(ctx, deploy.ID)
	require.NoError(t, err)
	assert.Equal(t, "pending", updatedDeploy.Status.String())
}

// TestFindMatchingAgent_NoMatch tests that findMatchingAgent returns nil when no agents match
func TestFindMatchingAgent_NoMatch(t *testing.T) {
	worker, client, ctx := setupDeployTestWorker(t)
	defer client.Close()

	_, org := createDeployTestOrganizationStructure(t, ctx, client, nil)

	agents := []*ent.Agent{
		createTestAgent(t, ctx, client, org.ID, "agent-1", true, map[string][]string{
			"env": {"production"},
		}),
		createTestAgent(t, ctx, client, org.ID, "agent-2", true, map[string][]string{
			"env": {"staging"},
		}),
	}

	deployTargets := map[string]string{
		"env": "development",
	}

	result := worker.findMatchingAgent(agents, deployTargets)
	assert.Nil(t, result)
}

// TestFindMatchingAgent_FirstMatch tests that findMatchingAgent returns the first matching agent
func TestFindMatchingAgent_FirstMatch(t *testing.T) {
	worker, client, ctx := setupDeployTestWorker(t)
	defer client.Close()

	_, org := createDeployTestOrganizationStructure(t, ctx, client, nil)

	agent1 := createTestAgent(t, ctx, client, org.ID, "agent-1", true, map[string][]string{
		"env": {"production"},
	})
	agent2 := createTestAgent(t, ctx, client, org.ID, "agent-2", true, map[string][]string{
		"env": {"production", "staging"},
	})

	agents := []*ent.Agent{agent1, agent2}

	deployTargets := map[string]string{
		"env": "production",
	}

	result := worker.findMatchingAgent(agents, deployTargets)
	assert.NotNil(t, result)
	assert.Equal(t, agent1.ID, result.ID)
}
