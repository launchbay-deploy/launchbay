package handler

import (
	"context"
	"encoding/json"
	"fmt"
	"launchbay/ent"
	"launchbay/internal/auth"
	"launchbay/internal/logger"
	"launchbay/internal/queue"
	"launchbay/internal/repository"
	"launchbay/internal/service"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/gorilla/websocket"
)

// DeployLogWebSocketHandler handles WebSocket connections for streaming deploy logs
type DeployLogWebSocketHandler struct {
	deployRepo    repository.DeployRepository
	deployLogRepo repository.DeployLogRepository
	authService   service.AuthService
	upgrader      websocket.Upgrader
	mu            sync.RWMutex
	subscribers   map[string]map[*websocket.Conn]struct{} // deployID -> set of connections
}

// NewDeployLogWebSocketHandler creates a new deploy log WebSocket handler
func NewDeployLogWebSocketHandler(
	deployRepo repository.DeployRepository,
	deployLogRepo repository.DeployLogRepository,
	authService service.AuthService,
) *DeployLogWebSocketHandler {
	return &DeployLogWebSocketHandler{
		deployRepo:    deployRepo,
		deployLogRepo: deployLogRepo,
		authService:   authService,
		upgrader: websocket.Upgrader{
			ReadBufferSize:  1024,
			WriteBufferSize: 1024,
			CheckOrigin: func(r *http.Request) bool {
				// TODO: Add proper origin checking for CORS
				return true
			},
		},
		subscribers: make(map[string]map[*websocket.Conn]struct{}),
	}
}

// AuthMessage represents the initial authentication message from client
type AuthMessage struct {
	Type          string `json:"type"`          // Must be "auth"
	Authorization string `json:"authorization"` // "Bearer <token>" or "ApiKey <key>"
}

// AuthResponse represents the server's response to auth attempt
type AuthResponse struct {
	Type    string `json:"type"` // "auth_response"
	Success bool   `json:"success"`
	Error   string `json:"error,omitempty"`
}

// LogMessage represents a log message sent over WebSocket
type LogMessage struct {
	Type          string `json:"type"`           // "chunk" or "status"
	ChunkSequence int    `json:"chunk_sequence"` // For type=chunk
	LogData       string `json:"log_data"`       // For type=chunk
	Status        string `json:"status"`         // For type=status (deploy status)
	Finished      bool   `json:"finished"`       // For type=status (true if deploy ended)
}

// authenticateConnection validates the WebSocket connection using initial auth message
func (h *DeployLogWebSocketHandler) authenticateConnection(
	ctx context.Context,
	conn *websocket.Conn,
) (*auth.AuthContext, error) {
	// Set read deadline for auth message (5 seconds)
	conn.SetReadDeadline(time.Now().Add(5 * time.Second))

	// Read auth message
	var authMsg AuthMessage
	if err := conn.ReadJSON(&authMsg); err != nil {
		return nil, fmt.Errorf("failed to read auth message: %w", err)
	}

	// Verify message type
	if authMsg.Type != "auth" {
		return nil, fmt.Errorf("expected 'auth' message, got '%s'", authMsg.Type)
	}

	// Extract authorization header value
	authHeader := authMsg.Authorization
	if authHeader == "" {
		return nil, fmt.Errorf("authorization field is required")
	}

	// Parse authorization header (same logic as HTTP middleware)
	var authCtx *auth.AuthContext
	var err error

	if strings.HasPrefix(authHeader, "Bearer ") {
		// JWT token authentication
		token := strings.TrimPrefix(authHeader, "Bearer ")
		authCtx, err = h.authService.ValidateToken(ctx, token)
		if err != nil {
			return nil, fmt.Errorf("invalid token: %w", err)
		}
	} else if strings.HasPrefix(authHeader, "ApiKey ") {
		// API key authentication
		apiKey := strings.TrimPrefix(authHeader, "ApiKey ")
		authCtx, err = h.authService.ValidateAPIKey(ctx, apiKey)
		if err != nil {
			return nil, fmt.Errorf("invalid API key: %w", err)
		}
	} else {
		// Check X-API-Key format (alternative format)
		authCtx, err = h.authService.ValidateAPIKey(ctx, authHeader)
		if err != nil {
			return nil, fmt.Errorf("invalid authorization format")
		}
	}

	// Reset read deadline after successful auth
	conn.SetReadDeadline(time.Time{})

	return authCtx, nil
}

// HandleWebSocket handles WebSocket connections for deploy log streaming
// Expected URL format: ws://<api-url>/deploy-logs?deploy-guid=<deploy-guid>
func (h *DeployLogWebSocketHandler) HandleWebSocket(w http.ResponseWriter, r *http.Request) {
	// Extract deploy-guid from query parameter
	deployGUID := r.URL.Query().Get("deploy-guid")
	if deployGUID == "" {
		http.Error(w, "deploy-guid query parameter is required", http.StatusBadRequest)
		return
	}

	// Parse deploy UUID
	deployID, err := uuid.Parse(deployGUID)
	if err != nil {
		http.Error(w, "invalid deploy_id format", http.StatusBadRequest)
		return
	}

	// Verify deploy exists and get its internal ID
	deploy, err := h.deployRepo.GetByPublicIDOnly(r.Context(), deployID)
	if err != nil {
		if ent.IsNotFound(err) {
			http.Error(w, "deploy not found", http.StatusNotFound)
			return
		}
		logger.Error("Failed to get deploy", "error", err, "deploy_id", deployGUID)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	// Upgrade HTTP connection to WebSocket
	conn, err := h.upgrader.Upgrade(w, r, nil)
	if err != nil {
		logger.Error("Failed to upgrade WebSocket connection", "error", err)
		return
	}
	defer conn.Close()

	// Authenticate the connection
	authCtx, err := h.authenticateConnection(r.Context(), conn)
	if err != nil {
		// Send auth failure response
		authResp := AuthResponse{
			Type:    "auth_response",
			Success: false,
			Error:   err.Error(),
		}
		conn.WriteJSON(authResp)
		logger.Warn("WebSocket authentication failed", "error", err, "deploy_id", deployGUID)
		return
	}

	// Send auth success response
	authResp := AuthResponse{
		Type:    "auth_response",
		Success: true,
	}
	if err := conn.WriteJSON(authResp); err != nil {
		logger.Error("Failed to send auth response", "error", err)
		return
	}

	// Verify user has access to this deploy's organization
	deployOrgID := deploy.Edges.Application.Edges.Applicationgroup.Edges.Organization.PublicID
	if authCtx.OrganizationID != deployOrgID {
		errorMsg := map[string]interface{}{
			"type":  "error",
			"error": "unauthorized: deploy belongs to different organization",
		}
		conn.WriteJSON(errorMsg)
		logger.Warn("Unauthorized deploy access attempt",
			"auth_org_id", authCtx.OrganizationID,
			"deploy_org_id", deployOrgID,
			"deploy_id", deployGUID)
		return
	}

	logger.Info("WebSocket connection authenticated",
		"deploy_id", deployGUID,
		"auth_type", authCtx.AuthType,
		"org_id", authCtx.OrganizationID)

	// Subscribe this connection to deploy updates
	h.subscribe(deployGUID, conn)
	defer h.unsubscribe(deployGUID, conn)

	// Send all existing logs
	if err := h.sendExistingLogs(r.Context(), conn, deploy.ID); err != nil {
		logger.Error("Failed to send existing logs", "error", err, "deploy_id", deployGUID)
		return
	}

	// Send current deploy status
	statusMsg := LogMessage{
		Type:     "status",
		Status:   string(deploy.Status),
		Finished: deploy.Status == "success" || deploy.Status == "failure",
	}
	if err := conn.WriteJSON(statusMsg); err != nil {
		logger.Error("Failed to send deploy status", "error", err)
		return
	}

	// If deploy is already finished, close connection
	if statusMsg.Finished {
		logger.Info("Deploy already finished, closing WebSocket", "deploy_id", deployGUID, "status", deploy.Status)
		return
	}

	// Subscribe to NATS for real-time updates
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()

	// Subscribe to deploy log updates
	logUpdateChan := make(chan []byte, 100)
	unsubscribe, err := queue.Subscribe(ctx, fmt.Sprintf("deploy.%s.log", deployGUID), func(data []byte) {
		select {
		case logUpdateChan <- data:
		default:
			logger.Warn("Log update channel full, dropping message", "deploy_id", deployGUID)
		}
	})
	if err != nil {
		logger.Error("Failed to subscribe to deploy logs", "error", err, "deploy_id", deployGUID)
		return
	}
	defer unsubscribe()

	// Subscribe to deploy status updates
	statusUpdateChan := make(chan []byte, 10)
	unsubscribeStatus, err := queue.Subscribe(ctx, fmt.Sprintf("deploy.%s.status", deployGUID), func(data []byte) {
		select {
		case statusUpdateChan <- data:
		default:
			logger.Warn("Status update channel full, dropping message", "deploy_id", deployGUID)
		}
	})
	if err != nil {
		logger.Error("Failed to subscribe to deploy status", "error", err, "deploy_id", deployGUID)
		return
	}
	defer unsubscribeStatus()

	// Set up ping/pong to detect dead connections
	conn.SetReadDeadline(time.Now().Add(60 * time.Second))
	conn.SetPongHandler(func(string) error {
		conn.SetReadDeadline(time.Now().Add(60 * time.Second))
		return nil
	})

	// Start ping ticker
	pingTicker := time.NewTicker(30 * time.Second)
	defer pingTicker.Stop()

	// Read loop (to handle pong and client disconnects)
	go func() {
		for {
			if _, _, err := conn.ReadMessage(); err != nil {
				cancel()
				return
			}
		}
	}()

	// Main event loop
	for {
		select {
		case <-ctx.Done():
			logger.Info("WebSocket context cancelled", "deploy_id", deployGUID)
			return

		case <-pingTicker.C:
			if err := conn.WriteMessage(websocket.PingMessage, nil); err != nil {
				logger.Info("Failed to send ping, connection likely closed", "deploy_id", deployGUID)
				return
			}

		case logData := <-logUpdateChan:
			// Parse log message
			var msg LogMessage
			if err := json.Unmarshal(logData, &msg); err != nil {
				logger.Error("Failed to parse log message", "error", err)
				continue
			}

			// Send to client
			if err := conn.WriteJSON(msg); err != nil {
				logger.Error("Failed to send log update", "error", err)
				return
			}

		case statusData := <-statusUpdateChan:
			// Parse status message
			var msg LogMessage
			if err := json.Unmarshal(statusData, &msg); err != nil {
				logger.Error("Failed to parse status message", "error", err)
				continue
			}

			// Send to client
			if err := conn.WriteJSON(msg); err != nil {
				logger.Error("Failed to send status update", "error", err)
				return
			}

			// If deploy finished, close connection
			if msg.Finished {
				logger.Info("Deploy finished, closing WebSocket", "deploy_id", deployGUID, "status", msg.Status)
				// Give client time to receive the message
				time.Sleep(100 * time.Millisecond)
				return
			}
		}
	}
}

// sendExistingLogs sends all existing log chunks to the client
func (h *DeployLogWebSocketHandler) sendExistingLogs(ctx context.Context, conn *websocket.Conn, deployInternalID int) error {
	// Get all log chunks ordered by sequence
	logs, err := h.deployLogRepo.GetByDeployID(ctx, deployInternalID)
	if err != nil {
		return fmt.Errorf("failed to get deploy logs: %w", err)
	}

	// Send each chunk
	for _, log := range logs {
		msg := LogMessage{
			Type:          "chunk",
			ChunkSequence: log.ChunkSequence,
			LogData:       log.LogData,
		}
		if err := conn.WriteJSON(msg); err != nil {
			return fmt.Errorf("failed to send log chunk: %w", err)
		}
	}

	return nil
}

// subscribe adds a connection to the subscriber list for a deploy
func (h *DeployLogWebSocketHandler) subscribe(deployID string, conn *websocket.Conn) {
	h.mu.Lock()
	defer h.mu.Unlock()

	if h.subscribers[deployID] == nil {
		h.subscribers[deployID] = make(map[*websocket.Conn]struct{})
	}
	h.subscribers[deployID][conn] = struct{}{}
}

// unsubscribe removes a connection from the subscriber list
func (h *DeployLogWebSocketHandler) unsubscribe(deployID string, conn *websocket.Conn) {
	h.mu.Lock()
	defer h.mu.Unlock()

	if subs, ok := h.subscribers[deployID]; ok {
		delete(subs, conn)
		if len(subs) == 0 {
			delete(h.subscribers, deployID)
		}
	}
}

// RegisterRoutes registers the WebSocket route
func (h *DeployLogWebSocketHandler) RegisterRoutes(router chi.Router) {
	router.HandleFunc("/deploy-logs", h.HandleWebSocket)
}
