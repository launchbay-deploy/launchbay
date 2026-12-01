package satelliteexec

import (
	"context"
	"errors"
	"testing"
	"time"

	"launchbay/internal/satellitemsg"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
)

// fakeRunner records every run it is asked to perform and answers with a
// canned result, so tests can observe exactly what the executor hands to the
// runtime without Docker or Kubernetes being present.
type fakeRunner struct {
	dockerRuns []DockerRun
	podRuns    []PodRun
	result     Result
	streamed   []string // lines the fake "container" prints during RunPod
}

func (f *fakeRunner) RunDocker(_ context.Context, run DockerRun) Result {
	f.dockerRuns = append(f.dockerRuns, run)
	return f.result
}

func (f *fakeRunner) RunPod(_ context.Context, run PodRun, send func([]string)) Result {
	f.podRuns = append(f.podRuns, run)
	if len(f.streamed) > 0 && send != nil {
		send(f.streamed)
	}
	r := f.result
	r.Streamed = true
	return r
}

// fakeResolver answers with a fixed token map or a fixed error.
type fakeResolver struct {
	values map[string]string
	err    error
}

func (f fakeResolver) Resolve(_ context.Context, _ *satellitemsg.ExecuteJobMessage) (map[string]string, error) {
	return f.values, f.err
}

func dockerJob(env map[string]string) *satellitemsg.ExecuteJobMessage {
	return satellitemsg.NewExecuteJobMessage("job-123456789abc", "deploy-1", "step-123456789abc", 0, 1,
		satellitemsg.JobTypeDocker,
		satellitemsg.DockerJobConfig{
			Image:       "alpine:3",
			Entrypoint:  []string{"/bin/sh", "-c"},
			Command:     []string{"echo hello"},
			Environment: env,
		}, nil)
}

func podJob(podSpec, podMetadata map[string]interface{}) *satellitemsg.ExecuteJobMessage {
	return satellitemsg.NewExecuteJobMessage("job-123456789abc", "deploy-1", "step-123456789abc", 2, 1,
		satellitemsg.JobTypeKubernetesPod,
		satellitemsg.KubernetesPodJobConfig{PodSpec: podSpec, PodMetadata: podMetadata}, nil)
}

func TestExecute_DockerEnvironmentReachesRunnerUnchanged(t *testing.T) {
	runner := &fakeRunner{result: Result{Status: "completed"}}
	ex := New(NoopResolver{}, runner)

	hostile := `it's "quoted"; rm -rf / $(whoami) ` + "`id` & | > /dev/null"
	res := ex.Execute(context.Background(), dockerJob(map[string]string{
		"PASSWORD": hostile,
		"PLAIN":    "value with spaces",
	}), nil)

	require.Equal(t, "completed", res.Status)
	require.Len(t, runner.dockerRuns, 1)
	run := runner.dockerRuns[0]
	assert.Equal(t, "alpine:3", run.Image)
	assert.Equal(t, []string{"/bin/sh", "-c"}, run.Entrypoint)
	assert.Equal(t, []string{"echo hello"}, run.Command)
	assert.Equal(t, map[string]string{
		"PASSWORD": hostile,
		"PLAIN":    "value with spaces",
	}, run.Env)
}

func TestDockerArgs_NoShellAndEachValueIsOneArgument(t *testing.T) {
	hostile := `it's "quoted"; rm -rf / $(whoami)`
	args := DockerArgs(DockerRun{
		Image:      "alpine:3",
		Entrypoint: []string{"/bin/sh", "-c"},
		Command:    []string{"echo $PASSWORD"},
		Env:        map[string]string{"PASSWORD": hostile, "A": "1"},
	})

	// Environment is sorted by key so the invocation is deterministic; each
	// value is exactly one argv element, never joined into a shell string.
	assert.Equal(t, []string{
		"run", "--rm",
		"-e", "A=1",
		"-e", "PASSWORD=" + hostile,
		"--entrypoint", "/bin/sh",
		"alpine:3",
		"-c", "echo $PASSWORD",
	}, args)
}

func TestExecute_TimeoutFromConfigReachesRunnerAndContext(t *testing.T) {
	runner := &fakeRunner{result: Result{Status: "completed"}}
	ex := New(NoopResolver{}, runner)

	job := satellitemsg.NewExecuteJobMessage("job", "d", "s", 0, 1, satellitemsg.JobTypeDocker,
		satellitemsg.DockerJobConfig{Image: "alpine", Timeout: 7}, nil)
	ex.Execute(context.Background(), job, nil)

	require.Len(t, runner.dockerRuns, 1)
	assert.Equal(t, 7*time.Second, runner.dockerRuns[0].Timeout)

	job = satellitemsg.NewExecuteJobMessage("job", "d", "s", 0, 1, satellitemsg.JobTypeDocker,
		satellitemsg.DockerJobConfig{Image: "alpine"}, nil)
	ex.Execute(context.Background(), job, nil)
	assert.Equal(t, 5*time.Minute, runner.dockerRuns[1].Timeout, "default timeout applies when config has none")
}

func TestExecute_PodTimeoutFromConfigReachesRunnerAndContext(t *testing.T) {
	runner := &fakeRunner{result: Result{Status: "completed"}}
	ex := New(NoopResolver{}, runner)

	podConfig := func(timeout int) satellitemsg.KubernetesPodJobConfig {
		return satellitemsg.KubernetesPodJobConfig{
			PodSpec: map[string]interface{}{
				"containers": []interface{}{map[string]interface{}{"name": "main", "image": "alpine"}},
			},
			Timeout: timeout,
		}
	}

	job := satellitemsg.NewExecuteJobMessage("job", "d", "s", 0, 1, satellitemsg.JobTypeKubernetesPod, podConfig(7), nil)
	ex.Execute(context.Background(), job, nil)

	require.Len(t, runner.podRuns, 1)
	assert.Equal(t, 7*time.Second, runner.podRuns[0].Timeout)

	job = satellitemsg.NewExecuteJobMessage("job", "d", "s", 0, 1, satellitemsg.JobTypeKubernetesPod, podConfig(0), nil)
	ex.Execute(context.Background(), job, nil)
	assert.Equal(t, 5*time.Minute, runner.podRuns[1].Timeout, "default timeout applies when config has none")
}

func TestExecute_DockerImageRequired(t *testing.T) {
	runner := &fakeRunner{result: Result{Status: "completed"}}
	ex := New(NoopResolver{}, runner)

	job := satellitemsg.NewExecuteJobMessage("job", "d", "s", 0, 1, satellitemsg.JobTypeDocker,
		satellitemsg.DockerJobConfig{Environment: map[string]string{"A": "1"}}, nil)
	res := ex.Execute(context.Background(), job, nil)

	assert.Equal(t, "failed", res.Status)
	assert.Contains(t, res.Error, "image")
	assert.Empty(t, runner.dockerRuns, "runner must not be called without an image")
}

func TestExecute_PodSpecCarriesEnvironmentOnEveryContainer(t *testing.T) {
	runner := &fakeRunner{result: Result{Status: "completed"}}
	ex := New(NoopResolver{}, runner)

	env := []interface{}{
		map[string]interface{}{"name": "TOKEN", "value": `it's "quoted"; $(x)`},
	}
	job := podJob(map[string]interface{}{
		"initContainers": []interface{}{
			map[string]interface{}{"name": "init", "image": "alpine", "env": env},
		},
		"containers": []interface{}{
			map[string]interface{}{"name": "main", "image": "alpine", "env": env},
			map[string]interface{}{"image": "busybox", "env": env},
		},
	}, map[string]interface{}{"namespace": "deploys", "labels": map[string]interface{}{"team": "a"}})

	res := ex.Execute(context.Background(), job, nil)
	require.Equal(t, "completed", res.Status)
	require.Len(t, runner.podRuns, 1)
	run := runner.podRuns[0]

	assert.Equal(t, "deploys", run.Namespace)
	require.Len(t, run.Pod.Spec.Containers, 2)
	for _, c := range run.Pod.Spec.Containers {
		require.Len(t, c.Env, 1)
		assert.Equal(t, corev1.EnvVar{Name: "TOKEN", Value: `it's "quoted"; $(x)`}, c.Env[0])
	}
	require.Len(t, run.Pod.Spec.InitContainers, 1)
	assert.Equal(t, corev1.EnvVar{Name: "TOKEN", Value: `it's "quoted"; $(x)`}, run.Pod.Spec.InitContainers[0].Env[0])
	assert.Equal(t, "main", run.Pod.Spec.Containers[0].Name)
	assert.Equal(t, "main", run.Pod.Spec.Containers[1].Name, "unnamed containers default to main")
	assert.Equal(t, corev1.RestartPolicyNever, run.Pod.Spec.RestartPolicy)
	assert.Equal(t, "launchbay", run.Pod.Labels["app.kubernetes.io/managed-by"])
	assert.Equal(t, "job-123456789abc", run.Pod.Labels["launchbay.io/job-id"])
	assert.Equal(t, "a", run.Pod.Labels["team"], "user labels are kept")
	assert.Equal(t, "launchbay-job-job-12345678-step-1234567-2", run.Pod.Name)
}

func TestExecute_PodWithoutContainersFailsBeforeRunner(t *testing.T) {
	runner := &fakeRunner{result: Result{Status: "completed"}}
	ex := New(NoopResolver{}, runner)

	res := ex.Execute(context.Background(), podJob(map[string]interface{}{}, nil), nil)

	assert.Equal(t, "failed", res.Status)
	assert.Contains(t, res.Error, "no containers")
	assert.Empty(t, runner.podRuns)
}

func TestExecute_PodResultIsStreamedAndLinesReachSender(t *testing.T) {
	runner := &fakeRunner{result: Result{Status: "completed", Output: []string{"a", "b"}}, streamed: []string{"a", "b"}}
	ex := New(NoopResolver{}, runner)

	var got [][]string
	res := ex.Execute(context.Background(), podJob(map[string]interface{}{
		"containers": []interface{}{map[string]interface{}{"image": "alpine"}},
	}, nil), func(lines []string) { got = append(got, lines) })

	assert.True(t, res.Streamed)
	assert.Equal(t, []string{"a", "b"}, res.Output)
	assert.Equal(t, [][]string{{"a", "b"}}, got)
}

func TestExecute_UnsupportedJobTypeFails(t *testing.T) {
	runner := &fakeRunner{}
	ex := New(NoopResolver{}, runner)

	job := satellitemsg.NewExecuteJobMessage("job", "d", "s", 0, 1, satellitemsg.JobTypeArgoWorkflow, map[string]interface{}{}, nil)
	res := ex.Execute(context.Background(), job, nil)

	assert.Equal(t, "failed", res.Status)
	assert.Contains(t, res.Error, "unsupported job type")
	assert.Empty(t, runner.dockerRuns)
	assert.Empty(t, runner.podRuns)
}

func TestExecute_ResolvedTokensAreSubstitutedBeforeRunner(t *testing.T) {
	runner := &fakeRunner{result: Result{Status: "completed"}}
	ex := New(fakeResolver{values: map[string]string{"__LB_SECRET_1__": "s3cr3t"}}, runner)

	res := ex.Execute(context.Background(), dockerJob(map[string]string{
		"DATABASE_URL": "postgres://app:__LB_SECRET_1__@db/app",
		"PLAIN":        "untouched",
	}), nil)

	require.Equal(t, "completed", res.Status)
	require.Len(t, runner.dockerRuns, 1)
	assert.Equal(t, "postgres://app:s3cr3t@db/app", runner.dockerRuns[0].Env["DATABASE_URL"])
	assert.Equal(t, "untouched", runner.dockerRuns[0].Env["PLAIN"])
}

func TestExecute_ResolvedTokensAreSubstitutedInPodSpec(t *testing.T) {
	runner := &fakeRunner{result: Result{Status: "completed"}}
	ex := New(fakeResolver{values: map[string]string{"__LB_SECRET_1__": "s3cr3t"}}, runner)

	res := ex.Execute(context.Background(), podJob(map[string]interface{}{
		"containers": []interface{}{map[string]interface{}{
			"image": "alpine",
			"env":   []interface{}{map[string]interface{}{"name": "PW", "value": "x-__LB_SECRET_1__-y"}},
		}},
	}, nil), nil)

	require.Equal(t, "completed", res.Status)
	require.Len(t, runner.podRuns, 1)
	assert.Equal(t, "x-s3cr3t-y", runner.podRuns[0].Pod.Spec.Containers[0].Env[0].Value)
}

func TestExecute_ResolverErrorFailsJobBeforeRunner(t *testing.T) {
	runner := &fakeRunner{result: Result{Status: "completed"}}
	ex := New(fakeResolver{err: errors.New("secret DB_PASSWORD (application scope) could not be resolved")}, runner)

	res := ex.Execute(context.Background(), dockerJob(map[string]string{"A": "1"}), nil)

	assert.Equal(t, "failed", res.Status)
	assert.Contains(t, res.Error, "DB_PASSWORD")
	assert.Empty(t, runner.dockerRuns, "runner must not be called when resolution fails")
}
