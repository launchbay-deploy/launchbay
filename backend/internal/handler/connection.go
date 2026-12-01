package handler

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"launchbay/internal/config"
	"launchbay/internal/dto"
	"launchbay/internal/logger"
	"launchbay/internal/middleware"
	"launchbay/internal/service"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"
)

// ConnectionHandler handles HTTP requests for connections
type ConnectionHandler struct {
	service service.ConnectionService
	config  *config.Config
}

// NewConnectionHandler creates a new connection handler
func NewConnectionHandler(service service.ConnectionService, cfg *config.Config) *ConnectionHandler {
	return &ConnectionHandler{
		service: service,
		config:  cfg,
	}
}

// GetAllConnectionsInput defines the input for GetAll
type GetAllConnectionsInput struct {
	OrgID uuid.UUID `path:"org_id" doc:"Organization ID"`
}

// GetAllConnectionsOutput defines the output for GetAll
type GetAllConnectionsOutput struct {
	Body []dto.ConnectionListResponseModel
}

// GetAll handles GET /organizations/{org_id}/connections
func (h *ConnectionHandler) GetAll(ctx context.Context, input *GetAllConnectionsInput) (*GetAllConnectionsOutput, error) {
	_, err := middleware.RequireAuth(ctx)
	if err != nil {
		return nil, middleware.ConvertToHumaError(err)
	}

	connections, err := h.service.GetAllByOrganizationPublicID(ctx, input.OrgID)
	if err != nil {
		return nil, huma.Error404NotFound("organization not found")
	}

	return &GetAllConnectionsOutput{Body: connections}, nil
}

// GetConnectionByIDInput defines the input for GetByPublicID
type GetConnectionByIDInput struct {
	OrgID        uuid.UUID `path:"org_id" doc:"Organization ID"`
	ConnectionID uuid.UUID `path:"connection_id" doc:"Connection ID"`
}

// GetConnectionByIDOutput defines the output for GetByPublicID
type GetConnectionByIDOutput struct {
	Body dto.ConnectionDetailResponseModel
}

// GetByPublicID handles GET /organizations/{org_id}/connections/{connection_id}
func (h *ConnectionHandler) GetByPublicID(ctx context.Context, input *GetConnectionByIDInput) (*GetConnectionByIDOutput, error) {
	_, err := middleware.RequireAuth(ctx)
	if err != nil {
		return nil, middleware.ConvertToHumaError(err)
	}

	connection, err := h.service.GetByPublicID(ctx, input.ConnectionID, input.OrgID)
	if err != nil {
		return nil, huma.Error404NotFound("connection not found")
	}

	return &GetConnectionByIDOutput{Body: *connection}, nil
}

// CreateConnectionInput defines the input for Create
type CreateConnectionInput struct {
	OrgID uuid.UUID `path:"org_id" doc:"Organization ID"`
	Body  dto.CreateConnectionRequestModel
}

// CreateConnectionOutput defines the output for Create
type CreateConnectionOutput struct {
	Status int
	Body   dto.ConnectionDetailResponseModel
}

// Create handles POST /organizations/{org_id}/connections
func (h *ConnectionHandler) Create(ctx context.Context, input *CreateConnectionInput) (*CreateConnectionOutput, error) {
	_, err := middleware.RequireAuth(ctx)
	if err != nil {
		return nil, middleware.ConvertToHumaError(err)
	}

	connection, err := h.service.Create(ctx, input.OrgID, input.Body)
	if err != nil {
		return nil, err
	}

	return &CreateConnectionOutput{Status: 201, Body: *connection}, nil
}

// UpdateConnectionInput defines the input for Update
type UpdateConnectionInput struct {
	OrgID        uuid.UUID `path:"org_id" doc:"Organization ID"`
	ConnectionID uuid.UUID `path:"connection_id" doc:"Connection ID"`
	Body         dto.UpdateConnectionRequestModel
}

// UpdateConnectionOutput defines the output for Update
type UpdateConnectionOutput struct {
	Body dto.ConnectionDetailResponseModel
}

// Update handles PUT /organizations/{org_id}/connections/{connection_id}
func (h *ConnectionHandler) Update(ctx context.Context, input *UpdateConnectionInput) (*UpdateConnectionOutput, error) {
	_, err := middleware.RequireAuth(ctx)
	if err != nil {
		return nil, middleware.ConvertToHumaError(err)
	}

	connection, err := h.service.Update(ctx, input.ConnectionID, input.OrgID, input.Body)
	if err != nil {
		return nil, huma.Error404NotFound("connection not found")
	}

	return &UpdateConnectionOutput{Body: *connection}, nil
}

// DeleteConnectionInput defines the input for Delete
type DeleteConnectionInput struct {
	OrgID        uuid.UUID `path:"org_id" doc:"Organization ID"`
	ConnectionID uuid.UUID `path:"connection_id" doc:"Connection ID"`
}

// DeleteConnectionOutput defines the output for Delete
type DeleteConnectionOutput struct {
	Status int
}

// Delete handles DELETE /organizations/{org_id}/connections/{connection_id}
func (h *ConnectionHandler) Delete(ctx context.Context, input *DeleteConnectionInput) (*DeleteConnectionOutput, error) {
	_, err := middleware.RequireAuth(ctx)
	if err != nil {
		return nil, middleware.ConvertToHumaError(err)
	}

	err = h.service.Delete(ctx, input.ConnectionID, input.OrgID)
	if err != nil {
		return nil, huma.Error404NotFound("connection not found")
	}

	return &DeleteConnectionOutput{Status: http.StatusNoContent}, nil
}

// GetGitHubInstallationURLInput defines the input for getting GitHub installation URL
type GetGitHubInstallationURLInput struct {
	OrgID uuid.UUID `path:"org_id" doc:"Organization ID"`
}

// GetGitHubInstallationURLOutput defines the output for getting GitHub installation URL
type GetGitHubInstallationURLOutput struct {
	Body dto.GitHubInstallationURLResponseModel
}

// GetGitHubInstallationURL handles GET /organizations/{org_id}/connections/github/install
func (h *ConnectionHandler) GetGitHubInstallationURL(ctx context.Context, input *GetGitHubInstallationURLInput) (*GetGitHubInstallationURLOutput, error) {
	_, err := middleware.RequireAuth(ctx)
	if err != nil {
		return nil, middleware.ConvertToHumaError(err)
	}

	result, err := h.service.GetGitHubInstallationURL(ctx, input.OrgID)
	if errors.Is(err, service.ErrGitHubAppNotConfigured) {
		return nil, huma.Error501NotImplemented(err.Error())
	}
	if err != nil {
		return nil, huma.Error404NotFound("organization not found")
	}

	return &GetGitHubInstallationURLOutput{Body: *result}, nil
}

// GitHubCallbackInput defines the input for GitHub callback
type GitHubCallbackInput struct {
	InstallationID int64  `query:"installation_id" doc:"GitHub App installation ID" required:"true"`
	SetupAction    string `query:"setup_action" doc:"The action performed (install, update, etc.)" required:"true"`
	State          string `query:"state" doc:"State parameter containing organization ID"`
}

// GitHubCallbackOutput defines the output for GitHub callback
type GitHubCallbackOutput struct {
	Status   int
	Location string `header:"Location"`
}

// GitHubCallback handles GET /connections/github/callback
func (h *ConnectionHandler) GitHubCallback(ctx context.Context, input *GitHubCallbackInput) (*GitHubCallbackOutput, error) {
	var orgID uuid.UUID
	var err error

	// Handle "update" action
	if input.SetupAction == "update" {
		logger.Info("GitHub installation update callback received",
			"installation_id", input.InstallationID,
			"setup_action", input.SetupAction)

		// Look up the organization ID from the installation ID
		orgPublicID, err := h.service.GetOrganizationPublicIDByInstallationID(ctx, input.InstallationID)
		if err != nil {
			logger.Warn("Could not find organization for installation",
				"installation_id", input.InstallationID,
				"error", err)
			// Redirect to frontend base URL if we can't find the organization
			redirectURL := fmt.Sprintf("%s/", h.config.FrontendBaseURL)
			return &GitHubCallbackOutput{Status: http.StatusFound, Location: redirectURL}, nil
		}

		// Redirect to the organization page
		redirectURL := fmt.Sprintf("%s/organizations/%s", h.config.FrontendBaseURL, orgPublicID.String())
		logger.Info("Redirecting to frontend after update", "url", redirectURL, "org_id", orgPublicID)
		return &GitHubCallbackOutput{Status: http.StatusFound, Location: redirectURL}, nil
	}

	// For "install" action, we need the state parameter
	if input.State == "" {
		return nil, huma.Error400BadRequest("state parameter is required for install action")
	}

	// Parse organization ID from state parameter
	orgID, err = uuid.Parse(input.State)
	if err != nil {
		return nil, huma.Error400BadRequest("invalid state parameter: must be a valid organization ID")
	}

	// Note: In a real implementation, we would fetch the list of repositories from the GitHub API
	// For now, we'll pass an empty list and this should be populated by calling GitHub's API
	var repositories []string

	_, err = h.service.HandleGitHubCallback(ctx, orgID, input.State, input.InstallationID, repositories)
	if err != nil {
		logger.Error("Failed to handle GitHub callback", "error", err)
		// Still redirect to frontend, let them know there was an issue
	}

	// Redirect to the frontend organization page
	redirectURL := fmt.Sprintf("%s/organizations/%s", h.config.FrontendBaseURL, orgID.String())
	logger.Info("Redirecting to frontend", "url", redirectURL, "org_id", orgID)

	return &GitHubCallbackOutput{Status: http.StatusFound, Location: redirectURL}, nil
}

// GitHubWebhookInput defines the input for GitHub webhook
type GitHubWebhookInput struct {
	// Signature is GitHub's HMAC-SHA256 of the request body, formatted as
	// "sha256=<hex>".
	Signature string `header:"X-Hub-Signature-256"`

	// TargetType and TargetID identify the app the delivery belongs to.
	// They are recorded for diagnostics and are the routing keys that a future
	// multi-app setup would use to select a secret.
	TargetType string `header:"X-GitHub-Hook-Installation-Target-Type"`
	TargetID   string `header:"X-GitHub-Hook-Installation-Target-ID"`

	// RawBody holds the bytes exactly as GitHub sent them. The signature must be
	// computed over these; re-marshalling Body would not reproduce them.
	RawBody []byte

	Body map[string]interface{} `json:"body"`
}

// GitHubWebhookOutput defines the output for GitHub webhook
type GitHubWebhookOutput struct {
	Status int
}

// GitHubWebhook handles POST /webhooks/github
func (h *ConnectionHandler) GitHubWebhook(ctx context.Context, input *GitHubWebhookInput) (*GitHubWebhookOutput, error) {
	if err := h.verifyGitHubSignature(input); err != nil {
		logger.Warn("Rejected GitHub webhook delivery",
			"error", err,
			"target_type", input.TargetType,
			"target_id", input.TargetID,
		)
		// Deliberately unspecific: an attacker probing this endpoint learns only
		// that the delivery was rejected.
		return nil, huma.Error401Unauthorized("invalid webhook signature")
	}

	if err := h.processGitHubWebhook(ctx, input.Body); err != nil {
		logger.Error("Failed to process GitHub webhook", "error", err)
		// Still return 200 OK to prevent GitHub from retrying
	}

	// Return 200 OK to acknowledge receipt
	return &GitHubWebhookOutput{Status: http.StatusOK}, nil
}

// verifyGitHubSignature checks the X-Hub-Signature-256 header against the
// webhook secret configured on the GitHub App.
//
// The signature proves the delivery came from GitHub; it says nothing about
// which organization the payload concerns. Tenant binding comes from the
// installation ID inside the payload, which this check is what makes
// trustworthy: only GitHub can assert an installation ID, and it only ever
// sends one to the app that installation belongs to.
//
// TODO: this assumes a single GitHub App, which is why one global secret is
// enough. Bring-your-own-App tenants and GitHub Enterprise Server customers are
// not supported for now; supporting them means several apps delivering to this
// same URL, so the secret would have to be selected per delivery, keyed on
// X-GitHub-Hook-Installation-Target-ID (already captured above) rather than
// read from config.
func (h *ConnectionHandler) verifyGitHubSignature(input *GitHubWebhookInput) error {
	if h.config == nil || h.config.GitHubWebhookSecret == "" {
		// Fail closed. Treating an unset secret as "verification disabled" is the
		// usual way this check ends up silently off in production.
		return fmt.Errorf("GITHUB_WEBHOOK_SECRET is not configured; refusing to trust webhook deliveries")
	}

	if input.Signature == "" {
		return fmt.Errorf("missing X-Hub-Signature-256 header")
	}

	expected := signGitHubPayload(h.config.GitHubWebhookSecret, input.RawBody)

	// Constant-time comparison: a byte-wise == would leak the expected digest
	// through response timing.
	if !hmac.Equal([]byte(expected), []byte(input.Signature)) {
		return fmt.Errorf("signature mismatch")
	}

	return nil
}

// signGitHubPayload computes the value GitHub sends in X-Hub-Signature-256.
func signGitHubPayload(secret string, payload []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(payload)
	return "sha256=" + hex.EncodeToString(mac.Sum(nil))
}

// processGitHubWebhook processes different types of GitHub webhook events
// Callers must verify the delivery signature before reaching this point; the
// installation IDs in the payload are trusted as tenant identifiers.
func (h *ConnectionHandler) processGitHubWebhook(ctx context.Context, payload map[string]interface{}) error {
	payloadJSON, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		logger.Error("Failed to marshal GitHub webhook payload", "error", err)
		return nil
	}

	// Extract event type if available
	eventType := "unknown"
	if action, ok := payload["action"].(string); ok {
		eventType = action
	}

	// Log the webhook with formatted JSON
	logger.Info("=== GitHub Webhook Received ===")
	logger.Info("Event Type", "action", eventType)

	logger.Info("===============================")

	action, ok := payload["action"].(string)
	if !ok {
		logger.Info("Unhandled webhook action type", "action", action)
		logger.Info("Payload", "json", "\n"+string(payloadJSON))
		return nil // No action field, nothing to process
	}

	switch action {
	case "created":
		return h.processInstallationCreated(ctx, payload)
	case "deleted":
		return h.processInstallationDeleted(ctx, payload)
	case "added":
		return h.processRepositoriesModified(ctx, payload)
	default:
		// Unknown action type, just log it
		logger.Info("Unhandled webhook action type", "action", action)
		logger.Info("Payload", "json", "\n"+string(payloadJSON))
		return nil
	}
}

// processInstallationCreated handles the installation "created" webhook event
func (h *ConnectionHandler) processInstallationCreated(ctx context.Context, payload map[string]interface{}) error {
	// Extract installation ID from the installation object
	installation, ok := payload["installation"].(map[string]interface{})
	if !ok {
		return fmt.Errorf("missing installation object in payload")
	}

	// Get installation ID - it might be a float64 from JSON unmarshaling
	var installationID int64
	switch id := installation["id"].(type) {
	case float64:
		installationID = int64(id)
	case int64:
		installationID = id
	case int:
		installationID = int64(id)
	default:
		return fmt.Errorf("installation ID has unexpected type: %T", installation["id"])
	}

	account, ok := installation["account"].(map[string]interface{})
	if !ok {
		return fmt.Errorf("missing account object in payload")
	}

	// Extract account name (html_url) if available
	var accountName *string
	if login, ok := account["html_url"].(string); ok && login != "" {
		accountName = &login
	}

	// Extract repositories
	repositoriesRaw, ok := payload["repositories"].([]interface{})
	if !ok {
		logger.Warn("No repositories found in installation created webhook")
		// Still update the name if we have it
		if accountName != nil {
			if err := h.service.UpdateConnectionByInstallationID(ctx, installationID, accountName, nil); err != nil {
				return fmt.Errorf("failed to update connection name: %w", err)
			}
		}
		return nil
	}

	// Extract repository full names
	var repositories []string
	for _, repoRaw := range repositoriesRaw {
		repo, ok := repoRaw.(map[string]interface{})
		if !ok {
			continue
		}

		fullName, ok := repo["full_name"].(string)
		if !ok {
			continue
		}

		repositories = append(repositories, fullName)
	}

	logger.Info("Processing installation created webhook",
		"installation_id", installationID,
		"account_name", accountName,
		"repositories", repositories)

	// Update both name and repositories in a single operation
	if err := h.service.UpdateConnectionByInstallationID(ctx, installationID, accountName, &repositories); err != nil {
		return fmt.Errorf("failed to update connection: %w", err)
	}

	logger.Info("Successfully updated connection for installation",
		"installation_id", installationID,
		"repository_count", len(repositories))

	return nil
}

// processInstallationDeleted handles the installation "deleted" webhook event
func (h *ConnectionHandler) processInstallationDeleted(ctx context.Context, payload map[string]interface{}) error {
	// Extract installation ID from the installation object
	installation, ok := payload["installation"].(map[string]interface{})
	if !ok {
		return fmt.Errorf("missing installation object in payload")
	}

	// Get installation ID - it might be a float64 from JSON unmarshaling
	var installationID int64
	switch id := installation["id"].(type) {
	case float64:
		installationID = int64(id)
	case int64:
		installationID = id
	case int:
		installationID = int64(id)
	default:
		return fmt.Errorf("installation ID has unexpected type: %T", installation["id"])
	}

	logger.Info("Processing installation deleted webhook",
		"installation_id", installationID)

	// Delete the connection associated with this installation
	if err := h.service.DeleteByInstallationID(ctx, installationID); err != nil {
		return fmt.Errorf("failed to delete connection: %w", err)
	}

	logger.Info("Successfully deleted connection for installation",
		"installation_id", installationID)

	return nil
}

// processRepositoriesModified handles the "added" webhook event when repositories are added or removed
func (h *ConnectionHandler) processRepositoriesModified(ctx context.Context, payload map[string]interface{}) error {
	// Extract installation ID from the installation object
	installation, ok := payload["installation"].(map[string]interface{})
	if !ok {
		return fmt.Errorf("missing installation object in payload")
	}

	// Get installation ID - it might be a float64 from JSON unmarshaling
	var installationID int64
	switch id := installation["id"].(type) {
	case float64:
		installationID = int64(id)
	case int64:
		installationID = id
	case int:
		installationID = int64(id)
	default:
		return fmt.Errorf("installation ID has unexpected type: %T", installation["id"])
	}

	// Extract repositories added
	var repositoriesAdded []string
	if reposAddedRaw, ok := payload["repositories_added"].([]interface{}); ok {
		for _, repoRaw := range reposAddedRaw {
			repo, ok := repoRaw.(map[string]interface{})
			if !ok {
				continue
			}

			fullName, ok := repo["full_name"].(string)
			if !ok {
				continue
			}

			repositoriesAdded = append(repositoriesAdded, fullName)
		}
	}

	// Extract repositories removed
	var repositoriesRemoved []string
	if reposRemovedRaw, ok := payload["repositories_removed"].([]interface{}); ok {
		for _, repoRaw := range reposRemovedRaw {
			repo, ok := repoRaw.(map[string]interface{})
			if !ok {
				continue
			}

			fullName, ok := repo["full_name"].(string)
			if !ok {
				continue
			}

			repositoriesRemoved = append(repositoriesRemoved, fullName)
		}
	}

	logger.Info("Processing repositories modified webhook",
		"installation_id", installationID,
		"repositories_added", repositoriesAdded,
		"repositories_removed", repositoriesRemoved)

	// Update the connection with the modified repository list
	if err := h.service.AddRepositoriesToInstallation(ctx, installationID, repositoriesAdded, repositoriesRemoved); err != nil {
		return fmt.Errorf("failed to modify repositories: %w", err)
	}

	logger.Info("Successfully modified repositories for installation",
		"installation_id", installationID,
		"added_count", len(repositoriesAdded),
		"removed_count", len(repositoriesRemoved))

	return nil
}

// RegisterRoutes registers the connection routes with the API
func (h *ConnectionHandler) RegisterRoutes(api huma.API) {
	huma.Register(api, huma.Operation{
		OperationID: "list-connections",
		Method:      http.MethodGet,
		Path:        "/organizations/{org_id}/connections",
		Summary:     "List all connections for an organization",
		Tags:        []string{"Connections"},
		Security: []map[string][]string{
			{"bearerAuth": {}},
			{"apiKeyAuth": {}},
		},
	}, h.GetAll)

	huma.Register(api, huma.Operation{
		OperationID: "get-connection",
		Method:      http.MethodGet,
		Path:        "/organizations/{org_id}/connections/{connection_id}",
		Summary:     "Get connection by ID",
		Tags:        []string{"Connections"},
		Security: []map[string][]string{
			{"bearerAuth": {}},
			{"apiKeyAuth": {}},
		},
	}, h.GetByPublicID)

	huma.Register(api, huma.Operation{
		OperationID: "create-connection",
		Method:      http.MethodPost,
		Path:        "/organizations/{org_id}/connections",
		Summary:     "Create a new connection",
		Tags:        []string{"Connections"},
		Security: []map[string][]string{
			{"bearerAuth": {}},
			{"apiKeyAuth": {}},
		},
	}, h.Create)

	huma.Register(api, huma.Operation{
		OperationID: "update-connection",
		Method:      http.MethodPut,
		Path:        "/organizations/{org_id}/connections/{connection_id}",
		Summary:     "Update a connection",
		Tags:        []string{"Connections"},
		Security: []map[string][]string{
			{"bearerAuth": {}},
			{"apiKeyAuth": {}},
		},
	}, h.Update)

	huma.Register(api, huma.Operation{
		OperationID: "delete-connection",
		Method:      http.MethodDelete,
		Path:        "/organizations/{org_id}/connections/{connection_id}",
		Summary:     "Delete a connection",
		Tags:        []string{"Connections"},
		Security: []map[string][]string{
			{"bearerAuth": {}},
			{"apiKeyAuth": {}},
		},
	}, h.Delete)

	huma.Register(api, huma.Operation{
		OperationID: "get-github-installation-url",
		Method:      http.MethodGet,
		Path:        "/organizations/{org_id}/connections/github/install",
		Summary:     "Get GitHub App installation URL",
		Tags:        []string{"Connections", "GitHub"},
		Security: []map[string][]string{
			{"bearerAuth": {}},
			{"apiKeyAuth": {}},
		},
	}, h.GetGitHubInstallationURL)

	huma.Register(api, huma.Operation{
		OperationID: "github-callback",
		Method:      http.MethodGet,
		Path:        "/connections/github/callback",
		Summary:     "Handle GitHub App installation callback",
		Tags:        []string{"Connections", "GitHub"},
	}, h.GitHubCallback)

	huma.Register(api, huma.Operation{
		OperationID: "github-webhook",
		Method:      http.MethodPost,
		Path:        "/webhooks/github",
		Summary:     "Handle GitHub webhooks",
		Tags:        []string{"Webhooks", "GitHub"},
	}, h.GitHubWebhook)
}
