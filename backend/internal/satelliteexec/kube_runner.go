package satelliteexec

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"sync"
	"time"

	"launchbay/internal/logger"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/watch"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"
)

const (
	// logBatchInterval is how often streamed pod output is flushed to the server
	// even if the batch is small. Keeps the live log window responsive without
	// sending a websocket message per line.
	logBatchInterval = 5 * time.Second
	// logBatchMaxLines caps how many lines accumulate before a batch is flushed
	// early, so a noisy pod doesn't build an unbounded in-memory batch between ticks.
	logBatchMaxLines = 500
)

// KubeRunner creates pods in a cluster and follows them to completion.
type KubeRunner struct {
	Client kubernetes.Interface
}

// NewKubernetesClient builds a clientset from in-cluster config, falling back
// to KUBECONFIG or ~/.kube/config.
func NewKubernetesClient() (kubernetes.Interface, error) {
	config, err := rest.InClusterConfig()
	if err != nil {
		kubeconfigPath := os.Getenv("KUBECONFIG")
		if kubeconfigPath == "" {
			homeDir, err := os.UserHomeDir()
			if err != nil {
				return nil, fmt.Errorf("failed to get home directory: %w", err)
			}
			kubeconfigPath = homeDir + "/.kube/config"
		}
		config, err = clientcmd.BuildConfigFromFlags("", kubeconfigPath)
		if err != nil {
			return nil, fmt.Errorf("failed to build config from kubeconfig: %w", err)
		}
	}

	clientset, err := kubernetes.NewForConfig(config)
	if err != nil {
		return nil, fmt.Errorf("failed to create clientset: %w", err)
	}
	return clientset, nil
}

// RunPod creates the pod and follows it to completion.
//
// While the pod runs, its container output is followed and streamed back
// through send in batches, so the deploy log window updates in near real time.
// The full output is also returned so the caller can record it as the result.
func (r KubeRunner) RunPod(ctx context.Context, run PodRun, send func([]string)) Result {
	pods := r.Client.CoreV1().Pods(run.Namespace)

	createdPod, err := pods.Create(ctx, run.Pod, metav1.CreateOptions{})
	if err != nil {
		// The API server's message can quote the spec, values included, so it
		// goes into the Result, which the executor masks, not the process log.
		logger.Error("Failed to create pod", "namespace", run.Namespace, "name", run.Pod.Name)
		return streamedFailure(fmt.Sprintf("failed to create pod: %v", err))
	}
	podName := createdPod.Name
	logger.Info("Pod created", "name", podName, "namespace", run.Namespace)

	var podOutcome string
	defer func() {
		skipDeletion := false
		switch run.SkipPodDeletion {
		case "Always":
			skipDeletion = true
		case "OnFailure":
			skipDeletion = podOutcome != "succeeded"
		}
		if skipDeletion {
			logger.Info("Skipping pod deletion", "name", podName, "skipPodDeletion", run.SkipPodDeletion, "outcome", podOutcome)
			return
		}

		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cleanupCancel()
		deletePolicy := metav1.DeletePropagationForeground
		if err := pods.Delete(cleanupCtx, podName, metav1.DeleteOptions{PropagationPolicy: &deletePolicy}); err != nil {
			logger.Error(fmt.Sprintf("Failed to delete pod %s: %v", podName, err))
		} else {
			logger.Info("Pod deleted", "name", podName)
		}
	}()

	containerNames := make([]string, 0, len(run.Pod.Spec.Containers))
	for _, c := range run.Pod.Spec.Containers {
		containerNames = append(containerNames, c.Name)
	}

	// Stream logs concurrently with waiting for completion. The follower retries
	// until each container starts, then streams until it terminates. streamCtx
	// lets us stop followers that are stuck (e.g. an image that never pulls).
	streamCtx, streamCancel := context.WithCancel(ctx)
	defer streamCancel()
	streamDone := make(chan []string, 1)
	go func() {
		streamDone <- r.streamPodLogs(streamCtx, run.Namespace, podName, containerNames, send)
	}()

	podStatus, err := r.waitForPodCompletion(ctx, run.Namespace, podName)
	podOutcome = podStatus

	// Give the followers a brief grace period to drain trailing output and hit
	// EOF naturally; if they don't, force-stop them so we don't block.
	var logs []string
	select {
	case logs = <-streamDone:
	case <-time.After(2 * time.Second):
		streamCancel()
		logs = <-streamDone
	}

	if err != nil {
		podOutcome = "failed"
		if ctx.Err() == context.DeadlineExceeded {
			podOutcome = "timeout"
			return Result{Status: "timeout", Output: logs, Error: fmt.Sprintf("pod execution timed out after %v", run.Timeout), Streamed: true}
		}
		return Result{Status: "failed", Output: logs, Error: fmt.Sprintf("error waiting for pod completion: %v", err), Streamed: true}
	}

	if podStatus == "succeeded" {
		return Result{Status: "completed", Output: logs, Streamed: true}
	}

	// Stream the container exit details too so they appear in the live log
	// window, and append them to the recorded output.
	exitDetails := r.containerExitDetails(ctx, run.Namespace, podName)
	if len(exitDetails) > 0 {
		send(exitDetails)
		logs = append(logs, exitDetails...)
	}
	return Result{Status: "failed", Output: logs, Error: "pod failed", Streamed: true}
}

func streamedFailure(msg string) Result {
	r := failed(msg)
	r.Streamed = true
	return r
}

// streamPodLogs follows the logs of every container in a pod and streams them
// via send in batches. It returns the full set of streamed lines once all
// container streams have ended or ctx is cancelled.
func (r KubeRunner) streamPodLogs(ctx context.Context, namespace, podName string, containers []string, send func([]string)) []string {
	linesCh := make(chan string, 1000)

	var followers sync.WaitGroup
	for _, container := range containers {
		followers.Add(1)
		go func(name string) {
			defer followers.Done()
			r.followContainerLogs(ctx, namespace, podName, name, linesCh)
		}(container)
	}
	go func() {
		followers.Wait()
		close(linesCh)
	}()

	var accumulated []string
	batch := make([]string, 0, logBatchMaxLines)

	ticker := time.NewTicker(logBatchInterval)
	defer ticker.Stop()

	flush := func() {
		if len(batch) == 0 {
			return
		}
		send(batch)
		accumulated = append(accumulated, batch...)
		batch = batch[:0]
	}

	for {
		select {
		case line, ok := <-linesCh:
			if !ok {
				flush()
				return accumulated
			}
			batch = append(batch, line)
			if len(batch) >= logBatchMaxLines {
				flush()
			}
		case <-ticker.C:
			flush()
		}
	}
}

// followContainerLogs waits until the container has started (a Follow stream
// opened while it is still Waiting returns an immediate EOF), then streams
// lines to linesCh until the container terminates or ctx is cancelled.
func (r KubeRunner) followContainerLogs(ctx context.Context, namespace, podName, container string, linesCh chan<- string) {
	for {
		if ctx.Err() != nil {
			return
		}
		started, err := r.containerStarted(ctx, namespace, podName, container)
		if err != nil {
			logger.Debug("Could not read container state (will retry)", "pod", podName, "container", container, "error", err)
		}
		if started {
			break
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(1 * time.Second):
		}
	}

	req := r.Client.CoreV1().Pods(namespace).GetLogs(podName, &corev1.PodLogOptions{Container: container, Follow: true})
	stream, err := req.Stream(ctx)
	if err != nil {
		logger.Debug("Could not open log stream", "pod", podName, "container", container, "error", err)
		return
	}
	defer stream.Close()

	scanner := bufio.NewScanner(stream)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		select {
		case linesCh <- scanner.Text():
		case <-ctx.Done():
			return
		}
	}
}

func (r KubeRunner) containerStarted(ctx context.Context, namespace, podName, container string) (bool, error) {
	pod, err := r.Client.CoreV1().Pods(namespace).Get(ctx, podName, metav1.GetOptions{})
	if err != nil {
		return false, err
	}
	for _, cs := range pod.Status.ContainerStatuses {
		if cs.Name == container {
			return cs.State.Running != nil || cs.State.Terminated != nil, nil
		}
	}
	return false, nil
}

// waitForPodCompletion watches a pod until it succeeds or fails.
func (r KubeRunner) waitForPodCompletion(ctx context.Context, namespace, podName string) (string, error) {
	watcher, err := r.Client.CoreV1().Pods(namespace).Watch(ctx, metav1.ListOptions{
		FieldSelector: fmt.Sprintf("metadata.name=%s", podName),
	})
	if err != nil {
		return "", fmt.Errorf("failed to watch pod: %w", err)
	}
	defer watcher.Stop()

	for {
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case event, ok := <-watcher.ResultChan():
			if !ok {
				return "", fmt.Errorf("watch channel closed unexpectedly")
			}
			if event.Type == watch.Error {
				return "", fmt.Errorf("watch error: %v", event.Object)
			}
			pod, ok := event.Object.(*corev1.Pod)
			if !ok {
				continue
			}

			logger.Debug("Pod status update", "phase", pod.Status.Phase, "name", podName)
			switch pod.Status.Phase {
			case corev1.PodSucceeded:
				return "succeeded", nil
			case corev1.PodFailed:
				return "failed", nil
			case corev1.PodPending:
				if reason := unrecoverableContainerError(pod); reason != "" {
					logger.Error(fmt.Sprintf("Pod %s has unrecoverable error: %s", podName, reason))
					return "failed", nil
				}
			}
		}
	}
}

// unrecoverableContainerError returns the reason if any container is stuck in
// a Waiting state the pod will never recover from.
func unrecoverableContainerError(pod *corev1.Pod) string {
	unrecoverable := map[string]bool{
		"ErrImagePull":               true,
		"ImagePullBackOff":           true,
		"InvalidImageName":           true,
		"CreateContainerConfigError": true,
		"CreateContainerError":       true,
	}
	for _, cs := range allContainerStatuses(pod) {
		if cs.State.Waiting != nil && unrecoverable[cs.State.Waiting.Reason] {
			return fmt.Sprintf("%s: %s", cs.State.Waiting.Reason, cs.State.Waiting.Message)
		}
	}
	return ""
}

// allContainerStatuses returns init container statuses followed by container
// statuses, in pod order.
func allContainerStatuses(pod *corev1.Pod) []corev1.ContainerStatus {
	all := make([]corev1.ContainerStatus, 0, len(pod.Status.InitContainerStatuses)+len(pod.Status.ContainerStatuses))
	all = append(all, pod.Status.InitContainerStatuses...)
	return append(all, pod.Status.ContainerStatuses...)
}

// containerExitDetails fetches the final pod status and returns human-readable
// exit information for each container.
func (r KubeRunner) containerExitDetails(ctx context.Context, namespace, podName string) []string {
	pod, err := r.Client.CoreV1().Pods(namespace).Get(ctx, podName, metav1.GetOptions{})
	if err != nil {
		return []string{fmt.Sprintf("(failed to fetch pod status: %v)", err)}
	}

	details := []string{fmt.Sprintf("Pod phase: %s", pod.Status.Phase)}
	if pod.Status.Reason != "" {
		details = append(details, fmt.Sprintf("Pod reason: %s", pod.Status.Reason))
	}
	if pod.Status.Message != "" {
		details = append(details, fmt.Sprintf("Pod message: %s", pod.Status.Message))
	}

	for _, cs := range allContainerStatuses(pod) {
		switch {
		case cs.State.Terminated != nil:
			t := cs.State.Terminated
			line := fmt.Sprintf("Container %q terminated: exit code %d", cs.Name, t.ExitCode)
			if t.Signal > 0 {
				line += fmt.Sprintf(", signal %d", t.Signal)
			}
			if t.Reason != "" {
				line += fmt.Sprintf(", reason: %s", t.Reason)
			}
			if t.Message != "" {
				line += fmt.Sprintf(", message: %s", t.Message)
			}
			details = append(details, line)
			if cs.LastTerminationState.Terminated != nil && cs.LastTerminationState.Terminated.Reason == "OOMKilled" {
				details = append(details, fmt.Sprintf("Container %q was previously OOMKilled", cs.Name))
			}
		case cs.State.Waiting != nil:
			w := cs.State.Waiting
			details = append(details, fmt.Sprintf("Container %q waiting: reason: %s, message: %s", cs.Name, w.Reason, w.Message))
		}
	}
	return details
}
