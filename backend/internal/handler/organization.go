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

// OrganizationHandler handles HTTP requests for organizations
type OrganizationHandler struct {
	service service.OrganizationService
}

// NewOrganizationHandler creates a new organization handler
func NewOrganizationHandler(service service.OrganizationService) *OrganizationHandler {
	return &OrganizationHandler{
		service: service,
	}
}

// GetAllInput defines the input for GetAll
type GetAllInput struct{}

// GetAllOutput defines the output for GetAll
type GetAllOutput struct {
	Body []dto.OrganizationListResponseModel
}

// GetAll handles GET /organizations
func (h *OrganizationHandler) GetAll(ctx context.Context, input *GetAllInput) (*GetAllOutput, error) {
	_, err := middleware.RequireAuth(ctx)
	if err != nil {
		return nil, middleware.ConvertToHumaError(err)
	}

	orgs, err := h.service.GetAll(ctx)
	if err != nil {
		return nil, middleware.ConvertToHumaError(err)
	}

	return &GetAllOutput{Body: h.onlyCallersOrg(ctx, orgs)}, nil
}

// onlyCallersOrg narrows a list of organizations to the one the caller belongs
// to. Listing routes carry no organization in their path, so OrgScopeMiddleware
// cannot cover them; without this filter they disclose every tenant's
// organization ID, which is the identifier the rest of the API is keyed on.
func (h *OrganizationHandler) onlyCallersOrg(ctx context.Context, orgs []dto.OrganizationListResponseModel) []dto.OrganizationListResponseModel {
	authCtx := middleware.OptionalAuth(ctx)
	if authCtx == nil || !authCtx.IsAuthenticated {
		return []dto.OrganizationListResponseModel{}
	}

	filtered := make([]dto.OrganizationListResponseModel, 0, 1)
	for _, org := range orgs {
		if org.ID == authCtx.OrganizationID {
			filtered = append(filtered, org)
		}
	}

	return filtered
}

// GetByPublicIDInput defines the input for GetByPublicID
type GetByPublicIDInput struct {
	ID uuid.UUID `path:"organization_id" doc:"Organization ID"`
}

// GetByPublicIDOutput defines the output for GetByPublicID
type GetByPublicIDOutput struct {
	Body dto.OrganizationDetailResponseModel
}

// GetByPublicID handles GET /organizations/{id}
func (h *OrganizationHandler) GetByPublicID(ctx context.Context, input *GetByPublicIDInput) (*GetByPublicIDOutput, error) {
	_, err := middleware.RequireAuth(ctx)
	if err != nil {
		return nil, middleware.ConvertToHumaError(err)
	}

	org, err := h.service.GetByPublicID(ctx, input.ID)
	if err != nil {
		return nil, huma.Error404NotFound("organization not found")
	}

	return &GetByPublicIDOutput{Body: *org}, nil
}

// CreateInput defines the input for Create
type CreateInput struct {
	Body dto.CreateOrganizationRequestModel
}

// CreateOutput defines the output for Create
type CreateOutput struct {
	Status int
	Body   dto.OrganizationDetailResponseModel
}

// Create handles POST /organizations
func (h *OrganizationHandler) Create(ctx context.Context, input *CreateInput) (*CreateOutput, error) {
	_, err := middleware.RequireAuth(ctx)
	if err != nil {
		return nil, middleware.ConvertToHumaError(err)
	}

	org, err := h.service.Create(ctx, input.Body)
	if err != nil {
		return nil, err
	}

	return &CreateOutput{Status: 201, Body: *org}, nil
}

// UpdateInput defines the input for Update
type UpdateInput struct {
	ID   uuid.UUID `path:"organization_id" doc:"Organization ID"`
	Body dto.UpdateOrganizationRequestModel
}

// UpdateOutput defines the output for Update
type UpdateOutput struct {
	Body dto.OrganizationDetailResponseModel
}

// Update handles PUT /organizations/{id}
func (h *OrganizationHandler) Update(ctx context.Context, input *UpdateInput) (*UpdateOutput, error) {
	_, err := middleware.RequireAuth(ctx)
	if err != nil {
		return nil, middleware.ConvertToHumaError(err)
	}

	org, err := h.service.Update(ctx, input.ID, input.Body)
	if err != nil {
		// A rejected rename is the caller's mistake, not a missing organization,
		// and the reason is the useful part of the response.
		if apperrors.IsValidationError(err) {
			return nil, huma.Error422UnprocessableEntity(err.Error())
		}
		return nil, huma.Error404NotFound("organization not found")
	}

	return &UpdateOutput{Body: *org}, nil
}

// DeleteInput defines the input for Delete
type DeleteInput struct {
	ID uuid.UUID `path:"organization_id" doc:"Organization ID"`
}

// DeleteOutput defines the output for Delete
type DeleteOutput struct {
	Status int
}

// Delete handles DELETE /organizations/{id}
func (h *OrganizationHandler) Delete(ctx context.Context, input *DeleteInput) (*DeleteOutput, error) {
	_, err := middleware.RequireAuth(ctx)
	if err != nil {
		return nil, middleware.ConvertToHumaError(err)
	}

	err = h.service.Delete(ctx, input.ID)
	if err != nil {
		return nil, huma.Error404NotFound("organization not found")
	}

	return &DeleteOutput{Status: http.StatusNoContent}, nil
}

// GetMeInput defines the input for GetMe
type GetMeInput struct{}

// GetMeOutput defines the output for GetMe
type GetMeOutput struct {
	Body dto.MeResponseModel
}

// GetMe handles GET /me - returns all organizations for the current user
func (h *OrganizationHandler) GetMe(ctx context.Context, input *GetMeInput) (*GetMeOutput, error) {
	_, err := middleware.RequireUser(ctx)
	if err != nil {
		return nil, middleware.ConvertToHumaError(err)
	}

	orgs, err := h.service.GetAll(ctx)
	if err != nil {
		return nil, middleware.ConvertToHumaError(err)
	}

	return &GetMeOutput{
		Body: dto.MeResponseModel{
			Organizations: h.onlyCallersOrg(ctx, orgs),
		},
	}, nil
}

// RegisterRoutes registers the organization routes with the API

// RegisterRoutes TODO: Move the "me" endpoint to a separate handler later
func (h *OrganizationHandler) RegisterRoutes(api huma.API) {
	huma.Register(api, huma.Operation{
		OperationID: "get-my-orgs",
		Method:      http.MethodGet,
		Path:        "/myorgs",
		Summary:     "Get current user's organizations",
		Tags:        []string{"Organizations"},
		Security: []map[string][]string{
			{"bearerAuth": {}},
		},
	}, h.GetMe)

	huma.Register(api, huma.Operation{
		OperationID: "list-organizations",
		Method:      http.MethodGet,
		Path:        "/organizations",
		Summary:     "List all organizations",
		Tags:        []string{"Organizations"},
		Security: []map[string][]string{
			{"bearerAuth": {}},
			{"apiKeyAuth": {}},
		},
	}, h.GetAll)

	huma.Register(api, huma.Operation{
		OperationID: "get-organization",
		Method:      http.MethodGet,
		Path:        "/organizations/{organization_id}",
		Summary:     "Get organization by ID",
		Tags:        []string{"Organizations"},
		Security: []map[string][]string{
			{"bearerAuth": {}},
			{"apiKeyAuth": {}},
		},
	}, h.GetByPublicID)

	huma.Register(api, huma.Operation{
		OperationID: "update-organization",
		Method:      http.MethodPut,
		Path:        "/organizations/{organization_id}",
		Summary:     "Update an organization",
		Tags:        []string{"Organizations"},
		Security: []map[string][]string{
			{"bearerAuth": {}},
			{"apiKeyAuth": {}},
		},
	}, h.Update)

	huma.Register(api, huma.Operation{
		OperationID: "delete-organization",
		Method:      http.MethodDelete,
		Path:        "/organizations/{organization_id}",
		Summary:     "Delete an organization",
		Tags:        []string{"Organizations"},
		Security: []map[string][]string{
			{"bearerAuth": {}},
			{"apiKeyAuth": {}},
		},
	}, h.Delete)
}
