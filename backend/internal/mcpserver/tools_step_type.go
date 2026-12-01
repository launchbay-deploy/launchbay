package mcpserver

import (
	"context"
	"fmt"

	"launchbay/internal/dto"
	"launchbay/internal/service"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Step types belong to the organization, not to an application. A step
// sequence names one by name and runs its highest version.

type stepTypeRef struct {
	StepType string `json:"step_type" jsonschema:"The step type: its ID from list_step_types, or its name"`
	Version  string `json:"version,omitempty" jsonschema:"The version, needed with a name that has several versions"`
}

type stepTypeSummary struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Version string `json:"version"`
	Type    string `json:"type" jsonschema:"How it runs: RunDockerContainerV1, RunKubernetesPodV1 or RunArgoWorkflowV1"`
	ETag    string `json:"etag" jsonschema:"The step type as now stored, to send as etag with update_step_type or delete_step_type"`
}

type listStepTypesInput struct{}

type listStepTypesOutput struct {
	StepTypes []stepTypeSummary `json:"step_types"`
}

type stepTypeOutput struct {
	stepTypeSummary
	EntrySpec map[string]any `json:"entry_spec,omitempty" jsonschema:"The step type's inputDefinition and spec; see get_guide topic step-types"`
	DryRun    bool           `json:"dry_run,omitempty" jsonschema:"Set when this was a dry run, which saved nothing"`
	Summary   string         `json:"summary,omitempty" jsonschema:"One line saying what happened and what to do next"`
}

type registerStepTypeInput struct {
	Name      string         `json:"name" jsonschema:"The name step sequences use for it, such as custom.deploy-to-aws"`
	Version   string         `json:"version" jsonschema:"Its version, such as 1 or v2"`
	Type      string         `json:"type" jsonschema:"How it runs: RunDockerContainerV1, RunKubernetesPodV1 or RunArgoWorkflowV1"`
	EntrySpec map[string]any `json:"entry_spec" jsonschema:"Its inputDefinition and spec; see get_guide topic step-types"`
	DryRun    bool           `json:"dry_run,omitempty" jsonschema:"Check the step type without registering it"`
}

type updateStepTypeInput struct {
	stepTypeRef
	EntrySpec map[string]any `json:"entry_spec" jsonschema:"The whole inputDefinition and spec, which replace the stored ones; see get_guide topic step-types"`
	ETag      string         `json:"etag" jsonschema:"The etag list_step_types or get_step_type returned. The edit is refused when the step type has changed since"`
	DryRun    bool           `json:"dry_run,omitempty" jsonschema:"Check the edit, including the etag, without saving anything"`
}

type deleteStepTypeInput struct {
	stepTypeRef
	ETag   string `json:"etag" jsonschema:"The etag list_step_types or get_step_type returned. The delete is refused when the step type has changed since"`
	DryRun bool   `json:"dry_run,omitempty" jsonschema:"Check the delete, including the etag, without deleting anything"`
}

func listStepTypes(deps Dependencies) mcp.ToolHandlerFor[listStepTypesInput, listStepTypesOutput] {
	return func(ctx context.Context, req *mcp.CallToolRequest, _ listStepTypesInput) (*mcp.CallToolResult, listStepTypesOutput, error) {
		out := listStepTypesOutput{StepTypes: []stepTypeSummary{}}
		ctx, principal, err := authorize(ctx, req, service.ScopeRead)
		if err != nil {
			return nil, out, err
		}
		all, err := deps.StepTypes.GetAll(ctx, principal.OrganizationID)
		if err != nil {
			return nil, out, toolError(err)
		}
		for _, st := range all {
			out.StepTypes = append(out.StepTypes, summarizeStepType(st.ID, st.Name, st.Version, st.Type, st.ETag))
		}
		return nil, out, nil
	}
}

func getStepType(deps Dependencies) mcp.ToolHandlerFor[stepTypeRef, stepTypeOutput] {
	return func(ctx context.Context, req *mcp.CallToolRequest, in stepTypeRef) (*mcp.CallToolResult, stepTypeOutput, error) {
		var out stepTypeOutput
		ctx, principal, err := authorize(ctx, req, service.ScopeRead)
		if err != nil {
			return nil, out, err
		}
		ref, err := deps.StepTypes.Resolve(ctx, principal.OrganizationID, in.StepType, in.Version)
		if err != nil {
			return nil, out, toolError(err)
		}
		st, etag, err := deps.StepTypes.GetByPublicID(ctx, ref.ID, principal.OrganizationID)
		if err != nil {
			return nil, out, toolError(err)
		}
		return nil, stepTypeDetail(st, etag), nil
	}
}

func registerStepType(deps Dependencies) mcp.ToolHandlerFor[registerStepTypeInput, stepTypeOutput] {
	return func(ctx context.Context, req *mcp.CallToolRequest, in registerStepTypeInput) (*mcp.CallToolResult, stepTypeOutput, error) {
		var out stepTypeOutput
		ctx, principal, err := authorize(ctx, req, service.ScopeConfigure)
		if err != nil {
			return nil, out, err
		}
		body, err := requestBody[dto.CreateStepTypeRegistryRequestModel](map[string]any{
			"name": in.Name, "version": in.Version, "type": in.Type, "entrySpec": in.EntrySpec,
		})
		if err != nil {
			return nil, out, err
		}

		// The same service call as POST .../step-type-registry.
		st, etag, err := deps.StepTypes.Create(ctx, principal.OrganizationID, body, in.DryRun)
		if err != nil {
			return nil, out, writeError(err, "get_step_type")
		}

		out = stepTypeDetail(st, etag)
		out.DryRun = in.DryRun
		if in.DryRun {
			// Nothing was stored, so there is nothing to name or write over.
			out.ID, out.ETag = "", ""
		}
		out.Summary = outcome(in.DryRun, fmt.Sprintf("Registered %s version %s.", st.Name, st.Version))
		return nil, out, nil
	}
}

func updateStepType(deps Dependencies) mcp.ToolHandlerFor[updateStepTypeInput, stepTypeOutput] {
	return func(ctx context.Context, req *mcp.CallToolRequest, in updateStepTypeInput) (*mcp.CallToolResult, stepTypeOutput, error) {
		var out stepTypeOutput
		ctx, principal, err := authorize(ctx, req, service.ScopeConfigure)
		if err != nil {
			return nil, out, err
		}
		ref, err := deps.StepTypes.Resolve(ctx, principal.OrganizationID, in.StepType, in.Version)
		if err != nil {
			return nil, out, toolError(err)
		}
		if err := requireETag(in.ETag, "get_step_type"); err != nil {
			return nil, out, err
		}
		body, err := requestBody[dto.UpdateStepTypeRegistryRequestModel](map[string]any{"entrySpec": in.EntrySpec})
		if err != nil {
			return nil, out, err
		}

		// The same service call as PUT .../step-type-registry/{id}.
		st, etag, err := deps.StepTypes.Update(ctx, ref.ID, principal.OrganizationID, body, in.ETag, in.DryRun)
		if err != nil {
			return nil, out, writeError(err, "get_step_type")
		}

		out = stepTypeDetail(st, etagAfter(in.DryRun, in.ETag, etag))
		out.DryRun = in.DryRun
		out.Summary = outcome(in.DryRun, fmt.Sprintf("Saved %s version %s. Send the returned etag with the next change.", st.Name, st.Version))
		return nil, out, nil
	}
}

func deleteStepType(deps Dependencies) mcp.ToolHandlerFor[deleteStepTypeInput, stepTypeOutput] {
	return func(ctx context.Context, req *mcp.CallToolRequest, in deleteStepTypeInput) (*mcp.CallToolResult, stepTypeOutput, error) {
		var out stepTypeOutput
		ctx, principal, err := authorize(ctx, req, service.ScopeConfigure)
		if err != nil {
			return nil, out, err
		}
		ref, err := deps.StepTypes.Resolve(ctx, principal.OrganizationID, in.StepType, in.Version)
		if err != nil {
			return nil, out, toolError(err)
		}
		if err := requireETag(in.ETag, "get_step_type"); err != nil {
			return nil, out, err
		}

		// The same service call as DELETE .../step-type-registry/{id}.
		if err := deps.StepTypes.Delete(ctx, ref.ID, principal.OrganizationID, in.ETag, in.DryRun); err != nil {
			return nil, out, writeError(err, "get_step_type")
		}

		out.stepTypeSummary = summarizeStepType(ref.ID, ref.Name, ref.Version, ref.Type, etagAfter(in.DryRun, in.ETag, ""))
		out.DryRun = in.DryRun
		out.Summary = outcome(in.DryRun, fmt.Sprintf("Deleted %s version %s.", ref.Name, ref.Version))
		return nil, out, nil
	}
}

func summarizeStepType(id uuid.UUID, name, version string, implementation dto.StepTypeImplementation, etag string) stepTypeSummary {
	return stepTypeSummary{ID: id.String(), Name: name, Version: version, Type: string(implementation), ETag: etag}
}

func stepTypeDetail(st *dto.StepTypeRegistryDetailResponseModel, etag string) stepTypeOutput {
	return stepTypeOutput{
		stepTypeSummary: summarizeStepType(st.ID, st.Name, st.Version, st.Type, etag),
		EntrySpec:       asJSON(st.EntrySpec),
	}
}
