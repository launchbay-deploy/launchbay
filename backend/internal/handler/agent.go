package handler

import (
	"context"
	"encoding/json"
	"fmt"
	"launchbay/ent"
	"launchbay/internal/agentmsg"
	"launchbay/internal/deploy_logger"
	"launchbay/internal/dto"
	"launchbay/internal/logger"
	"launchbay/internal/middleware"
	"launchbay/internal/queue"
	"launchbay/internal/repository"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/gorilla/websocket"
)

// AgentHandler handles WebSocket connections for agents
type AgentHandler struct {
	agentRepo      repository.AgentRepository
	agentJobRepo   repository.AgentJobRepository
	agentTokenRepo repository.AgentTokenRepository
	orgRepo        repository.OrganizationRepository
	instanceRepo   repository.InstanceRepository
	deployRepo     repository.DeployRepository
	deployLogRepo  repository.DeployLogRepository
	logLineRepo    repository.LogLineRepository
	instanceID     int // The database ID of the current API instance
	upgrader       websocket.Upgrader
	// Track active connections by agent public ID
	connections map[uuid.UUID]*websocket.Conn
	mu          sync.RWMutex
}

// NewAgentHandler creates a new agent handler
func NewAgentHandler(
	agentRepo repository.AgentRepository,
	agentJobRepo repository.AgentJobRepository,
	agentTokenRepo repository.AgentTokenRepository,
	orgRepo repository.OrganizationRepository,
	instanceRepo repository.InstanceRepository,
	deployRepo repository.DeployRepository,
	deployLogRepo repository.DeployLogRepository,
	logLineRepo repository.LogLineRepository,
	instanceID int,
) *AgentHandler {
	return &AgentHandler{
		agentRepo:      agentRepo,
		agentJobRepo:   agentJobRepo,
		agentTokenRepo: agentTokenRepo,
		orgRepo:        orgRepo,
		instanceRepo:   instanceRepo,
		deployRepo:     deployRepo,
		deployLogRepo:  deployLogRepo,
		logLineRepo:    logLineRepo,
		instanceID:     instanceID,
		upgrader: websocket.Upgrader{
			CheckOrigin: func(r *http.Request) bool {
				return true // Allow all origins for now
			},
		},
		connections: make(map[uuid.UUID]*websocket.Conn),
	}
}

// HandleWebSocket handles WebSocket connections for agent registration
func (h *AgentHandler) HandleWebSocket(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	// Extract organization ID from URL
	orgIDStr := chi.URLParam(r, "organization_id")
	orgPublicID, err := uuid.Parse(orgIDStr)
	if err != nil {
		http.Error(w, "invalid organization ID", http.StatusBadRequest)
		return
	}

	// Verify organization exists
	org, err := h.orgRepo.GetByPublicID(ctx, orgPublicID)
	if err != nil {
		http.Error(w, "organization not found", http.StatusNotFound)
		return
	}

	// Validate agent token (required for WebSocket authentication)
	tokenStr := r.URL.Query().Get("token")
	if tokenStr == "" {
		http.Error(w, "token is required for WebSocket authentication", http.StatusUnauthorized)
		return
	}

	tokenUUID, err := uuid.Parse(tokenStr)
	if err != nil {
		http.Error(w, "invalid token format", http.StatusBadRequest)
		return
	}

	// Validate token exists, is not expired, and has not been used
	agentToken, err := h.agentTokenRepo.GetValidToken(ctx, tokenUUID, org.ID)
	if err != nil {
		logger.Info("Invalid agent token", "error", err, "token", tokenStr, "org_id", org.PublicID)
		http.Error(w, "invalid or expired token", http.StatusUnauthorized)
		return
	}

	// Delete the token immediately (single-use token)
	if err := h.agentTokenRepo.Delete(ctx, agentToken.ID); err != nil {
		logger.Info("Failed to delete used token", "error", err, "token_id", agentToken.ID)
		http.Error(w, "failed to validate token", http.StatusInternalServerError)
		return
	}

	// Clean up any other expired tokens in the background
	go func() {
		if deleted, err := h.agentTokenRepo.DeleteExpired(context.Background()); err != nil {
			logger.Info("Failed to clean up expired tokens", "error", err)
		} else if deleted > 0 {
			logger.Debug("Cleaned up expired agent tokens", "count", deleted)
		}
	}()

	logger.Info("Agent token validated successfully", "org_id", org.PublicID)

	// Check if reconnecting with agent_id
	agentIDStr := r.URL.Query().Get("agent_id")
	var agent *ent.Agent
	isReconnect := false

	if agentIDStr != "" {
		// Reconnecting with existing agent_id
		agentPublicID, err := uuid.Parse(agentIDStr)
		if err != nil {
			http.Error(w, "invalid agent_id", http.StatusBadRequest)
			return
		}

		agent, err = h.agentRepo.GetByPublicID(ctx, agentPublicID, org.ID)
		if err != nil {
			http.Error(w, "agent not found", http.StatusNotFound)
			return
		}

		// Parse targets from query parameters
		targets, err := parseTargets(r)
		if err != nil {
			http.Error(w, "invalid targets format: "+err.Error(), http.StatusBadRequest)
			return
		}

		// Parse capabilities from query parameters
		capabilities, err := parseCapabilities(r)
		if err != nil {
			http.Error(w, "invalid capabilities format: "+err.Error(), http.StatusBadRequest)
			return
		}

		logger.Debug("Parsed capabilities for reconnecting agent", "agent_id", agent.PublicID, "capabilities", capabilities, "count", len(capabilities))

		// Update last_seen, targets, and capabilities
		agent, err = h.agentRepo.UpdateLastSeenTargetsAndCapabilities(ctx, agent.PublicID, org.ID, targets, capabilities)
		if err != nil {
			logger.Info("Failed to update last_seen, targets, and capabilities", "error", err)
			// Continue with connection
		} else {
			logger.Debug("Updated agent capabilities", "agent_id", agent.PublicID, "stored_capabilities", agent.Capabilities, "stored_count", len(agent.Capabilities))
		}
		isReconnect = true
	} else {
		// First time connection - need agent name
		agentName := r.URL.Query().Get("name")
		if agentName == "" {
			http.Error(w, "agent name is required for new connection", http.StatusBadRequest)
			return
		}

		// Parse targets from query parameters
		targets, err := parseTargets(r)
		if err != nil {
			http.Error(w, "invalid targets format: "+err.Error(), http.StatusBadRequest)
			return
		}

		// Parse capabilities from query parameters
		capabilities, err := parseCapabilities(r)
		if err != nil {
			http.Error(w, "invalid capabilities format: "+err.Error(), http.StatusBadRequest)
			return
		}

		logger.Debug("Parsed capabilities for new agent", "name", agentName, "capabilities", capabilities, "count", len(capabilities))

		// Check if agent exists by name
		existingAgent, err := h.agentRepo.GetByNameAndOrganizationID(ctx, agentName, org.ID)

		// Check if there's an active connection for this agent name
		var hasActiveConnection bool
		var existingConn *websocket.Conn
		if err == nil {
			h.mu.Lock()
			existingConn, hasActiveConnection = h.connections[existingAgent.PublicID]
			h.mu.Unlock()
		}

		if hasActiveConnection {
			// Disconnect the existing agent
			h.mu.Lock()
			disconnectMsg := map[string]string{
				"type":    "disconnect",
				"reason":  "duplicate_connection",
				"message": "Another agent with the same name has connected",
			}
			disconnectJSON, err := json.Marshal(disconnectMsg)
			if err == nil {
				existingConn.WriteMessage(websocket.TextMessage, disconnectJSON)
			}
			existingConn.Close()
			delete(h.connections, existingAgent.PublicID)
			h.mu.Unlock()
			logger.Info("Disconnected existing agent due to duplicate connection", "name", existingAgent.Name, "agent_id", existingAgent.PublicID)

			// Connection takeover: create a new agent with same name
			agent, err = h.agentRepo.Create(ctx, agentName, org.ID, targets, capabilities)
			if err != nil {
				http.Error(w, "failed to create agent", http.StatusInternalServerError)
				logger.Info("Failed to create agent", "error", err)
				return
			}
			logger.Info("Connection takeover: created new agent", "name", agentName, "agent_id", agent.PublicID, "old_agent_id", existingAgent.PublicID, "stored_capabilities", agent.Capabilities, "stored_count", len(agent.Capabilities))
		} else if err != nil {
			// Agent doesn't exist, create it
			agent, err = h.agentRepo.Create(ctx, agentName, org.ID, targets, capabilities)
			if err != nil {
				http.Error(w, "failed to create agent", http.StatusInternalServerError)
				logger.Info("Failed to create agent", "error", err)
				return
			}
			logger.Debug("Created new agent", "name", agentName, "agent_id", agent.PublicID, "stored_capabilities", agent.Capabilities, "stored_count", len(agent.Capabilities))
		} else {
			// Agent exists but not connected, reuse it
			agent = existingAgent
			agent, err = h.agentRepo.UpdateLastSeenTargetsAndCapabilities(ctx, agent.PublicID, org.ID, targets, capabilities)
			if err != nil {
				logger.Info("Failed to update last_seen, targets, and capabilities", "error", err)
				// Continue with connection
			} else {
				logger.Debug("Updated existing agent", "agent_id", agent.PublicID, "stored_capabilities", agent.Capabilities, "stored_count", len(agent.Capabilities))
			}
		}
	}

	// Upgrade to WebSocket
	conn, err := h.upgrader.Upgrade(w, r, nil)
	if err != nil {
		logger.Info("Failed to upgrade connection", "error", err)
		return
	}
	defer conn.Close()

	// Store the new connection
	h.mu.Lock()
	h.connections[agent.PublicID] = conn
	h.mu.Unlock()

	// Set agent as active and associate with this instance
	_, err = h.agentRepo.UpdateActiveStatusAndInstance(ctx, agent.PublicID, true, &h.instanceID, org.ID)
	if err != nil {
		logger.Info("Failed to set agent active and instance", "error", err)
		return
	}

	if isReconnect {
		logger.Info("Agent reconnected", "name", agent.Name, "agent_id", agent.PublicID, "organization_id", orgPublicID)
	} else {
		logger.Info("Agent connected", "name", agent.Name, "agent_id", agent.PublicID, "organization_id", orgPublicID)
	}

	// Clean up on disconnect
	defer func() {
		h.mu.Lock()
		delete(h.connections, agent.PublicID)
		h.mu.Unlock()

		// Set agent as inactive and clear instance association
		_, err := h.agentRepo.UpdateActiveStatusAndInstance(context.Background(), agent.PublicID, false, nil, org.ID)
		if err != nil {
			logger.Info("Failed to set agent inactive and clear instance", "error", err)
		}
		logger.Info("Agent disconnected from instance", "name", agent.Name, "instance_id", h.instanceID)
	}()

	// Send agent ID to client (JSON message)
	welcomeMsg := map[string]string{
		"type":     "agent_id",
		"agent_id": agent.PublicID.String(),
		"name":     agent.Name,
	}
	welcomeJSON, err := json.Marshal(welcomeMsg)
	if err != nil {
		logger.Info("Failed to marshal welcome message", "error", err)
		return
	}

	err = conn.WriteMessage(websocket.TextMessage, welcomeJSON)
	if err != nil {
		logger.Info("Failed to send agent ID", "error", err)
		return
	}

	// Set up heartbeat monitoring - expect messages (including heartbeats) every 30 seconds
	// Agents send heartbeats every 10 seconds, so 30 seconds allows for some leeway
	const heartbeatTimeout = 30 * time.Second

	// Keep connection alive and handle messages
	for {
		// Set read deadline - connection will timeout if no message received within heartbeatTimeout
		conn.SetReadDeadline(time.Now().Add(heartbeatTimeout))

		_, message, err := conn.ReadMessage()
		if err != nil {
			if websocket.IsUnexpectedCloseError(err, websocket.CloseGoingAway, websocket.CloseAbnormalClosure) {
				logger.Info("WebSocket error", "error", err)
			} else if netErr, ok := err.(net.Error); ok && netErr.Timeout() {
				logger.Info("Agent heartbeat timeout - no message received",
					"agent_name", agent.Name,
					"agent_id", agent.PublicID,
					"timeout", heartbeatTimeout)
			}
			break
		}

		logger.Info("Received message from agent", "name", agent.Name, "message_length", len(message))

		// Handle the message based on its type
		if err := h.handleAgentMessage(ctx, agent, message); err != nil {
			logger.Info("Failed to handle agent message", "error", err, "agent_name", agent.Name)
			// Send error response back to agent
			errorMsg := map[string]string{
				"type":  "error",
				"error": err.Error(),
			}
			errorJSON, _ := json.Marshal(errorMsg)
			conn.WriteMessage(websocket.TextMessage, errorJSON)
		}
	}
}

// handleAgentMessage processes messages received from agents
func (h *AgentHandler) handleAgentMessage(ctx context.Context, agent *ent.Agent, message []byte) error {
	// Parse message using agentmsg package
	msg, err := agentmsg.UnmarshalMessage(message)
	if err != nil {
		return fmt.Errorf("failed to unmarshal agent message: %w", err)
	}

	switch msg.GetType() {
	case agentmsg.TypeJobAck:
		return h.handleJobAck(ctx, agent, msg.(*agentmsg.JobAckMessage))
	case agentmsg.TypeJobLog:
		return h.handleJobLog(ctx, agent, msg.(*agentmsg.JobLogMessage))
	case agentmsg.TypeJobResult:
		return h.handleJobResult(ctx, agent, msg.(*agentmsg.JobResultMessage))
	case agentmsg.TypeHeartbeat:
		return h.handleHeartbeat(ctx, agent, msg.(*agentmsg.HeartbeatMessage))
	default:
		logger.Info("Unknown message type from agent", "message_type", msg.GetType(), "agent_name", agent.Name)
		return nil
	}
}

// handleJobAck processes job acknowledgment messages from agents
// This is sent when an agent starts executing a job, updating status from "pending" to "running"
func (h *AgentHandler) handleJobAck(ctx context.Context, agent *ent.Agent, jobAck *agentmsg.JobAckMessage) error {
	logger.Info("Processing job ack from agent",
		"agent_name", agent.Name,
		"job_id", jobAck.JobID,
	)

	// Parse job ID
	jobID, err := uuid.Parse(jobAck.JobID)
	if err != nil {
		return fmt.Errorf("invalid job ID: %w", err)
	}

	// Get organization ID from agent
	var orgID int
	if agent.Edges.Organization == nil {
		agentWithOrg, err := h.agentRepo.GetByPublicID(ctx, agent.PublicID, agent.OrganizationID)
		if err != nil {
			return err
		}
		if agentWithOrg.Edges.Organization != nil {
			orgID = agentWithOrg.Edges.Organization.ID
		} else {
			orgID = agent.OrganizationID
		}
	} else {
		orgID = agent.Edges.Organization.ID
	}

	// Update agent job status to running and set started_at timestamp
	agentJob, err := h.agentJobRepo.UpdateStarted(ctx, jobID, orgID)
	if err != nil {
		return fmt.Errorf("failed to update job status to running: %w", err)
	}

	logger.Info("Updated agent job status to running",
		"job_id", agentJob.PublicID,
		"agent_name", agent.Name,
	)

	return nil
}

// resolveOrgID returns the internal organization ID for an agent, loading it from
// the database if the edge isn't populated on the passed-in agent.
func (h *AgentHandler) resolveOrgID(ctx context.Context, agent *ent.Agent) (int, error) {
	if agent.Edges.Organization != nil {
		return agent.Edges.Organization.ID, nil
	}
	agentWithOrg, err := h.agentRepo.GetByPublicID(ctx, agent.PublicID, agent.OrganizationID)
	if err != nil {
		return 0, err
	}
	if agentWithOrg.Edges.Organization != nil {
		return agentWithOrg.Edges.Organization.ID, nil
	}
	return agent.OrganizationID, nil
}

// handleJobLog processes a batch of streamed log lines from a running agent job
// and writes them to the deploy log. The deploy logger publishes the resulting
// chunk to NATS, which the deploy-log WebSocket forwards to the frontend, giving
// near real-time output instead of waiting for the final JobResultMessage.
func (h *AgentHandler) handleJobLog(ctx context.Context, agent *ent.Agent, jobLog *agentmsg.JobLogMessage) error {
	if len(jobLog.Lines) == 0 {
		return nil
	}

	jobID, err := uuid.Parse(jobLog.JobID)
	if err != nil {
		return fmt.Errorf("invalid job ID: %w", err)
	}

	orgID, err := h.resolveOrgID(ctx, agent)
	if err != nil {
		return err
	}

	agentJob, err := h.agentJobRepo.GetByPublicID(ctx, jobID, orgID)
	if err != nil {
		return fmt.Errorf("failed to load agent job for log streaming: %w", err)
	}

	if agentJob.DeployID == 0 {
		return nil // No deploy to attach logs to
	}

	deploy, err := h.deployRepo.GetByIDWithSteps(ctx, agentJob.DeployID)
	if err != nil {
		return fmt.Errorf("failed to load deploy for log streaming: %w", err)
	}

	deployLogger := deploy_logger.NewDeployLogger(
		deploy.ID,
		deploy.PublicID,
		h.deployRepo,
		h.deployLogRepo,
		h.logLineRepo,
		queue.Publish,
	)
	if agentJob.DeployStepID != 0 {
		deployLogger.SetStep(agentJob.DeployStepID)
	}
	// Flush this batch so it becomes a chunk and is published to NATS immediately,
	// rather than waiting for the buffer to reach the size-based flush threshold.
	defer deployLogger.Flush(ctx)

	if err := deployLogger.WriteLines(ctx, jobLog.Lines); err != nil {
		return fmt.Errorf("failed to write streamed log lines: %w", err)
	}

	logger.Info("Wrote streamed agent log batch to deploy logs",
		"deploy_id", deploy.PublicID,
		"job_id", jobLog.JobID,
		"lines", len(jobLog.Lines),
	)

	return nil
}

// handleJobResult processes job result messages from agents
func (h *AgentHandler) handleJobResult(ctx context.Context, agent *ent.Agent, jobResult *agentmsg.JobResultMessage) error {
	logger.Info("Processing job result from agent",
		"agent_name", agent.Name,
		"job_id", jobResult.JobID,
		"status", jobResult.Status,
	)

	// Parse job ID
	jobID, err := uuid.Parse(jobResult.JobID)
	if err != nil {
		return fmt.Errorf("invalid job ID: %w", err)
	}

	// Get organization ID from agent
	var orgID int
	if agent.Edges.Organization == nil {
		// Need to load it
		agentWithOrg, err := h.agentRepo.GetByPublicID(ctx, agent.PublicID, agent.OrganizationID)
		if err != nil {
			return err
		}
		if agentWithOrg.Edges.Organization != nil {
			orgID = agentWithOrg.Edges.Organization.ID
		} else {
			orgID = agent.OrganizationID
		}
	} else {
		orgID = agent.Edges.Organization.ID
	}

	// Update agent job with result
	agentJob, err := h.agentJobRepo.UpdateResult(ctx, jobID, jobResult.Status, jobResult.Output, jobResult.Error, orgID)
	if err != nil {
		return err
	}

	logger.Info("Updated agent job - worker will poll and continue workflow",
		"job_id", agentJob.PublicID,
		"status", agentJob.Status,
		"deploy_step_id", agentJob.DeployStepID,
	)

	// Write job output to deploy logs
	if agentJob.DeployID != 0 {
		// Load deploy to get public ID
		deploy, err := h.deployRepo.GetByIDWithSteps(ctx, agentJob.DeployID)
		if err != nil {
			logger.Info("Failed to load deploy for logging", "error", err, "deploy_id", agentJob.DeployID)
			// Don't fail the job result processing if logging fails
		} else {
			// Create deploy logger
			deployLogger := deploy_logger.NewDeployLogger(
				deploy.ID,
				deploy.PublicID,
				h.deployRepo,
				h.deployLogRepo,
				h.logLineRepo,
				queue.Publish,
			)
			defer deployLogger.Flush(ctx)
			if agentJob.DeployStepID != 0 {
				deployLogger.SetStep(agentJob.DeployStepID)
			}

			// Write output from agent. When the agent streamed its output live via
			// JobLogMessage (jobResult.Streamed), the lines are already in the deploy
			// log, so skip re-writing them here to avoid duplicating every line.
			if !jobResult.Streamed && len(jobResult.Output) > 0 {
				if err := deployLogger.WriteLine(ctx, "Agent output:"); err != nil {
					logger.Info("Failed to write output to deploy logs", "error", err)
				}
				for _, line := range jobResult.Output {
					if line != "" {
						if err := deployLogger.WriteLine(ctx, line); err != nil {
							logger.Info("Failed to write output to deploy logs", "error", err)
						}
					}
				}
			}

			// Write error if present
			if jobResult.Error != "" {
				if err := deployLogger.WriteLine(ctx, fmt.Sprintf("ERROR: %s", jobResult.Error)); err != nil {
					logger.Info("Failed to write error to deploy logs", "error", err)
				}
			}

			logger.Info("Wrote agent job output to deploy logs",
				"deploy_id", deploy.PublicID,
				"output_lines", len(jobResult.Output),
			)

			deployLogger.WriteLine(ctx, fmt.Sprintf(
				"Agent job result: %s (status: %s)",
				agentJob.PublicID,
				agentJob.Status,
			))
		}
	}

	// NOTE: We no longer trigger workflow continuation from the WebSocket handler.
	// The execute step worker uses a polling pattern (wake-and-check) to detect
	// when the agent job completes and continues the workflow. This provides
	// resilience - if this WebSocket message is lost or the handler fails,
	// the deploy will still complete when the worker polls and detects the
	// agent job status change.

	return nil
}

// handleHeartbeat processes heartbeat messages from agents
func (h *AgentHandler) handleHeartbeat(ctx context.Context, agent *ent.Agent, heartbeat *agentmsg.HeartbeatMessage) error {
	logger.Debug("Processing heartbeat from agent",
		"agent_name", agent.Name,
		"job_id", heartbeat.JobID,
	)

	// Get organization ID from agent
	var orgID int
	if agent.Edges.Organization == nil {
		// Need to load it
		agentWithOrg, err := h.agentRepo.GetByPublicID(ctx, agent.PublicID, agent.OrganizationID)
		if err != nil {
			return err
		}
		if agentWithOrg.Edges.Organization != nil {
			orgID = agentWithOrg.Edges.Organization.ID
		} else {
			orgID = agent.OrganizationID
		}
	} else {
		orgID = agent.Edges.Organization.ID
	}

	// Update agent's last_seen timestamp to track agent liveness
	_, err := h.agentRepo.UpdateLastSeenAndTargets(ctx, agent.PublicID, orgID, nil)
	if err != nil {
		return fmt.Errorf("failed to update agent last_seen: %w", err)
	}

	logger.Debug("Updated agent last_seen from heartbeat",
		"agent_name", agent.Name,
	)

	return nil
}

// GetActiveAgents returns all active agents for an organization
func (h *AgentHandler) GetActiveAgents(orgID int) []*ent.Agent {
	agents, err := h.agentRepo.GetAllByOrganizationID(context.Background(), orgID)
	if err != nil {
		return nil
	}

	var activeAgents []*ent.Agent
	for _, agent := range agents {
		if agent.IsActive {
			activeAgents = append(activeAgents, agent)
		}
	}
	return activeAgents
}

// RegisterRoutes registers the agent routes. Not part of Huma, so path is defined manually
func (h *AgentHandler) RegisterRoutes(router chi.Router) {
	router.HandleFunc("/api/v1/organizations/{organization_id}/agents/ws", h.HandleWebSocket)
}

// RegisterAPIRoutes registers the Huma REST API routes for agents
func (h *AgentHandler) RegisterAPIRoutes(api huma.API) {
	huma.Register(api, huma.Operation{
		OperationID: "list-agents",
		Method:      http.MethodGet,
		Path:        "/organizations/{organization_id}/agents",
		Summary:     "List all agents for an organization",
		Tags:        []string{"Agents"},
		Security: []map[string][]string{
			{"bearerAuth": {}},
			{"apiKeyAuth": {}},
		},
	}, h.GetAll)

	huma.Register(api, huma.Operation{
		OperationID: "list-agent-jobs",
		Method:      http.MethodGet,
		Path:        "/organizations/{organization_id}/agents/{agent_id}/jobs",
		Summary:     "List all jobs for a specific agent",
		Tags:        []string{"Agents"},
		Security: []map[string][]string{
			{"bearerAuth": {}},
			{"apiKeyAuth": {}},
		},
	}, h.GetAgentJobs)

	huma.Register(api, huma.Operation{
		OperationID:   "create-agent-token",
		Method:        http.MethodPost,
		Path:          "/organizations/{organization_id}/agents/connect-token",
		Summary:       "Create a short-lived token for agent WebSocket authentication",
		Description:   "Issues a token with a 5-second TTL that can be used to authenticate an agent WebSocket connection. The token can only be used once.",
		Tags:          []string{"Agents"},
		DefaultStatus: http.StatusCreated,
		Security: []map[string][]string{
			{"bearerAuth": {}},
			{"apiKeyAuth": {}},
		},
	}, h.CreateAgentToken)
}

// HandleBroadcastMessage processes messages from NATS broadcast and forwards them to connected agents
// This is called by the API server's broadcast listener
func (h *AgentHandler) HandleBroadcastMessage(ctx context.Context, body []byte) error {
	// Parse the broadcast envelope to determine which agent(s) to forward to
	var envelope queue.AgentBroadcastEnvelope

	if err := json.Unmarshal(body, &envelope); err != nil {
		return err
	}
	logger.Info("Received broadcast message for agent", "agent_id", envelope.AgentID)

	h.mu.RLock()
	defer h.mu.RUnlock()

	if envelope.AgentID != "" {
		// Send to specific agent
		agentPublicID, err := uuid.Parse(envelope.AgentID)
		if err != nil {
			return err
		}

		conn, ok := h.connections[agentPublicID]
		if !ok {
			logger.Info("Agent not connected to this API instance", "agent_id", envelope.AgentID)
			return nil // Not an error - agent might be connected to another API instance
		}

		if err := conn.WriteMessage(websocket.TextMessage, []byte(envelope.Message)); err != nil {
			logger.Info("Failed to forward message to agent", "agent_id", envelope.AgentID, "error", err)
			return err
		}

		logger.Info("Forwarded message to agent", "agent_id", envelope.AgentID)
	} else {
		// Broadcast to all connected agents
		messageBytes := []byte(envelope.Message)
		for agentID, conn := range h.connections {
			if err := conn.WriteMessage(websocket.TextMessage, messageBytes); err != nil {
				logger.Info("Failed to forward message to agent", "agent_id", agentID, "error", err)
				continue
			}
		}
		logger.Info("Broadcasted message to agents", "count", len(h.connections))
	}

	return nil
}

// SendMessageToAgent sends a message to a specific agent (if connected to this API instance)
// Returns true if the agent was connected to this instance and message was sent
func (h *AgentHandler) SendMessageToAgent(agentPublicID uuid.UUID, message []byte) bool {
	h.mu.RLock()
	conn, ok := h.connections[agentPublicID]
	h.mu.RUnlock()

	if !ok {
		return false
	}

	if err := conn.WriteMessage(websocket.TextMessage, message); err != nil {
		logger.Info("Failed to send message to agent", "agent_id", agentPublicID, "error", err)
		return false
	}

	return true
}

// parseTargets parses targets from query parameters
// Supports two formats:
// 1. JSON format: ?targets={"key1":["value1","value2"],"key2":["value3"]}
// 2. Key-value pairs with comma-separated values: ?target=key1=value1,value2&target=key2=value3
func parseTargets(r *http.Request) (map[string][]string, error) {
	targets := make(map[string][]string)

	// Check for JSON format first
	if targetsJSON := r.URL.Query().Get("targets"); targetsJSON != "" {
		if err := json.Unmarshal([]byte(targetsJSON), &targets); err != nil {
			return nil, err
		}
		return targets, nil
	}

	// Parse key=value pairs with comma-separated values
	if targetPairs := r.URL.Query()["target"]; len(targetPairs) > 0 {
		for _, pair := range targetPairs {
			parts := strings.SplitN(pair, "=", 2)
			if len(parts) != 2 {
				continue // Skip invalid pairs
			}
			key := parts[0]
			// Split values by comma
			values := strings.Split(parts[1], ",")
			// Trim whitespace from each value
			for i, v := range values {
				values[i] = strings.TrimSpace(v)
			}
			targets[key] = values
		}
		return targets, nil
	}

	// No targets provided
	return nil, nil
}

// parseCapabilities parses capabilities from query parameters
// Expects a comma-separated list: ?capabilities=docker,kubernetespod
// Validates that all capabilities are valid JobType values
func parseCapabilities(r *http.Request) ([]string, error) {
	capabilitiesStr := r.URL.Query().Get("capabilities")
	if capabilitiesStr == "" {
		return nil, nil
	}

	// Split by comma and trim whitespace
	rawCapabilities := strings.Split(capabilitiesStr, ",")
	capabilities := make([]string, 0, len(rawCapabilities))

	// Valid capabilities map (based on agentmsg.JobType)
	validCapabilities := map[string]bool{
		string(agentmsg.JobTypeDocker):        true,
		string(agentmsg.JobTypeKubernetesPod): true,
		string(agentmsg.JobTypeArgoWorkflow):  true,
	}

	for _, cap := range rawCapabilities {
		cap = strings.TrimSpace(cap)
		if cap == "" {
			continue
		}

		// Validate capability
		if !validCapabilities[cap] {
			return nil, fmt.Errorf("invalid capability '%s': must be one of: docker, kubernetespod, argoworkflow", cap)
		}

		capabilities = append(capabilities, cap)
	}

	return capabilities, nil
}

// GetAllAgentsInput defines the input for GetAll
type GetAllAgentsInput struct {
	OrgID           uuid.UUID `path:"organization_id" doc:"Organization ID"`
	IncludeInactive bool      `query:"include_inactive" doc:"Include inactive agents (default: false, only active agents)"`
}

// GetAllAgentsOutput defines the output for GetAll
type GetAllAgentsOutput struct {
	Body []dto.AgentListResponseModel
}

// GetAll handles GET /organizations/{organization_id}/agents
func (h *AgentHandler) GetAll(ctx context.Context, input *GetAllAgentsInput) (*GetAllAgentsOutput, error) {
	// Require authentication
	_, err := middleware.RequireAuth(ctx)
	if err != nil {
		return nil, middleware.ConvertToHumaError(err)
	}

	// Get organization to convert public ID to internal ID
	org, err := h.orgRepo.GetByPublicID(ctx, input.OrgID)
	if err != nil {
		return nil, huma.Error404NotFound("organization not found")
	}

	// Get agents with their jobs (filtered by active status at database level)
	// activeOnly = true when include_inactive is false (default behavior)
	activeOnly := !input.IncludeInactive
	agents, err := h.agentRepo.GetAllByOrganizationIDWithJobs(ctx, org.ID, activeOnly)
	if err != nil {
		return nil, huma.Error500InternalServerError("failed to retrieve agents", err)
	}

	// Convert to response models
	responseModels := make([]dto.AgentListResponseModel, 0, len(agents))
	for _, agent := range agents {
		model := dto.AgentListResponseModel{
			ID:           agent.PublicID,
			Name:         agent.Name,
			IsActive:     agent.IsActive,
			Capabilities: agent.Capabilities,
			Targets:      agent.Targets,
			FirstSeen:    agent.FirstSeen,
			LastSeen:     agent.LastSeen,
		}

		// Find currently running job (if any)
		if agent.Edges.Jobs != nil {
			for _, job := range agent.Edges.Jobs {
				// Check if job is currently running or pending
				if job.Status == "pending" || job.Status == "running" {
					currentJob := &dto.CurrentAgentJob{
						JobID:     job.PublicID,
						JobType:   job.JobType,
						Status:    job.Status,
						StartedAt: job.AssignedAt,
					}

					// Get deploy public ID from edge
					if job.Edges.Deploy != nil {
						currentJob.DeployID = job.Edges.Deploy.PublicID
					}

					// Get deploy step public ID from edge
					if job.Edges.DeployStep != nil {
						currentJob.StepID = job.Edges.DeployStep.PublicID
					}

					model.CurrentJob = currentJob
					break // Only show one current job
				}
			}
		}

		responseModels = append(responseModels, model)
	}

	return &GetAllAgentsOutput{Body: responseModels}, nil
}

// GetAgentJobsInput defines the input for GetAgentJobs
type GetAgentJobsInput struct {
	OrgID   uuid.UUID `path:"organization_id" doc:"Organization ID"`
	AgentID uuid.UUID `path:"agent_id" doc:"Agent ID"`
}

// GetAgentJobsOutput defines the output for GetAgentJobs
type GetAgentJobsOutput struct {
	Body []dto.AgentJobListResponseModel
}

// GetAgentJobs handles GET /organizations/{organization_id}/agents/{agent_id}/jobs
func (h *AgentHandler) GetAgentJobs(ctx context.Context, input *GetAgentJobsInput) (*GetAgentJobsOutput, error) {
	// Require authentication
	_, err := middleware.RequireAuth(ctx)
	if err != nil {
		return nil, middleware.ConvertToHumaError(err)
	}

	// Get organization to convert public ID to internal ID
	org, err := h.orgRepo.GetByPublicID(ctx, input.OrgID)
	if err != nil {
		return nil, huma.Error404NotFound("organization not found")
	}

	// Verify agent exists and belongs to organization
	_, err = h.agentRepo.GetByPublicID(ctx, input.AgentID, org.ID)
	if err != nil {
		return nil, huma.Error404NotFound("agent not found")
	}

	// Get all jobs for this agent
	jobs, err := h.agentJobRepo.GetAllByAgentPublicIDWithEdges(ctx, input.AgentID, org.ID)
	if err != nil {
		return nil, huma.Error500InternalServerError("failed to retrieve agent jobs", err)
	}

	// Convert to response models
	responseModels := make([]dto.AgentJobListResponseModel, 0, len(jobs))
	for _, job := range jobs {
		model := dto.AgentJobListResponseModel{
			ID:          job.PublicID,
			JobType:     job.JobType,
			Status:      job.Status,
			AssignedAt:  job.AssignedAt,
			StartedAt:   job.StartedAt,
			CompletedAt: job.CompletedAt,
			JobConfig:   job.JobConfig,
		}

		// Get deploy public ID from edge
		if job.Edges.Deploy != nil {
			model.DeployID = job.Edges.Deploy.PublicID
		}

		// Get deploy step public ID from edge
		if job.Edges.DeployStep != nil {
			model.StepID = job.Edges.DeployStep.PublicID
		}

		responseModels = append(responseModels, model)
	}

	return &GetAgentJobsOutput{Body: responseModels}, nil
}

// CreateAgentTokenInput defines the input for CreateAgentToken
type CreateAgentTokenInput struct {
	OrgID uuid.UUID `path:"organization_id" doc:"Organization ID"`
}

// CreateAgentTokenOutput defines the output for CreateAgentToken
type CreateAgentTokenOutput struct {
	Status int
	Body   dto.AgentTokenResponseModel
}

// CreateAgentToken handles POST /organizations/{organization_id}/agents/connect-token
// This endpoint issues a short-lived token that an agent can use to connect via WebSocket
func (h *AgentHandler) CreateAgentToken(ctx context.Context, input *CreateAgentTokenInput) (*CreateAgentTokenOutput, error) {
	// Require authentication (API key or bearer token)
	_, err := middleware.RequireAuth(ctx)
	if err != nil {
		return nil, middleware.ConvertToHumaError(err)
	}

	// Get organization to convert public ID to internal ID
	org, err := h.orgRepo.GetByPublicID(ctx, input.OrgID)
	if err != nil {
		return nil, huma.Error404NotFound("organization not found")
	}

	// Create a new short-lived agent token
	token, err := h.agentTokenRepo.Create(ctx, org.ID)
	if err != nil {
		logger.Info("Failed to create agent token", "error", err)
		return nil, huma.Error500InternalServerError("failed to create agent token", err)
	}

	logger.Info("Created agent connection token", "org_id", org.PublicID, "expires_at", token.ExpiresAt)

	return &CreateAgentTokenOutput{
		Status: http.StatusCreated,
		Body: dto.AgentTokenResponseModel{
			Token:     token.Token,
			ExpiresAt: token.ExpiresAt,
		},
	}, nil
}
