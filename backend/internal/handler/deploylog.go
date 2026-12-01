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

// DeployLogHandler serves a deploy's log over REST. Following a running
// deploy live is the deploy-log websocket's job; this is for reading what
// has been written so far, or all of it once the deploy has finished.
type DeployLogHandler struct {
	service service.DeployLogService
}

// NewDeployLogHandler creates a new deploy log handler
func NewDeployLogHandler(service service.DeployLogService) *DeployLogHandler {
	return &DeployLogHandler{service: service}
}

// GetDeployLogsInput defines the input for GetLogs
type GetDeployLogsInput struct {
	OrgID      uuid.UUID `path:"org_id" doc:"Organization ID"`
	AppGroupID uuid.UUID `path:"app_group_id" doc:"Application Group ID"`
	AppID      uuid.UUID `path:"application_id" doc:"Application ID"`
	DeployID   uuid.UUID `path:"deploy_id" doc:"Deploy ID"`
	StepID     string    `query:"step_id" format:"uuid" doc:"Only return lines written by this step of the deploy"`
	Tail       int       `query:"tail" default:"1000" minimum:"1" maximum:"10000" doc:"Return only the last N lines (default: 1000, max: 10000)"`
}

// GetDeployLogsOutput defines the output for GetLogs
type GetDeployLogsOutput struct {
	Body dto.DeployLogDetailResponseModel
}

// GetLogs handles GET /organizations/{org_id}/application-groups/{app_group_id}/applications/{application_id}/deploys/{deploy_id}/logs
func (h *DeployLogHandler) GetLogs(ctx context.Context, input *GetDeployLogsInput) (*GetDeployLogsOutput, error) {
	if _, err := middleware.RequireAuth(ctx); err != nil {
		return nil, middleware.ConvertToHumaError(err)
	}

	query := service.DeployLogQuery{Tail: input.Tail}
	if input.StepID != "" {
		stepID, err := uuid.Parse(input.StepID)
		if err != nil {
			return nil, huma.Error422UnprocessableEntity("step_id must be a UUID")
		}
		query.StepID = &stepID
	}

	logs, err := h.service.GetLogs(ctx, input.OrgID, input.AppGroupID, input.AppID, input.DeployID, query)
	if err != nil {
		return nil, middleware.ConvertToHumaError(err)
	}
	return &GetDeployLogsOutput{Body: *logs}, nil
}

// RegisterRoutes registers the deploy log routes with the API
func (h *DeployLogHandler) RegisterRoutes(api huma.API) {
	huma.Register(api, huma.Operation{
		OperationID: "get-deploy-logs",
		Method:      http.MethodGet,
		Path:        "/organizations/{org_id}/application-groups/{app_group_id}/applications/{application_id}/deploys/{deploy_id}/logs",
		Summary:     "Get a deploy's log",
		Description: "Read a deploy's log lines, oldest first, each with the step that wrote it. Works for finished and running deploys; a running deploy returns its output so far. Use the deploy-log websocket to follow a running deploy live.",
		Tags:        []string{"Deploys"},
		Security: []map[string][]string{
			{"bearerAuth": {}},
			{"apiKeyAuth": {}},
		},
	}, h.GetLogs)
}
