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

// TargetVariablesHandler serves reading and replacing an application's target
// variables.
type TargetVariablesHandler struct {
	service service.TargetVariablesService
}

// NewTargetVariablesHandler creates a TargetVariablesHandler.
func NewTargetVariablesHandler(service service.TargetVariablesService) *TargetVariablesHandler {
	return &TargetVariablesHandler{service: service}
}

// GetTargetVariablesInput defines the input for Get
type GetTargetVariablesInput struct {
	OrgID      uuid.UUID `path:"org_id" doc:"Organization ID"`
	AppGroupID uuid.UUID `path:"app_group_id" doc:"Application Group ID"`
	AppID      uuid.UUID `path:"application_id" doc:"Application ID"`
}

// ReplaceTargetVariablesInput defines the input for Replace
type ReplaceTargetVariablesInput struct {
	precondition.IfMatch
	precondition.DryRun
	OrgID      uuid.UUID `path:"org_id" doc:"Organization ID"`
	AppGroupID uuid.UUID `path:"app_group_id" doc:"Application Group ID"`
	AppID      uuid.UUID `path:"application_id" doc:"Application ID"`
	Body       dto.ReplaceTargetVariablesRequestModel
}

// PreviewTargetVariablesInput defines the input for Preview, which changes
// nothing and so names no version
type PreviewTargetVariablesInput struct {
	OrgID      uuid.UUID `path:"org_id" doc:"Organization ID"`
	AppGroupID uuid.UUID `path:"app_group_id" doc:"Application Group ID"`
	AppID      uuid.UUID `path:"application_id" doc:"Application ID"`
	Body       dto.ReplaceTargetVariablesRequestModel
}

// TargetVariablesOutput defines the output for Get and Replace
type TargetVariablesOutput struct {
	ETag string `header:"ETag" doc:"ETag of the target variables, to send as If-Match when replacing them"`
	Body dto.TargetVariablesResponseModel
}

// Get handles GET .../applications/{application_id}/target-variables
func (h *TargetVariablesHandler) Get(ctx context.Context, input *GetTargetVariablesInput) (*TargetVariablesOutput, error) {
	if _, err := middleware.RequireAuth(ctx); err != nil {
		return nil, middleware.ConvertToHumaError(err)
	}

	result, etag, err := h.service.Get(ctx, input.OrgID, input.AppGroupID, input.AppID)
	if err != nil {
		return nil, targetVariablesError(err)
	}
	return &TargetVariablesOutput{ETag: precondition.Header(etag), Body: *result}, nil
}

// Replace handles PUT .../applications/{application_id}/target-variables
func (h *TargetVariablesHandler) Replace(ctx context.Context, input *ReplaceTargetVariablesInput) (*TargetVariablesOutput, error) {
	if _, err := middleware.RequireAuth(ctx); err != nil {
		return nil, middleware.ConvertToHumaError(err)
	}

	result, etag, err := h.service.Replace(ctx, input.OrgID, input.AppGroupID, input.AppID, input.Body, input.IfMatch.Value, input.DryRun.Enabled)
	if err != nil {
		return nil, targetVariablesError(err)
	}
	return &TargetVariablesOutput{ETag: precondition.Header(etag), Body: *result}, nil
}

// PreviewTargetVariablesOutput defines the output for Preview
type PreviewTargetVariablesOutput struct {
	Body dto.TargetVariablesPreviewResponseModel
}

// Preview handles POST .../applications/{application_id}/target-variables/preview
func (h *TargetVariablesHandler) Preview(ctx context.Context, input *PreviewTargetVariablesInput) (*PreviewTargetVariablesOutput, error) {
	if _, err := middleware.RequireAuth(ctx); err != nil {
		return nil, middleware.ConvertToHumaError(err)
	}

	result, err := h.service.Preview(ctx, input.OrgID, input.AppGroupID, input.AppID, input.Body)
	if err != nil {
		return nil, targetVariablesError(err)
	}
	return &PreviewTargetVariablesOutput{Body: *result}, nil
}

func targetVariablesError(err error) error {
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
	return huma.Error500InternalServerError("failed to work with the application's target variables", err)
}

// RegisterRoutes registers the target variable routes with the API
func (h *TargetVariablesHandler) RegisterRoutes(api huma.API) {
	security := []map[string][]string{
		{"bearerAuth": {}},
		{"apiKeyAuth": {}},
	}
	path := "/organizations/{org_id}/application-groups/{app_group_id}/applications/{application_id}/target-variables"

	huma.Register(api, huma.Operation{
		OperationID: "get-target-variables",
		Method:      http.MethodGet,
		Path:        path,
		Summary:     "Get an application's target variables",
		Description: "The application's target variables: named values its steps read as {{ vars.NAME }}, whose value depends on the deploy target. Each has entries naming the deploy targets they apply to by listing values for some dimensions, each holding one string. An application with none reads as an empty set.",
		Tags:        []string{"Applications"},
		Security:    security,
	}, h.Get)

	huma.Register(api, huma.Operation{
		OperationID: "replace-target-variables",
		Method:      http.MethodPut,
		Path:        path,
		Summary:     "Replace an application's target variables",
		Description: "Replaces all of the application's target variables with the ones given. Refused with 422, naming the variable, the entry and the problem, when a name is not letters, digits and underscores or is used twice, a priority is outside 0-99, or an entry names a dimension or value the application's dimension group does not declare. An entry's priority defaults to 50.",
		Tags:        []string{"Applications"},
		Errors:      append([]int{http.StatusNotFound, http.StatusUnprocessableEntity}, precondition.WriteErrors...),
		Security:    security,
	}, h.Replace)

	huma.Register(api, huma.Operation{
		OperationID: "preview-target-variables",
		Method:      http.MethodPost,
		Path:        path + "/preview",
		Summary:     "Preview an application's target variables",
		Description: "Resolves the target variables given, as replacing them would save them, for every valid combination of the application's dimension group, and changes nothing. Each cell gives the value and the 1-based entry that supplied it, nothing when no entry matches, or the entries that tie there with different values. A document that would be refused is not an error: its problems are returned, the same messages replacing gives, and the rows are left out unless the only problems are ties. It also says which target variables the application's saved step sequence reads, and which names it reads that the document does not declare, since a deploy is refused only when a variable its steps read has no value, or is not declared. To see the saved target variables for one deploy target, send what get-target-variables returns and pick its row.",
		Tags:        []string{"Applications"},
		Security:    security,
	}, h.Preview)
}
