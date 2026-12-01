package satelliteexec

import (
	"context"
	"fmt"
	"sync"

	"k8s.io/client-go/kubernetes"
)

// RuntimeRunner is the Runner used by the real satellite: Docker jobs go to the
// local docker binary and pod jobs to the cluster the satellite can reach. The
// Kubernetes client is built on first use so a satellite that only ever runs
// Docker jobs never needs cluster access.
type RuntimeRunner struct {
	docker DockerRunner

	kubeMu sync.Mutex
	kube   kubernetes.Interface
}

// NewRuntimeRunner returns a RuntimeRunner backed by the local runtimes.
func NewRuntimeRunner() *RuntimeRunner {
	return &RuntimeRunner{}
}

// RunDocker implements Runner.
func (r *RuntimeRunner) RunDocker(ctx context.Context, run DockerRun) Result {
	return r.docker.RunDocker(ctx, run)
}

// RunPod implements Runner.
func (r *RuntimeRunner) RunPod(ctx context.Context, run PodRun, send func([]string)) Result {
	client, err := r.kubeClient()
	if err != nil {
		return streamedFailure(fmt.Sprintf("failed to create kubernetes client: %v", err))
	}
	return KubeRunner{Client: client}.RunPod(ctx, run, send)
}

// kubeClient returns the shared client, building it on first success. A
// failed attempt is not cached, so a transient problem (kubeconfig not yet
// mounted, API server briefly unreachable) is retried on the next job.
func (r *RuntimeRunner) kubeClient() (kubernetes.Interface, error) {
	r.kubeMu.Lock()
	defer r.kubeMu.Unlock()
	if r.kube != nil {
		return r.kube, nil
	}
	client, err := NewKubernetesClient()
	if err != nil {
		return nil, err
	}
	r.kube = client
	return client, nil
}
