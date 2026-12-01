package queue

import (
	"bytes"
	"log/slog"
	"testing"

	"launchbay/internal/logger"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// captureLogs redirects both the standard library's default logger and the
// internal logger package at debug level into a buffer for the duration of the
// test, and returns everything written.
//
// Both are needed: the worker logs through package-level slog calls, while
// util and the satellite-dispatch path log through internal/logger.
func captureLogs(t *testing.T) *bytes.Buffer {
	t.Helper()

	var buf bytes.Buffer
	handler := slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug})
	captured := slog.New(handler)

	priorDefault := slog.Default()
	priorLogger := logger.Logger
	slog.SetDefault(captured)
	logger.Logger = captured
	t.Cleanup(func() {
		slog.SetDefault(priorDefault)
		logger.Logger = priorLogger
	})

	return &buf
}

// TestExecuteStepWorker_DoesNotLogDeployVariables is the guarantee that lets a
// resolved secret travel through a deploy without ending up in the worker's
// process log. The deploy carries a variable the step never reads; executing
// the step must not print it anywhere.
//
// See adr/secrets/satellite-side-resolution.md.
func TestExecuteStepWorker_DoesNotLogDeployVariables(t *testing.T) {
	const secretish = "hunter2-do-not-log-this"

	worker, client, ctx := setupTestWorker(t)
	defer client.Close()

	deploy, _ := createTestOrganizationStructure(t, ctx, client)
	_, err := client.Deploy.UpdateOneID(deploy.ID).
		SetVariables(map[string]interface{}{
			"db_password": secretish,
			"version":     "1.0.0",
		}).
		Save(ctx)
	require.NoError(t, err)

	step := createTestDeployStep(t, ctx, client, deploy.ID, "pre", 0, "stdlib.log")

	logs := captureLogs(t)

	job := createMockJob(ExecuteStepJobArgs{
		DeployID:  deploy.PublicID.String(),
		StepID:    step.PublicID.String(),
		HookName:  "pre",
		StepIndex: 0,
	})
	assertNoErrorExceptRiverNotInitialized(t, worker.Work(ctx, job))

	assert.NotContains(t, logs.String(), secretish,
		"a deploy variable value must never reach the process log")
}

// TestExecuteStepWorker_DoesNotLogStepConfig covers the other half: the step's
// own configuration, which after rendering holds whatever the variables did.
func TestExecuteStepWorker_DoesNotLogStepConfig(t *testing.T) {
	const secretish = "s3cr3t-in-the-step-config"

	worker, client, ctx := setupTestWorker(t)
	defer client.Close()

	deploy, _ := createTestOrganizationStructure(t, ctx, client)
	step := createTestDeployStep(t, ctx, client, deploy.ID, "pre", 0, "stdlib.wait")
	_, err := client.DeployStep.UpdateOneID(step.ID).
		SetStepConfig(map[string]interface{}{
			"seconds": 0,
			"token":   secretish,
		}).
		Save(ctx)
	require.NoError(t, err)

	logs := captureLogs(t)

	job := createMockJob(ExecuteStepJobArgs{
		DeployID:  deploy.PublicID.String(),
		StepID:    step.PublicID.String(),
		HookName:  "pre",
		StepIndex: 0,
	})
	assertNoErrorExceptRiverNotInitialized(t, worker.Work(ctx, job))

	assert.NotContains(t, logs.String(), secretish,
		"a step config value must never reach the process log")
}

// TestExecuteStepWorker_StillLogsStepIdentity guards against fixing the leak by
// deleting the logging that makes a deploy debuggable: the step still has to be
// identifiable in the log.
func TestExecuteStepWorker_StillLogsStepIdentity(t *testing.T) {
	worker, client, ctx := setupTestWorker(t)
	defer client.Close()

	deploy, _ := createTestOrganizationStructure(t, ctx, client)
	step := createTestDeployStep(t, ctx, client, deploy.ID, "pre", 0, "stdlib.log")

	logs := captureLogs(t)

	job := createMockJob(ExecuteStepJobArgs{
		DeployID:  deploy.PublicID.String(),
		StepID:    step.PublicID.String(),
		HookName:  "pre",
		StepIndex: 0,
	})
	assertNoErrorExceptRiverNotInitialized(t, worker.Work(ctx, job))

	out := logs.String()
	assert.Contains(t, out, step.PublicID.String(), "the step id must still be logged")
	assert.Contains(t, out, "stdlib.log", "the step type must still be logged")
}
