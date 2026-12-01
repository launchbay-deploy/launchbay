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

// OpenValueHandler serves an application's open values: listing them, and
// retiring one.
type OpenValueHandler struct {
	service service.OpenValueService
}

// NewOpenValueHandler creates an OpenValueHandler.
func NewOpenValueHandler(service service.OpenValueService) *OpenValueHandler {
	return &OpenValueHandler{service: service}
}

// ListOpenValuesInput defines the input for List
type ListOpenValuesInput struct {
	OrgID      uuid.UUID `path:"org_id" doc:"Organization ID"`
	AppGroupID uuid.UUID `path:"app_group_id" doc:"Application Group ID"`
	AppID      uuid.UUID `path:"application_id" doc:"Application ID"`
	Dimension  string    `query:"dimension" doc:"Only values of this open dimension"`
	Status     string    `query:"status" enum:"active,retired" doc:"Only values with this status"`
}

// ListOpenValuesOutput defines the output for List
type ListOpenValuesOutput struct {
	Body []dto.OpenValueListResponseModel
}

// List handles GET .../applications/{application_id}/open-values
func (h *OpenValueHandler) List(ctx context.Context, input *ListOpenValuesInput) (*ListOpenValuesOutput, error) {
	if _, err := middleware.RequireAuth(ctx); err != nil {
		return nil, middleware.ConvertToHumaError(err)
	}

	values, err := h.service.List(ctx, input.OrgID, input.AppGroupID, input.AppID, service.OpenValueQuery{
		Dimension: input.Dimension,
		Status:    dto.OpenValueStatus(input.Status),
	})
	if err != nil {
		return nil, openValueError(err)
	}
	return &ListOpenValuesOutput{Body: values}, nil
}

// RetireOpenValueInput defines the input for Retire
type RetireOpenValueInput struct {
	OrgID       uuid.UUID `path:"org_id" doc:"Organization ID"`
	AppGroupID  uuid.UUID `path:"app_group_id" doc:"Application Group ID"`
	AppID       uuid.UUID `path:"application_id" doc:"Application ID"`
	OpenValueID uuid.UUID `path:"open_value_id" doc:"Open value ID"`
}

// RetireOpenValueOutput defines the output for Retire
type RetireOpenValueOutput struct {
	Body dto.OpenValueDetailResponseModel
}

// Retire handles POST .../applications/{application_id}/open-values/{open_value_id}/retire
func (h *OpenValueHandler) Retire(ctx context.Context, input *RetireOpenValueInput) (*RetireOpenValueOutput, error) {
	if _, err := middleware.RequireAuth(ctx); err != nil {
		return nil, middleware.ConvertToHumaError(err)
	}

	value, err := h.service.Retire(ctx, input.OrgID, input.AppGroupID, input.AppID, input.OpenValueID)
	if err != nil {
		return nil, openValueError(err)
	}
	return &RetireOpenValueOutput{Body: *value}, nil
}

func openValueError(err error) error {
	var appErr *apperrors.AppError
	if apperrors.As(err, &appErr) {
		return middleware.ConvertToHumaError(err)
	}
	return huma.Error500InternalServerError("failed to work with the application's open values", err)
}

// RegisterRoutes registers the open value routes with the API
func (h *OpenValueHandler) RegisterRoutes(api huma.API) {
	security := []map[string][]string{
		{"bearerAuth": {}},
		{"apiKeyAuth": {}},
	}
	path := "/organizations/{org_id}/application-groups/{app_group_id}/applications/{application_id}/open-values"

	huma.Register(api, huma.Operation{
		OperationID: "list-open-values",
		Method:      http.MethodGet,
		Path:        path,
		Summary:     "List an application's open values",
		Description: "The values of the application's open dimensions that something has deployed to, active and retired, by dimension and then value. Each comes with the version live on each deploy target carrying it and its most recent deploy.",
		Tags:        []string{"Applications"},
		Security:    security,
	}, h.List)

	huma.Register(api, huma.Operation{
		OperationID: "retire-open-value",
		Method:      http.MethodPost,
		Path:        path + "/{open_value_id}/retire",
		Summary:     "Retire an open value",
		Description: "Marks the open value retired and removes its current version on every deploy target carrying it. Its deploys stay in the deploy history, nothing runs against the infrastructure, and deploying to it again makes it active. Refused with 409 while a deploy to it has not finished. Retiring a retired value changes nothing.",
		Tags:        []string{"Applications"},
		Security:    security,
	}, h.Retire)
}
