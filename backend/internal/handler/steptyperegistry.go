package handler

import (
	"context"
	"errors"
	"launchbay/ent"
	"launchbay/internal/dto"
	"launchbay/internal/middleware"
	"launchbay/internal/precondition"
	"launchbay/internal/service"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"
)

// StepTypeRegistryHandler handles HTTP requests for step type registry
type StepTypeRegistryHandler struct {
	service service.StepTypeRegistryService
}

// NewStepTypeRegistryHandler creates a new step type registry handler
func NewStepTypeRegistryHandler(service service.StepTypeRegistryService) *StepTypeRegistryHandler {
	return &StepTypeRegistryHandler{
		service: service,
	}
}

// GetAllStepTypeRegistriesInput defines the input for GetAll
type GetAllStepTypeRegistriesInput struct {
	OrgID uuid.UUID `path:"org_id" doc:"Organization ID"`
}

// GetAllStepTypeRegistriesOutput defines the output for GetAll
type GetAllStepTypeRegistriesOutput struct {
	Body []dto.StepTypeRegistryListResponseModel
}

// GetAll handles GET /organizations/{org_id}/step-type-registry
func (h *StepTypeRegistryHandler) GetAll(ctx context.Context, input *GetAllStepTypeRegistriesInput) (*GetAllStepTypeRegistriesOutput, error) {
	_, err := middleware.RequireAuth(ctx)
	if err != nil {
		return nil, middleware.ConvertToHumaError(err)
	}

	registries, err := h.service.GetAll(ctx, input.OrgID)
	if err != nil {
		return nil, huma.Error500InternalServerError("failed to retrieve step type registries", err)
	}

	return &GetAllStepTypeRegistriesOutput{Body: registries}, nil
}

// GetStepTypeRegistryByIDInput defines the input for GetByPublicID
type GetStepTypeRegistryByIDInput struct {
	OrgID uuid.UUID `path:"org_id" doc:"Organization ID"`
	ID    uuid.UUID `path:"step_type_registry_id" doc:"Step Type Registry ID"`
}

// GetStepTypeRegistryByIDOutput defines the output for GetByPublicID
type GetStepTypeRegistryByIDOutput struct {
	ETag string `header:"ETag" doc:"ETag of the step type, to send as If-Match when editing or deleting it"`
	Body dto.StepTypeRegistryDetailResponseModel
}

// GetByPublicID handles GET /organizations/{org_id}/step-type-registry/{step_type_registry_id}
func (h *StepTypeRegistryHandler) GetByPublicID(ctx context.Context, input *GetStepTypeRegistryByIDInput) (*GetStepTypeRegistryByIDOutput, error) {
	_, err := middleware.RequireAuth(ctx)
	if err != nil {
		return nil, middleware.ConvertToHumaError(err)
	}

	registry, etag, err := h.service.GetByPublicID(ctx, input.ID, input.OrgID)
	if err != nil {
		return nil, huma.Error404NotFound("step type registry not found")
	}

	return &GetStepTypeRegistryByIDOutput{ETag: precondition.Header(etag), Body: *registry}, nil
}

// CreateStepTypeRegistryInput defines the input for Create
type CreateStepTypeRegistryInput struct {
	precondition.DryRun
	OrgID uuid.UUID `path:"org_id" doc:"Organization ID"`
	Body  dto.CreateStepTypeRegistryRequestModel
}

// CreateStepTypeRegistryOutput defines the output for Create
type CreateStepTypeRegistryOutput struct {
	Status int
	ETag   string `header:"ETag" doc:"ETag of the step type as created"`
	Body   dto.StepTypeRegistryDetailResponseModel
}

// Create handles POST /organizations/{org_id}/step-type-registry
func (h *StepTypeRegistryHandler) Create(ctx context.Context, input *CreateStepTypeRegistryInput) (*CreateStepTypeRegistryOutput, error) {
	_, err := middleware.RequireAuth(ctx)
	if err != nil {
		return nil, middleware.ConvertToHumaError(err)
	}

	registry, etag, err := h.service.Create(ctx, input.OrgID, input.Body, input.DryRun.Enabled)
	if err != nil {
		return nil, huma.Error400BadRequest(err.Error())
	}

	return &CreateStepTypeRegistryOutput{Status: 201, ETag: precondition.Header(etag), Body: *registry}, nil
}

// UpdateStepTypeRegistryInput defines the input for Update
type UpdateStepTypeRegistryInput struct {
	precondition.IfMatch
	precondition.DryRun
	OrgID uuid.UUID `path:"org_id" doc:"Organization ID"`
	ID    uuid.UUID `path:"step_type_registry_id" doc:"Step Type Registry ID"`
	Body  dto.UpdateStepTypeRegistryRequestModel
}

// UpdateStepTypeRegistryOutput defines the output for Update
type UpdateStepTypeRegistryOutput struct {
	ETag string `header:"ETag" doc:"ETag of the step type as saved"`
	Body dto.StepTypeRegistryDetailResponseModel
}

// Update handles PUT /organizations/{org_id}/step-type-registry/{step_type_registry_id}
func (h *StepTypeRegistryHandler) Update(ctx context.Context, input *UpdateStepTypeRegistryInput) (*UpdateStepTypeRegistryOutput, error) {
	_, err := middleware.RequireAuth(ctx)
	if err != nil {
		return nil, middleware.ConvertToHumaError(err)
	}

	registry, etag, err := h.service.Update(ctx, input.ID, input.OrgID, input.Body, input.IfMatch.Value, input.DryRun.Enabled)
	switch {
	case errors.Is(err, precondition.ErrStale):
		return nil, precondition.StaleError(err)
	case ent.IsNotFound(err):
		return nil, huma.Error404NotFound("step type registry not found")
	case err != nil:
		return nil, huma.Error400BadRequest(err.Error())
	}

	return &UpdateStepTypeRegistryOutput{ETag: precondition.Header(etag), Body: *registry}, nil
}

// DeleteStepTypeRegistryInput defines the input for Delete
type DeleteStepTypeRegistryInput struct {
	precondition.IfMatch
	precondition.DryRun
	OrgID uuid.UUID `path:"org_id" doc:"Organization ID"`
	ID    uuid.UUID `path:"step_type_registry_id" doc:"Step Type Registry ID"`
}

// DeleteStepTypeRegistryOutput defines the output for Delete
type DeleteStepTypeRegistryOutput struct {
	Status int
}

// Delete handles DELETE /organizations/{org_id}/step-type-registry/{step_type_registry_id}
func (h *StepTypeRegistryHandler) Delete(ctx context.Context, input *DeleteStepTypeRegistryInput) (*DeleteStepTypeRegistryOutput, error) {
	_, err := middleware.RequireAuth(ctx)
	if err != nil {
		return nil, middleware.ConvertToHumaError(err)
	}

	err = h.service.Delete(ctx, input.ID, input.OrgID, input.IfMatch.Value, input.DryRun.Enabled)
	if errors.Is(err, precondition.ErrStale) {
		return nil, precondition.StaleError(err)
	}
	if err != nil {
		return nil, huma.Error404NotFound("step type registry not found")
	}

	return &DeleteStepTypeRegistryOutput{Status: http.StatusNoContent}, nil
}

// RegisterRoutes registers all step type registry routes with the API
func (h *StepTypeRegistryHandler) RegisterRoutes(api huma.API) {
	huma.Register(api, huma.Operation{
		OperationID: "list-step-type-registries",
		Method:      http.MethodGet,
		Path:        "/organizations/{org_id}/step-type-registry",
		Summary:     "List all step type registry entries",
		Tags:        []string{"Step Type Registry"},
		Security: []map[string][]string{
			{"bearerAuth": {}},
			{"apiKeyAuth": {}},
		},
	}, h.GetAll)

	huma.Register(api, huma.Operation{
		OperationID: "get-step-type-registry",
		Method:      http.MethodGet,
		Path:        "/organizations/{org_id}/step-type-registry/{step_type_registry_id}",
		Summary:     "Get step type registry entry by ID",
		Tags:        []string{"Step Type Registry"},
		Security: []map[string][]string{
			{"bearerAuth": {}},
			{"apiKeyAuth": {}},
		},
	}, h.GetByPublicID)

	huma.Register(api, huma.Operation{
		OperationID:   "create-step-type-registry",
		Method:        http.MethodPost,
		Path:          "/organizations/{org_id}/step-type-registry",
		Summary:       "Create a new step type registry entry",
		DefaultStatus: http.StatusCreated,
		Tags:          []string{"Step Type Registry"},
		Security: []map[string][]string{
			{"bearerAuth": {}},
			{"apiKeyAuth": {}},
		},
	}, h.Create)

	huma.Register(api, huma.Operation{
		OperationID: "update-step-type-registry",
		Method:      http.MethodPut,
		Path:        "/organizations/{org_id}/step-type-registry/{step_type_registry_id}",
		Summary:     "Update a step type registry entry",
		Tags:        []string{"Step Type Registry"},
		Errors:      append([]int{http.StatusBadRequest, http.StatusNotFound}, precondition.WriteErrors...),
		Security: []map[string][]string{
			{"bearerAuth": {}},
			{"apiKeyAuth": {}},
		},
	}, h.Update)

	huma.Register(api, huma.Operation{
		OperationID: "delete-step-type-registry",
		Method:      http.MethodDelete,
		Path:        "/organizations/{org_id}/step-type-registry/{step_type_registry_id}",
		Summary:     "Delete a step type registry entry",
		Tags:        []string{"Step Type Registry"},
		Errors:      append([]int{http.StatusNotFound}, precondition.WriteErrors...),
		Security: []map[string][]string{
			{"bearerAuth": {}},
			{"apiKeyAuth": {}},
		},
	}, h.Delete)
}
