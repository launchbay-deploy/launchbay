package handler

import (
	"context"
	"net/http"

	"launchbay/internal/dto"
	"launchbay/internal/middleware"
	"launchbay/internal/service"

	"github.com/danielgtaylor/huma/v2"
)

// InstallationHandler reports facts about the installation: its version and,
// when the operator enabled one, its MCP server.
type InstallationHandler struct {
	version string
	oauth   service.OAuthService
}

// NewInstallationHandler creates an installation handler. oauth is nil when
// the MCP server is disabled.
func NewInstallationHandler(version string, oauth service.OAuthService) *InstallationHandler {
	return &InstallationHandler{version: version, oauth: oauth}
}

// GetInstallationInput defines the input for getting the installation
type GetInstallationInput struct{}

// GetInstallationOutput defines the output for getting the installation
type GetInstallationOutput struct {
	Body dto.InstallationResponseModel
}

// Get handles GET /installation
func (h *InstallationHandler) Get(ctx context.Context, input *GetInstallationInput) (*GetInstallationOutput, error) {
	// Any caller the installation knows, users and API keys alike, but not
	// anonymous ones: the version is not something to hand to strangers.
	if _, err := middleware.RequireAuth(ctx); err != nil {
		return nil, middleware.ConvertToHumaError(err)
	}

	body := dto.InstallationResponseModel{Version: h.version}
	if h.oauth != nil {
		mcpURL := h.oauth.Settings().ResourceURL()
		body.MCPURL = &mcpURL
	}
	return &GetInstallationOutput{Body: body}, nil
}

// RegisterRoutes registers the installation routes with the API
func (h *InstallationHandler) RegisterRoutes(api huma.API) {
	huma.Register(api, huma.Operation{
		OperationID: "get-installation",
		Method:      http.MethodGet,
		Path:        "/installation",
		Summary:     "Get the installation",
		Description: "The installation's version, and its MCP server's URL when the operator has enabled one",
		Tags:        []string{"Installation"},
		Security: []map[string][]string{
			{"bearerAuth": {}},
			{"apiKeyAuth": {}},
		},
	}, h.Get)
}
