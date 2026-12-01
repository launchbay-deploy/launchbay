package handler

import (
	"context"
	"launchbay/internal/dto"
	apperrors "launchbay/internal/errors"
	"launchbay/internal/middleware"
	"launchbay/internal/service"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"
)

// InvalidDeploysHandler serves an application's deploys to invalid
// combinations: counting them, and deleting them.
type InvalidDeploysHandler struct {
	service service.InvalidDeploysService
}

// NewInvalidDeploysHandler creates an InvalidDeploysHandler.
func NewInvalidDeploysHandler(service service.InvalidDeploysService) *InvalidDeploysHandler {
	return &InvalidDeploysHandler{service: service}
}

// InvalidDeploysInput defines the input for Get and Delete
type InvalidDeploysInput struct {
	OrgID      uuid.UUID `path:"org_id" doc:"Organization ID"`
	AppGroupID uuid.UUID `path:"app_group_id" doc:"Application Group ID"`
	AppID      uuid.UUID `path:"application_id" doc:"Application ID"`
}

// GetInvalidDeploysOutput defines the output for Get
type GetInvalidDeploysOutput struct {
	Body dto.InvalidDeploysResponseModel
}

// Get handles GET .../applications/{application_id}/invalid-deploys
func (h *InvalidDeploysHandler) Get(ctx context.Context, input *InvalidDeploysInput) (*GetInvalidDeploysOutput, error) {
	if _, err := middleware.RequireAuth(ctx); err != nil {
		return nil, middleware.ConvertToHumaError(err)
	}

	result, err := h.service.Get(ctx, input.OrgID, input.AppGroupID, input.AppID)
	if err != nil {
		return nil, invalidDeploysError(err)
	}
	return &GetInvalidDeploysOutput{Body: *result}, nil
}

// DeleteInvalidDeploysOutput defines the output for Delete
type DeleteInvalidDeploysOutput struct {
	Body dto.DeleteInvalidDeploysResponseModel
}

// Delete handles DELETE .../applications/{application_id}/invalid-deploys
func (h *InvalidDeploysHandler) Delete(ctx context.Context, input *InvalidDeploysInput) (*DeleteInvalidDeploysOutput, error) {
	if _, err := middleware.RequireAuth(ctx); err != nil {
		return nil, middleware.ConvertToHumaError(err)
	}

	result, err := h.service.Delete(ctx, input.OrgID, input.AppGroupID, input.AppID)
	if err != nil {
		return nil, invalidDeploysError(err)
	}
	return &DeleteInvalidDeploysOutput{Body: *result}, nil
}

func invalidDeploysError(err error) error {
	var appErr *apperrors.AppError
	if apperrors.As(err, &appErr) {
		return middleware.ConvertToHumaError(err)
	}
	return huma.Error500InternalServerError("failed to work with the application's invalid deploys", err)
}

// RegisterRoutes registers the invalid deploy routes with the API
func (h *InvalidDeploysHandler) RegisterRoutes(api huma.API) {
	security := []map[string][]string{
		{"bearerAuth": {}},
		{"apiKeyAuth": {}},
	}
	path := "/organizations/{org_id}/application-groups/{app_group_id}/applications/{application_id}/invalid-deploys"

	huma.Register(api, huma.Operation{
		OperationID: "get-invalid-deploys",
		Method:      http.MethodGet,
		Path:        path,
		Summary:     "Count an application's deploys to invalid combinations",
		Description: "How many of the application's finished deploys are to a deploy target its current dimension group does not permit, and which targets those are. Changes nothing.",
		Tags:        []string{"Applications"},
		Security:    security,
	}, h.Get)

	huma.Register(api, huma.Operation{
		OperationID: "delete-invalid-deploys",
		Method:      http.MethodDelete,
		Path:        path,
		Summary:     "Delete an application's deploys to invalid combinations",
		Description: "Permanently deletes the application's finished deploys to a deploy target its current dimension group does not permit, with their steps, satellite jobs, logs and current-version rows. Deploys to valid combinations and versions are never touched. Refused with 409 if the dimension group changes while it runs.",
		Tags:        []string{"Applications"},
		Security:    security,
	}, h.Delete)
}
