package mcpserver

import (
	"context"
	"fmt"

	"launchbay/internal/dto"
	"launchbay/internal/service"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// An application's target variables are one document, read and replaced as
// a whole. A secret entry names a secret; no secret's value ever appears
// here, and secrets themselves cannot be created or set.

type targetVariablesInput struct {
	Application string `json:"application" jsonschema:"The application: its ID from list_applications, or its exact name"`
}

type targetVariablesDocumentInput struct {
	targetVariablesInput
	Variables []map[string]any `json:"variables" jsonschema:"Every target variable the application has after the change; one left out is removed. See get_guide topic target-variables"`
}

type saveTargetVariablesInput struct {
	targetVariablesDocumentInput
	ETag   string `json:"etag" jsonschema:"The etag get_target_variables returned. The save is refused when the target variables have changed since"`
	DryRun bool   `json:"dry_run,omitempty" jsonschema:"Check the save, including the etag, without saving anything"`
}

type targetVariablesOutput struct {
	Application applicationSummary `json:"application"`
	Variables   []map[string]any   `json:"variables" jsonschema:"The application's target variables: each one's name and entries, an entry giving a literal value or the name of a secret"`
	ETag        string             `json:"etag" jsonschema:"The target variables as now stored, to send as etag with the next save_target_variables"`
	DryRun      bool               `json:"dry_run,omitempty" jsonschema:"Set when this was a dry run, which saved nothing"`
	Summary     string             `json:"summary,omitempty" jsonschema:"One line saying what happened and what to do next"`
}

func getTargetVariables(deps Dependencies) mcp.ToolHandlerFor[targetVariablesInput, targetVariablesOutput] {
	return func(ctx context.Context, req *mcp.CallToolRequest, in targetVariablesInput) (*mcp.CallToolResult, targetVariablesOutput, error) {
		var out targetVariablesOutput
		ctx, principal, err := authorize(ctx, req, service.ScopeRead)
		if err != nil {
			return nil, out, err
		}
		ref, err := deps.Applications.Resolve(ctx, principal.OrganizationID, in.Application)
		if err != nil {
			return nil, out, toolError(err)
		}
		variables, etag, err := deps.TargetVariables.Get(ctx, principal.OrganizationID, ref.ApplicationGroupID, ref.ID)
		if err != nil {
			return nil, out, toolError(err)
		}
		return nil, targetVariablesOutput{Application: summarize(ref), Variables: variablesJSON(variables), ETag: etag}, nil
	}
}

// previewTargetVariables returns REST's preview as plain JSON, since the
// schema the SDK infers for a uuid.UUID is a byte array.
func previewTargetVariables(deps Dependencies) mcp.ToolHandlerFor[targetVariablesDocumentInput, map[string]any] {
	return func(ctx context.Context, req *mcp.CallToolRequest, in targetVariablesDocumentInput) (*mcp.CallToolResult, map[string]any, error) {
		ctx, principal, err := authorize(ctx, req, service.ScopeRead)
		if err != nil {
			return nil, nil, err
		}
		ref, err := deps.Applications.Resolve(ctx, principal.OrganizationID, in.Application)
		if err != nil {
			return nil, nil, toolError(err)
		}
		body, err := requestBody[dto.ReplaceTargetVariablesRequestModel](map[string]any{"variables": jsonList(in.Variables)})
		if err != nil {
			return nil, nil, err
		}
		preview, err := deps.TargetVariables.Preview(ctx, principal.OrganizationID, ref.ApplicationGroupID, ref.ID, body)
		if err != nil {
			return nil, nil, toolError(err)
		}
		return nil, asJSON(preview), nil
	}
}

func saveTargetVariables(deps Dependencies) mcp.ToolHandlerFor[saveTargetVariablesInput, targetVariablesOutput] {
	return func(ctx context.Context, req *mcp.CallToolRequest, in saveTargetVariablesInput) (*mcp.CallToolResult, targetVariablesOutput, error) {
		var out targetVariablesOutput
		ctx, principal, err := authorize(ctx, req, service.ScopeConfigure)
		if err != nil {
			return nil, out, err
		}
		ref, err := deps.Applications.Resolve(ctx, principal.OrganizationID, in.Application)
		if err != nil {
			return nil, out, toolError(err)
		}
		if err := requireETag(in.ETag, "get_target_variables"); err != nil {
			return nil, out, err
		}
		body, err := requestBody[dto.ReplaceTargetVariablesRequestModel](map[string]any{"variables": jsonList(in.Variables)})
		if err != nil {
			return nil, out, err
		}

		// The same service call as PUT .../target-variables.
		saved, etag, err := deps.TargetVariables.Replace(ctx, principal.OrganizationID, ref.ApplicationGroupID, ref.ID, body, in.ETag, in.DryRun)
		if err != nil {
			return nil, out, writeError(err, "get_target_variables")
		}

		return nil, targetVariablesOutput{
			Application: summarize(ref),
			Variables:   variablesJSON(saved),
			ETag:        etagAfter(in.DryRun, in.ETag, etag),
			DryRun:      in.DryRun,
			Summary:     outcome(in.DryRun, fmt.Sprintf("Saved %s's target variables. Send the returned etag with the next save.", ref.Name)),
		}, nil
	}
}

func variablesJSON(variables *dto.TargetVariablesResponseModel) []map[string]any {
	out := []map[string]any{}
	for _, v := range variables.Variables {
		out = append(out, asJSON(v))
	}
	return out
}
