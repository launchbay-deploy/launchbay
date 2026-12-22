package mcpserver

import (
	"context"
	"fmt"
	"strings"

	"launchbay/internal/dto"
	"launchbay/internal/service"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// deployFreeze is a deploy freeze as a model reads it.
type deployFreeze struct {
	ID         string              `json:"id"`
	Dimensions map[string][]string `json:"dimensions" jsonschema:"The deploy targets it covers: values within a dimension are alternatives, every dimension named must match, and one left out matches every value. Empty when it covers every deploy target"`
	Reason     string              `json:"reason"`
	CreatedBy  string              `json:"created_by"`
	CreatedAt  string              `json:"created_at"`
}

func deployFreezeOf(freeze dto.DeployFreezeListResponseModel) deployFreeze {
	return deployFreeze{
		ID:         freeze.ID.String(),
		Dimensions: freeze.Dimensions,
		Reason:     freeze.Reason,
		CreatedBy:  freeze.CreatedBy,
		CreatedAt:  formatTime(freeze.CreatedAt),
	}
}

type createDeployFreezeInput struct {
	Application string              `json:"application" jsonschema:"The application: its ID from list_applications, or its exact name"`
	Dimensions  map[string][]string `json:"dimensions,omitempty" jsonschema:"The deploy targets to freeze, such as {\"environment\": [\"prod\"], \"region\": [\"us-east\"]}: values within a dimension are alternatives, every dimension named must match, and one left out matches every value. Leave it out to freeze every deploy target of the application. An open dimension cannot be named"`
	Reason      string              `json:"reason" jsonschema:"Why, shown to whoever is refused a deploy"`
}

type liftDeployFreezeInput struct {
	Application    string `json:"application" jsonschema:"The application: its ID from list_applications, or its exact name"`
	DeployFreezeID string `json:"deploy_freeze_id" jsonschema:"The deploy freeze's ID, from get_application"`
}

type deployFreezeOutput struct {
	Application  applicationSummary `json:"application"`
	DeployFreeze deployFreeze       `json:"deploy_freeze"`
	Summary      string             `json:"summary"`
}

func createDeployFreeze(deps Dependencies) mcp.ToolHandlerFor[createDeployFreezeInput, deployFreezeOutput] {
	return func(ctx context.Context, req *mcp.CallToolRequest, in createDeployFreezeInput) (*mcp.CallToolResult, deployFreezeOutput, error) {
		var out deployFreezeOutput
		ctx, principal, err := authorize(ctx, req, service.ScopeConfigure)
		if err != nil {
			return nil, out, err
		}
		org := principal.OrganizationID

		ref, err := deps.Applications.Resolve(ctx, org, in.Application)
		if err != nil {
			return nil, out, toolError(err)
		}
		// As plain JSON values, which is what the REST schema checks.
		dimensions := make(map[string]any, len(in.Dimensions))
		for dimension, values := range in.Dimensions {
			list := make([]any, len(values))
			for i, value := range values {
				list[i] = value
			}
			dimensions[dimension] = list
		}
		body, err := requestBody[dto.CreateDeployFreezeRequestModel](map[string]any{"dimensions": dimensions, "reason": in.Reason})
		if err != nil {
			return nil, out, err
		}
		// The same service call as POST .../deploy-freezes.
		created, err := deps.DeployFreezes.Create(ctx, org, ref.ApplicationGroupID, ref.ID, body, principal.Username)
		if err != nil {
			return nil, out, toolError(err)
		}
		return nil, deployFreezeOutput{
			Application:  summarize(ref),
			DeployFreeze: deployFreezeOf(dto.DeployFreezeListResponseModel(*created)),
			Summary: fmt.Sprintf("Froze deploys of %s. Every deploy to a deploy target it covers is refused, forced or not, until lift_deploy_freeze lifts it. Deploys already created run to their end.",
				ref.Name),
		}, nil
	}
}

func liftDeployFreeze(deps Dependencies) mcp.ToolHandlerFor[liftDeployFreezeInput, deployFreezeOutput] {
	return func(ctx context.Context, req *mcp.CallToolRequest, in liftDeployFreezeInput) (*mcp.CallToolResult, deployFreezeOutput, error) {
		var out deployFreezeOutput
		ctx, principal, err := authorize(ctx, req, service.ScopeConfigure)
		if err != nil {
			return nil, out, err
		}
		org := principal.OrganizationID

		ref, err := deps.Applications.Resolve(ctx, org, in.Application)
		if err != nil {
			return nil, out, toolError(err)
		}
		id, err := uuid.Parse(strings.TrimSpace(in.DeployFreezeID))
		if err != nil {
			return nil, out, fmt.Errorf("deploy_freeze_id %q is not a deploy freeze ID; get_application lists the application's deploy freezes", in.DeployFreezeID)
		}
		// The same service call as DELETE .../deploy-freezes/{id}.
		lifted, err := deps.DeployFreezes.Lift(ctx, org, ref.ApplicationGroupID, ref.ID, id)
		if err != nil {
			return nil, out, toolError(err)
		}
		return nil, deployFreezeOutput{
			Application:  summarize(ref),
			DeployFreeze: deployFreezeOf(dto.DeployFreezeListResponseModel(*lifted)),
			Summary: fmt.Sprintf("Lifted the deploy freeze of %s. The deploy targets it covered can be deployed to again, unless another deploy freeze covers them too.",
				ref.Name),
		}, nil
	}
}
