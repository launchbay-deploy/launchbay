package handler

import (
	"context"
	"launchbay/internal/auth"
	"launchbay/internal/dto"
	"launchbay/internal/middleware"
	"launchbay/internal/service"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"
)

// DeployHandler handles HTTP requests for deploys
type DeployHandler struct {
	service service.DeployService
}

// NewDeployHandler creates a new deploy handler
func NewDeployHandler(service service.DeployService) *DeployHandler {
	return &DeployHandler{service: service}
}

// GetAllDeploysInput defines the input for GetAll
type GetAllDeploysInput struct {
	OrgID         uuid.UUID `path:"org_id" doc:"Organization ID"`
	AppGroupID    uuid.UUID `path:"app_group_id" doc:"Application Group ID"`
	AppID         uuid.UUID `path:"application_id" doc:"Application ID"`
	Status        string    `query:"status" doc:"Filter by deploy status (pending, accepted, running, success, failure, cancelling, cancelled)"`
	VersionFilter string    `query:"version" doc:"Filter deploys by version prefix (e.g., '1.1' matches deploys of '1.1.0', '1.1.1')"`
	Limit         int       `query:"limit" default:"100" minimum:"1" maximum:"500" doc:"Maximum number of items to return (default: 100, max: 500)"`
	Offset        int       `query:"offset" default:"0" minimum:"0" doc:"Number of items to skip (default: 0)"`
}

// DeployPaginatedResponseBody defines the paginated response body for deploys
type DeployPaginatedResponseBody struct {
	Data       []dto.DeployListResponseModel `json:"data"`
	Pagination dto.PaginationMeta            `json:"pagination"`
}

// GetAllDeploysOutput defines the output for GetAll
type GetAllDeploysOutput struct {
	Body DeployPaginatedResponseBody
}

// GetAll handles GET /organizations/{org_id}/application-groups/{app_group_id}/applications/{application_id}/deploys
func (h *DeployHandler) GetAll(ctx context.Context, input *GetAllDeploysInput) (*GetAllDeploysOutput, error) {
	_, err := middleware.RequireAuth(ctx)
	if err != nil {
		return nil, middleware.ConvertToHumaError(err)
	}

	params := service.DeployQueryParams{
		Status:        input.Status,
		VersionFilter: input.VersionFilter,
		Limit:         input.Limit,
		Offset:        input.Offset,
	}

	result, err := h.service.GetAllByApplicationPublicIDPaginated(ctx, input.OrgID, input.AppGroupID, input.AppID, params)
	if err != nil {
		return nil, huma.Error404NotFound("application not found")
	}

	return &GetAllDeploysOutput{
		Body: DeployPaginatedResponseBody{
			Data:       result.Data,
			Pagination: result.Pagination,
		},
	}, nil
}

// GetDeployByIDInput defines the input for GetByPublicID
type GetDeployByIDInput struct {
	OrgID      uuid.UUID `path:"org_id" doc:"Organization ID"`
	AppGroupID uuid.UUID `path:"app_group_id" doc:"Application Group ID"`
	AppID      uuid.UUID `path:"application_id" doc:"Application ID"`
	DeployID   uuid.UUID `path:"deploy_id" doc:"Deploy ID"`
}

// GetDeployByIDOutput defines the output for GetByPublicID
type GetDeployByIDOutput struct {
	Body dto.DeployDetailResponseModel
}

// GetByPublicID handles GET /organizations/{org_id}/application-groups/{app_group_id}/applications/{application_id}/deploys/{deploy_id}
func (h *DeployHandler) GetByPublicID(ctx context.Context, input *GetDeployByIDInput) (*GetDeployByIDOutput, error) {
	_, err := middleware.RequireAuth(ctx)
	if err != nil {
		return nil, middleware.ConvertToHumaError(err)
	}

	deploy, err := h.service.GetByPublicID(ctx, input.DeployID, input.OrgID, input.AppGroupID, input.AppID)
	if err != nil {
		return nil, huma.Error404NotFound("deploy not found")
	}

	return &GetDeployByIDOutput{Body: *deploy}, nil
}

// CreateDeployInput defines the input for Create
type CreateDeployInput struct {
	OrgID      uuid.UUID `path:"org_id" doc:"Organization ID"`
	AppGroupID uuid.UUID `path:"app_group_id" doc:"Application Group ID"`
	AppID      uuid.UUID `path:"application_id" doc:"Application ID"`
	Preflight  bool      `query:"preflight" default:"false" doc:"If true, perform preflight validation without creating the deploy"`
	Body       dto.CreateDeployRequestModel
}

// CreateDeployOutput defines the output for Create
type CreateDeployOutput struct {
	Status int
	Body   struct {
		Deploy    *dto.DeployDetailResponseModel    `json:"deploy,omitempty"`
		Preflight *dto.DeployPreflightResponseModel `json:"preflight,omitempty"`
	}
}

// Create handles POST /organizations/{org_id}/application-groups/{app_group_id}/applications/{application_id}/deploys
func (h *DeployHandler) Create(ctx context.Context, input *CreateDeployInput) (*CreateDeployOutput, error) {
	authCtx, err := middleware.RequireAuth(ctx)
	if err != nil {
		return nil, middleware.ConvertToHumaError(err)
	}

	// A user started the deploy, unless it came in with an API key.
	var origin service.DeployOrigin
	if authCtx.AuthType == auth.AuthTypeUser {
		origin.UserID = &authCtx.UserID
	} else {
		origin.APIKeyPrefix = authCtx.APIKeyPrefix
	}

	output := &CreateDeployOutput{}

	// If preflight mode, validate without creating
	if input.Preflight {
		preflight, err := h.service.Preflight(ctx, input.OrgID, input.AppGroupID, input.AppID, input.Body)
		if err != nil {
			return nil, huma.Error400BadRequest(err.Error())
		}
		output.Status = http.StatusOK
		output.Body.Preflight = preflight
		return output, nil
	}

	// Normal creation flow
	deploy, err := h.service.Create(ctx, input.OrgID, input.AppGroupID, input.AppID, input.Body, origin)
	if err != nil {
		return nil, huma.Error400BadRequest(err.Error())
	}

	output.Status = http.StatusCreated
	output.Body.Deploy = deploy
	return output, nil
}

// UpdateDeployInput defines the input for Update
type UpdateDeployInput struct {
	OrgID      uuid.UUID `path:"org_id" doc:"Organization ID"`
	AppGroupID uuid.UUID `path:"app_group_id" doc:"Application Group ID"`
	AppID      uuid.UUID `path:"application_id" doc:"Application ID"`
	DeployID   uuid.UUID `path:"deploy_id" doc:"Deploy ID"`
	Body       dto.UpdateDeployRequestModel
}

// UpdateDeployOutput defines the output for Update
type UpdateDeployOutput struct {
	Body dto.DeployDetailResponseModel
}

// Update handles PUT /organizations/{org_id}/application-groups/{app_group_id}/applications/{application_id}/deploys/{deploy_id}
func (h *DeployHandler) Update(ctx context.Context, input *UpdateDeployInput) (*UpdateDeployOutput, error) {
	_, err := middleware.RequireAuth(ctx)
	if err != nil {
		return nil, middleware.ConvertToHumaError(err)
	}

	deploy, err := h.service.Update(ctx, input.DeployID, input.OrgID, input.AppGroupID, input.AppID, input.Body)
	if err != nil {
		return nil, huma.Error404NotFound("deploy not found")
	}

	return &UpdateDeployOutput{Body: *deploy}, nil
}

// DeleteDeployInput defines the input for Delete
type DeleteDeployInput struct {
	OrgID      uuid.UUID `path:"org_id" doc:"Organization ID"`
	AppGroupID uuid.UUID `path:"app_group_id" doc:"Application Group ID"`
	AppID      uuid.UUID `path:"application_id" doc:"Application ID"`
	DeployID   uuid.UUID `path:"deploy_id" doc:"Deploy ID"`
}

// DeleteDeployOutput defines the output for Delete
type DeleteDeployOutput struct {
	Status int
}

// Delete handles DELETE /organizations/{org_id}/application-groups/{app_group_id}/applications/{application_id}/deploys/{deploy_id}
func (h *DeployHandler) Delete(ctx context.Context, input *DeleteDeployInput) (*DeleteDeployOutput, error) {
	_, err := middleware.RequireAuth(ctx)
	if err != nil {
		return nil, middleware.ConvertToHumaError(err)
	}

	err = h.service.Delete(ctx, input.DeployID, input.OrgID, input.AppGroupID, input.AppID)
	if err != nil {
		return nil, huma.Error404NotFound("deploy not found")
	}

	return &DeleteDeployOutput{Status: http.StatusNoContent}, nil
}

// CancelDeployInput defines the input for Cancel
type CancelDeployInput struct {
	OrgID      uuid.UUID `path:"org_id" doc:"Organization ID"`
	AppGroupID uuid.UUID `path:"app_group_id" doc:"Application Group ID"`
	AppID      uuid.UUID `path:"application_id" doc:"Application ID"`
	DeployID   uuid.UUID `path:"deploy_id" doc:"Deploy ID"`
	Body       dto.CancelDeployRequestModel
}

// CancelDeployOutput defines the output for Cancel
type CancelDeployOutput struct {
	Body dto.DeployDetailResponseModel
}

// Cancel handles POST /organizations/{org_id}/application-groups/{app_group_id}/applications/{application_id}/deploys/{deploy_id}/cancel
func (h *DeployHandler) Cancel(ctx context.Context, input *CancelDeployInput) (*CancelDeployOutput, error) {
	_, err := middleware.RequireAuth(ctx)
	if err != nil {
		return nil, middleware.ConvertToHumaError(err)
	}

	deploy, err := h.service.Cancel(ctx, input.DeployID, input.OrgID, input.AppGroupID, input.AppID, input.Body.Mode)
	if err != nil {
		return nil, huma.Error400BadRequest(err.Error())
	}

	return &CancelDeployOutput{Body: *deploy}, nil
}

// GetDeploymentsOverviewInput defines the input for GetDeploymentsOverview
type GetDeploymentsOverviewInput struct {
	OrgID uuid.UUID `path:"organization_id" doc:"Organization ID"`
}

// GetDeploymentsOverviewOutput defines the output for GetDeploymentsOverview
type GetDeploymentsOverviewOutput struct {
	Body dto.DeploymentsOverviewResponseModel
}

// GetDeploymentsOverview handles GET /organizations/{organization_id}/deployments-overview
func (h *DeployHandler) GetDeploymentsOverview(ctx context.Context, input *GetDeploymentsOverviewInput) (*GetDeploymentsOverviewOutput, error) {
	_, err := middleware.RequireAuth(ctx)
	if err != nil {
		return nil, middleware.ConvertToHumaError(err)
	}

	overview, err := h.service.GetDeploymentsOverview(ctx, input.OrgID)
	if err != nil {
		return nil, err
	}

	return &GetDeploymentsOverviewOutput{Body: *overview}, nil
}

// RegisterRoutes registers all deploy routes with the API
func (h *DeployHandler) RegisterRoutes(api huma.API) {
	huma.Register(api, huma.Operation{
		OperationID: "get-deployments-overview",
		Method:      http.MethodGet,
		Path:        "/organizations/{organization_id}/deployments-overview",
		Summary:     "Get deployments overview for an organization",
		Tags:        []string{"Deploys"},
		Security: []map[string][]string{
			{"bearerAuth": {}},
			{"apiKeyAuth": {}},
		},
	}, h.GetDeploymentsOverview)

	huma.Register(api, huma.Operation{
		OperationID: "list-deploys",
		Method:      http.MethodGet,
		Path:        "/organizations/{org_id}/application-groups/{app_group_id}/applications/{application_id}/deploys",
		Summary:     "List all deploys for an application",
		Tags:        []string{"Deploys"},
		Security: []map[string][]string{
			{"bearerAuth": {}},
			{"apiKeyAuth": {}},
		},
	}, h.GetAll)

	huma.Register(api, huma.Operation{
		OperationID: "get-deploy",
		Method:      http.MethodGet,
		Path:        "/organizations/{org_id}/application-groups/{app_group_id}/applications/{application_id}/deploys/{deploy_id}",
		Summary:     "Get deploy by ID",
		Tags:        []string{"Deploys"},
		Security: []map[string][]string{
			{"bearerAuth": {}},
			{"apiKeyAuth": {}},
		},
	}, h.GetByPublicID)

	huma.Register(api, huma.Operation{
		OperationID: "create-deploy",
		Method:      http.MethodPost,
		Path:        "/organizations/{org_id}/application-groups/{app_group_id}/applications/{application_id}/deploys",
		Summary:     "Create a new deploy",
		Tags:        []string{"Deploys"},
		Security: []map[string][]string{
			{"bearerAuth": {}},
			{"apiKeyAuth": {}},
		},
	}, h.Create)

	huma.Register(api, huma.Operation{
		OperationID: "update-deploy",
		Method:      http.MethodPut,
		Path:        "/organizations/{org_id}/application-groups/{app_group_id}/applications/{application_id}/deploys/{deploy_id}",
		Summary:     "Update a deploy",
		Tags:        []string{"Deploys"},
		Security: []map[string][]string{
			{"bearerAuth": {}},
			{"apiKeyAuth": {}},
		},
	}, h.Update)

	huma.Register(api, huma.Operation{
		OperationID: "delete-deploy",
		Method:      http.MethodDelete,
		Path:        "/organizations/{org_id}/application-groups/{app_group_id}/applications/{application_id}/deploys/{deploy_id}",
		Summary:     "Delete a deploy",
		Tags:        []string{"Deploys"},
		Security: []map[string][]string{
			{"bearerAuth": {}},
			{"apiKeyAuth": {}},
		},
	}, h.Delete)

	huma.Register(api, huma.Operation{
		OperationID: "cancel-deploy",
		Method:      http.MethodPost,
		Path:        "/organizations/{org_id}/application-groups/{app_group_id}/applications/{application_id}/deploys/{deploy_id}/cancel",
		Summary:     "Cancel a deploy",
		Description: "Cancel a deploy. Use mode 'soft' to wait for current step to complete, or 'hard' to immediately cancel all queued jobs.",
		Tags:        []string{"Deploys"},
		Security: []map[string][]string{
			{"bearerAuth": {}},
			{"apiKeyAuth": {}},
		},
	}, h.Cancel)
}
