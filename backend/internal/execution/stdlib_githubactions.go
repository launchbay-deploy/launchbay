package execution

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"launchbay/ent"
	"launchbay/ent/connection"
	"launchbay/internal/logger"
	"launchbay/internal/repository"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/go-github/v57/github"
	"golang.org/x/oauth2"
)

// GitHubActionsStepHandler handles stdlib.githubactions step execution
type GitHubActionsStepHandler struct {
	connectionRepo      repository.ConnectionRepository
	githubAppPrivateKey []byte
	githubAppID         string
	organizationID      int     // Organization ID for the current deploy
	previousExternalID  *string // Run ID from previous execution (for polling)
	deployLogger        DeployLogger
	loggedJobs          map[int64]struct{} // Track which jobs we've already logged to avoid duplicates
}

// NewGitHubActionsStepHandler creates a new GitHub Actions step handler
func NewGitHubActionsStepHandler(
	connectionRepo repository.ConnectionRepository,
	privateKeyPath string,
	appID string,
	orgID int,
	previousExternalID *string,
) (*GitHubActionsStepHandler, error) {
	var privateKey []byte
	var err error

	// Load private key if path is provided
	if privateKeyPath != "" {
		privateKey, err = os.ReadFile(privateKeyPath)
		if err != nil {
			return nil, fmt.Errorf("failed to read GitHub App private key: %w", err)
		}
	}

	return &GitHubActionsStepHandler{
		connectionRepo:      connectionRepo,
		githubAppPrivateKey: privateKey,
		githubAppID:         appID,
		organizationID:      orgID,
		previousExternalID:  previousExternalID,
		loggedJobs:          make(map[int64]struct{}),
	}, nil
}

// SetDeployLogger sets the deploy logger for this handler
func (h *GitHubActionsStepHandler) SetDeployLogger(logger DeployLogger) {
	h.deployLogger = logger
}

// Execute executes a GitHub Actions workflow dispatch
// If previousExternalID is set, it polls the status instead of dispatching
func (h *GitHubActionsStepHandler) Execute(ctx context.Context, config map[string]interface{}, isRetryAfterWait bool) (*StepResult, error) {
	// Parse config into strongly-typed spec
	spec, err := ParseSpec[GitHubActionsStepSpec](config)
	if err != nil {
		return &StepResult{
			Success: false,
			Output:  "",
			Error:   fmt.Errorf("failed to parse GitHub Actions step spec: %w", err),
		}, nil
	}

	// Validate required fields
	if err := h.validateSpec(spec); err != nil {
		return &StepResult{
			Success: false,
			Output:  "",
			Error:   err,
		}, nil
	}

	// Load connection
	conn, err := h.connectionRepo.GetByNameAndOrganization(ctx, spec.ConnectionName, h.organizationID)
	if err != nil {
		return &StepResult{
			Success: false,
			Output:  "",
			Error:   fmt.Errorf("failed to load connection '%s': %w", spec.ConnectionName, err),
		}, nil
	}

	// Verify connection type is GitHub
	if conn.Type != connection.TypeGithub {
		return &StepResult{
			Success: false,
			Output:  "",
			Error:   fmt.Errorf("connection '%s' is not a GitHub connection (type: %s)", spec.ConnectionName, conn.Type),
		}, nil
	}

	// Extract owner from connection config
	owner := strings.Replace(conn.Name, "https://github.com/", "", 1)
	if owner == "" {
		return &StepResult{
			Success: false,
			Output:  "",
			Error:   fmt.Errorf("connection '%s' does not have 'owner' configured", spec.ConnectionName),
		}, nil
	}

	// Get GitHub client
	client, err := h.getGitHubClient(ctx, conn)
	if err != nil {
		return &StepResult{
			Success: false,
			Output:  "",
			Error:   fmt.Errorf("failed to authenticate with GitHub: %w", err),
		}, nil
	}

	// If we have a previous external ID, poll the status
	if h.previousExternalID != nil && *h.previousExternalID != "" {
		return h.pollWorkflowStatus(ctx, client, owner, spec.Repo, spec, *h.previousExternalID)
	}

	// Otherwise, dispatch the workflow
	return h.dispatchWorkflow(ctx, client, owner, spec.Repo, spec)
}

// validateSpec validates the parsed spec
func (h *GitHubActionsStepHandler) validateSpec(spec *GitHubActionsStepSpec) error {
	if spec.ConnectionName == "" {
		return fmt.Errorf("connection_name is required")
	}
	if spec.Repo == "" {
		return fmt.Errorf("repo is required")
	}
	if spec.Ref == "" {
		return fmt.Errorf("ref is required")
	}
	if spec.ActionPath == "" {
		return fmt.Errorf("action_path is required")
	}
	return nil
}

// getGitHubClient creates an authenticated GitHub client
func (h *GitHubActionsStepHandler) getGitHubClient(ctx context.Context, conn *ent.Connection) (*github.Client, error) {
	// Generate JWT for GitHub App authentication
	jwtToken, err := h.generateJWT()
	if err != nil {
		return nil, fmt.Errorf("failed to generate JWT: %w", err)
	}

	// Get installation access token
	installationID := conn.ProviderID
	accessToken, err := h.getInstallationToken(ctx, jwtToken, installationID)
	if err != nil {
		return nil, fmt.Errorf("failed to get installation token: %w", err)
	}

	// Create authenticated client with installation token
	ts := oauth2.StaticTokenSource(&oauth2.Token{AccessToken: accessToken})
	tc := oauth2.NewClient(ctx, ts)
	return github.NewClient(tc), nil
}

// generateJWT generates a JWT for GitHub App authentication
func (h *GitHubActionsStepHandler) generateJWT() (string, error) {
	if len(h.githubAppPrivateKey) == 0 || h.githubAppID == "" {
		return "", fmt.Errorf("the GitHub integration is not configured on this Launchbay installation: set GITHUB_APP_ID and GITHUB_APP_PRIVATE_KEY_PATH")
	}

	// Parse private key
	key, err := jwt.ParseRSAPrivateKeyFromPEM(h.githubAppPrivateKey)
	if err != nil {
		return "", fmt.Errorf("failed to parse private key: %w", err)
	}

	// Create JWT claims
	now := time.Now()
	claims := jwt.MapClaims{
		"iat": now.Unix(),
		"exp": now.Add(10 * time.Minute).Unix(),
		"iss": h.githubAppID,
	}

	// Create and sign token
	token := jwt.NewWithClaims(jwt.SigningMethodRS256, claims)
	signedToken, err := token.SignedString(key)
	if err != nil {
		return "", fmt.Errorf("failed to sign JWT: %w", err)
	}

	return signedToken, nil
}

// getInstallationToken exchanges JWT for an installation access token
func (h *GitHubActionsStepHandler) getInstallationToken(ctx context.Context, jwtToken string, installationID string) (string, error) {
	// Make request to get installation token
	url := fmt.Sprintf("https://api.github.com/app/installations/%s/access_tokens", installationID)
	req, err := http.NewRequestWithContext(ctx, "POST", url, nil)
	if err != nil {
		return "", err
	}

	// Set authorization header with JWT
	req.Header.Set("Authorization", "Bearer "+jwtToken)
	req.Header.Set("Accept", "application/vnd.github+json")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusCreated {
		body, _ := io.ReadAll(resp.Body)
		return "", fmt.Errorf("failed to get installation token: status %d: %s", resp.StatusCode, string(body))
	}

	var result struct {
		Token string `json:"token"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return "", err
	}

	return result.Token, nil
}

// dispatchWorkflow triggers a GitHub Actions workflow
func (h *GitHubActionsStepHandler) dispatchWorkflow(ctx context.Context, client *github.Client, owner, repo string, spec *GitHubActionsStepSpec) (*StepResult, error) {
	slog.Info("Dispatching GitHub Actions workflow",
		"owner", owner,
		"repo", repo,
		"ref", spec.Ref,
		"workflow", spec.ActionPath,
	)

	// Log to deploy logger if available
	if h.deployLogger != nil {
		h.deployLogger.WriteLine(ctx, fmt.Sprintf("Dispatching GitHub Actions workflow: %s/%s @ %s (workflow: %s)", owner, repo, spec.Ref, spec.ActionPath))
	}

	// Extract workflow file name from path
	workflowFile := spec.ActionPath
	if strings.Contains(workflowFile, "/") {
		parts := strings.Split(workflowFile, "/")
		workflowFile = parts[len(parts)-1]
	}

	// Prepare inputs
	inputs := spec.ActionInput
	if inputs == nil {
		inputs = make(map[string]interface{})
	}

	// Create workflow dispatch event
	dispatchOpts := github.CreateWorkflowDispatchEventRequest{
		Ref:    spec.Ref,
		Inputs: inputs,
	}

	// Dispatch the workflow
	_, err := client.Actions.CreateWorkflowDispatchEventByFileName(
		ctx,
		owner,
		repo,
		workflowFile,
		dispatchOpts,
	)
	if err != nil {
		logger.Error("Failed to dispatch workflow: %s", err)
		return &StepResult{
			Success: false,
			Output:  "",
			Error:   fmt.Errorf("failed to dispatch workflow: %w", err),
		}, nil
	}

	// Wait briefly for workflow run to be created
	time.Sleep(2 * time.Second)

	// Get the most recent workflow run
	runID, err := h.getLatestWorkflowRun(ctx, client, owner, repo, spec)
	if err != nil {
		return &StepResult{
			Success: false,
			Output:  "",
			Error:   fmt.Errorf("failed to get workflow run ID: %w", err),
		}, nil
	}

	slog.Info("GitHub Actions workflow dispatched",
		"run_id", runID,
		"owner", owner,
		"repo", repo,
	)

	runIDStr := fmt.Sprintf("%d", runID)
	runURL := fmt.Sprintf("https://github.com/%s/%s/actions/runs/%d", owner, repo, runID)

	// Log to deploy logger if available
	if h.deployLogger != nil {
		h.deployLogger.WriteLine(ctx, fmt.Sprintf("GitHub Actions workflow dispatched (Run ID: %d): %s", runID, runURL))
	}

	return &StepResult{
		Success:      true,
		Waiting:      true,
		WaitDuration: 30, // Poll every 30 seconds
		ExternalID:   &runIDStr,
		Output:       fmt.Sprintf("GitHub Actions workflow dispatched: %s", runURL),
	}, nil
}

// getLatestWorkflowRun gets the most recent workflow run for the workflow
func (h *GitHubActionsStepHandler) getLatestWorkflowRun(ctx context.Context, client *github.Client, owner, repo string, spec *GitHubActionsStepSpec) (int64, error) {
	// Extract workflow file name
	workflowFile := spec.ActionPath
	if strings.Contains(workflowFile, "/") {
		parts := strings.Split(workflowFile, "/")
		workflowFile = parts[len(parts)-1]
	}

	// List workflow runs
	opts := &github.ListWorkflowRunsOptions{
		ListOptions: github.ListOptions{PerPage: 1},
	}

	runs, _, err := client.Actions.ListWorkflowRunsByFileName(
		ctx,
		owner,
		repo,
		workflowFile,
		opts,
	)
	if err != nil {
		return 0, err
	}

	if len(runs.WorkflowRuns) == 0 {
		return 0, fmt.Errorf("no workflow runs found")
	}

	return *runs.WorkflowRuns[0].ID, nil
}

// pollWorkflowStatus polls the status of a running workflow
func (h *GitHubActionsStepHandler) pollWorkflowStatus(ctx context.Context, client *github.Client, owner, repo string, spec *GitHubActionsStepSpec, runIDStr string) (*StepResult, error) {
	// Parse run ID
	var runID int64
	_, err := fmt.Sscanf(runIDStr, "%d", &runID)
	if err != nil {
		return &StepResult{
			Success: false,
			Output:  "",
			Error:   fmt.Errorf("invalid run ID: %w", err),
		}, nil
	}

	slog.Info("Polling GitHub Actions workflow status",
		"run_id", runID,
		"owner", owner,
		"repo", repo,
	)

	// Log to deploy logger if available
	if h.deployLogger != nil {
		h.deployLogger.WriteLine(ctx, fmt.Sprintf("Polling GitHub Actions workflow status (Run ID: %d)", runID))
	}

	// Get workflow run status
	run, _, err := client.Actions.GetWorkflowRunByID(ctx, owner, repo, runID)
	if err != nil {
		return &StepResult{
			Success: false,
			Output:  "",
			Error:   fmt.Errorf("failed to get workflow run: %w", err),
		}, nil
	}

	status := run.GetStatus()
	conclusion := run.GetConclusion()

	// Fetch and log completed job logs
	if h.deployLogger != nil {
		if err := h.fetchAndLogJobLogs(ctx, client, owner, repo, runID); err != nil {
			slog.Warn("Failed to fetch job logs", "error", err, "run_id", runID)
			// Don't fail the step if we can't get logs - continue with status polling
		}
	}

	slog.Info("GitHub Actions workflow status",
		"run_id", runID,
		"status", status,
		"conclusion", conclusion,
	)

	runURL := fmt.Sprintf("https://github.com/%s/%s/actions/runs/%d", owner, repo, runID)

	// Log status to deploy logger if available
	if h.deployLogger != nil {
		h.deployLogger.WriteLine(ctx, fmt.Sprintf("GitHub Actions workflow status: %s (conclusion: %s)", status, conclusion))
	}

	// Check if workflow is still running
	if status == "queued" || status == "in_progress" || status == "waiting" {
		if h.deployLogger != nil {
			h.deployLogger.WriteLine(ctx, fmt.Sprintf("Workflow still running, will continue polling..."))
		}
		return &StepResult{
			Success:      true,
			Waiting:      true,
			WaitDuration: 30, // Continue polling every 30 seconds
			ExternalID:   &runIDStr,
			Output:       fmt.Sprintf("GitHub Actions workflow running (status: %s): %s", status, runURL),
		}, nil
	}

	// Workflow completed
	if status == "completed" {
		if conclusion == "success" {
			if h.deployLogger != nil {
				h.deployLogger.WriteLine(ctx, fmt.Sprintf("GitHub Actions workflow completed successfully: %s", runURL))
			}
			return &StepResult{
				Success: true,
				Output:  fmt.Sprintf("GitHub Actions workflow completed successfully: %s", runURL),
			}, nil
		}

		// Workflow failed
		if h.deployLogger != nil {
			h.deployLogger.WriteLine(ctx, fmt.Sprintf("GitHub Actions workflow failed (conclusion: %s): %s", conclusion, runURL))
		}
		return &StepResult{
			Success: false,
			Output:  fmt.Sprintf("GitHub Actions workflow failed: %s", runURL),
			Error:   fmt.Errorf("workflow failed with conclusion: %s", conclusion),
		}, nil
	}

	// Unknown status
	return &StepResult{
		Success: false,
		Output:  "",
		Error:   fmt.Errorf("unknown workflow status: %s", status),
	}, nil
}

// fetchAndLogJobLogs fetches logs for completed jobs and writes them to deploy logger
func (h *GitHubActionsStepHandler) fetchAndLogJobLogs(ctx context.Context, client *github.Client, owner, repo string, runID int64) error {
	// List all jobs for the workflow run
	jobs, _, err := client.Actions.ListWorkflowJobs(ctx, owner, repo, runID, &github.ListWorkflowJobsOptions{
		ListOptions: github.ListOptions{PerPage: 100},
	})
	if err != nil {
		return fmt.Errorf("failed to list workflow jobs: %w", err)
	}

	// Process each job
	for _, job := range jobs.Jobs {
		jobID := job.GetID()

		// Skip if we've already logged this job
		if _, logged := h.loggedJobs[jobID]; logged {
			continue
		}

		jobStatus := job.GetStatus()
		jobConclusion := job.GetConclusion()

		// Only fetch logs for completed jobs (GitHub doesn't provide logs for running jobs via API)
		if jobStatus != "completed" {
			slog.Debug("Job not completed yet, skipping log fetch",
				"job_id", jobID,
				"job_name", job.GetName(),
				"status", jobStatus,
			)
			continue
		}

		// Log job header
		jobName := job.GetName()
		h.deployLogger.WriteLine(ctx, fmt.Sprintf("--- Job: %s (Status: %s, Conclusion: %s) ---", jobName, jobStatus, jobConclusion))

		// Download job logs
		logURL, _, err := client.Actions.GetWorkflowJobLogs(ctx, owner, repo, jobID, 2) // 2 = follow redirects
		if err != nil {
			slog.Warn("Failed to get job logs",
				"error", err,
				"job_id", jobID,
				"job_name", jobName,
			)
			h.deployLogger.WriteLine(ctx, fmt.Sprintf("  [Warning: Could not fetch logs for job %s: %v]", jobName, err))
			// Mark as logged even if failed to avoid repeated attempts
			h.loggedJobs[jobID] = struct{}{}
			continue
		}

		if logURL == nil {
			slog.Warn("No log URL returned for job",
				"job_id", jobID,
				"job_name", jobName,
			)
			h.loggedJobs[jobID] = struct{}{}
			continue
		}

		// Fetch the log content from the URL
		resp, err := http.Get(logURL.String())
		if err != nil {
			slog.Warn("Failed to fetch job log content",
				"error", err,
				"job_id", jobID,
				"job_name", jobName,
			)
			h.deployLogger.WriteLine(ctx, fmt.Sprintf("  [Warning: Could not download logs for job %s: %v]", jobName, err))
			h.loggedJobs[jobID] = struct{}{}
			continue
		}
		defer resp.Body.Close()

		// Read the log content
		logContent, err := io.ReadAll(resp.Body)
		if err != nil {
			slog.Warn("Failed to read job log content",
				"error", err,
				"job_id", jobID,
				"job_name", jobName,
			)
			h.deployLogger.WriteLine(ctx, fmt.Sprintf("  [Warning: Could not read logs for job %s: %v]", jobName, err))
			h.loggedJobs[jobID] = struct{}{}
			continue
		}

		// Write logs to deploy logger (split by lines to maintain formatting)
		logLines := strings.Split(string(logContent), "\n")
		for _, line := range logLines {
			if line != "" {
				h.deployLogger.WriteLine(ctx, "  "+line)
			}
		}

		h.deployLogger.WriteLine(ctx, fmt.Sprintf("--- End of Job: %s ---", jobName))

		// Mark this job as logged
		h.loggedJobs[jobID] = struct{}{}

		slog.Info("Job logs written to deploy logger",
			"job_id", jobID,
			"job_name", jobName,
			"log_lines", len(logLines),
		)
	}

	return nil
}
