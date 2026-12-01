package satelliteexec

import (
	"bytes"
	"context"
	"log/slog"
	"testing"

	"launchbay/internal/logger"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// captureLogs redirects the satellite's logging into a buffer at debug level for
// the duration of the test and returns everything written.
func captureLogs(t *testing.T) *bytes.Buffer {
	t.Helper()

	var buf bytes.Buffer
	captured := slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug}))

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

// TestExecute_DoesNotLogEnvironmentValues is the satellite-side half of the
// guarantee: a value that reached a container must not also reach the satellite's
// own process log. See adr/secrets/satellite-side-resolution.md.
func TestExecute_DoesNotLogEnvironmentValues(t *testing.T) {
	const secretish = "hunter2-do-not-log-this"

	runner := &fakeRunner{result: Result{Status: "completed"}}
	ex := New(fakeResolver{values: map[string]string{"__LB_SECRET_1__": secretish}}, runner)

	logs := captureLogs(t)

	res := ex.Execute(context.Background(), dockerJob(map[string]string{
		"DATABASE_URL": "postgres://app:__LB_SECRET_1__@db/app",
	}), nil)

	require.Equal(t, "completed", res.Status)
	require.Len(t, runner.dockerRuns, 1)
	require.Contains(t, runner.dockerRuns[0].Env["DATABASE_URL"], secretish,
		"the container must receive the resolved value")
	assert.NotContains(t, logs.String(), secretish,
		"a resolved value must never reach the satellite's process log")
}

// TestExecute_DoesNotLogPodEnvironmentValues covers the same for pod jobs,
// where the values live inside a nested spec rather than a flat map.
func TestExecute_DoesNotLogPodEnvironmentValues(t *testing.T) {
	const secretish = "pod-value-do-not-log-this"

	runner := &fakeRunner{result: Result{Status: "completed"}}
	ex := New(fakeResolver{values: map[string]string{"__LB_SECRET_1__": secretish}}, runner)

	logs := captureLogs(t)

	res := ex.Execute(context.Background(), podJob(map[string]interface{}{
		"containers": []interface{}{map[string]interface{}{
			"name":  "main",
			"image": "alpine",
			"env":   []interface{}{map[string]interface{}{"name": "TOKEN", "value": "__LB_SECRET_1__"}},
		}},
	}, nil), nil)

	require.Equal(t, "completed", res.Status)
	require.Len(t, runner.podRuns, 1)
	require.Equal(t, secretish, runner.podRuns[0].Pod.Spec.Containers[0].Env[0].Value)
	assert.NotContains(t, logs.String(), secretish,
		"a resolved value must never reach the satellite's process log")
}

// TestExecute_StillLogsJobIdentity guards against fixing the leak by removing
// the logging that makes a job traceable.
func TestExecute_StillLogsJobIdentity(t *testing.T) {
	runner := &fakeRunner{result: Result{Status: "completed"}}
	ex := New(NoopResolver{}, runner)

	logs := captureLogs(t)
	ex.Execute(context.Background(), dockerJob(map[string]string{"PLAIN": "value"}), nil)

	out := logs.String()
	assert.Contains(t, out, "job-123456789abc", "the job id must still be logged")
	assert.Contains(t, out, "alpine:3", "the image must still be logged")
}
