package repository

import (
	"context"
	"launchbay/ent/enttest"
	"testing"

	"github.com/google/uuid"
	_ "github.com/mattn/go-sqlite3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestApplicationCurrentVersionRepository(t *testing.T) {
	client := enttest.Open(t, "sqlite3", "file:ent?mode=memory&cache=shared&_fk=1")
	defer client.Close()

	ctx := context.Background()
	repo := NewApplicationCurrentVersionRepository(client)

	// Create test data
	org, err := client.Organization.Create().
		SetPublicID(uuid.New()).
		SetName("test-org").
		SetDisplayName("Test Org").
		Save(ctx)
	require.NoError(t, err)

	dimGroup, err := client.DimensionGroup.Create().
		SetPublicID(uuid.New()).
		SetName("Test Dimensions").
		SetOrganizationID(org.ID).
		SetConfig(map[string]interface{}{}).
		Save(ctx)
	require.NoError(t, err)

	appGroup, err := client.ApplicationGroup.Create().
		SetPublicID(uuid.New()).
		SetName("Test App Group").
		SetOrganizationID(org.ID).
		Save(ctx)
	require.NoError(t, err)

	app, err := client.Application.Create().
		SetPublicID(uuid.New()).
		SetName("Test App").
		SetApplicationgroupID(appGroup.ID).
		SetDimensiongroupID(dimGroup.ID).
		Save(ctx)
	require.NoError(t, err)

	version, err := client.Version.Create().
		SetPublicID(uuid.New()).
		SetVersion("1.0.0").
		SetApplicationID(app.ID).
		Save(ctx)
	require.NoError(t, err)

	deploy, err := client.Deploy.Create().
		SetPublicID(uuid.New()).
		SetStatus("success").
		SetTargets(map[string]string{"env": "prod", "region": "us"}).
		SetVariables(map[string]any{"env": "prod", "region": "us"}).
		SetVersionID(version.ID).
		SetApplicationID(app.ID).
		Save(ctx)
	require.NoError(t, err)

	t.Run("UpsertCurrentVersion creates new record", func(t *testing.T) {
		dimensions := map[string]string{"env": "prod", "region": "us"}

		cv, err := repo.UpsertCurrentVersion(ctx, app.ID, dimensions, version.ID, deploy.ID)
		require.NoError(t, err)
		assert.NotNil(t, cv)
		assert.Equal(t, app.ID, cv.ApplicationID)
		assert.Equal(t, version.ID, cv.CurrentVersionID)
		assert.Equal(t, deploy.ID, cv.CurrentDeployID)
		assert.Equal(t, dimensions, cv.DimensionCombination)
	})

	t.Run("GetCurrentVersionForDimensions retrieves existing record", func(t *testing.T) {
		dimensions := map[string]string{"env": "prod", "region": "us"}

		cv, err := repo.GetCurrentVersionForDimensions(ctx, app.ID, dimensions)
		require.NoError(t, err)
		assert.NotNil(t, cv)
		assert.Equal(t, app.ID, cv.ApplicationID)
		assert.Equal(t, version.ID, cv.CurrentVersionID)
		assert.Equal(t, deploy.ID, cv.CurrentDeployID)
	})

	t.Run("UpsertCurrentVersion updates existing record", func(t *testing.T) {
		// Create a new version and deploy
		version2, err := client.Version.Create().
			SetPublicID(uuid.New()).
			SetVersion("2.0.0").
			SetApplicationID(app.ID).
			Save(ctx)
		require.NoError(t, err)

		deploy2, err := client.Deploy.Create().
			SetPublicID(uuid.New()).
			SetStatus("success").
			SetTargets(map[string]string{"env": "prod", "region": "us"}).
			SetVariables(map[string]any{"env": "prod", "region": "us"}).
			SetVersionID(version2.ID).
			SetApplicationID(app.ID).
			Save(ctx)
		require.NoError(t, err)

		dimensions := map[string]string{"env": "prod", "region": "us"}

		cv, err := repo.UpsertCurrentVersion(ctx, app.ID, dimensions, version2.ID, deploy2.ID)
		require.NoError(t, err)
		assert.NotNil(t, cv)
		assert.Equal(t, version2.ID, cv.CurrentVersionID)
		assert.Equal(t, deploy2.ID, cv.CurrentDeployID)
	})

	t.Run("GetAllCurrentVersionsForApplication retrieves all records", func(t *testing.T) {
		// Create another dimension combination
		deploy3, err := client.Deploy.Create().
			SetPublicID(uuid.New()).
			SetStatus("success").
			SetTargets(map[string]string{"env": "staging", "region": "eu"}).
			SetVariables(map[string]any{"env": "staging", "region": "eu"}).
			SetVersionID(version.ID).
			SetApplicationID(app.ID).
			Save(ctx)
		require.NoError(t, err)

		dimensions2 := map[string]string{"env": "staging", "region": "eu"}
		_, err = repo.UpsertCurrentVersion(ctx, app.ID, dimensions2, version.ID, deploy3.ID)
		require.NoError(t, err)

		cvs, err := repo.GetAllCurrentVersionsForApplication(ctx, app.ID)
		require.NoError(t, err)
		assert.GreaterOrEqual(t, len(cvs), 2)
	})

	t.Run("GetCurrentVersionForDimensions returns not found for non-existent dimension", func(t *testing.T) {
		dimensions := map[string]string{"env": "dev", "region": "asia"}

		cv, err := repo.GetCurrentVersionForDimensions(ctx, app.ID, dimensions)
		assert.Error(t, err)
		assert.Nil(t, cv)
	})
}
