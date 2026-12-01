package handler

import (
	"context"
	"launchbay/internal/dto"
	"launchbay/internal/middleware"
	"launchbay/internal/service"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"
)

// APIKeyHandler handles HTTP requests for API keys
type APIKeyHandler struct {
	service service.APIKeyService
}

// NewAPIKeyHandler creates a new API key handler
func NewAPIKeyHandler(service service.APIKeyService) *APIKeyHandler {
	return &APIKeyHandler{
		service: service,
	}
}

// CreateAPIKeyInput defines the input for Create
type CreateAPIKeyInput struct {
	OrgID uuid.UUID `path:"org_id" doc:"Organization ID"`
	Body  dto.CreateAPIKeyRequestModel
}

// CreateAPIKeyOutput defines the output for Create
type CreateAPIKeyOutput struct {
	Status int
	Body   dto.CreateAPIKeyResponseModel
}

// Create handles POST /organizations/{organization_id}/api-keys
func (h *APIKeyHandler) Create(ctx context.Context, input *CreateAPIKeyInput) (*CreateAPIKeyOutput, error) {
	_, err := middleware.RequireAuth(ctx)
	if err != nil {
		return nil, middleware.ConvertToHumaError(err)
	}

	apiKey, err := h.service.Create(ctx, input.OrgID, input.Body)
	if err != nil {
		return nil, huma.Error400BadRequest(err.Error())
	}

	return &CreateAPIKeyOutput{
		Status: 201,
		Body:   *apiKey,
	}, nil
}

// ListAPIKeysInput defines the input for List
type ListAPIKeysInput struct {
	OrgID uuid.UUID `path:"org_id" doc:"Organization ID"`
}

// ListAPIKeysOutput defines the output for List
type ListAPIKeysOutput struct {
	Body []dto.APIKeyListResponseModel
}

// List handles GET /organizations/{organization_id}/api-keys
func (h *APIKeyHandler) List(ctx context.Context, input *ListAPIKeysInput) (*ListAPIKeysOutput, error) {
	_, err := middleware.RequireAuth(ctx)
	if err != nil {
		return nil, middleware.ConvertToHumaError(err)
	}

	keys, err := h.service.List(ctx, input.OrgID)
	if err != nil {
		return nil, huma.Error404NotFound("organization not found")
	}

	return &ListAPIKeysOutput{Body: keys}, nil
}

// GetAPIKeyByIDInput defines the input for GetByPublicID
type GetAPIKeyByIDInput struct {
	OrgID uuid.UUID `path:"org_id" doc:"Organization ID"`
	ID    uuid.UUID `path:"api_key_id" doc:"API Key ID"`
}

// GetAPIKeyByIDOutput defines the output for GetByPublicID
type GetAPIKeyByIDOutput struct {
	Body dto.APIKeyDetailResponseModel
}

// GetByPublicID handles GET /organizations/{organization_id}/api-keys/{api_key_id}
func (h *APIKeyHandler) GetByPublicID(ctx context.Context, input *GetAPIKeyByIDInput) (*GetAPIKeyByIDOutput, error) {
	_, err := middleware.RequireAuth(ctx)
	if err != nil {
		return nil, middleware.ConvertToHumaError(err)
	}

	apiKey, err := h.service.GetByPublicID(ctx, input.OrgID, input.ID)
	if err != nil {
		return nil, huma.Error404NotFound("API key not found")
	}

	return &GetAPIKeyByIDOutput{Body: *apiKey}, nil
}

// DeleteAPIKeyInput defines the input for Delete
type DeleteAPIKeyInput struct {
	OrgID uuid.UUID `path:"org_id" doc:"Organization ID"`
	ID    uuid.UUID `path:"api_key_id" doc:"API Key ID"`
}

// DeleteAPIKeyOutput defines the output for Delete
type DeleteAPIKeyOutput struct {
	Status int
}

// Delete handles DELETE /organizations/{organization_id}/api-keys/{api_key_id}
func (h *APIKeyHandler) Delete(ctx context.Context, input *DeleteAPIKeyInput) (*DeleteAPIKeyOutput, error) {
	_, err := middleware.RequireAuth(ctx)
	if err != nil {
		return nil, middleware.ConvertToHumaError(err)
	}

	err = h.service.Delete(ctx, input.OrgID, input.ID)
	if err != nil {
		return nil, huma.Error404NotFound("API key not found")
	}

	return &DeleteAPIKeyOutput{Status: 204}, nil
}

// RegisterRoutes registers the API key routes with the API
func (h *APIKeyHandler) RegisterRoutes(api huma.API) {
	huma.Register(api, huma.Operation{
		OperationID: "create-api-key",
		Method:      "POST",
		Path:        "/organizations/{org_id}/api-keys",
		Summary:     "Create a new API key",
		Description: "Creates a new API key for programmatic access. The full key is only shown once.",
		Tags:        []string{"API Keys"},
		Security: []map[string][]string{
			{"bearerAuth": {}},
			{"apiKeyAuth": {}},
		},
	}, h.Create)

	huma.Register(api, huma.Operation{
		OperationID: "list-api-keys",
		Method:      "GET",
		Path:        "/organizations/{org_id}/api-keys",
		Summary:     "List all API keys",
		Description: "Returns all API keys for an organization",
		Tags:        []string{"API Keys"},
		Security: []map[string][]string{
			{"bearerAuth": {}},
			{"apiKeyAuth": {}},
		},
	}, h.List)

	huma.Register(api, huma.Operation{
		OperationID: "get-api-key",
		Method:      "GET",
		Path:        "/organizations/{org_id}/api-keys/{api_key_id}",
		Summary:     "Get API key by ID",
		Description: "Returns details of a specific API key (without the actual key)",
		Tags:        []string{"API Keys"},
		Security: []map[string][]string{
			{"bearerAuth": {}},
			{"apiKeyAuth": {}},
		},
	}, h.GetByPublicID)

	huma.Register(api, huma.Operation{
		OperationID: "delete-api-key",
		Method:      "DELETE",
		Path:        "/organizations/{org_id}/api-keys/{api_key_id}",
		Summary:     "Delete an API key",
		Description: "Permanently deletes an API key",
		Tags:        []string{"API Keys"},
		Security: []map[string][]string{
			{"bearerAuth": {}},
			{"apiKeyAuth": {}},
		},
	}, h.Delete)
}
