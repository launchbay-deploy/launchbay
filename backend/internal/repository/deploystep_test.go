package repository

import (
	"context"
	"launchbay/ent/deploystep"
	"launchbay/ent/enttest"
	"testing"

	"github.com/google/uuid"
	_ "github.com/mattn/go-sqlite3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDeployStepRepository_Create(t *testing.T) {
	client := enttest.Open(t, "sqlite3", "file:ent?mode=memory&cache=shared&_fk=1")
	defer client.Close()

	ctx := context.Background()

	// Create a deploy first
	deploy, err := client.Deploy.Create().
		SetPublicID(uuid.New()).
		SetStatus("pending").
		SetTargets(map[string]string{"env": "staging"}).
		Save(ctx)
	require.NoError(t, err)

	// Create repository
	repo := NewDeployStepRepository(client)

	// Test Create
	stepConfig := map[string]interface{}{
		"message": "test message",
	}

	step, err := repo.Create(ctx, deploy.ID, "pre", 0, "log test", "stdlib.log", stepConfig)
	require.NoError(t, err)
	assert.NotNil(t, step)
	assert.Equal(t, "pre", step.HookName)
	assert.Equal(t, 0, step.StepIndex)
	assert.Equal(t, "stdlib.log", step.StepType)
	assert.Equal(t, deploystep.StatusPending, step.Status)
	assert.NotEqual(t, uuid.Nil, step.PublicID)
}

func TestDeployStepRepository_GetAllByDeployID(t *testing.T) {
	client := enttest.Open(t, "sqlite3", "file:ent?mode=memory&cache=shared&_fk=1")
	defer client.Close()

	ctx := context.Background()

	// Create a deploy
	deploy, err := client.Deploy.Create().
		SetPublicID(uuid.New()).
		SetStatus("pending").
		SetTargets(map[string]string{"env": "staging"}).
		Save(ctx)
	require.NoError(t, err)

	// Create repository
	repo := NewDeployStepRepository(client)

	// Create multiple steps
	_, err = repo.Create(ctx, deploy.ID, "pre", 0, "log step 1", "stdlib.log", map[string]interface{}{"message": "step 1"})
	require.NoError(t, err)

	_, err = repo.Create(ctx, deploy.ID, "pre", 1, "wait step", "stdlib.wait", map[string]interface{}{"waitTimeSecs": 5})
	require.NoError(t, err)

	_, err = repo.Create(ctx, deploy.ID, "execute", 0, "log step 3", "stdlib.log", map[string]interface{}{"message": "step 3"})
	require.NoError(t, err)

	// Get all steps
	steps, err := repo.GetAllByDeployID(ctx, deploy.ID)
	require.NoError(t, err)
	assert.Len(t, steps, 3)

	// Verify order (should be ordered by hook_name, then step_index)
	assert.Equal(t, "execute", steps[0].HookName)
	assert.Equal(t, 0, steps[0].StepIndex)
	assert.Equal(t, "pre", steps[1].HookName)
	assert.Equal(t, 0, steps[1].StepIndex)
	assert.Equal(t, "pre", steps[2].HookName)
	assert.Equal(t, 1, steps[2].StepIndex)
}

func TestDeployStepRepository_MarkStarted(t *testing.T) {
	client := enttest.Open(t, "sqlite3", "file:ent?mode=memory&cache=shared&_fk=1")
	defer client.Close()

	ctx := context.Background()

	// Create a deploy
	deploy, err := client.Deploy.Create().
		SetPublicID(uuid.New()).
		SetStatus("pending").
		SetTargets(map[string]string{"env": "staging"}).
		Save(ctx)
	require.NoError(t, err)

	// Create repository
	repo := NewDeployStepRepository(client)

	// Create a step
	step, err := repo.Create(ctx, deploy.ID, "pre", 0, "log test", "stdlib.log", map[string]interface{}{})
	require.NoError(t, err)

	// Mark as started
	updatedStep, err := repo.MarkStarted(ctx, step.PublicID)
	require.NoError(t, err)
	assert.Equal(t, deploystep.StatusRunning, updatedStep.Status)
	assert.NotNil(t, updatedStep.StartedAt)
}

func TestDeployStepRepository_MarkCompleted(t *testing.T) {
	client := enttest.Open(t, "sqlite3", "file:ent?mode=memory&cache=shared&_fk=1")
	defer client.Close()

	ctx := context.Background()

	// Create a deploy
	deploy, err := client.Deploy.Create().
		SetPublicID(uuid.New()).
		SetStatus("pending").
		SetTargets(map[string]string{"env": "staging"}).
		Save(ctx)
	require.NoError(t, err)

	// Create repository
	repo := NewDeployStepRepository(client)

	// Create a step
	step, err := repo.Create(ctx, deploy.ID, "pre", 0, "log test", "stdlib.log", map[string]interface{}{})
	require.NoError(t, err)

	// Mark as completed successfully
	output := "Log message executed"
	updatedStep, err := repo.MarkCompleted(ctx, step.PublicID, deploystep.StatusSuccess, []string{output}, nil)
	require.NoError(t, err)
	assert.Equal(t, deploystep.StatusSuccess, updatedStep.Status)
	assert.Equal(t, output, updatedStep.Output)
	assert.NotNil(t, updatedStep.CompletedAt)

	// Test with error
	step2, err := repo.Create(ctx, deploy.ID, "pre", 1, "log test 2", "stdlib.log", map[string]interface{}{})
	require.NoError(t, err)

	errorMsg := "Something went wrong"
	updatedStep2, err := repo.MarkCompleted(ctx, step2.PublicID, deploystep.StatusFailure, []string{}, &errorMsg)
	require.NoError(t, err)
	assert.Equal(t, deploystep.StatusFailure, updatedStep2.Status)
	assert.Equal(t, errorMsg, updatedStep2.ErrorMessage)
}
