package mcpserver

import (
	"context"
	"fmt"

	"launchbay/internal/dto"
	"launchbay/internal/service"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type getStepSequenceInput struct {
	Application string `json:"application" jsonschema:"The application: its ID from list_applications, or its exact name"`
}

type saveStepSequenceInput struct {
	Application  string         `json:"application" jsonschema:"The application: its ID from list_applications, or its exact name"`
	StepSequence map[string]any `json:"step_sequence" jsonschema:"The whole StepSequence/v1 document, which replaces the one stored; see get_guide topic step-sequences"`
	ETag         string         `json:"etag" jsonschema:"The etag get_step_sequence returned with the step sequence this one replaces. A save is refused when the step sequence has changed since"`
	DryRun       bool           `json:"dry_run,omitempty" jsonschema:"Check the save, including the etag, without saving anything"`
}

type stepSequenceOutput struct {
	Application  applicationSummary `json:"application"`
	StepSequence map[string]any     `json:"step_sequence" jsonschema:"The application's StepSequence/v1 document; empty when it has none"`
	ETag         string             `json:"etag" jsonschema:"The version of the step sequence now stored, to send as etag with the next save_step_sequence"`
	DryRun       bool               `json:"dry_run,omitempty" jsonschema:"Set when this was a dry run, which saved nothing"`
	Summary      string             `json:"summary,omitempty" jsonschema:"One line saying what happened and what to do next"`
}

func getStepSequence(deps Dependencies) mcp.ToolHandlerFor[getStepSequenceInput, stepSequenceOutput] {
	return func(ctx context.Context, req *mcp.CallToolRequest, in getStepSequenceInput) (*mcp.CallToolResult, stepSequenceOutput, error) {
		var out stepSequenceOutput
		ctx, principal, err := authorize(ctx, req, service.ScopeRead)
		if err != nil {
			return nil, out, err
		}
		ref, err := deps.Applications.Resolve(ctx, principal.OrganizationID, in.Application)
		if err != nil {
			return nil, out, toolError(err)
		}
		definition, etag, err := deps.Applications.GetStepSequenceDefinition(ctx, ref.ID, principal.OrganizationID, ref.ApplicationGroupID)
		if err != nil {
			return nil, out, toolError(err)
		}
		return nil, stepSequenceOutput{Application: summarize(ref), StepSequence: orEmpty(definition.StepSequenceDefinition), ETag: etag}, nil
	}
}

func saveStepSequence(deps Dependencies) mcp.ToolHandlerFor[saveStepSequenceInput, stepSequenceOutput] {
	return func(ctx context.Context, req *mcp.CallToolRequest, in saveStepSequenceInput) (*mcp.CallToolResult, stepSequenceOutput, error) {
		var out stepSequenceOutput
		ctx, principal, err := authorize(ctx, req, service.ScopeConfigure)
		if err != nil {
			return nil, out, err
		}
		ref, err := deps.Applications.Resolve(ctx, principal.OrganizationID, in.Application)
		if err != nil {
			return nil, out, toolError(err)
		}
		if err := requireETag(in.ETag, "get_step_sequence"); err != nil {
			return nil, out, err
		}

		body, err := requestBody[dto.UpdateStepSequenceDefinitionRequestModel](map[string]any{"step_sequence_definition": in.StepSequence})
		if err != nil {
			return nil, out, err
		}

		// The same service call as PUT .../step-sequence-definition, so the
		// schema, the secret rules and the etag are checked exactly as there.
		saved, etag, err := deps.StepSequences.Save(ctx, principal.OrganizationID, ref.ApplicationGroupID, ref.ID, body, in.ETag, in.DryRun)
		if err != nil {
			return nil, out, writeError(err, "get_step_sequence")
		}

		return nil, stepSequenceOutput{
			Application:  summarize(ref),
			StepSequence: orEmpty(saved.StepSequenceDefinition),
			ETag:         etagAfter(in.DryRun, in.ETag, etag),
			DryRun:       in.DryRun,
			Summary:      outcome(in.DryRun, fmt.Sprintf("Saved %s's step sequence. Send the returned etag with the next save.", ref.Name)),
		}, nil
	}
}

// orEmpty is m, or an empty object instead of null for an application with no
// step sequence.
func orEmpty(m map[string]any) map[string]any {
	if m == nil {
		return map[string]any{}
	}
	return m
}
