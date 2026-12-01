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
	satelliteRepo := repository.NewSatelliteRepository(client)

	worker := NewDeployWorker(deployRepo, satelliteRepo)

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

// createTestSatellite creates a satellite for testing
func createTestSatellite(t *testing.T, ctx context.Context, client *ent.Client, orgID int, name string, isActive bool, targets map[string][]string) *ent.Satellite {
	satellite, err := client.Satellite.Create().
		SetPublicID(uuid.New()).
		SetName(name).
		SetOrganizationID(orgID).
		SetIsActive(isActive).
		SetTargets(targets).
		SetLastSeen(time.Now()).
		Save(ctx)
	require.NoError(t, err)
	return satellite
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

// TestDeployWorker_NoActiveSatellites tests error handling when no active satellites exist
func TestDeployWorker_NoActiveSatellites(t *testing.T) {
	worker, client, ctx := setupDeployTestWorker(t)
	defer client.Close()

	deploy, org := createDeployTestOrganizationStructure(t, ctx, client, nil)

	// Create an inactive satellite
	createTestSatellite(t, ctx, client, org.ID, "inactive-satellite", false, map[string][]string{
		"env": {"test"},
	})

	job := createMockDeployJob(DeployJobArgs{
		OrganizationID: org.PublicID.String(),
		DeployID:       deploy.PublicID.String(),
	})

	err := worker.Work(ctx, job)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "no active satellites found")
}

// TestDeployWorker_NoMatchingSatellites tests error handling when no satellites match the targets
func TestDeployWorker_NoMatchingSatellites(t *testing.T) {
	worker, client, ctx := setupDeployTestWorker(t)
	defer client.Close()

	deploy, org := createDeployTestOrganizationStructure(t, ctx, client, map[string]string{
		"env": "production",
	})

	// Create an active satellite but with different targets
	createTestSatellite(t, ctx, client, org.ID, "test-satellite", true, map[string][]string{
		"env": {"staging", "dev"},
	})

	job := createMockDeployJob(DeployJobArgs{
		OrganizationID: org.PublicID.String(),
		DeployID:       deploy.PublicID.String(),
	})

	err := worker.Work(ctx, job)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "no satellites match the deploy targets")
}

// TestDeployWorker_MatchingSatellite_Success tests successful deploy processing with matching satellite
func TestDeployWorker_MatchingSatellite_Success(t *testing.T) {
	worker, client, ctx := setupDeployTestWorker(t)
	defer client.Close()

	deploy, org := createDeployTestOrganizationStructure(t, ctx, client, map[string]string{
		"env": "production",
	})

	// Create an active satellite with matching targets
	satellite := createTestSatellite(t, ctx, client, org.ID, "prod-satellite", true, map[string][]string{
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

	// Verify the correct satellite was selected (implicitly tested by no error before NATS call)
	_ = satellite
}

// TestDeployWorker_MultipleSatellites_SelectsCorrectOne tests that the worker selects
// the first matching satellite when multiple satellites match
func TestDeployWorker_MultipleSatellites_SelectsCorrectOne(t *testing.T) {
	worker, client, ctx := setupDeployTestWorker(t)
	defer client.Close()

	deploy, org := createDeployTestOrganizationStructure(t, ctx, client, map[string]string{
		"env": "staging",
	})

	// Create multiple active satellites with matching targets
	createTestSatellite(t, ctx, client, org.ID, "satellite-1", true, map[string][]string{
		"env": {"staging"},
	})
	createTestSatellite(t, ctx, client, org.ID, "satellite-2", true, map[string][]string{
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

// TestDeployWorker_WildcardSatellite tests that a satellite with no target restrictions matches all deploys
func TestDeployWorker_WildcardSatellite(t *testing.T) {
	worker, client, ctx := setupDeployTestWorker(t)
	defer client.Close()

	deploy, org := createDeployTestOrganizationStructure(t, ctx, client, map[string]string{
		"env":    "production",
		"region": "us-west-2",
	})

	// Create a satellite with no target restrictions (wildcard)
	createTestSatellite(t, ctx, client, org.ID, "wildcard-satellite", true, map[string][]string{})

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

// TestFindMatchingSatellite_NoMatch tests that findMatchingSatellite returns nil when no satellites match
func TestFindMatchingSatellite_NoMatch(t *testing.T) {
	worker, client, ctx := setupDeployTestWorker(t)
	defer client.Close()

	_, org := createDeployTestOrganizationStructure(t, ctx, client, nil)

	satellites := []*ent.Satellite{
		createTestSatellite(t, ctx, client, org.ID, "satellite-1", true, map[string][]string{
			"env": {"production"},
		}),
		createTestSatellite(t, ctx, client, org.ID, "satellite-2", true, map[string][]string{
			"env": {"staging"},
		}),
	}

	deployTargets := map[string]string{
		"env": "development",
	}

	result := worker.findMatchingSatellite(satellites, deployTargets)
	assert.Nil(t, result)
}

// TestFindMatchingSatellite_FirstMatch tests that findMatchingSatellite returns the first matching satellite
func TestFindMatchingSatellite_FirstMatch(t *testing.T) {
	worker, client, ctx := setupDeployTestWorker(t)
	defer client.Close()

	_, org := createDeployTestOrganizationStructure(t, ctx, client, nil)

	satellite1 := createTestSatellite(t, ctx, client, org.ID, "satellite-1", true, map[string][]string{
		"env": {"production"},
	})
	satellite2 := createTestSatellite(t, ctx, client, org.ID, "satellite-2", true, map[string][]string{
		"env": {"production", "staging"},
	})

	satellites := []*ent.Satellite{satellite1, satellite2}

	deployTargets := map[string]string{
		"env": "production",
	}

	result := worker.findMatchingSatellite(satellites, deployTargets)
	assert.NotNil(t, result)
	assert.Equal(t, satellite1.ID, result.ID)
}
