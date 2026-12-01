package repository

import (
	"context"
	"launchbay/ent/deploy"
	"launchbay/ent/enttest"
	"testing"
	"time"

	"github.com/google/uuid"
	_ "github.com/mattn/go-sqlite3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDeployRepository_GetByPublicID(t *testing.T) {
	client := enttest.Open(t, "sqlite3", "file:ent?mode=memory&cache=shared&_fk=1")
	defer client.Close()
	ctx := context.Background()

	// Setup dependencies
	org, err := client.Organization.Create().
		SetPublicID(uuid.New()).
		SetName("test-org").
		SetDisplayName("Test Org").
		Save(ctx)
	require.NoError(t, err)

	appGroup, err := client.ApplicationGroup.Create().
		SetPublicID(uuid.New()).
		SetName("test-group").
		SetOrganizationID(org.ID).
		Save(ctx)
	require.NoError(t, err)

	dimGroup, err := client.DimensionGroup.Create().
		SetPublicID(uuid.New()).
		SetName("test-dims").
		SetDescription("Test Dims").
		SetConfig(map[string]interface{}{}).
		SetOrganizationID(org.ID).
		Save(ctx)
	require.NoError(t, err)

	app, err := client.Application.Create().
		SetPublicID(uuid.New()).
		SetName("test-app").
		SetApplicationgroupID(appGroup.ID).
		SetDimensiongroupID(dimGroup.ID).
		Save(ctx)
	require.NoError(t, err)

	version, err := client.Version.Create().
		SetPublicID(uuid.New()).
		SetVersion("1.0.0").
		SetApplicationID(app.ID).
		SetMetadata(map[string]interface{}{}).
		Save(ctx)
	require.NoError(t, err)

	publicID := uuid.New()
	_, err = client.Deploy.Create().
		SetPublicID(publicID).
		SetStatus("pending").
		SetTargets(map[string]string{}).
		SetVersionID(version.ID).
		SetApplicationID(app.ID).
		Save(ctx)
	require.NoError(t, err)

	repo := NewDeployRepository(client)

	// Test GetByPublicID
	dep, err := repo.GetByPublicID(ctx, publicID, app.ID)
	require.NoError(t, err)
	assert.Equal(t, publicID, dep.PublicID)
	assert.NotNil(t, dep.Edges.Version)

	// Test with wrong app ID
	_, err = repo.GetByPublicID(ctx, publicID, app.ID+1)
	assert.Error(t, err)
}

func TestDeployRepository_GetByPublicIDOnly(t *testing.T) {
	client := enttest.Open(t, "sqlite3", "file:ent?mode=memory&cache=shared&_fk=1")
	defer client.Close()
	ctx := context.Background()

	// Setup dependencies
	org, err := client.Organization.Create().
		SetPublicID(uuid.New()).
		SetName("test-org").
		SetDisplayName("Test Org").
		Save(ctx)
	require.NoError(t, err)

	appGroup, err := client.ApplicationGroup.Create().
		SetPublicID(uuid.New()).
		SetName("test-group").
		SetOrganizationID(org.ID).
		Save(ctx)
	require.NoError(t, err)

	dimGroup, err := client.DimensionGroup.Create().
		SetPublicID(uuid.New()).
		SetName("test-dims").
		SetDescription("Test Dims").
		SetConfig(map[string]interface{}{}).
		SetOrganizationID(org.ID).
		Save(ctx)
	require.NoError(t, err)

	app, err := client.Application.Create().
		SetPublicID(uuid.New()).
		SetName("test-app").
		SetApplicationgroupID(appGroup.ID).
		SetDimensiongroupID(dimGroup.ID).
		Save(ctx)
	require.NoError(t, err)

	version, err := client.Version.Create().
		SetPublicID(uuid.New()).
		SetVersion("1.0.0").
		SetApplicationID(app.ID).
		SetMetadata(map[string]interface{}{}).
		Save(ctx)
	require.NoError(t, err)

	publicID := uuid.New()
	_, err = client.Deploy.Create().
		SetPublicID(publicID).
		SetStatus("pending").
		SetTargets(map[string]string{}).
		SetVersionID(version.ID).
		SetApplicationID(app.ID).
		Save(ctx)
	require.NoError(t, err)

	repo := NewDeployRepository(client)

	// Test GetByPublicIDOnly
	dep, err := repo.GetByPublicIDOnly(ctx, publicID)
	require.NoError(t, err)
	assert.Equal(t, publicID, dep.PublicID)
	// Verify edges are loaded
	require.NotNil(t, dep.Edges.Application)
	require.NotNil(t, dep.Edges.Application.Edges.Applicationgroup)
	require.NotNil(t, dep.Edges.Application.Edges.Applicationgroup.Edges.Organization)
}

func TestDeployRepository_GetAllByVersionID(t *testing.T) {
	client := enttest.Open(t, "sqlite3", "file:ent?mode=memory&cache=shared&_fk=1")
	defer client.Close()
	ctx := context.Background()

	// Setup dependencies
	org, err := client.Organization.Create().
		SetPublicID(uuid.New()).
		SetName("test-org").
		SetDisplayName("Test Org").
		Save(ctx)
	require.NoError(t, err)

	appGroup, err := client.ApplicationGroup.Create().
		SetPublicID(uuid.New()).
		SetName("test-group").
		SetOrganizationID(org.ID).
		Save(ctx)
	require.NoError(t, err)

	dimGroup, err := client.DimensionGroup.Create().
		SetPublicID(uuid.New()).
		SetName("test-dims").
		SetDescription("Test Dims").
		SetConfig(map[string]interface{}{}).
		SetOrganizationID(org.ID).
		Save(ctx)
	require.NoError(t, err)

	app, err := client.Application.Create().
		SetPublicID(uuid.New()).
		SetName("test-app").
		SetApplicationgroupID(appGroup.ID).
		SetDimensiongroupID(dimGroup.ID).
		Save(ctx)
	require.NoError(t, err)

	version, err := client.Version.Create().
		SetPublicID(uuid.New()).
		SetVersion("1.0.0").
		SetApplicationID(app.ID).
		SetMetadata(map[string]interface{}{}).
		Save(ctx)
	require.NoError(t, err)

	// Create multiple deploys
	for i := 0; i < 3; i++ {
		_, err = client.Deploy.Create().
			SetPublicID(uuid.New()).
			SetStatus("pending").
			SetTargets(map[string]string{}).
			SetVersionID(version.ID).
			SetApplicationID(app.ID).
			Save(ctx)
		require.NoError(t, err)
	}

	repo := NewDeployRepository(client)

	// Test GetAllByVersionID
	deploys, err := repo.GetAllByVersionID(ctx, version.ID)
	require.NoError(t, err)
	assert.Len(t, deploys, 3)
}

func TestDeployRepository_GetExecutingByApplicationID(t *testing.T) {
	client := enttest.Open(t, "sqlite3", "file:ent?mode=memory&cache=shared&_fk=1")
	defer client.Close()
	ctx := context.Background()

	// Setup dependencies
	org, err := client.Organization.Create().
		SetPublicID(uuid.New()).
		SetName("test-org").
		SetDisplayName("Test Org").
		Save(ctx)
	require.NoError(t, err)

	appGroup, err := client.ApplicationGroup.Create().
		SetPublicID(uuid.New()).
		SetName("test-group").
		SetOrganizationID(org.ID).
		Save(ctx)
	require.NoError(t, err)

	dimGroup, err := client.DimensionGroup.Create().
		SetPublicID(uuid.New()).
		SetName("test-dims").
		SetDescription("Test Dims").
		SetConfig(map[string]interface{}{}).
		SetOrganizationID(org.ID).
		Save(ctx)
	require.NoError(t, err)

	app, err := client.Application.Create().
		SetPublicID(uuid.New()).
		SetName("test-app").
		SetApplicationgroupID(appGroup.ID).
		SetDimensiongroupID(dimGroup.ID).
		Save(ctx)
	require.NoError(t, err)

	version, err := client.Version.Create().
		SetPublicID(uuid.New()).
		SetVersion("1.0.0").
		SetApplicationID(app.ID).
		SetMetadata(map[string]interface{}{}).
		Save(ctx)
	require.NoError(t, err)

	// Create pending deploy
	_, err = client.Deploy.Create().
		SetPublicID(uuid.New()).
		SetStatus(deploy.StatusPending).
		SetTargets(map[string]string{}).
		SetVersionID(version.ID).
		SetApplicationID(app.ID).
		Save(ctx)
	require.NoError(t, err)

	// Create running deploy
	_, err = client.Deploy.Create().
		SetPublicID(uuid.New()).
		SetStatus(deploy.StatusRunning).
		SetTargets(map[string]string{}).
		SetVersionID(version.ID).
		SetApplicationID(app.ID).
		Save(ctx)
	require.NoError(t, err)

	// Create success deploy (should not be returned)
	_, err = client.Deploy.Create().
		SetPublicID(uuid.New()).
		SetStatus(deploy.StatusSuccess).
		SetTargets(map[string]string{}).
		SetVersionID(version.ID).
		SetApplicationID(app.ID).
		Save(ctx)
	require.NoError(t, err)

	repo := NewDeployRepository(client)

	// Test GetExecutingByApplicationID
	deploys, err := repo.GetExecutingByApplicationID(ctx, app.ID)
	require.NoError(t, err)
	assert.Len(t, deploys, 2)
	for _, d := range deploys {
		assert.True(t, d.Status == deploy.StatusPending || d.Status == deploy.StatusRunning)
	}
}

func TestDeployRepository_Update(t *testing.T) {
	client := enttest.Open(t, "sqlite3", "file:ent?mode=memory&cache=shared&_fk=1")
	defer client.Close()
	ctx := context.Background()

	// Setup dependencies
	org, err := client.Organization.Create().
		SetPublicID(uuid.New()).
		SetName("test-org").
		SetDisplayName("Test Org").
		Save(ctx)
	require.NoError(t, err)

	appGroup, err := client.ApplicationGroup.Create().
		SetPublicID(uuid.New()).
		SetName("test-group").
		SetOrganizationID(org.ID).
		Save(ctx)
	require.NoError(t, err)

	dimGroup, err := client.DimensionGroup.Create().
		SetPublicID(uuid.New()).
		SetName("test-dims").
		SetDescription("Test Dims").
		SetConfig(map[string]interface{}{}).
		SetOrganizationID(org.ID).
		Save(ctx)
	require.NoError(t, err)

	app, err := client.Application.Create().
		SetPublicID(uuid.New()).
		SetName("test-app").
		SetApplicationgroupID(appGroup.ID).
		SetDimensiongroupID(dimGroup.ID).
		Save(ctx)
	require.NoError(t, err)

	version, err := client.Version.Create().
		SetPublicID(uuid.New()).
		SetVersion("1.0.0").
		SetApplicationID(app.ID).
		SetMetadata(map[string]interface{}{}).
		Save(ctx)
	require.NoError(t, err)

	publicID := uuid.New()
	_, err = client.Deploy.Create().
		SetPublicID(publicID).
		SetStatus("pending").
		SetTargets(map[string]string{}).
		SetVersionID(version.ID).
		SetApplicationID(app.ID).
		Save(ctx)
	require.NoError(t, err)

	repo := NewDeployRepository(client)

	// Test Update
	status := "running"
	now := time.Now()
	updated, err := repo.Update(ctx, publicID, &status, &now, app.ID)
	require.NoError(t, err)
	assert.Equal(t, deploy.StatusRunning, updated.Status)
	// Check time with some tolerance or just that it's set
	assert.False(t, updated.Finished.IsZero())
}

func TestDeployRepository_Delete(t *testing.T) {
	client := enttest.Open(t, "sqlite3", "file:ent?mode=memory&cache=shared&_fk=1")
	defer client.Close()
	ctx := context.Background()

	// Setup dependencies
	org, err := client.Organization.Create().
		SetPublicID(uuid.New()).
		SetName("test-org").
		SetDisplayName("Test Org").
		Save(ctx)
	require.NoError(t, err)

	appGroup, err := client.ApplicationGroup.Create().
		SetPublicID(uuid.New()).
		SetName("test-group").
		SetOrganizationID(org.ID).
		Save(ctx)
	require.NoError(t, err)

	dimGroup, err := client.DimensionGroup.Create().
		SetPublicID(uuid.New()).
		SetName("test-dims").
		SetDescription("Test Dims").
		SetConfig(map[string]interface{}{}).
		SetOrganizationID(org.ID).
		Save(ctx)
	require.NoError(t, err)

	app, err := client.Application.Create().
		SetPublicID(uuid.New()).
		SetName("test-app").
		SetApplicationgroupID(appGroup.ID).
		SetDimensiongroupID(dimGroup.ID).
		Save(ctx)
	require.NoError(t, err)

	version, err := client.Version.Create().
		SetPublicID(uuid.New()).
		SetVersion("1.0.0").
		SetApplicationID(app.ID).
		SetMetadata(map[string]interface{}{}).
		Save(ctx)
	require.NoError(t, err)

	publicID := uuid.New()
	_, err = client.Deploy.Create().
		SetPublicID(publicID).
		SetStatus("pending").
		SetTargets(map[string]string{}).
		SetVersionID(version.ID).
		SetApplicationID(app.ID).
		Save(ctx)
	require.NoError(t, err)

	repo := NewDeployRepository(client)

	// Test Delete
	err = repo.Delete(ctx, publicID, app.ID)
	require.NoError(t, err)

	// Verify it's gone
	exists, err := client.Deploy.Query().Where(deploy.PublicID(publicID)).Exist(ctx)
	require.NoError(t, err)
	assert.False(t, exists)
}
