package satelliteexec

import (
	"context"
	"fmt"
	"os/exec"
	"strings"

	"launchbay/internal/logger"
)

// DockerRunner executes runs with the local docker binary. It invokes the
// binary directly with an argv (see DockerArgs); no shell is involved.
//
// Container output is returned in the Result and never written to the satellite's
// own log: once secrets are substituted it may contain plaintext values, and
// the deploy log is the only place output belongs.
type DockerRunner struct {
	// Binary is the docker executable to invoke. Empty means "docker".
	Binary string
}

// RunDocker runs the container to completion and collects its output.
func (r DockerRunner) RunDocker(ctx context.Context, run DockerRun) Result {
	binary := r.Binary
	if binary == "" {
		binary = "docker"
	}

	cmd := exec.CommandContext(ctx, binary, DockerArgs(run)...)
	outputBytes, err := cmd.CombinedOutput()
	output := splitLines(string(outputBytes))

	if err != nil {
		if ctx.Err() == context.DeadlineExceeded {
			logger.Error("docker execution timed out", "image", run.Image)
			return Result{Status: "timeout", Output: output, Error: fmt.Sprintf("execution timed out after %v", run.Timeout)}
		}
		logger.Error("docker execution failed", "image", run.Image, "error", err)
		return Result{Status: "failed", Output: output, Error: fmt.Sprintf("docker execution failed: %v", err)}
	}
	return Result{Status: "completed", Output: output}
}

// splitLines turns combined process output into log lines; empty output is
// an empty slice rather than one empty line.
func splitLines(s string) []string {
	s = strings.TrimSpace(s)
	if s == "" {
		return []string{}
	}
	return strings.Split(s, "\n")
}
