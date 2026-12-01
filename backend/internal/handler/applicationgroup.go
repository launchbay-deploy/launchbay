package handler

import (
	"context"
	"launchbay/internal/dto"
	"launchbay/internal/middleware"
	"launchbay/internal/service"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"
)

// ApplicationGroupHandler handles HTTP requests for application groups
type ApplicationGroupHandler struct {
	service service.ApplicationGroupService
}

// NewApplicationGroupHandler creates a new application group handler
func NewApplicationGroupHandler(service service.ApplicationGroupService) *ApplicationGroupHandler {
	return &ApplicationGroupHandler{
		service: service,
	}
}

// GetAllApplicationGroupsInput defines the input for GetAll
type GetAllApplicationGroupsInput struct {
	OrgID uuid.UUID `path:"org_id" doc:"Organization ID"`
}

// GetAllApplicationGroupsOutput defines the output for GetAll
type GetAllApplicationGroupsOutput struct {
	Body []dto.ApplicationGroupListResponseModel
}

// GetAll handles GET /organizations/{org_id}/application-groups
func (h *ApplicationGroupHandler) GetAll(ctx context.Context, input *GetAllApplicationGroupsInput) (*GetAllApplicationGroupsOutput, error) {
	_, err := middleware.RequireAuth(ctx)
	if err != nil {
		return nil, middleware.ConvertToHumaError(err)
	}

	groups, err := h.service.GetAllByOrganizationPublicID(ctx, input.OrgID)
	if err != nil {
		return nil, huma.Error404NotFound("organization not found")
	}

	return &GetAllApplicationGroupsOutput{Body: groups}, nil
}

// GetApplicationGroupByIDInput defines the input for GetByPublicID
type GetApplicationGroupByIDInput struct {
	OrgID uuid.UUID `path:"org_id" doc:"Organization ID"`
	ID    uuid.UUID `path:"application_group_id" doc:"Application Group ID"`
}

// GetApplicationGroupByIDOutput defines the output for GetByPublicID
type GetApplicationGroupByIDOutput struct {
	Body dto.ApplicationGroupDetailResponseModel
}

// GetByPublicID handles GET /organizations/{org_id}/application-groups/{id}
func (h *ApplicationGroupHandler) GetByPublicID(ctx context.Context, input *GetApplicationGroupByIDInput) (*GetApplicationGroupByIDOutput, error) {
	_, err := middleware.RequireAuth(ctx)
	if err != nil {
		return nil, middleware.ConvertToHumaError(err)
	}

	group, err := h.service.GetByPublicID(ctx, input.ID, input.OrgID)
	if err != nil {
		return nil, huma.Error404NotFound("application group not found")
	}

	return &GetApplicationGroupByIDOutput{Body: *group}, nil
}

// CreateApplicationGroupInput defines the input for Create
type CreateApplicationGroupInput struct {
	OrgID uuid.UUID `path:"org_id" doc:"Organization ID"`
	Body  dto.CreateApplicationGroupRequestModel
}

// CreateApplicationGroupOutput defines the output for Create
type CreateApplicationGroupOutput struct {
	Status int
	Body   dto.ApplicationGroupDetailResponseModel
}

// Create handles POST /organizations/{org_id}/application-groups
func (h *ApplicationGroupHandler) Create(ctx context.Context, input *CreateApplicationGroupInput) (*CreateApplicationGroupOutput, error) {
	_, err := middleware.RequireAuth(ctx)
	if err != nil {
		return nil, middleware.ConvertToHumaError(err)
	}

	group, err := h.service.Create(ctx, input.OrgID, input.Body)
	if err != nil {
		return nil, err
	}

	return &CreateApplicationGroupOutput{Status: 201, Body: *group}, nil
}

// UpdateApplicationGroupInput defines the input for Update
type UpdateApplicationGroupInput struct {
	OrgID uuid.UUID `path:"org_id" doc:"Organization ID"`
	ID    uuid.UUID `path:"application_group_id" doc:"Application Group ID"`
	Body  dto.UpdateApplicationGroupRequestModel
}

// UpdateApplicationGroupOutput defines the output for Update
type UpdateApplicationGroupOutput struct {
	Body dto.ApplicationGroupDetailResponseModel
}

// Update handles PUT /organizations/{org_id}/application-groups/{id}
func (h *ApplicationGroupHandler) Update(ctx context.Context, input *UpdateApplicationGroupInput) (*UpdateApplicationGroupOutput, error) {
	_, err := middleware.RequireAuth(ctx)
	if err != nil {
		return nil, middleware.ConvertToHumaError(err)
	}

	group, err := h.service.Update(ctx, input.ID, input.OrgID, input.Body)
	if err != nil {
		return nil, huma.Error404NotFound("application group not found")
	}

	return &UpdateApplicationGroupOutput{Body: *group}, nil
}

// DeleteApplicationGroupInput defines the input for Delete
type DeleteApplicationGroupInput struct {
	OrgID uuid.UUID `path:"org_id" doc:"Organization ID"`
	ID    uuid.UUID `path:"application_group_id" doc:"Application Group ID"`
}

// DeleteApplicationGroupOutput defines the output for Delete
type DeleteApplicationGroupOutput struct {
	Status int
}

// Delete handles DELETE /organizations/{org_id}/application-groups/{id}
func (h *ApplicationGroupHandler) Delete(ctx context.Context, input *DeleteApplicationGroupInput) (*DeleteApplicationGroupOutput, error) {
	_, err := middleware.RequireAuth(ctx)
	if err != nil {
		return nil, middleware.ConvertToHumaError(err)
	}

	err = h.service.Delete(ctx, input.ID, input.OrgID)
	if err != nil {
		return nil, huma.Error404NotFound("application group not found")
	}

	return &DeleteApplicationGroupOutput{Status: http.StatusNoContent}, nil
}

// RegisterRoutes registers the application group routes with the API
func (h *ApplicationGroupHandler) RegisterRoutes(api huma.API) {
	huma.Register(api, huma.Operation{
		OperationID: "list-application-groups",
		Method:      http.MethodGet,
		Path:        "/organizations/{org_id}/application-groups",
		Summary:     "List all application groups for an organization",
		Tags:        []string{"Application Groups"},
		Security: []map[string][]string{
			{"bearerAuth": {}},
			{"apiKeyAuth": {}},
		},
	}, h.GetAll)

	huma.Register(api, huma.Operation{
		OperationID: "get-application-group",
		Method:      http.MethodGet,
		Path:        "/organizations/{org_id}/application-groups/{application_group_id}",
		Summary:     "Get application group by ID",
		Tags:        []string{"Application Groups"},
		Security: []map[string][]string{
			{"bearerAuth": {}},
			{"apiKeyAuth": {}},
		},
	}, h.GetByPublicID)

	huma.Register(api, huma.Operation{
		OperationID:   "create-application-group",
		Method:        http.MethodPost,
		Path:          "/organizations/{org_id}/application-groups",
		Summary:       "Create a new application group",
		DefaultStatus: http.StatusCreated,
		Tags:          []string{"Application Groups"},
		Security: []map[string][]string{
			{"bearerAuth": {}},
			{"apiKeyAuth": {}},
		},
	}, h.Create)

	huma.Register(api, huma.Operation{
		OperationID: "update-application-group",
		Method:      http.MethodPut,
		Path:        "/organizations/{org_id}/application-groups/{application_group_id}",
		Summary:     "Update an application group",
		Tags:        []string{"Application Groups"},
		Security: []map[string][]string{
			{"bearerAuth": {}},
			{"apiKeyAuth": {}},
		},
	}, h.Update)

	huma.Register(api, huma.Operation{
		OperationID: "delete-application-group",
		Method:      http.MethodDelete,
		Path:        "/organizations/{org_id}/application-groups/{application_group_id}",
		Summary:     "Delete an application group",
		Tags:        []string{"Application Groups"},
		Security: []map[string][]string{
			{"bearerAuth": {}},
			{"apiKeyAuth": {}},
		},
	}, h.Delete)
}
