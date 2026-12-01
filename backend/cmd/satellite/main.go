package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"launchbay/internal/config"
	"launchbay/internal/logger"
	"launchbay/internal/satelliteexec"
	"launchbay/internal/satellitemsg"
	"launchbay/internal/secretref"
	"log"
	"math"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/websocket"
	"github.com/spf13/cobra"
)

var (
	// CLI flags (can override env vars)
	serverAddrFlag       string
	orgIDFlag            string
	satelliteNameFlag    string
	apiKeyFlag           string
	useTLSFlag           bool
	targetsJSONFlag      string
	targetsList          []string
	capabilitiesListFlag []string
	maxParallelTasksFlag int
	logLevelFlag         string
	logFormatFlag        string

	// Runtime values (resolved from env + flags)
	serverAddr       string
	orgID            string
	satelliteName    string
	targetsJSON      string
	capabilitiesList []string // List of capabilities
	satelliteID      string   // Stored satellite ID for reconnections
	maxParallelTasks int      // Maximum number of parallel job executions (0 = unlimited)
	apiKey           string   // API key for authentication
	useTLS           bool     // Whether to use TLS (https/wss) connections

	// Config loaded from environment
	cfg *config.SatelliteConfig
)

const (
	initialBackoff = 1 * time.Second
	maxBackoff     = 60 * time.Second
	backoffFactor  = 2.0
)

// safeConn wraps a websocket connection with a write mutex. gorilla/websocket
// does not support concurrent writers, and we now write from several goroutines
// (job execution, log streaming, heartbeats, pings), so all writes must be
// serialized through here.
type safeConn struct {
	conn *websocket.Conn
	mu   sync.Mutex
}

func (c *safeConn) WriteMessage(messageType int, data []byte) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.conn.WriteMessage(messageType, data)
}

// executor prepares jobs (resolving secrets, building runs) and hands them
// to the local runtimes. It is built in runSatellite once the server address and
// credentials are known, because resolving a centralized secret means asking
// the control plane. See internal/satelliteexec.
var executor *satelliteexec.Executor

// newExecutor wires the satellite's resolver: every backend type it has no local
// resolver for is fetched from the control plane with the job's token.
func newExecutor() *satelliteexec.Executor {
	scheme := "http"
	if useTLS {
		scheme = "https"
	}
	pull := satelliteexec.NewPullResolver(&http.Client{Timeout: 30 * time.Second}, scheme+"://"+serverAddr, orgID, apiKey)

	// Backends the satellite reaches itself. A Kubernetes client is built on first
	// use, so a satellite that runs only Docker jobs and references no cluster
	// secret never needs one.
	// A Vault backend is configured per name, so the satellite learns which it can
	// reach by reading its own environment: SATELLITE_<NAME>_VAULT_ADDR and friends,
	// where <NAME> is the backend's name uppercased with hyphens as
	// underscores. A backend with no configuration fails the job saying which
	// variable to set, rather than falling back to another Vault.
	vault := satelliteexec.NewVaultResolver(
		&http.Client{Timeout: 30 * time.Second},
		satelliteexec.VaultConfigsFromEnvironment(os.Environ()),
	)
	if configured := vault.ConfiguredPrefixes(); len(configured) > 0 {
		logger.Info("Vault backends this satellite can resolve", "env_prefixes", strings.Join(configured, ", "))
	} else {
		logger.Info("No Vault backends configured; a secret in one will fail the step that uses it")
	}
	if incomplete := vault.IncompletePrefixes(); len(incomplete) > 0 {
		logger.Warn("Vault backends configured but missing an address or a role",
			"env_prefixes", strings.Join(incomplete, ", "))
	}

	byType := map[string]satelliteexec.TokenResolver{
		secretref.KubernetesBackendType: satelliteexec.NewLazyKubernetesResolver(satelliteexec.NewKubernetesClient),
		secretref.VaultBackendType:      vault,
	}
	return satelliteexec.New(satelliteexec.NewCompositeResolver(pull, byType), satelliteexec.NewRuntimeRunner())
}

// handleExecuteJob runs one job and reports its result back over the websocket.
func handleExecuteJob(conn *safeConn, msg *satellitemsg.ExecuteJobMessage) {
	logger.Info("Handling execute job", "job_id", msg.JobID, "job_type", msg.JobType)

	// Send job ack to indicate we're starting execution
	ackMsg := satellitemsg.NewJobAckMessage(msg.JobID)
	ackJSON, err := satellitemsg.MarshalMessage(ackMsg)
	if err != nil {
		logger.Info("Failed to marshal job ack", "error", err)
	} else {
		if err := conn.WriteMessage(websocket.TextMessage, ackJSON); err != nil {
			logger.Info("Failed to send job ack", "error", err)
		} else {
			logger.Info("Sent job ack", "job_id", msg.JobID)
		}
	}

	// logSender streams a batch of log lines back to the server while the job runs.
	logSender := func(lines []string) {
		if len(lines) == 0 {
			return
		}
		logMsg := satellitemsg.NewJobLogMessage(msg.JobID, lines)
		logJSON, err := satellitemsg.MarshalMessage(logMsg)
		if err != nil {
			logger.Info("Failed to marshal job log batch", "error", err)
			return
		}
		if err := conn.WriteMessage(websocket.TextMessage, logJSON); err != nil {
			logger.Info("Failed to send job log batch", "error", err)
			return
		}
		logger.Info("Sent job log batch", "job_id", msg.JobID, "lines", len(lines))
	}

	result := executor.Execute(context.Background(), msg, logSender)

	// Send result back to server. Output is still included so the backend can
	// record it as the job's result, but Streamed tells the backend the lines
	// were already delivered live and must not be re-written to the deploy log.
	resultMsg := satellitemsg.NewJobResultMessage(msg.JobID, result.Status, result.Output, result.Error)
	resultMsg.Streamed = result.Streamed
	resultJSON, err := satellitemsg.MarshalMessage(resultMsg)
	if err != nil {
		logger.Info("Failed to marshal job result", "error", err)
		return
	}

	if err := conn.WriteMessage(websocket.TextMessage, resultJSON); err != nil {
		logger.Info("Failed to send job result", "error", err)
		return
	}

	logger.Info("Sent job result", "job_id", msg.JobID, "status", result.Status)
}

// satelliteTokenResponse represents the response from the token endpoint
type satelliteTokenResponse struct {
	Token     uuid.UUID `json:"token"`
	ExpiresAt time.Time `json:"expires_at"`
}

// errUnauthorized is returned when the API key is invalid (401)
var errUnauthorized = fmt.Errorf("unauthorized")

// getConnectionToken gets a short-lived connection token from the API
func getConnectionToken() (uuid.UUID, error) {
	// Build the URL for the token endpoint
	scheme := "http"
	if useTLS {
		scheme = "https"
	}

	tokenURL := fmt.Sprintf("%s://%s/api/v1/organizations/%s/satellites/connect-token", scheme, serverAddr, orgID)

	// Create the request
	req, err := http.NewRequest(http.MethodPost, tokenURL, nil)
	if err != nil {
		return uuid.Nil, fmt.Errorf("failed to create token request: %w", err)
	}

	// Add API key header
	req.Header.Set("X-API-Key", apiKey)

	// Make the request
	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return uuid.Nil, fmt.Errorf("failed to request token: %w", err)
	}
	defer resp.Body.Close()

	// Check response status
	if resp.StatusCode == http.StatusUnauthorized {
		return uuid.Nil, errUnauthorized
	}
	if resp.StatusCode != http.StatusCreated {
		bodyBytes, _ := io.ReadAll(resp.Body)
		return uuid.Nil, fmt.Errorf("token request failed with status %d: %s", resp.StatusCode, string(bodyBytes))
	}

	// Parse response
	var tokenResp satelliteTokenResponse
	if err := json.NewDecoder(resp.Body).Decode(&tokenResp); err != nil {
		return uuid.Nil, fmt.Errorf("failed to parse token response: %w", err)
	}

	logger.Debug("Got connection token", "expires_at", tokenResp.ExpiresAt)
	return tokenResp.Token, nil
}

func main() {
	// Load configuration from environment variables first
	var err error
	cfg, err = config.LoadSatellite()
	if err != nil {
		log.Fatalf("Failed to load configuration: %v", err)
	}

	rootCmd := &cobra.Command{
		Use:   "satellite",
		Short: "LaunchBay satellite client",
		Long: `A WebSocket client that connects to the LaunchBay API as a satellite for a specific organization.

Configuration can be provided via environment variables or CLI flags.
CLI flags take precedence over environment variables.

Environment variables:
  SATELLITE_SERVER_ADDR        Server address (default: localhost:8080)
  SATELLITE_ORG_ID             Organization ID (required)
  SATELLITE_NAME               Satellite name (required)
  SATELLITE_API_KEY            API key for authentication (required)
  SATELLITE_USE_TLS            Use TLS connections (default: false)
  SATELLITE_TARGETS_JSON       Targets as JSON string
  SATELLITE_CAPABILITIES       Comma-separated capabilities (e.g., docker,kubernetespod)
  SATELLITE_MAX_PARALLEL_TASKS Maximum parallel job executions (default: 0 = unlimited)

Vault backends are configured per backend name, so that two of them never read
the same store. For a backend called "team-vault", uppercase it and replace
hyphens with underscores to get the prefix:

  SATELLITE_TEAM_VAULT_VAULT_ADDR         Vault address for that backend
  SATELLITE_TEAM_VAULT_VAULT_ROLE         Vault role the satellite logs in as
  SATELLITE_TEAM_VAULT_VAULT_AUTH_MOUNT   Where Vault mounts Kubernetes auth (default: kubernetes)
  SATELLITE_TEAM_VAULT_VAULT_TOKEN_PATH   Token to log in with (default: the projected one)
  SATELLITE_LOG_LEVEL          Log level (default: debug)
  SATELLITE_LOG_FORMAT         Log format (default: text)`,
		PreRun: resolveConfig,
		Run:    runSatellite,
	}

	// CLI flags (use empty defaults to detect if explicitly set)
	rootCmd.Flags().StringVarP(&serverAddrFlag, "server", "s", "", "Server address (env: SATELLITE_SERVER_ADDR)")
	rootCmd.Flags().StringVarP(&orgIDFlag, "org", "o", "", "Organization ID (env: SATELLITE_ORG_ID)")
	rootCmd.Flags().StringVarP(&satelliteNameFlag, "name", "n", "", "Satellite name (env: SATELLITE_NAME)")
	rootCmd.Flags().StringVarP(&apiKeyFlag, "api-key", "k", "", "API key for authentication (env: SATELLITE_API_KEY)")
	rootCmd.Flags().BoolVar(&useTLSFlag, "tls", false, "Use TLS (https/wss) connections (env: SATELLITE_USE_TLS)")
	rootCmd.Flags().StringVar(&targetsJSONFlag, "targets-json", "", "Targets as JSON string (env: SATELLITE_TARGETS_JSON)")
	rootCmd.Flags().StringArrayVarP(&targetsList, "target", "t", []string{}, "Target key=value pairs (e.g., -t env=prod,staging)")
	rootCmd.Flags().StringArrayVarP(&capabilitiesListFlag, "capability", "c", []string{}, "Satellite capabilities (env: SATELLITE_CAPABILITIES)")
	rootCmd.Flags().IntVarP(&maxParallelTasksFlag, "max-parallel-tasks", "p", -1, "Maximum parallel job executions, 0=unlimited (env: SATELLITE_MAX_PARALLEL_TASKS)")
	rootCmd.Flags().StringVar(&logLevelFlag, "log-level", "", "Log level (env: SATELLITE_LOG_LEVEL)")
	rootCmd.Flags().StringVar(&logFormatFlag, "log-format", "", "Log format (env: SATELLITE_LOG_FORMAT)")

	if err := rootCmd.Execute(); err != nil {
		log.Fatal(err)
	}
}

// resolveConfig merges CLI flags with environment config (CLI takes precedence)
func resolveConfig(cmd *cobra.Command, args []string) {
	// Server address: CLI > env > default
	if serverAddrFlag != "" {
		serverAddr = serverAddrFlag
	} else {
		serverAddr = cfg.ServerAddr
	}

	// Organization ID: CLI > env (required)
	if orgIDFlag != "" {
		orgID = orgIDFlag
	} else {
		orgID = cfg.OrgID
	}

	// Satellite name: CLI > env (required)
	if satelliteNameFlag != "" {
		satelliteName = satelliteNameFlag
	} else {
		satelliteName = cfg.SatelliteName
	}

	// API key: CLI > env (required)
	if apiKeyFlag != "" {
		apiKey = apiKeyFlag
	} else {
		apiKey = cfg.APIKey
	}

	// Validate required fields
	var missing []string
	if orgID == "" {
		missing = append(missing, "org (SATELLITE_ORG_ID)")
	}
	if satelliteName == "" {
		missing = append(missing, "name (SATELLITE_NAME)")
	}
	if apiKey == "" {
		missing = append(missing, "api-key (SATELLITE_API_KEY)")
	}
	if len(missing) > 0 {
		logger.Error("Missing required configuration", "fields", strings.Join(missing, ", "))
		os.Exit(1)
	}

	// TLS: CLI flag or env
	if cmd.Flags().Changed("tls") {
		useTLS = useTLSFlag
	} else {
		useTLS = cfg.UseTLS
	}

	// Targets JSON: CLI > env
	if targetsJSONFlag != "" {
		targetsJSON = targetsJSONFlag
	} else {
		targetsJSON = cfg.TargetsJSON
	}

	// Capabilities: CLI > env
	if len(capabilitiesListFlag) > 0 {
		capabilitiesList = capabilitiesListFlag
	} else if cfg.Capabilities != "" {
		// Parse comma-separated capabilities from env
		capabilitiesList = strings.Split(cfg.Capabilities, ",")
		for i, cap := range capabilitiesList {
			capabilitiesList[i] = strings.TrimSpace(cap)
		}
	}

	// Max parallel tasks: CLI > env
	if maxParallelTasksFlag >= 0 {
		maxParallelTasks = maxParallelTasksFlag
	} else {
		maxParallelTasks = cfg.MaxParallelTasks
	}

	// Log level: CLI > env
	logLevel := cfg.LogLevel
	if logLevelFlag != "" {
		logLevel = logLevelFlag
	}

	// Log format: CLI > env
	logFormat := cfg.LogFormat
	if logFormatFlag != "" {
		logFormat = logFormatFlag
	}

	// Initialize logger with resolved config
	logger.Initialize(logger.Config{
		Level:   logLevel,
		Format:  logFormat,
		Service: "satellite",
	})
}

func runSatellite(cmd *cobra.Command, args []string) {
	// Validate capabilities before attempting connection
	if err := validateCapabilities(); err != nil {
		logger.Error(fmt.Sprintf("Invalid capabilities: %s", err))
		os.Exit(1)
	}
	executor = newExecutor()

	// Set up interrupt handler
	interrupt := make(chan os.Signal, 1)
	signal.Notify(interrupt, os.Interrupt)

	// Create semaphore for limiting parallel tasks (nil if unlimited)
	var jobSemaphore chan struct{}
	if maxParallelTasks > 0 {
		jobSemaphore = make(chan struct{}, maxParallelTasks)
		logger.Info("Max parallel tasks limit set", "limit", maxParallelTasks)
	}

	// Reconnection loop with exponential backoff
	backoff := initialBackoff
	attemptCount := 0

	for {
		attemptCount++

		// Get a fresh connection token before each connection attempt
		token, err := getConnectionToken()
		if err != nil {
			if err == errUnauthorized {
				logger.Error("Authentication failed: invalid API key")
				os.Exit(1)
			}
			logger.Error("Failed to get connection token", "error", err)
			// Treat token failure similar to connection failure - use backoff
			select {
			case <-time.After(backoff):
				backoff = time.Duration(math.Min(float64(maxBackoff), float64(backoff)*backoffFactor))
				continue
			case <-interrupt:
				logger.Info("Interrupt received during token fetch backoff, exiting...")
				return
			}
		}

		// Build WebSocket URL with the token
		wsURL := buildWebSocketURL(token)
		logger.Debug("Connection attempt #%d", attemptCount)

		// Try to connect and run
		shouldExit := connectAndRun(wsURL, interrupt, jobSemaphore)
		if shouldExit {
			logger.Info("Exiting satellite")
			return
		}

		// Connection lost, calculate backoff
		logger.Info("Connection lost. Reconnecting in %v...", backoff)

		select {
		case <-time.After(backoff):
			// Calculate next backoff with exponential increase
			backoff = time.Duration(math.Min(float64(maxBackoff), float64(backoff)*backoffFactor))
		case <-interrupt:
			logger.Info("Interrupt received during backoff, exiting...")
			return
		}
	}
}

func buildWebSocketURL(token uuid.UUID) string {
	// Build query parameters
	query := url.Values{}

	// Add the connection token (required)
	query.Set("token", token.String())

	// If we have a satellite ID (reconnecting), use it instead of name
	if satelliteID != "" {
		query.Set("satellite_id", satelliteID)
	} else {
		query.Set("name", satelliteName)
	}

	// Add targets to query
	if err := addTargetsToQuery(query); err != nil {
		log.Fatalf("Failed to parse targets: %v", err)
	}

	// Add capabilities to query
	if len(capabilitiesList) > 0 {
		// Flatten capabilities (support both multiple flags and comma-separated values)
		var allCapabilities []string
		for _, cap := range capabilitiesList {
			// Split by comma in case user provided comma-separated values
			parts := strings.Split(cap, ",")
			for _, part := range parts {
				trimmed := strings.TrimSpace(part)
				if trimmed != "" {
					allCapabilities = append(allCapabilities, trimmed)
				}
			}
		}
		// Join with comma for the query parameter
		if len(allCapabilities) > 0 {
			query.Set("capabilities", strings.Join(allCapabilities, ","))
		}
	}

	// Build WebSocket URL
	scheme := "ws"
	if useTLS {
		scheme = "wss"
	}
	u := url.URL{
		Scheme:   scheme,
		Host:     serverAddr,
		Path:     fmt.Sprintf("/api/v1/organizations/%s/satellites/ws", orgID),
		RawQuery: query.Encode(),
	}

	return u.String()
}

func connectAndRun(wsURL string, interrupt chan os.Signal, jobSemaphore chan struct{}) bool {
	// Connect to WebSocket
	conn, resp, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		// Check if this is a client error (4xx) which indicates invalid parameters
		// These errors should not be retried (e.g., invalid capabilities, bad org ID, etc.)
		if resp != nil && resp.StatusCode >= 400 && resp.StatusCode < 500 {
			logger.Error("Connection rejected by server: HTTP %d - %s", resp.StatusCode, err)
			logger.Error("This is likely due to invalid parameters (capabilities, org ID, or name)")
			logger.Error("Please check your satellite configuration and try again")
			return true // Exit the satellite - don't retry
		}
		logger.Info("Failed to connect: %v", err)
		return false // Don't exit, retry
	}
	defer conn.Close()

	// All writes go through sc so they are serialized; gorilla/websocket does not
	// allow concurrent writers, and job execution streams logs from goroutines.
	sc := &safeConn{conn: conn}

	logger.Info("Connected successfully as satellite: %s", satelliteName)

	// Channel for receiving messages
	done := make(chan struct{})

	// Channel to signal graceful shutdown
	shutdown := make(chan bool, 1)

	// Start goroutine to read messages from server
	go func() {
		defer close(done)
		firstMessage := true
		for {
			_, messageData, err := conn.ReadMessage()
			if err != nil {
				if websocket.IsCloseError(err, websocket.CloseNormalClosure, websocket.CloseGoingAway) {
					logger.Info("Connection closed by server")
				} else {
					logger.Info("Read error: %v", err)
				}
				return
			}

			// Parse message using the satellitemsg library
			msg, err := satellitemsg.UnmarshalMessage(messageData)
			if err != nil {
				// The raw payload is not logged: an execute-job message carries
				// a job token and backend keys.
				logger.Info("Failed to parse message", "error", err, "bytes", len(messageData))
				continue
			}

			// Handle different message types using type assertion
			switch m := msg.(type) {
			case *satellitemsg.SatelliteIDMessage:
				if firstMessage {
					firstMessage = false
					satelliteID = m.SatelliteID
					logger.Info("Received satellite ID", "satellite_id", m.SatelliteID, "name", m.Name)
				}

			case *satellitemsg.DisconnectMessage:
				logger.Info("Server requested disconnect", "message", m.Message, "reason", m.Reason)
				if m.Reason == "duplicate_connection" {
					log.Println("Exiting due to duplicate connection")
					shutdown <- true
					return
				}
				return

			case *satellitemsg.SimpleDeployJobMessage:
				logger.Info("Received simple deploy job", "deploy_id", m.DeployID)
				// TODO: Handle deploy job execution
				// For now, just log it

			case *satellitemsg.DeployJobMessage:
				logger.Info("Received deploy job", "job", m.JobID, "deploy_id", m.DeployID, "targets", m.Targets)
				// TODO: Handle deploy job execution
				// For now, just log it

			case *satellitemsg.ExecuteJobMessage:
				logger.Info("Received execute job",
					"job_id", m.JobID,
					"deploy_id", m.DeployID,
					"job_type", m.JobType,
					"targets", m.Targets,
				)
				// Handle job execution in a goroutine to not block message receiving
				// Use semaphore to limit parallel execution if configured
				if jobSemaphore != nil {
					jobSemaphore <- struct{}{} // Acquire semaphore slot (blocks if at capacity)
					go func(msg *satellitemsg.ExecuteJobMessage) {
						defer func() { <-jobSemaphore }() // Release semaphore slot when done
						handleExecuteJob(sc, msg)
					}(m)
				} else {
					go handleExecuteJob(sc, m)
				}

			case *satellitemsg.PingMessage:
				logger.Info("Received ping from server")
				// TODO: Send pong response

			default:
				logger.Info("Received unknown message type", "type", msg.GetType())
			}
		}
	}()

	// Start goroutine to send messages from stdin
	stdinDone := make(chan struct{})
	go func() {
		defer close(stdinDone)
		scanner := bufio.NewScanner(os.Stdin)
		logger.Info("Type messages to send to server (Ctrl+C to exit):")
		for scanner.Scan() {
			message := scanner.Text()
			err := sc.WriteMessage(websocket.TextMessage, []byte(message))
			if err != nil {
				logger.Info("Write error: %v", err)
				return
			}
		}
	}()

	// Send periodic ping to keep connection alive (WebSocket-level)
	pingTicker := time.NewTicker(30 * time.Second)
	defer pingTicker.Stop()

	// Send periodic heartbeat to update satellite's last_seen (application-level)
	heartbeatTicker := time.NewTicker(10 * time.Second)
	defer heartbeatTicker.Stop()

	for {
		select {
		case <-done:
			// Connection closed, will reconnect
			return false
		case <-pingTicker.C:
			err := sc.WriteMessage(websocket.PingMessage, nil)
			if err != nil {
				logger.Info("Ping error: %v", err)
				return false // Connection lost, will reconnect
			}
		case <-heartbeatTicker.C:
			// Send heartbeat message to update satellite's last_seen timestamp
			heartbeatMsg := satellitemsg.HeartbeatMessage{
				BaseMessage: satellitemsg.BaseMessage{Type: satellitemsg.TypeHeartbeat},
			}
			heartbeatJSON, err := satellitemsg.MarshalMessage(&heartbeatMsg)
			if err != nil {
				logger.Info("Failed to marshal heartbeat: %v", err)
				continue
			}
			err = sc.WriteMessage(websocket.TextMessage, heartbeatJSON)
			if err != nil {
				logger.Info("Heartbeat error: %v", err)
				return false // Connection lost, will reconnect
			}
			logger.Debug("Sent heartbeat to server")
		case <-interrupt:
			log.Println("Interrupt received, closing connection...")

			// Send close message
			err := sc.WriteMessage(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseNormalClosure, ""))
			if err != nil {
				logger.Info("Write close error: %v", err)
			}

			// Wait for done or timeout
			select {
			case <-done:
			case <-time.After(time.Second):
			}
			return true // Exit the program
		case <-shutdown:
			return true // Exit the program
		}
	}
}

// addTargetsToQuery adds targets to the query parameters
// Supports both JSON format and key=value pairs with comma-separated values
func addTargetsToQuery(query url.Values) error {
	// If both formats are provided, prefer JSON
	if targetsJSON != "" {
		// Validate JSON
		var targets map[string][]string
		if err := json.Unmarshal([]byte(targetsJSON), &targets); err != nil {
			return fmt.Errorf("invalid JSON format: %w", err)
		}
		query.Set("targets", targetsJSON)
		return nil
	}

	// Parse key=value pairs with comma-separated values
	if len(targetsList) > 0 {
		for _, pair := range targetsList {
			parts := strings.SplitN(pair, "=", 2)
			if len(parts) != 2 {
				return fmt.Errorf("invalid target format '%s', expected key=value1,value2", pair)
			}
			// Add the pair as-is (server will parse comma-separated values)
			query.Add("target", pair)
		}
	}

	return nil
}

func validateDockerCapability() error {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()

	cmd := exec.CommandContext(ctx, "sh", "-c", "docker info -f json")
	_, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("failed to execute docker info: %w", err)
	}
	return nil
}

func validateKubernetesCapability() error {
	// Try to create a Kubernetes client to verify we have valid credentials
	_, err := satelliteexec.NewKubernetesClient()
	if err != nil {
		return fmt.Errorf("failed to create kubernetes client: %w", err)
	}
	return nil
}

// validateCapabilities validates that all specified capabilities are valid JobType values
// validateCapabilityNames checks that every capability declared is one this
// satellite knows about. It reads nothing outside the process, which is what
// separates it from validateCapabilities: a name is wrong on every machine,
// while whether a capability is usable depends on the machine.
func validateCapabilityNames() error {
	if len(capabilitiesList) == 0 {
		return nil // No capabilities specified is valid (satellite supports all types)
	}

	// Valid capabilities map (based on satellitemsg.JobType)
	validCapabilities := map[string]bool{
		string(satellitemsg.JobTypeDocker):        true,
		string(satellitemsg.JobTypeKubernetesPod): true,
		string(satellitemsg.JobTypeArgoWorkflow):  true,
	}

	// Validate each capability (handle both array elements and comma-separated values)
	for _, capabilityGroup := range capabilitiesList {
		// Split by comma in case user provided comma-separated values
		capabilities := strings.Split(capabilityGroup, ",")
		for _, capability := range capabilities {
			capability = strings.TrimSpace(capability)
			if capability == "" {
				continue
			}

			if !validCapabilities[capability] {
				return fmt.Errorf("'%s' is not a valid capability", capability)
			}
		}
	}

	return nil
}

// validateCapabilities also checks that what was declared can actually be done
// here, which reaches Docker and the cluster. That is a startup check and
// depends on where the satellite runs.
func validateCapabilities() error {
	if err := validateCapabilityNames(); err != nil {
		return err
	}

	for _, capability := range capabilitiesList {
		if capability == string(satellitemsg.JobTypeDocker) {
			err := validateDockerCapability()
			if err != nil {
				return fmt.Errorf("docker capability is specified, but docker is not installed or running: %w", err)
			}
		}
		if capability == string(satellitemsg.JobTypeKubernetesPod) {
			err := validateKubernetesCapability()
			if err != nil {
				return fmt.Errorf("kubernetespod capability is specified, but kubernetes is not accessible: %w", err)
			}
		}
	}

	return nil
}
