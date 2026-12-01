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

// DimensionGroupHandler handles HTTP requests for dimension groups
type DimensionGroupHandler struct {
	service service.DimensionGroupService
}

// NewDimensionGroupHandler creates a new dimension group handler
func NewDimensionGroupHandler(service service.DimensionGroupService) *DimensionGroupHandler {
	return &DimensionGroupHandler{
		service: service,
	}
}

// GetAllDimensionGroupsInput defines the input for GetAll
type GetAllDimensionGroupsInput struct {
	OrgID uuid.UUID `path:"org_id" doc:"Organization ID"`
}

// GetAllDimensionGroupsOutput defines the output for GetAll
type GetAllDimensionGroupsOutput struct {
	Body []dto.DimensionGroupListResponseModel
}

// GetAll handles GET /organizations/{org_id}/dimension-groups
func (h *DimensionGroupHandler) GetAll(ctx context.Context, input *GetAllDimensionGroupsInput) (*GetAllDimensionGroupsOutput, error) {
	_, err := middleware.RequireAuth(ctx)
	if err != nil {
		return nil, middleware.ConvertToHumaError(err)
	}

	groups, err := h.service.GetAllByOrganizationPublicID(ctx, input.OrgID)
	if err != nil {
		return nil, huma.Error404NotFound("organization not found")
	}

	return &GetAllDimensionGroupsOutput{Body: groups}, nil
}

// GetDimensionGroupByIDInput defines the input for GetByPublicID
type GetDimensionGroupByIDInput struct {
	OrgID uuid.UUID `path:"org_id" doc:"Organization ID"`
	ID    uuid.UUID `path:"dimension_group_id" doc:"Dimension Group ID"`
}

// GetDimensionGroupByIDOutput defines the output for GetByPublicID
type GetDimensionGroupByIDOutput struct {
	ETag string `header:"ETag" doc:"ETag of the dimension group, to send as If-Match when editing or deleting it"`
	Body dto.DimensionGroupDetailResponseModel
}

// GetByPublicID handles GET /organizations/{org_id}/dimension-groups/{id}
func (h *DimensionGroupHandler) GetByPublicID(ctx context.Context, input *GetDimensionGroupByIDInput) (*GetDimensionGroupByIDOutput, error) {
	_, err := middleware.RequireAuth(ctx)
	if err != nil {
		return nil, middleware.ConvertToHumaError(err)
	}

	group, etag, err := h.service.GetByPublicID(ctx, input.ID, input.OrgID)
	if err != nil {
		return nil, huma.Error404NotFound("dimension group not found")
	}

	return &GetDimensionGroupByIDOutput{ETag: precondition.Header(etag), Body: *group}, nil
}

// CreateDimensionGroupInput defines the input for Create
type CreateDimensionGroupInput struct {
	precondition.DryRun
	OrgID uuid.UUID `path:"org_id" doc:"Organization ID"`
	Body  dto.CreateDimensionGroupRequestModel
}

// CreateDimensionGroupOutput defines the output for Create
type CreateDimensionGroupOutput struct {
	Status int
	ETag   string `header:"ETag" doc:"ETag of the dimension group as created"`
	Body   dto.DimensionGroupDetailResponseModel
}

// Create handles POST /organizations/{org_id}/dimension-groups
func (h *DimensionGroupHandler) Create(ctx context.Context, input *CreateDimensionGroupInput) (*CreateDimensionGroupOutput, error) {
	_, err := middleware.RequireAuth(ctx)
	if err != nil {
		return nil, middleware.ConvertToHumaError(err)
	}

	group, etag, err := h.service.Create(ctx, input.OrgID, input.Body, input.DryRun.Enabled)
	if err != nil {
		// A config the caller got wrong is their mistake to fix, not a server
		// fault. Without this it reaches them as a 500 carrying an explanation
		// of exactly what to change, which is a confusing pair.
		if apperrors.IsValidationError(err) {
			return nil, huma.Error400BadRequest(err.Error())
		}
		return nil, err
	}

	return &CreateDimensionGroupOutput{Status: 201, ETag: precondition.Header(etag), Body: *group}, nil
}

// UpdateDimensionGroupInput defines the input for Update
type UpdateDimensionGroupInput struct {
	precondition.IfMatch
	precondition.DryRun
	OrgID uuid.UUID `path:"org_id" doc:"Organization ID"`
	ID    uuid.UUID `path:"dimension_group_id" doc:"Dimension Group ID"`
	Body  dto.UpdateDimensionGroupRequestModel
}

// UpdateDimensionGroupOutput defines the output for Update
type UpdateDimensionGroupOutput struct {
	ETag string `header:"ETag" doc:"ETag of the dimension group as saved"`
	Body dto.DimensionGroupDetailResponseModel
}

// Update handles PUT /organizations/{org_id}/dimension-groups/{id}
func (h *DimensionGroupHandler) Update(ctx context.Context, input *UpdateDimensionGroupInput) (*UpdateDimensionGroupOutput, error) {
	_, err := middleware.RequireAuth(ctx)
	if err != nil {
		return nil, middleware.ConvertToHumaError(err)
	}

	group, etag, err := h.service.Update(ctx, input.ID, input.OrgID, input.Body, input.IfMatch.Value, input.DryRun.Enabled)
	if err != nil {
		if errors.Is(err, precondition.ErrStale) {
			return nil, precondition.StaleError(err)
		}
		// Everything here used to come back as "not found", which is wrong for
		// a config the caller got wrong: the group was found, its contents were
		// refused, and the message says which value to fix.
		if apperrors.IsValidationError(err) {
			return nil, huma.Error400BadRequest(err.Error())
		}
		// A changed dimension type with something in its way: the detail says
		// what was refused, and each blocker is an error of its own, so the
		// group editor can list them.
		var refusal *service.TypeChangeRefusal
		if errors.As(err, &refusal) {
			details := make([]error, len(refusal.Blockers))
			for i, b := range refusal.Blockers {
				details[i] = &huma.ErrorDetail{Message: b.Message, Location: b.Location}
			}
			return nil, huma.Error409Conflict(refusal.Message, details...)
		}
		return nil, huma.Error404NotFound("dimension group not found")
	}

	return &UpdateDimensionGroupOutput{ETag: precondition.Header(etag), Body: *group}, nil
}

// DeleteDimensionGroupInput defines the input for Delete
type DeleteDimensionGroupInput struct {
	precondition.IfMatch
	precondition.DryRun
	OrgID uuid.UUID `path:"org_id" doc:"Organization ID"`
	ID    uuid.UUID `path:"dimension_group_id" doc:"Dimension Group ID"`
}

// DeleteDimensionGroupOutput defines the output for Delete
type DeleteDimensionGroupOutput struct {
	Status int
}

// Delete handles DELETE /organizations/{org_id}/dimension-groups/{id}
func (h *DimensionGroupHandler) Delete(ctx context.Context, input *DeleteDimensionGroupInput) (*DeleteDimensionGroupOutput, error) {
	_, err := middleware.RequireAuth(ctx)
	if err != nil {
		return nil, middleware.ConvertToHumaError(err)
	}

	err = h.service.Delete(ctx, input.ID, input.OrgID, input.IfMatch.Value, input.DryRun.Enabled)
	if errors.Is(err, precondition.ErrStale) {
		return nil, precondition.StaleError(err)
	}
	var appErr *apperrors.AppError
	if apperrors.As(err, &appErr) && appErr.Code == http.StatusConflict {
		return nil, middleware.ConvertToHumaError(err)
	}
	if err != nil {
		return nil, huma.Error404NotFound("dimension group not found")
	}

	return &DeleteDimensionGroupOutput{Status: http.StatusNoContent}, nil
}

// GetAllValidCombinationsInput defines the input for GetAllValidCombinations
type GetAllValidCombinationsInput struct {
	OrgID uuid.UUID `path:"org_id" doc:"Organization ID"`
	ID    uuid.UUID `path:"dimension_group_id" doc:"Dimension Group ID"`
}

// GetAllValidCombinationsOutput defines the output for GetAllValidCombinations
type GetAllValidCombinationsOutput struct {
	Body dto.DimensionGroupValidCombinationsResponseModel
}

// GetAllValidCombinations handles GET /organizations/{org_id}/dimension-groups/{id}/all-valid-combinations
func (h *DimensionGroupHandler) GetAllValidCombinations(ctx context.Context, input *GetAllValidCombinationsInput) (*GetAllValidCombinationsOutput, error) {
	_, err := middleware.RequireAuth(ctx)
	if err != nil {
		return nil, middleware.ConvertToHumaError(err)
	}

	combinations, err := h.service.GetAllValidCombinations(ctx, input.ID, input.OrgID)
	if err != nil {
		return nil, huma.Error404NotFound("dimension group not found")
	}

	return &GetAllValidCombinationsOutput{Body: *combinations}, nil
}

// FilterValidCombinationsInput defines the input for FilterValidCombinations
type FilterValidCombinationsInput struct {
	OrgID uuid.UUID `path:"org_id" doc:"Organization ID"`
	ID    uuid.UUID `path:"dimension_group_id" doc:"Dimension Group ID"`
	Body  dto.FilterValidCombinationsRequestModel
}

// FilterValidCombinationsOutput defines the output for FilterValidCombinations
type FilterValidCombinationsOutput struct {
	Body dto.FilterValidCombinationsResponseModel
}

// FilterValidCombinations handles POST /organizations/{org_id}/dimension-groups/{id}/all-valid-combinations
func (h *DimensionGroupHandler) FilterValidCombinations(ctx context.Context, input *FilterValidCombinationsInput) (*FilterValidCombinationsOutput, error) {
	_, err := middleware.RequireAuth(ctx)
	if err != nil {
		return nil, middleware.ConvertToHumaError(err)
	}

	result, err := h.service.FilterValidCombinations(ctx, input.ID, input.OrgID, input.Body.Filters)
	if err != nil {
		return nil, huma.Error404NotFound("dimension group not found")
	}

	return &FilterValidCombinationsOutput{Body: *result}, nil
}

// RegisterRoutes registers the dimension group routes with the API
func (h *DimensionGroupHandler) RegisterRoutes(api huma.API) {
	huma.Register(api, huma.Operation{
		OperationID: "list-dimension-groups",
		Method:      http.MethodGet,
		Path:        "/organizations/{org_id}/dimension-groups",
		Summary:     "List all dimension groups for an organization",
		Tags:        []string{"Dimension Groups"},
		Security: []map[string][]string{
			{"bearerAuth": {}},
			{"apiKeyAuth": {}},
		},
	}, h.GetAll)

	huma.Register(api, huma.Operation{
		OperationID: "get-dimension-group",
		Method:      http.MethodGet,
		Path:        "/organizations/{org_id}/dimension-groups/{dimension_group_id}",
		Summary:     "Get dimension group by ID",
		Tags:        []string{"Dimension Groups"},
		Security: []map[string][]string{
			{"bearerAuth": {}},
			{"apiKeyAuth": {}},
		},
	}, h.GetByPublicID)

	huma.Register(api, huma.Operation{
		OperationID:   "create-dimension-group",
		Method:        http.MethodPost,
		Path:          "/organizations/{org_id}/dimension-groups",
		Summary:       "Create a new dimension group",
		DefaultStatus: http.StatusCreated,
		Tags:          []string{"Dimension Groups"},
		Security: []map[string][]string{
			{"bearerAuth": {}},
			{"apiKeyAuth": {}},
		},
	}, h.Create)

	huma.Register(api, huma.Operation{
		OperationID: "update-dimension-group",
		Method:      http.MethodPut,
		Path:        "/organizations/{org_id}/dimension-groups/{dimension_group_id}",
		Summary:     "Update a dimension group",
		Tags:        []string{"Dimension Groups"},
		Errors:      append([]int{http.StatusBadRequest, http.StatusNotFound, http.StatusConflict}, precondition.WriteErrors...),
		Security: []map[string][]string{
			{"bearerAuth": {}},
			{"apiKeyAuth": {}},
		},
	}, h.Update)

	huma.Register(api, huma.Operation{
		OperationID: "delete-dimension-group",
		Method:      http.MethodDelete,
		Path:        "/organizations/{org_id}/dimension-groups/{dimension_group_id}",
		Summary:     "Delete a dimension group",
		Tags:        []string{"Dimension Groups"},
		Errors:      append([]int{http.StatusNotFound, http.StatusConflict}, precondition.WriteErrors...),
		Security: []map[string][]string{
			{"bearerAuth": {}},
			{"apiKeyAuth": {}},
		},
	}, h.Delete)

	huma.Register(api, huma.Operation{
		OperationID: "get-all-valid-combinations",
		Method:      http.MethodGet,
		Path:        "/organizations/{org_id}/dimension-groups/{dimension_group_id}/all-valid-combinations",
		Summary:     "Get all valid combinations for a dimension group",
		Tags:        []string{"Dimension Groups"},
		Security: []map[string][]string{
			{"bearerAuth": {}},
			{"apiKeyAuth": {}},
		},
	}, h.GetAllValidCombinations)

	huma.Register(api, huma.Operation{
		OperationID: "filter-valid-combinations",
		Method:      http.MethodPost,
		Path:        "/organizations/{org_id}/dimension-groups/{dimension_group_id}/all-valid-combinations",
		Summary:     "Filter valid combinations based on dimension filters",
		Tags:        []string{"Dimension Groups"},
		Security: []map[string][]string{
			{"bearerAuth": {}},
			{"apiKeyAuth": {}},
		},
	}, h.FilterValidCombinations)
}
