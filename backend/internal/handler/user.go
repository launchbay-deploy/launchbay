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

// UserHandler handles HTTP requests for users
type UserHandler struct {
	service service.UserService
}

// NewUserHandler creates a new user handler
func NewUserHandler(service service.UserService) *UserHandler {
	return &UserHandler{
		service: service,
	}
}

// GetAllUsersInput defines the input for GetAll
type GetAllUsersInput struct {
	OrgID uuid.UUID `path:"org_id" doc:"Organization ID"`
}

// GetAllUsersOutput defines the output for GetAll
type GetAllUsersOutput struct {
	Body []dto.UserListResponseModel
}

// GetAll handles GET /organizations/{org_id}/users
func (h *UserHandler) GetAll(ctx context.Context, input *GetAllUsersInput) (*GetAllUsersOutput, error) {
	_, err := middleware.RequireAuth(ctx)
	if err != nil {
		return nil, middleware.ConvertToHumaError(err)
	}

	users, err := h.service.GetAllByOrganizationPublicID(ctx, input.OrgID)
	if err != nil {
		return nil, huma.Error404NotFound("organization not found")
	}

	return &GetAllUsersOutput{Body: users}, nil
}

// GetUserByIDInput defines the input for GetByPublicID
type GetUserByIDInput struct {
	OrgID uuid.UUID `path:"org_id" doc:"Organization ID"`
	ID    uuid.UUID `path:"user_id" doc:"User ID"`
}

// GetUserByIDOutput defines the output for GetByPublicID
type GetUserByIDOutput struct {
	Body dto.UserDetailResponseModel
}

// GetByPublicID handles GET /organizations/{org_id}/users/{id}
func (h *UserHandler) GetByPublicID(ctx context.Context, input *GetUserByIDInput) (*GetUserByIDOutput, error) {
	_, err := middleware.RequireAuth(ctx)
	if err != nil {
		return nil, middleware.ConvertToHumaError(err)
	}

	user, err := h.service.GetByPublicID(ctx, input.ID, input.OrgID)
	if err != nil {
		return nil, huma.Error404NotFound("user not found")
	}

	return &GetUserByIDOutput{Body: *user}, nil
}

// CreateUserInput defines the input for Create
type CreateUserInput struct {
	OrgID uuid.UUID `path:"org_id" doc:"Organization ID"`
	Body  dto.CreateUserRequestModel
}

// CreateUserOutput defines the output for Create
type CreateUserOutput struct {
	Status int
	Body   dto.UserDetailResponseModel
}

// Create handles POST /organizations/{org_id}/users
func (h *UserHandler) Create(ctx context.Context, input *CreateUserInput) (*CreateUserOutput, error) {
	_, err := middleware.RequireAuth(ctx)
	if err != nil {
		return nil, middleware.ConvertToHumaError(err)
	}

	user, err := h.service.Create(ctx, input.OrgID, input.Body)
	if err != nil {
		if apperrors.IsValidationError(err) {
			return nil, huma.Error422UnprocessableEntity(err.Error())
		}
		return nil, middleware.ConvertToHumaError(err)
	}

	return &CreateUserOutput{Status: 201, Body: *user}, nil
}

// UpdateUserInput defines the input for Update
type UpdateUserInput struct {
	OrgID uuid.UUID `path:"org_id" doc:"Organization ID"`
	ID    uuid.UUID `path:"user_id" doc:"User ID"`
	Body  dto.UpdateUserRequestModel
}

// UpdateUserOutput defines the output for Update
type UpdateUserOutput struct {
	Body dto.UserDetailResponseModel
}

// Update handles PUT /organizations/{org_id}/users/{id}
func (h *UserHandler) Update(ctx context.Context, input *UpdateUserInput) (*UpdateUserOutput, error) {
	_, err := middleware.RequireAuth(ctx)
	if err != nil {
		return nil, middleware.ConvertToHumaError(err)
	}

	user, err := h.service.Update(ctx, input.ID, input.OrgID, input.Body)
	if err != nil {
		var appErr *apperrors.AppError
		switch {
		case apperrors.IsValidationError(err):
			return nil, huma.Error422UnprocessableEntity(err.Error())
		case apperrors.As(err, &appErr):
			return nil, middleware.ConvertToHumaError(err)
		}
		return nil, huma.Error404NotFound("user not found")
	}

	return &UpdateUserOutput{Body: *user}, nil
}

// DeleteUserInput defines the input for Delete
type DeleteUserInput struct {
	OrgID uuid.UUID `path:"org_id" doc:"Organization ID"`
	ID    uuid.UUID `path:"user_id" doc:"User ID"`
}

// DeleteUserOutput defines the output for Delete
type DeleteUserOutput struct {
	Status int
}

// Delete handles DELETE /organizations/{org_id}/users/{id}
func (h *UserHandler) Delete(ctx context.Context, input *DeleteUserInput) (*DeleteUserOutput, error) {
	_, err := middleware.RequireAuth(ctx)
	if err != nil {
		return nil, middleware.ConvertToHumaError(err)
	}

	err = h.service.Delete(ctx, input.ID, input.OrgID)
	if err != nil {
		return nil, huma.Error404NotFound("user not found")
	}

	return &DeleteUserOutput{Status: http.StatusNoContent}, nil
}

// RegisterRoutes registers the user routes with the API
func (h *UserHandler) RegisterRoutes(api huma.API) {
	huma.Register(api, huma.Operation{
		OperationID: "list-users",
		Method:      http.MethodGet,
		Path:        "/organizations/{org_id}/users",
		Summary:     "List all users for an organization",
		Tags:        []string{"Users"},
		Security: []map[string][]string{
			{"bearerAuth": {}},
			{"apiKeyAuth": {}},
		},
	}, h.GetAll)

	huma.Register(api, huma.Operation{
		OperationID: "get-user",
		Method:      http.MethodGet,
		Path:        "/organizations/{org_id}/users/{user_id}",
		Summary:     "Get user by ID",
		Tags:        []string{"Users"},
		Security: []map[string][]string{
			{"bearerAuth": {}},
			{"apiKeyAuth": {}},
		},
	}, h.GetByPublicID)

	huma.Register(api, huma.Operation{
		OperationID: "create-user",
		Method:      http.MethodPost,
		Path:        "/organizations/{org_id}/users",
		Summary:     "Create a new user",
		Tags:        []string{"Users"},
		Security: []map[string][]string{
			{"bearerAuth": {}},
			{"apiKeyAuth": {}},
		},
	}, h.Create)

	huma.Register(api, huma.Operation{
		OperationID: "update-user",
		Method:      http.MethodPut,
		Path:        "/organizations/{org_id}/users/{user_id}",
		Summary:     "Update a user",
		Tags:        []string{"Users"},
		Security: []map[string][]string{
			{"bearerAuth": {}},
			{"apiKeyAuth": {}},
		},
	}, h.Update)

	huma.Register(api, huma.Operation{
		OperationID: "delete-user",
		Method:      http.MethodDelete,
		Path:        "/organizations/{org_id}/users/{user_id}",
		Summary:     "Delete a user",
		Tags:        []string{"Users"},
		Security: []map[string][]string{
			{"bearerAuth": {}},
			{"apiKeyAuth": {}},
		},
	}, h.Delete)
}
