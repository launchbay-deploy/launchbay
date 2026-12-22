package handler

import (
	"context"
	"net/http"

	"launchbay/internal/auth"
	"launchbay/internal/dto"
	apperrors "launchbay/internal/errors"
	"launchbay/internal/middleware"
	"launchbay/internal/service"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"
)

// DeployFreezeHandler handles HTTP requests for an application's deploy freezes
type DeployFreezeHandler struct {
	service service.DeployFreezeService
}

// NewDeployFreezeHandler creates a new deploy freeze handler
func NewDeployFreezeHandler(service service.DeployFreezeService) *DeployFreezeHandler {
	return &DeployFreezeHandler{service: service}
}

// ListDeployFreezesInput defines the input for List
type ListDeployFreezesInput struct {
	OrgID      uuid.UUID `path:"org_id" doc:"Organization ID"`
	AppGroupID uuid.UUID `path:"app_group_id" doc:"Application Group ID"`
	AppID      uuid.UUID `path:"application_id" doc:"Application ID"`
}

// ListDeployFreezesOutput defines the output for List
type ListDeployFreezesOutput struct {
	Body []dto.DeployFreezeListResponseModel
}

// List handles GET .../applications/{application_id}/deploy-freezes
func (h *DeployFreezeHandler) List(ctx context.Context, input *ListDeployFreezesInput) (*ListDeployFreezesOutput, error) {
	if _, err := middleware.RequireAuth(ctx); err != nil {
		return nil, middleware.ConvertToHumaError(err)
	}
	freezes, err := h.service.List(ctx, input.OrgID, input.AppGroupID, input.AppID)
	if err != nil {
		return nil, middleware.ConvertToHumaError(err)
	}
	return &ListDeployFreezesOutput{Body: freezes}, nil
}

// CreateDeployFreezeInput defines the input for Create
type CreateDeployFreezeInput struct {
	OrgID      uuid.UUID `path:"org_id" doc:"Organization ID"`
	AppGroupID uuid.UUID `path:"app_group_id" doc:"Application Group ID"`
	AppID      uuid.UUID `path:"application_id" doc:"Application ID"`
	Body       dto.CreateDeployFreezeRequestModel
}

// CreateDeployFreezeOutput defines the output for Create
type CreateDeployFreezeOutput struct {
	Body dto.DeployFreezeDetailResponseModel
}

// Create handles POST .../applications/{application_id}/deploy-freezes
func (h *DeployFreezeHandler) Create(ctx context.Context, input *CreateDeployFreezeInput) (*CreateDeployFreezeOutput, error) {
	authCtx, err := middleware.RequireAuth(ctx)
	if err != nil {
		return nil, middleware.ConvertToHumaError(err)
	}
	// Who created it, as it is shown: as for who stopped a rollout.
	by := "API key " + authCtx.APIKeyPrefix
	if authCtx.AuthType == auth.AuthTypeUser {
		by = authCtx.Username
	}
	created, err := h.service.Create(ctx, input.OrgID, input.AppGroupID, input.AppID, input.Body, by)
	if apperrors.IsValidationError(err) {
		return nil, huma.Error400BadRequest(err.Error())
	}
	if err != nil {
		return nil, middleware.ConvertToHumaError(err)
	}
	return &CreateDeployFreezeOutput{Body: *created}, nil
}

// LiftDeployFreezeInput defines the input for Lift
type LiftDeployFreezeInput struct {
	OrgID          uuid.UUID `path:"org_id" doc:"Organization ID"`
	AppGroupID     uuid.UUID `path:"app_group_id" doc:"Application Group ID"`
	AppID          uuid.UUID `path:"application_id" doc:"Application ID"`
	DeployFreezeID uuid.UUID `path:"deploy_freeze_id" doc:"Deploy freeze ID"`
}

// Lift handles DELETE .../applications/{application_id}/deploy-freezes/{deploy_freeze_id}
func (h *DeployFreezeHandler) Lift(ctx context.Context, input *LiftDeployFreezeInput) (*struct{}, error) {
	if _, err := middleware.RequireAuth(ctx); err != nil {
		return nil, middleware.ConvertToHumaError(err)
	}
	if _, err := h.service.Lift(ctx, input.OrgID, input.AppGroupID, input.AppID, input.DeployFreezeID); err != nil {
		return nil, middleware.ConvertToHumaError(err)
	}
	return nil, nil
}

// RegisterRoutes registers all deploy freeze routes with the API
func (h *DeployFreezeHandler) RegisterRoutes(api huma.API) {
	const base = "/organizations/{org_id}/application-groups/{app_group_id}/applications/{application_id}/deploy-freezes"
	security := []map[string][]string{
		{"bearerAuth": {}},
		{"apiKeyAuth": {}},
	}

	huma.Register(api, huma.Operation{
		OperationID: "list-deploy-freezes",
		Method:      http.MethodGet,
		Path:        base,
		Summary:     "List an application's deploy freezes, oldest first",
		Tags:        []string{"Deploy Freezes"},
		Security:    security,
	}, h.List)

	huma.Register(api, huma.Operation{
		OperationID:   "create-deploy-freeze",
		Method:        http.MethodPost,
		Path:          base,
		Summary:       "Freeze some of an application's deploy targets",
		Description:   "While the freeze exists, every deploy to a deploy target it covers is refused, forced or not, and so is every rollout naming one. Deploys already created are left alone. A rollout under way has its deploy to a frozen target refused when that target's turn comes, and its on-failure setting decides what follows. A freeze is not edited: lift it and create another.",
		Tags:          []string{"Deploy Freezes"},
		Security:      security,
		DefaultStatus: http.StatusCreated,
	}, h.Create)

	huma.Register(api, huma.Operation{
		OperationID:   "lift-deploy-freeze",
		Method:        http.MethodDelete,
		Path:          base + "/{deploy_freeze_id}",
		Summary:       "Lift a deploy freeze",
		Description:   "Deletes the freeze. Its deploy targets can be deployed to again, unless another freeze also covers them.",
		Tags:          []string{"Deploy Freezes"},
		Security:      security,
		DefaultStatus: http.StatusNoContent,
	}, h.Lift)
}
