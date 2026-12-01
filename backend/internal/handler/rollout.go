package handler

import (
	"context"
	"net/http"

	"launchbay/ent"
	"launchbay/internal/auth"
	"launchbay/internal/dto"
	apperrors "launchbay/internal/errors"
	"launchbay/internal/middleware"
	"launchbay/internal/service"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"
)

// RolloutHandler handles HTTP requests for rollouts
type RolloutHandler struct {
	service service.RolloutService
}

// NewRolloutHandler creates a new rollout handler
func NewRolloutHandler(service service.RolloutService) *RolloutHandler {
	return &RolloutHandler{service: service}
}

// rolloutError turns a service error into the response it is: a refusal says
// why, and anything not found is a 404 whichever of the path's IDs it was.
func rolloutError(err error, notFound string) error {
	switch {
	case apperrors.IsValidationError(err):
		return huma.Error400BadRequest(err.Error())
	case ent.IsNotFound(err):
		return huma.Error404NotFound(notFound)
	default:
		return middleware.ConvertToHumaError(err)
	}
}

// ListRolloutsInput defines the input for List
type ListRolloutsInput struct {
	OrgID      uuid.UUID `path:"org_id" doc:"Organization ID"`
	AppGroupID uuid.UUID `path:"app_group_id" doc:"Application Group ID"`
	AppID      uuid.UUID `path:"application_id" doc:"Application ID"`
	Limit      int       `query:"limit" default:"100" minimum:"1" maximum:"500" doc:"Maximum number of items to return (default: 100, max: 500)"`
	Offset     int       `query:"offset" default:"0" minimum:"0" doc:"Number of items to skip (default: 0)"`
}

// RolloutPaginatedResponseBody defines the paginated response body for rollouts
type RolloutPaginatedResponseBody struct {
	Data       []dto.RolloutListResponseModel `json:"data"`
	Pagination dto.PaginationMeta             `json:"pagination"`
}

// ListRolloutsOutput defines the output for List
type ListRolloutsOutput struct {
	Body RolloutPaginatedResponseBody
}

// List handles GET .../applications/{application_id}/rollouts
func (h *RolloutHandler) List(ctx context.Context, input *ListRolloutsInput) (*ListRolloutsOutput, error) {
	if _, err := middleware.RequireAuth(ctx); err != nil {
		return nil, middleware.ConvertToHumaError(err)
	}
	result, err := h.service.List(ctx, input.OrgID, input.AppGroupID, input.AppID, input.Limit, input.Offset)
	if err != nil {
		return nil, rolloutError(err, "application not found")
	}
	return &ListRolloutsOutput{Body: RolloutPaginatedResponseBody{Data: result.Data, Pagination: result.Pagination}}, nil
}

// GetRolloutInput defines the input for Get
type GetRolloutInput struct {
	OrgID      uuid.UUID `path:"org_id" doc:"Organization ID"`
	AppGroupID uuid.UUID `path:"app_group_id" doc:"Application Group ID"`
	AppID      uuid.UUID `path:"application_id" doc:"Application ID"`
	RolloutID  uuid.UUID `path:"rollout_id" doc:"Rollout ID"`
}

// RolloutOutput carries one rollout
type RolloutOutput struct {
	Body dto.RolloutDetailResponseModel
}

// Get handles GET .../applications/{application_id}/rollouts/{rollout_id}
func (h *RolloutHandler) Get(ctx context.Context, input *GetRolloutInput) (*RolloutOutput, error) {
	if _, err := middleware.RequireAuth(ctx); err != nil {
		return nil, middleware.ConvertToHumaError(err)
	}
	found, err := h.service.GetByPublicID(ctx, input.RolloutID, input.OrgID, input.AppGroupID, input.AppID)
	if err != nil {
		return nil, rolloutError(err, "rollout not found")
	}
	return &RolloutOutput{Body: *found}, nil
}

// CreateRolloutInput defines the input for Create
type CreateRolloutInput struct {
	OrgID      uuid.UUID `path:"org_id" doc:"Organization ID"`
	AppGroupID uuid.UUID `path:"app_group_id" doc:"Application Group ID"`
	AppID      uuid.UUID `path:"application_id" doc:"Application ID"`
	Body       dto.CreateRolloutRequestModel
}

// Create handles POST .../applications/{application_id}/rollouts
func (h *RolloutHandler) Create(ctx context.Context, input *CreateRolloutInput) (*RolloutOutput, error) {
	authCtx, err := middleware.RequireAuth(ctx)
	if err != nil {
		return nil, middleware.ConvertToHumaError(err)
	}

	// A user created the rollout, unless it came in with an API key. Its
	// deploys are made as the same.
	var origin service.DeployOrigin
	if authCtx.AuthType == auth.AuthTypeUser {
		origin.UserID = &authCtx.UserID
	} else {
		origin.APIKeyPrefix = authCtx.APIKeyPrefix
	}

	created, err := h.service.Create(ctx, input.OrgID, input.AppGroupID, input.AppID, input.Body, origin)
	if err != nil {
		return nil, rolloutError(err, "application or version not found")
	}
	return &RolloutOutput{Body: *created}, nil
}

// StopRolloutInput defines the input for Stop
type StopRolloutInput struct {
	OrgID      uuid.UUID `path:"org_id" doc:"Organization ID"`
	AppGroupID uuid.UUID `path:"app_group_id" doc:"Application Group ID"`
	AppID      uuid.UUID `path:"application_id" doc:"Application ID"`
	RolloutID  uuid.UUID `path:"rollout_id" doc:"Rollout ID"`
}

// Stop handles POST .../applications/{application_id}/rollouts/{rollout_id}/stop
func (h *RolloutHandler) Stop(ctx context.Context, input *StopRolloutInput) (*RolloutOutput, error) {
	authCtx, err := middleware.RequireAuth(ctx)
	if err != nil {
		return nil, middleware.ConvertToHumaError(err)
	}

	// Who stopped it, as it is shown: the user's handle, or the API key's
	// prefix, as for who forced a deploy.
	by := "API key " + authCtx.APIKeyPrefix
	if authCtx.AuthType == auth.AuthTypeUser {
		by = authCtx.Username
	}

	stopped, err := h.service.Stop(ctx, input.RolloutID, input.OrgID, input.AppGroupID, input.AppID, by)
	if err != nil {
		return nil, rolloutError(err, "rollout not found")
	}
	return &RolloutOutput{Body: *stopped}, nil
}

// RegisterRoutes registers all rollout routes with the API
func (h *RolloutHandler) RegisterRoutes(api huma.API) {
	const base = "/organizations/{org_id}/application-groups/{app_group_id}/applications/{application_id}/rollouts"
	security := []map[string][]string{
		{"bearerAuth": {}},
		{"apiKeyAuth": {}},
	}

	huma.Register(api, huma.Operation{
		OperationID: "list-rollouts",
		Method:      http.MethodGet,
		Path:        base,
		Summary:     "List an application's rollouts, newest first",
		Tags:        []string{"Rollouts"},
		Security:    security,
	}, h.List)

	huma.Register(api, huma.Operation{
		OperationID: "get-rollout",
		Method:      http.MethodGet,
		Path:        base + "/{rollout_id}",
		Summary:     "Get a rollout and what has become of each of its deploy targets",
		Tags:        []string{"Rollouts"},
		Security:    security,
	}, h.Get)

	huma.Register(api, huma.Operation{
		OperationID:   "create-rollout",
		Method:        http.MethodPost,
		Path:          base,
		Summary:       "Roll one version out to several deploy targets",
		Description:   "Creates a rollout: one version of the application, to the deploy targets given, in the order given, one at a time or all at once. The rollout is refused whole, and nothing is deployed, when any of its deploy targets would be refused a deploy now. Each deploy is an ordinary deploy that names the rollout, made as whoever created the rollout.",
		Tags:          []string{"Rollouts"},
		Security:      security,
		DefaultStatus: http.StatusCreated,
	}, h.Create)

	huma.Register(api, huma.Operation{
		OperationID: "stop-rollout",
		Method:      http.MethodPost,
		Path:        base + "/{rollout_id}/stop",
		Summary:     "Stop a rollout",
		Description: "Tells a one_at_a_time rollout to create no more deploys. The deploy under way is not cancelled: it runs to its end, the rollout is stopping until then, and the deploy targets after it are never deployed to by this rollout. A stopped rollout does not resume. Refused for an all_at_once rollout, which created every deploy when it was created, and for a rollout that has ended.",
		Tags:        []string{"Rollouts"},
		Security:    security,
	}, h.Stop)
}
