package handler

import (
	"context"
	"encoding/json"
	"fmt"
	"launchbay/ent"
	"launchbay/internal/deploy_logger"
	"launchbay/internal/dto"
	"launchbay/internal/logger"
	"launchbay/internal/middleware"
	"launchbay/internal/queue"
	"launchbay/internal/repository"
	"launchbay/internal/satellitemsg"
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

// SatelliteHandler handles WebSocket connections for satellites
type SatelliteHandler struct {
	satelliteRepo      repository.SatelliteRepository
	satelliteJobRepo   repository.SatelliteJobRepository
	satelliteTokenRepo repository.SatelliteTokenRepository
	orgRepo            repository.OrganizationRepository
	instanceRepo       repository.InstanceRepository
	deployRepo         repository.DeployRepository
	deployLogRepo      repository.DeployLogRepository
	logLineRepo        repository.LogLineRepository
	instanceID         int // The database ID of the current API instance
	upgrader           websocket.Upgrader
	// Track active connections by satellite public ID
	connections map[uuid.UUID]*websocket.Conn
	mu          sync.RWMutex
}

// NewSatelliteHandler creates a new satellite handler
func NewSatelliteHandler(
	satelliteRepo repository.SatelliteRepository,
	satelliteJobRepo repository.SatelliteJobRepository,
	satelliteTokenRepo repository.SatelliteTokenRepository,
	orgRepo repository.OrganizationRepository,
	instanceRepo repository.InstanceRepository,
	deployRepo repository.DeployRepository,
	deployLogRepo repository.DeployLogRepository,
	logLineRepo repository.LogLineRepository,
	instanceID int,
) *SatelliteHandler {
	return &SatelliteHandler{
		satelliteRepo:      satelliteRepo,
		satelliteJobRepo:   satelliteJobRepo,
		satelliteTokenRepo: satelliteTokenRepo,
		orgRepo:            orgRepo,
		instanceRepo:       instanceRepo,
		deployRepo:         deployRepo,
		deployLogRepo:      deployLogRepo,
		logLineRepo:        logLineRepo,
		instanceID:         instanceID,
		upgrader: websocket.Upgrader{
			CheckOrigin: func(r *http.Request) bool {
				return true // Allow all origins for now
			},
		},
		connections: make(map[uuid.UUID]*websocket.Conn),
	}
}

// HandleWebSocket handles WebSocket connections for satellite registration
func (h *SatelliteHandler) HandleWebSocket(w http.ResponseWriter, r *http.Request) {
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

	// Validate satellite token (required for WebSocket authentication)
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
	satelliteToken, err := h.satelliteTokenRepo.GetValidToken(ctx, tokenUUID, org.ID)
	if err != nil {
		logger.Info("Invalid agent token", "error", err, "token", tokenStr, "org_id", org.PublicID)
		http.Error(w, "invalid or expired token", http.StatusUnauthorized)
		return
	}

	// Delete the token immediately (single-use token)
	if err := h.satelliteTokenRepo.Delete(ctx, satelliteToken.ID); err != nil {
		logger.Info("Failed to delete used token", "error", err, "token_id", satelliteToken.ID)
		http.Error(w, "failed to validate token", http.StatusInternalServerError)
		return
	}

	// Clean up any other expired tokens in the background
	go func() {
		if deleted, err := h.satelliteTokenRepo.DeleteExpired(context.Background()); err != nil {
			logger.Info("Failed to clean up expired tokens", "error", err)
		} else if deleted > 0 {
			logger.Debug("Cleaned up expired agent tokens", "count", deleted)
		}
	}()

	logger.Info("Agent token validated successfully", "org_id", org.PublicID)

	// Check if reconnecting with agent_id
	satelliteIDStr := r.URL.Query().Get("agent_id")
	var satellite *ent.Satellite
	isReconnect := false

	if satelliteIDStr != "" {
		// Reconnecting with existing agent_id
		satellitePublicID, err := uuid.Parse(satelliteIDStr)
		if err != nil {
			http.Error(w, "invalid agent_id", http.StatusBadRequest)
			return
		}

		satellite, err = h.satelliteRepo.GetByPublicID(ctx, satellitePublicID, org.ID)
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

		logger.Debug("Parsed capabilities for reconnecting agent", "agent_id", satellite.PublicID, "capabilities", capabilities, "count", len(capabilities))

		// Update last_seen, targets, and capabilities
		satellite, err = h.satelliteRepo.UpdateLastSeenTargetsAndCapabilities(ctx, satellite.PublicID, org.ID, targets, capabilities)
		if err != nil {
			logger.Info("Failed to update last_seen, targets, and capabilities", "error", err)
			// Continue with connection
		} else {
			logger.Debug("Updated agent capabilities", "agent_id", satellite.PublicID, "stored_capabilities", satellite.Capabilities, "stored_count", len(satellite.Capabilities))
		}
		isReconnect = true
	} else {
		// First time connection - need satellite name
		satelliteName := r.URL.Query().Get("name")
		if satelliteName == "" {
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

		logger.Debug("Parsed capabilities for new agent", "name", satelliteName, "capabilities", capabilities, "count", len(capabilities))

		// Check if satellite exists by name
		existingSatellite, err := h.satelliteRepo.GetByNameAndOrganizationID(ctx, satelliteName, org.ID)

		// Check if there's an active connection for this satellite name
		var hasActiveConnection bool
		var existingConn *websocket.Conn
		if err == nil {
			h.mu.Lock()
			existingConn, hasActiveConnection = h.connections[existingSatellite.PublicID]
			h.mu.Unlock()
		}

		if hasActiveConnection {
			// Disconnect the existing satellite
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
			delete(h.connections, existingSatellite.PublicID)
			h.mu.Unlock()
			logger.Info("Disconnected existing agent due to duplicate connection", "name", existingSatellite.Name, "agent_id", existingSatellite.PublicID)

			// Connection takeover: create a new satellite with same name
			satellite, err = h.satelliteRepo.Create(ctx, satelliteName, org.ID, targets, capabilities)
			if err != nil {
				http.Error(w, "failed to create agent", http.StatusInternalServerError)
				logger.Info("Failed to create agent", "error", err)
				return
			}
			logger.Info("Connection takeover: created new agent", "name", satelliteName, "agent_id", satellite.PublicID, "old_agent_id", existingSatellite.PublicID, "stored_capabilities", satellite.Capabilities, "stored_count", len(satellite.Capabilities))
		} else if err != nil {
			// Satellite doesn't exist, create it
			satellite, err = h.satelliteRepo.Create(ctx, satelliteName, org.ID, targets, capabilities)
			if err != nil {
				http.Error(w, "failed to create agent", http.StatusInternalServerError)
				logger.Info("Failed to create agent", "error", err)
				return
			}
			logger.Debug("Created new agent", "name", satelliteName, "agent_id", satellite.PublicID, "stored_capabilities", satellite.Capabilities, "stored_count", len(satellite.Capabilities))
		} else {
			// Satellite exists but not connected, reuse it
			satellite = existingSatellite
			satellite, err = h.satelliteRepo.UpdateLastSeenTargetsAndCapabilities(ctx, satellite.PublicID, org.ID, targets, capabilities)
			if err != nil {
				logger.Info("Failed to update last_seen, targets, and capabilities", "error", err)
				// Continue with connection
			} else {
				logger.Debug("Updated existing agent", "agent_id", satellite.PublicID, "stored_capabilities", satellite.Capabilities, "stored_count", len(satellite.Capabilities))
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
	h.connections[satellite.PublicID] = conn
	h.mu.Unlock()

	// Set satellite as active and associate with this instance
	_, err = h.satelliteRepo.UpdateActiveStatusAndInstance(ctx, satellite.PublicID, true, &h.instanceID, org.ID)
	if err != nil {
		logger.Info("Failed to set agent active and instance", "error", err)
		return
	}

	if isReconnect {
		logger.Info("Agent reconnected", "name", satellite.Name, "agent_id", satellite.PublicID, "organization_id", orgPublicID)
	} else {
		logger.Info("Agent connected", "name", satellite.Name, "agent_id", satellite.PublicID, "organization_id", orgPublicID)
	}

	// Clean up on disconnect
	defer func() {
		h.mu.Lock()
		delete(h.connections, satellite.PublicID)
		h.mu.Unlock()

		// Set satellite as inactive and clear instance association
		_, err := h.satelliteRepo.UpdateActiveStatusAndInstance(context.Background(), satellite.PublicID, false, nil, org.ID)
		if err != nil {
			logger.Info("Failed to set agent inactive and clear instance", "error", err)
		}
		logger.Info("Agent disconnected from instance", "name", satellite.Name, "instance_id", h.instanceID)
	}()

	// Send satellite ID to client (JSON message)
	welcomeMsg := map[string]string{
		"type":     "agent_id",
		"agent_id": satellite.PublicID.String(),
		"name":     satellite.Name,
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
	// Satellites send heartbeats every 10 seconds, so 30 seconds allows for some leeway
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
					"agent_name", satellite.Name,
					"agent_id", satellite.PublicID,
					"timeout", heartbeatTimeout)
			}
			break
		}

		logger.Info("Received message from agent", "name", satellite.Name, "message_length", len(message))

		// Handle the message based on its type
		if err := h.handleSatelliteMessage(ctx, satellite, message); err != nil {
			logger.Info("Failed to handle agent message", "error", err, "agent_name", satellite.Name)
			// Send error response back to satellite
			errorMsg := map[string]string{
				"type":  "error",
				"error": err.Error(),
			}
			errorJSON, _ := json.Marshal(errorMsg)
			conn.WriteMessage(websocket.TextMessage, errorJSON)
		}
	}
}

// handleSatelliteMessage processes messages received from satellites
func (h *SatelliteHandler) handleSatelliteMessage(ctx context.Context, satellite *ent.Satellite, message []byte) error {
	// Parse message using satellitemsg package
	msg, err := satellitemsg.UnmarshalMessage(message)
	if err != nil {
		return fmt.Errorf("failed to unmarshal agent message: %w", err)
	}

	switch msg.GetType() {
	case satellitemsg.TypeJobAck:
		return h.handleJobAck(ctx, satellite, msg.(*satellitemsg.JobAckMessage))
	case satellitemsg.TypeJobLog:
		return h.handleJobLog(ctx, satellite, msg.(*satellitemsg.JobLogMessage))
	case satellitemsg.TypeJobResult:
		return h.handleJobResult(ctx, satellite, msg.(*satellitemsg.JobResultMessage))
	case satellitemsg.TypeHeartbeat:
		return h.handleHeartbeat(ctx, satellite, msg.(*satellitemsg.HeartbeatMessage))
	default:
		logger.Info("Unknown message type from agent", "message_type", msg.GetType(), "agent_name", satellite.Name)
		return nil
	}
}

// handleJobAck processes job acknowledgment messages from satellites
// This is sent when a satellite starts executing a job, updating status from "pending" to "running"
func (h *SatelliteHandler) handleJobAck(ctx context.Context, satellite *ent.Satellite, jobAck *satellitemsg.JobAckMessage) error {
	logger.Info("Processing job ack from agent",
		"agent_name", satellite.Name,
		"job_id", jobAck.JobID,
	)

	// Parse job ID
	jobID, err := uuid.Parse(jobAck.JobID)
	if err != nil {
		return fmt.Errorf("invalid job ID: %w", err)
	}

	// Get organization ID from satellite
	var orgID int
	if satellite.Edges.Organization == nil {
		satelliteWithOrg, err := h.satelliteRepo.GetByPublicID(ctx, satellite.PublicID, satellite.OrganizationID)
		if err != nil {
			return err
		}
		if satelliteWithOrg.Edges.Organization != nil {
			orgID = satelliteWithOrg.Edges.Organization.ID
		} else {
			orgID = satellite.OrganizationID
		}
	} else {
		orgID = satellite.Edges.Organization.ID
	}

	// Update satellite job status to running and set started_at timestamp
	satelliteJob, err := h.satelliteJobRepo.UpdateStarted(ctx, jobID, orgID)
	if err != nil {
		return fmt.Errorf("failed to update job status to running: %w", err)
	}

	logger.Info("Updated agent job status to running",
		"job_id", satelliteJob.PublicID,
		"agent_name", satellite.Name,
	)

	return nil
}

// resolveOrgID returns the internal organization ID for a satellite, loading it from
// the database if the edge isn't populated on the passed-in satellite.
func (h *SatelliteHandler) resolveOrgID(ctx context.Context, satellite *ent.Satellite) (int, error) {
	if satellite.Edges.Organization != nil {
		return satellite.Edges.Organization.ID, nil
	}
	satelliteWithOrg, err := h.satelliteRepo.GetByPublicID(ctx, satellite.PublicID, satellite.OrganizationID)
	if err != nil {
		return 0, err
	}
	if satelliteWithOrg.Edges.Organization != nil {
		return satelliteWithOrg.Edges.Organization.ID, nil
	}
	return satellite.OrganizationID, nil
}

// handleJobLog processes a batch of streamed log lines from a running satellite job
// and writes them to the deploy log. The deploy logger publishes the resulting
// chunk to NATS, which the deploy-log WebSocket forwards to the frontend, giving
// near real-time output instead of waiting for the final JobResultMessage.
func (h *SatelliteHandler) handleJobLog(ctx context.Context, satellite *ent.Satellite, jobLog *satellitemsg.JobLogMessage) error {
	if len(jobLog.Lines) == 0 {
		return nil
	}

	jobID, err := uuid.Parse(jobLog.JobID)
	if err != nil {
		return fmt.Errorf("invalid job ID: %w", err)
	}

	orgID, err := h.resolveOrgID(ctx, satellite)
	if err != nil {
		return err
	}

	satelliteJob, err := h.satelliteJobRepo.GetByPublicID(ctx, jobID, orgID)
	if err != nil {
		return fmt.Errorf("failed to load agent job for log streaming: %w", err)
	}

	if satelliteJob.DeployID == 0 {
		return nil // No deploy to attach logs to
	}

	deploy, err := h.deployRepo.GetByIDWithSteps(ctx, satelliteJob.DeployID)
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
	if satelliteJob.DeployStepID != 0 {
		deployLogger.SetStep(satelliteJob.DeployStepID)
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

// handleJobResult processes job result messages from satellites
func (h *SatelliteHandler) handleJobResult(ctx context.Context, satellite *ent.Satellite, jobResult *satellitemsg.JobResultMessage) error {
	logger.Info("Processing job result from agent",
		"agent_name", satellite.Name,
		"job_id", jobResult.JobID,
		"status", jobResult.Status,
	)

	// Parse job ID
	jobID, err := uuid.Parse(jobResult.JobID)
	if err != nil {
		return fmt.Errorf("invalid job ID: %w", err)
	}

	// Get organization ID from satellite
	var orgID int
	if satellite.Edges.Organization == nil {
		// Need to load it
		satelliteWithOrg, err := h.satelliteRepo.GetByPublicID(ctx, satellite.PublicID, satellite.OrganizationID)
		if err != nil {
			return err
		}
		if satelliteWithOrg.Edges.Organization != nil {
			orgID = satelliteWithOrg.Edges.Organization.ID
		} else {
			orgID = satellite.OrganizationID
		}
	} else {
		orgID = satellite.Edges.Organization.ID
	}

	// Update satellite job with result
	satelliteJob, err := h.satelliteJobRepo.UpdateResult(ctx, jobID, jobResult.Status, jobResult.Output, jobResult.Error, orgID)
	if err != nil {
		return err
	}

	logger.Info("Updated agent job - worker will poll and continue workflow",
		"job_id", satelliteJob.PublicID,
		"status", satelliteJob.Status,
		"deploy_step_id", satelliteJob.DeployStepID,
	)

	// Write job output to deploy logs
	if satelliteJob.DeployID != 0 {
		// Load deploy to get public ID
		deploy, err := h.deployRepo.GetByIDWithSteps(ctx, satelliteJob.DeployID)
		if err != nil {
			logger.Info("Failed to load deploy for logging", "error", err, "deploy_id", satelliteJob.DeployID)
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
			if satelliteJob.DeployStepID != 0 {
				deployLogger.SetStep(satelliteJob.DeployStepID)
			}

			// Write output from satellite. When the satellite streamed its output live via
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
				satelliteJob.PublicID,
				satelliteJob.Status,
			))
		}
	}

	// NOTE: We no longer trigger workflow continuation from the WebSocket handler.
	// The execute step worker uses a polling pattern (wake-and-check) to detect
	// when the satellite job completes and continues the workflow. This provides
	// resilience - if this WebSocket message is lost or the handler fails,
	// the deploy will still complete when the worker polls and detects the
	// satellite job status change.

	return nil
}

// handleHeartbeat processes heartbeat messages from satellites
func (h *SatelliteHandler) handleHeartbeat(ctx context.Context, satellite *ent.Satellite, heartbeat *satellitemsg.HeartbeatMessage) error {
	logger.Debug("Processing heartbeat from agent",
		"agent_name", satellite.Name,
		"job_id", heartbeat.JobID,
	)

	// Get organization ID from satellite
	var orgID int
	if satellite.Edges.Organization == nil {
		// Need to load it
		satelliteWithOrg, err := h.satelliteRepo.GetByPublicID(ctx, satellite.PublicID, satellite.OrganizationID)
		if err != nil {
			return err
		}
		if satelliteWithOrg.Edges.Organization != nil {
			orgID = satelliteWithOrg.Edges.Organization.ID
		} else {
			orgID = satellite.OrganizationID
		}
	} else {
		orgID = satellite.Edges.Organization.ID
	}

	// Update satellite's last_seen timestamp to track satellite liveness
	_, err := h.satelliteRepo.UpdateLastSeenAndTargets(ctx, satellite.PublicID, orgID, nil)
	if err != nil {
		return fmt.Errorf("failed to update agent last_seen: %w", err)
	}

	logger.Debug("Updated agent last_seen from heartbeat",
		"agent_name", satellite.Name,
	)

	return nil
}

// GetActiveSatellites returns all active satellites for an organization
func (h *SatelliteHandler) GetActiveSatellites(orgID int) []*ent.Satellite {
	satellites, err := h.satelliteRepo.GetAllByOrganizationID(context.Background(), orgID)
	if err != nil {
		return nil
	}

	var activeSatellites []*ent.Satellite
	for _, satellite := range satellites {
		if satellite.IsActive {
			activeSatellites = append(activeSatellites, satellite)
		}
	}
	return activeSatellites
}

// RegisterRoutes registers the satellite routes. Not part of Huma, so path is defined manually
func (h *SatelliteHandler) RegisterRoutes(router chi.Router) {
	router.HandleFunc("/api/v1/organizations/{organization_id}/agents/ws", h.HandleWebSocket)
}

// RegisterAPIRoutes registers the Huma REST API routes for satellites
func (h *SatelliteHandler) RegisterAPIRoutes(api huma.API) {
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
	}, h.GetSatelliteJobs)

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
	}, h.CreateSatelliteToken)
}

// HandleBroadcastMessage processes messages from NATS broadcast and forwards them to connected satellites
// This is called by the API server's broadcast listener
func (h *SatelliteHandler) HandleBroadcastMessage(ctx context.Context, body []byte) error {
	// Parse the broadcast envelope to determine which satellite(s) to forward to
	var envelope queue.SatelliteBroadcastEnvelope

	if err := json.Unmarshal(body, &envelope); err != nil {
		return err
	}
	logger.Info("Received broadcast message for agent", "agent_id", envelope.SatelliteID)

	h.mu.RLock()
	defer h.mu.RUnlock()

	if envelope.SatelliteID != "" {
		// Send to specific satellite
		satellitePublicID, err := uuid.Parse(envelope.SatelliteID)
		if err != nil {
			return err
		}

		conn, ok := h.connections[satellitePublicID]
		if !ok {
			logger.Info("Agent not connected to this API instance", "agent_id", envelope.SatelliteID)
			return nil // Not an error - satellite might be connected to another API instance
		}

		if err := conn.WriteMessage(websocket.TextMessage, []byte(envelope.Message)); err != nil {
			logger.Info("Failed to forward message to agent", "agent_id", envelope.SatelliteID, "error", err)
			return err
		}

		logger.Info("Forwarded message to agent", "agent_id", envelope.SatelliteID)
	} else {
		// Broadcast to all connected satellites
		messageBytes := []byte(envelope.Message)
		for satelliteID, conn := range h.connections {
			if err := conn.WriteMessage(websocket.TextMessage, messageBytes); err != nil {
				logger.Info("Failed to forward message to agent", "agent_id", satelliteID, "error", err)
				continue
			}
		}
		logger.Info("Broadcasted message to agents", "count", len(h.connections))
	}

	return nil
}

// SendMessageToSatellite sends a message to a specific satellite (if connected to this API instance)
// Returns true if the satellite was connected to this instance and message was sent
func (h *SatelliteHandler) SendMessageToSatellite(satellitePublicID uuid.UUID, message []byte) bool {
	h.mu.RLock()
	conn, ok := h.connections[satellitePublicID]
	h.mu.RUnlock()

	if !ok {
		return false
	}

	if err := conn.WriteMessage(websocket.TextMessage, message); err != nil {
		logger.Info("Failed to send message to agent", "agent_id", satellitePublicID, "error", err)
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

	// Valid capabilities map (based on satellitemsg.JobType)
	validCapabilities := map[string]bool{
		string(satellitemsg.JobTypeDocker):        true,
		string(satellitemsg.JobTypeKubernetesPod): true,
		string(satellitemsg.JobTypeArgoWorkflow):  true,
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

// GetAllSatellitesInput defines the input for GetAll
type GetAllSatellitesInput struct {
	OrgID           uuid.UUID `path:"organization_id" doc:"Organization ID"`
	IncludeInactive bool      `query:"include_inactive" doc:"Include inactive agents (default: false, only active agents)"`
}

// GetAllSatellitesOutput defines the output for GetAll
type GetAllSatellitesOutput struct {
	Body []dto.AgentListResponseModel
}

// GetAll handles GET /organizations/{organization_id}/agents
func (h *SatelliteHandler) GetAll(ctx context.Context, input *GetAllSatellitesInput) (*GetAllSatellitesOutput, error) {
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

	// Get satellites with their jobs (filtered by active status at database level)
	// activeOnly = true when include_inactive is false (default behavior)
	activeOnly := !input.IncludeInactive
	satellites, err := h.satelliteRepo.GetAllByOrganizationIDWithJobs(ctx, org.ID, activeOnly)
	if err != nil {
		return nil, huma.Error500InternalServerError("failed to retrieve agents", err)
	}

	// Convert to response models
	responseModels := make([]dto.AgentListResponseModel, 0, len(satellites))
	for _, satellite := range satellites {
		model := dto.AgentListResponseModel{
			ID:           satellite.PublicID,
			Name:         satellite.Name,
			IsActive:     satellite.IsActive,
			Capabilities: satellite.Capabilities,
			Targets:      satellite.Targets,
			FirstSeen:    satellite.FirstSeen,
			LastSeen:     satellite.LastSeen,
		}

		// Find currently running job (if any)
		if satellite.Edges.Jobs != nil {
			for _, job := range satellite.Edges.Jobs {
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

	return &GetAllSatellitesOutput{Body: responseModels}, nil
}

// GetSatelliteJobsInput defines the input for GetSatelliteJobs
type GetSatelliteJobsInput struct {
	OrgID       uuid.UUID `path:"organization_id" doc:"Organization ID"`
	SatelliteID uuid.UUID `path:"agent_id" doc:"Agent ID"`
}

// GetSatelliteJobsOutput defines the output for GetSatelliteJobs
type GetSatelliteJobsOutput struct {
	Body []dto.AgentJobListResponseModel
}

// GetSatelliteJobs handles GET /organizations/{organization_id}/agents/{agent_id}/jobs
func (h *SatelliteHandler) GetSatelliteJobs(ctx context.Context, input *GetSatelliteJobsInput) (*GetSatelliteJobsOutput, error) {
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

	// Verify satellite exists and belongs to organization
	_, err = h.satelliteRepo.GetByPublicID(ctx, input.SatelliteID, org.ID)
	if err != nil {
		return nil, huma.Error404NotFound("agent not found")
	}

	// Get all jobs for this satellite
	jobs, err := h.satelliteJobRepo.GetAllBySatellitePublicIDWithEdges(ctx, input.SatelliteID, org.ID)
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

	return &GetSatelliteJobsOutput{Body: responseModels}, nil
}

// CreateSatelliteTokenInput defines the input for CreateSatelliteToken
type CreateSatelliteTokenInput struct {
	OrgID uuid.UUID `path:"organization_id" doc:"Organization ID"`
}

// CreateSatelliteTokenOutput defines the output for CreateSatelliteToken
type CreateSatelliteTokenOutput struct {
	Status int
	Body   dto.AgentTokenResponseModel
}

// CreateSatelliteToken handles POST /organizations/{organization_id}/agents/connect-token
// This endpoint issues a short-lived token that a satellite can use to connect via WebSocket
func (h *SatelliteHandler) CreateSatelliteToken(ctx context.Context, input *CreateSatelliteTokenInput) (*CreateSatelliteTokenOutput, error) {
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

	// Create a new short-lived satellite token
	token, err := h.satelliteTokenRepo.Create(ctx, org.ID)
	if err != nil {
		logger.Info("Failed to create agent token", "error", err)
		return nil, huma.Error500InternalServerError("failed to create agent token", err)
	}

	logger.Info("Created agent connection token", "org_id", org.PublicID, "expires_at", token.ExpiresAt)

	return &CreateSatelliteTokenOutput{
		Status: http.StatusCreated,
		Body: dto.AgentTokenResponseModel{
			Token:     token.Token,
			ExpiresAt: token.ExpiresAt,
		},
	}, nil
}
