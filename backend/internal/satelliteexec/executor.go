// Package satelliteexec is the satellite's job execution seam.
//
// The satellite receives an ExecuteJobMessage, turns it into something a runtime
// can execute, and reports a Result. Everything that touches a real runtime
// (Docker, Kubernetes) lives behind the Runner interface, and everything that
// turns secret placeholder tokens into values lives behind the Resolver
// interface, so the translation in between can be tested without either.
//
// See adr/secrets/satellite-side-resolution.md: values are resolved here, on the
// satellite, and substituted immediately before the runner is called.
package satelliteexec

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"launchbay/internal/logger"
	"launchbay/internal/satellitemsg"
	"launchbay/internal/secretref"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// defaultTimeout bounds a job whose config does not set one.
const defaultTimeout = 5 * time.Minute

// Result is the outcome of a job, in the shape the server expects back.
type Result struct {
	Status string   // "completed", "failed", "timeout"
	Output []string // recorded output lines
	Error  string   // human-readable failure reason, empty on success
	// Streamed reports that Output was already delivered line-by-line through
	// the log sender while the job ran, so the server must not write it to the
	// deploy log a second time.
	Streamed bool
}

// DockerRun is a fully-substituted Docker invocation, ready for a runtime.
// Env values are exactly what the container must see: no quoting, no escaping.
type DockerRun struct {
	Image      string
	Entrypoint []string
	Command    []string
	Env        map[string]string
	Timeout    time.Duration // the deadline already applied to ctx, for messages
}

// PodRun is a fully-substituted Kubernetes pod, ready to be created.
type PodRun struct {
	Pod             *corev1.Pod
	Namespace       string
	SkipPodDeletion string        // "", "Never", "Always", "OnFailure"
	Timeout         time.Duration // the deadline already applied to ctx, for messages
}

// Runner executes a prepared run against a runtime. Implementations must
// treat ctx's deadline as the job timeout and report Status "timeout" when it
// is exceeded.
type Runner interface {
	RunDocker(ctx context.Context, run DockerRun) Result
	// RunPod streams container output through send in batches while the pod
	// runs and returns the full output in the Result with Streamed set.
	RunPod(ctx context.Context, run PodRun, send func([]string)) Result
}

// Resolver turns a job's secret placeholder tokens into values. The returned
// map is keyed by placeholder token; every occurrence of a key in the job's
// environment values (Docker environment, pod container and init container
// env) is replaced by its value before the runner is called. Step inputs only
// ever reach a container as environment variables, so nothing else in a run
// is substituted. An error means at least one token could not be resolved;
// the job then fails before anything executes.
type Resolver interface {
	Resolve(ctx context.Context, job *satellitemsg.ExecuteJobMessage) (map[string]string, error)
}

// NoopResolver resolves nothing. Jobs run exactly as received.
type NoopResolver struct{}

// Resolve implements Resolver.
func (NoopResolver) Resolve(context.Context, *satellitemsg.ExecuteJobMessage) (map[string]string, error) {
	return nil, nil
}

// Executor prepares jobs and hands them to a Runner.
type Executor struct {
	resolver Resolver
	runner   Runner
}

// New returns an Executor. A nil resolver behaves as NoopResolver.
func New(resolver Resolver, runner Runner) *Executor {
	if resolver == nil {
		resolver = NoopResolver{}
	}
	return &Executor{resolver: resolver, runner: runner}
}

// Execute runs one job to completion. send receives batches of output lines
// while a streaming job runs; it may be nil.
func (e *Executor) Execute(ctx context.Context, job *satellitemsg.ExecuteJobMessage, send func([]string)) Result {
	if send == nil {
		send = func([]string) {}
	}

	secretValues, err := e.resolver.Resolve(ctx, job)
	if err != nil {
		return failed(fmt.Sprintf("secret resolution failed: %v", err))
	}

	// From here on this process holds plaintext, so everything that leaves it
	// passes through the masker: streamed lines, recorded output, and the
	// error text, since a runtime's error often quotes what it was given.
	// Every value is masked whatever its length. A one-character secret will
	// redact every occurrence of that character in the output, which is noisy
	// but the safe side of the trade; a minimum length would be a leak rule.
	masker := secretref.NewMasker(valuesOf(secretValues))
	maskedSend := func(lines []string) { send(masker.MaskLines(lines)) }

	var result Result
	switch job.JobType {
	case satellitemsg.JobTypeDocker:
		result = e.executeDocker(ctx, job, secretValues)
	case satellitemsg.JobTypeKubernetesPod:
		result = e.executePod(ctx, job, secretValues, maskedSend)
	default:
		logger.Info("Unsupported job type", "job_id", job.JobID, "job_type", job.JobType)
		return failed(fmt.Sprintf("unsupported job type: %s", job.JobType))
	}

	result.Output = masker.MaskLines(result.Output)
	result.Error = masker.Mask(result.Error)
	return result
}

func valuesOf(m map[string]string) []string {
	values := make([]string, 0, len(m))
	for _, v := range m {
		values = append(values, v)
	}
	return values
}

func (e *Executor) executeDocker(ctx context.Context, job *satellitemsg.ExecuteJobMessage, secretValues map[string]string) Result {
	cfg, ok := job.JobConfig.(satellitemsg.DockerJobConfig)
	if !ok {
		return failed("invalid job config type for docker job")
	}
	if cfg.Image == "" {
		return failed("docker image not specified in job_config")
	}

	env := make(map[string]string, len(cfg.Environment))
	for k, v := range cfg.Environment {
		env[k] = substitute(v, secretValues)
	}

	timeout := timeoutFor(cfg.Timeout)
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	logger.Info("Executing docker job", "job_id", job.JobID, "image", cfg.Image, "env_count", len(env))
	return e.runner.RunDocker(ctx, DockerRun{
		Image:      cfg.Image,
		Entrypoint: cfg.Entrypoint,
		Command:    cfg.Command,
		Env:        env,
		Timeout:    timeout,
	})
}

func (e *Executor) executePod(ctx context.Context, job *satellitemsg.ExecuteJobMessage, secretValues map[string]string, send func([]string)) Result {
	cfg, ok := job.JobConfig.(satellitemsg.KubernetesPodJobConfig)
	if !ok {
		return failed("invalid job config type for kubernetes pod job")
	}

	pod, err := BuildPod(job.JobID, job.DeployStepID, job.HookStepIndex, cfg, secretValues)
	if err != nil {
		return failed(fmt.Sprintf("failed to build pod from config: %v", err))
	}

	namespace := "default"
	if ns, ok := cfg.PodMetadata["namespace"].(string); ok && ns != "" {
		namespace = ns
	}

	timeout := timeoutFor(cfg.Timeout)
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	logger.Info("Executing kubernetes pod job", "job_id", job.JobID, "namespace", namespace, "pod", pod.Name)
	return e.runner.RunPod(ctx, PodRun{
		Pod:             pod,
		Namespace:       namespace,
		SkipPodDeletion: cfg.SkipPodDeletion,
		Timeout:         timeout,
	}, send)
}

// BuildPod turns a KubernetesPodJobConfig into a Pod object with every
// placeholder token substituted. It JSON round-trips podSpec and podMetadata
// into native Kubernetes types, so any valid Kubernetes field is supported.
func BuildPod(jobID, stepID string, hookStepIndex int, cfg satellitemsg.KubernetesPodJobConfig, secretValues map[string]string) (*corev1.Pod, error) {
	specJSON, err := json.Marshal(cfg.PodSpec)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal podSpec: %w", err)
	}
	var podSpec corev1.PodSpec
	if err := json.Unmarshal(specJSON, &podSpec); err != nil {
		return nil, fmt.Errorf("failed to unmarshal podSpec into corev1.PodSpec: %w", err)
	}

	if len(podSpec.Containers) == 0 {
		return nil, fmt.Errorf("no containers specified in pod spec")
	}

	for i := range podSpec.Containers {
		if podSpec.Containers[i].Name == "" {
			podSpec.Containers[i].Name = "main"
		}
		for j := range podSpec.Containers[i].Env {
			podSpec.Containers[i].Env[j].Value = substitute(podSpec.Containers[i].Env[j].Value, secretValues)
		}
	}
	for i := range podSpec.InitContainers {
		for j := range podSpec.InitContainers[i].Env {
			podSpec.InitContainers[i].Env[j].Value = substitute(podSpec.InitContainers[i].Env[j].Value, secretValues)
		}
	}

	// Job pods never restart; the deploy step decides what to do on failure.
	podSpec.RestartPolicy = corev1.RestartPolicyNever

	var objectMeta metav1.ObjectMeta
	if len(cfg.PodMetadata) > 0 {
		metaJSON, err := json.Marshal(cfg.PodMetadata)
		if err != nil {
			return nil, fmt.Errorf("failed to marshal podMetadata: %w", err)
		}
		if err := json.Unmarshal(metaJSON, &objectMeta); err != nil {
			return nil, fmt.Errorf("failed to unmarshal podMetadata into ObjectMeta: %w", err)
		}
	}

	if objectMeta.Name == "" {
		objectMeta.Name = fmt.Sprintf("launchbay-job-%s-%s-%d", prefix(jobID, 12), prefix(stepID, 12), hookStepIndex)
	}
	if objectMeta.Labels == nil {
		objectMeta.Labels = make(map[string]string)
	}
	objectMeta.Labels["app.kubernetes.io/managed-by"] = "launchbay"
	objectMeta.Labels["launchbay.io/job-id"] = jobID

	return &corev1.Pod{ObjectMeta: objectMeta, Spec: podSpec}, nil
}

// DockerArgs builds the argv for `docker <args...>` from a run. Each element is
// passed to the docker binary directly; nothing goes through a shell, so
// environment values cannot break out of the invocation. The first entrypoint
// element becomes --entrypoint and any remaining elements are prepended to the
// command, which is how Docker expresses a multi-word entrypoint.
func DockerArgs(run DockerRun) []string {
	args := []string{"run", "--rm"}

	keys := make([]string, 0, len(run.Env))
	for k := range run.Env {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		args = append(args, "-e", k+"="+run.Env[k])
	}

	var command []string
	if len(run.Entrypoint) > 0 {
		args = append(args, "--entrypoint", run.Entrypoint[0])
		command = append(command, run.Entrypoint[1:]...)
	}
	args = append(args, run.Image)
	command = append(command, run.Command...)
	args = append(args, command...)
	return args
}

// substitute replaces every placeholder token in s with its resolved value.
// Tokens are applied in sorted order so the result is deterministic even if a
// value happens to contain another token.
func substitute(s string, secretValues map[string]string) string {
	if len(secretValues) == 0 {
		return s
	}
	tokens := make([]string, 0, len(secretValues))
	for token := range secretValues {
		tokens = append(tokens, token)
	}
	sort.Strings(tokens)
	for _, token := range tokens {
		s = strings.ReplaceAll(s, token, secretValues[token])
	}
	return s
}

func timeoutFor(seconds int) time.Duration {
	if seconds > 0 {
		return time.Duration(seconds) * time.Second
	}
	return defaultTimeout
}

func failed(msg string) Result {
	return Result{Status: "failed", Output: []string{}, Error: msg}
}

func prefix(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}
