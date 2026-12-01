package handler

import (
	"context"
	"errors"
	"launchbay/internal/dto"
	apperrors "launchbay/internal/errors"
	"launchbay/internal/middleware"
	"launchbay/internal/precondition"
	"launchbay/internal/service"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"
)

// DimensionGroupReassignHandler serves reassigning an application's dimension
// group and previewing what that would strand.
type DimensionGroupReassignHandler struct {
	service service.DimensionGroupReassignService
}

// NewDimensionGroupReassignHandler creates a DimensionGroupReassignHandler.
func NewDimensionGroupReassignHandler(service service.DimensionGroupReassignService) *DimensionGroupReassignHandler {
	return &DimensionGroupReassignHandler{service: service}
}

// PreviewReassignInput defines the input for Preview
type PreviewReassignInput struct {
	OrgID            uuid.UUID `path:"org_id" doc:"Organization ID"`
	AppGroupID       uuid.UUID `path:"app_group_id" doc:"Application Group ID"`
	AppID            uuid.UUID `path:"application_id" doc:"Application ID"`
	DimensionGroupID uuid.UUID `query:"dimension_group_id" required:"true" doc:"The dimension group to preview reassigning to"`
}

// PreviewReassignOutput defines the output for Preview
type PreviewReassignOutput struct {
	Body dto.ReassignDimensionGroupPreviewResponseModel
}

// Preview handles GET .../applications/{application_id}/reassign-preview
func (h *DimensionGroupReassignHandler) Preview(ctx context.Context, input *PreviewReassignInput) (*PreviewReassignOutput, error) {
	if _, err := middleware.RequireAuth(ctx); err != nil {
		return nil, middleware.ConvertToHumaError(err)
	}

	preview, err := h.service.Preview(ctx, input.OrgID, input.AppGroupID, input.AppID, input.DimensionGroupID)
	if err != nil {
		return nil, reassignError(err)
	}
	return &PreviewReassignOutput{Body: *preview}, nil
}

// ReassignInput defines the input for Reassign
type ReassignInput struct {
	precondition.IfMatch
	precondition.DryRun
	OrgID      uuid.UUID `path:"org_id" doc:"Organization ID"`
	AppGroupID uuid.UUID `path:"app_group_id" doc:"Application Group ID"`
	AppID      uuid.UUID `path:"application_id" doc:"Application ID"`
	Body       dto.ReassignDimensionGroupRequestModel
}

// ReassignOutput defines the output for Reassign
type ReassignOutput struct {
	ETag string `header:"ETag" doc:"ETag of the application's settings after reassigning"`
	Body dto.ApplicationDetailResponseModel
}

// Reassign handles POST .../applications/{application_id}/reassign-dimension-group
func (h *DimensionGroupReassignHandler) Reassign(ctx context.Context, input *ReassignInput) (*ReassignOutput, error) {
	if _, err := middleware.RequireAuth(ctx); err != nil {
		return nil, middleware.ConvertToHumaError(err)
	}

	app, etag, err := h.service.Reassign(ctx, input.OrgID, input.AppGroupID, input.AppID, input.Body, input.IfMatch.Value, input.DryRun.Enabled)
	if err != nil {
		return nil, reassignError(err)
	}
	return &ReassignOutput{ETag: precondition.Header(etag), Body: *app}, nil
}

func reassignError(err error) error {
	if errors.Is(err, precondition.ErrStale) {
		return precondition.StaleError(err)
	}
	var appErr *apperrors.AppError
	if apperrors.As(err, &appErr) {
		return middleware.ConvertToHumaError(err)
	}
	if apperrors.IsValidationError(err) {
		return huma.Error422UnprocessableEntity(err.Error())
	}
	return huma.Error500InternalServerError("failed to reassign the dimension group", err)
}

// RegisterRoutes registers the reassign routes with the API
func (h *DimensionGroupReassignHandler) RegisterRoutes(api huma.API) {
	security := []map[string][]string{
		{"bearerAuth": {}},
		{"apiKeyAuth": {}},
	}

	huma.Register(api, huma.Operation{
		OperationID: "preview-reassign-dimension-group",
		Method:      http.MethodGet,
		Path:        "/organizations/{org_id}/application-groups/{app_group_id}/applications/{application_id}/reassign-preview",
		Summary:     "Preview reassigning an application's dimension group",
		Description: "What reassigning the application to the dimension group would strand: deploys and live versions to targets the group does not permit, deployment rules and target variable entries naming what it does not declare, and any deploy that has not finished and would block it. Changes nothing.",
		Tags:        []string{"Applications"},
		Security:    security,
	}, h.Preview)

	huma.Register(api, huma.Operation{
		OperationID: "reassign-dimension-group",
		Method:      http.MethodPost,
		Path:        "/organizations/{org_id}/application-groups/{app_group_id}/applications/{application_id}/reassign-dimension-group",
		Summary:     "Reassign an application's dimension group",
		Description: "Points the application at a different dimension group and changes nothing else. Refused with 409 while the application has a deploy that has not finished.",
		Tags:        []string{"Applications"},
		Errors:      append([]int{http.StatusNotFound, http.StatusConflict}, precondition.WriteErrors...),
		Security:    security,
	}, h.Reassign)
}
