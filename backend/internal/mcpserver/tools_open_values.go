package mcpserver

import (
	"context"
	"fmt"
	"strings"

	"launchbay/internal/service"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type retireOpenValueInput struct {
	Application string `json:"application" jsonschema:"The application: its ID from list_applications, or its exact name"`
	Dimension   string `json:"dimension" jsonschema:"The open dimension, such as branch"`
	Value       string `json:"value" jsonschema:"The open value to retire, such as feature-login; list_deploy_targets lists the active ones"`
}

type retireOpenValueOutput struct {
	Application applicationSummary `json:"application"`
	Dimension   string             `json:"dimension"`
	Value       string             `json:"value"`
	Status      string             `json:"status" jsonschema:"retired"`
	Summary     string             `json:"summary"`
}

func retireOpenValue(deps Dependencies) mcp.ToolHandlerFor[retireOpenValueInput, retireOpenValueOutput] {
	return func(ctx context.Context, req *mcp.CallToolRequest, in retireOpenValueInput) (*mcp.CallToolResult, retireOpenValueOutput, error) {
		var out retireOpenValueOutput
		ctx, principal, err := authorize(ctx, req, service.ScopeDeploy)
		if err != nil {
			return nil, out, err
		}
		org := principal.OrganizationID

		ref, err := deps.Applications.Resolve(ctx, org, in.Application)
		if err != nil {
			return nil, out, toolError(err)
		}
		dimension, value := strings.TrimSpace(in.Dimension), strings.TrimSpace(in.Value)
		// The same service call as POST .../open-values/{id}/retire.
		retired, err := deps.OpenValues.RetireByValue(ctx, org, ref.ApplicationGroupID, ref.ID, dimension, value)
		if err != nil {
			return nil, out, toolError(err)
		}

		out = retireOpenValueOutput{
			Application: summarize(ref),
			Dimension:   retired.Dimension,
			Value:       retired.Value,
			Status:      string(retired.Status),
			Summary: fmt.Sprintf("Retired %s=%s of %s: it no longer has a current version, and its deploys stay in the history. Deploying to it again makes it active.",
				retired.Dimension, retired.Value, ref.Name),
		}
		return nil, out, nil
	}
}
