package mcpserver

import (
	"context"
	"fmt"

	"launchbay/internal/dto"
	"launchbay/internal/service"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Dimension groups belong to the organization; each application is on one,
// and its valid combinations are that application's deploy targets.

type dimensionGroupRef struct {
	DimensionGroup string `json:"dimension_group" jsonschema:"The dimension group: its ID from list_dimension_groups, or its exact name"`
}

type dimensionGroupSummary struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	ETag        string `json:"etag" jsonschema:"The dimension group as now stored, to send as etag with update_dimension_group or delete_dimension_group"`
}

type listDimensionGroupsInput struct{}

type listDimensionGroupsOutput struct {
	DimensionGroups []dimensionGroupSummary `json:"dimension_groups"`
}

type dimensionGroupOutput struct {
	dimensionGroupSummary
	Config  map[string]any `json:"config,omitempty" jsonschema:"Its dimensions, their types and values, and its rules; see get_guide topic dimension-groups"`
	DryRun  bool           `json:"dry_run,omitempty" jsonschema:"Set when this was a dry run, which changed nothing"`
	Summary string         `json:"summary,omitempty" jsonschema:"One line saying what happened and what to do next"`
}

type createDimensionGroupInput struct {
	Name        string         `json:"name" jsonschema:"The dimension group's name"`
	Description string         `json:"description" jsonschema:"What the dimension group is for; may be empty"`
	Config      map[string]any `json:"config" jsonschema:"Its dimensions, their types and values, and its rules; see get_guide topic dimension-groups"`
	DryRun      bool           `json:"dry_run,omitempty" jsonschema:"Check the dimension group without creating it"`
}

type updateDimensionGroupInput struct {
	dimensionGroupRef
	Name        *string        `json:"name,omitempty" jsonschema:"A new name; leave out to keep it"`
	Description *string        `json:"description,omitempty" jsonschema:"A new description; leave out to keep it"`
	Config      map[string]any `json:"config,omitempty" jsonschema:"The whole config, which replaces the stored one; leave out to keep it. Start from what get_dimension_group returns"`
	ETag        string         `json:"etag" jsonschema:"The etag list_dimension_groups or get_dimension_group returned. The edit is refused when the dimension group has changed since"`
	DryRun      bool           `json:"dry_run,omitempty" jsonschema:"Check the edit, including the etag, without saving anything"`
}

type deleteDimensionGroupInput struct {
	dimensionGroupRef
	ETag   string `json:"etag" jsonschema:"The etag list_dimension_groups or get_dimension_group returned. The delete is refused when the dimension group has changed since"`
	DryRun bool   `json:"dry_run,omitempty" jsonschema:"Check the delete, including the etag, without deleting anything"`
}

type reassignInput struct {
	Application    string `json:"application" jsonschema:"The application: its ID from list_applications, or its exact name"`
	DimensionGroup string `json:"dimension_group" jsonschema:"The dimension group to put it on: its ID from list_dimension_groups, or its exact name"`
}

type reassignDimensionGroupInput struct {
	reassignInput
	ETag   string `json:"etag" jsonschema:"The etag get_application returned: reassigning changes the application. It is refused when the application has changed since"`
	DryRun bool   `json:"dry_run,omitempty" jsonschema:"Check the reassign, including the etag, without changing anything"`
}

func listDimensionGroups(deps Dependencies) mcp.ToolHandlerFor[listDimensionGroupsInput, listDimensionGroupsOutput] {
	return func(ctx context.Context, req *mcp.CallToolRequest, _ listDimensionGroupsInput) (*mcp.CallToolResult, listDimensionGroupsOutput, error) {
		out := listDimensionGroupsOutput{DimensionGroups: []dimensionGroupSummary{}}
		ctx, principal, err := authorize(ctx, req, service.ScopeRead)
		if err != nil {
			return nil, out, err
		}
		groups, err := deps.DimensionGroups.GetAllByOrganizationPublicID(ctx, principal.OrganizationID)
		if err != nil {
			return nil, out, toolError(err)
		}
		for _, g := range groups {
			out.DimensionGroups = append(out.DimensionGroups, summarizeDimensionGroup(g.ID, g.Name, g.Description, g.ETag))
		}
		return nil, out, nil
	}
}

func getDimensionGroup(deps Dependencies) mcp.ToolHandlerFor[dimensionGroupRef, dimensionGroupOutput] {
	return func(ctx context.Context, req *mcp.CallToolRequest, in dimensionGroupRef) (*mcp.CallToolResult, dimensionGroupOutput, error) {
		var out dimensionGroupOutput
		ctx, principal, err := authorize(ctx, req, service.ScopeRead)
		if err != nil {
			return nil, out, err
		}
		ref, err := deps.DimensionGroups.Resolve(ctx, principal.OrganizationID, in.DimensionGroup)
		if err != nil {
			return nil, out, toolError(err)
		}
		group, etag, err := deps.DimensionGroups.GetByPublicID(ctx, ref.ID, principal.OrganizationID)
		if err != nil {
			return nil, out, toolError(err)
		}
		return nil, dimensionGroupDetail(group, etag), nil
	}
}

func createDimensionGroup(deps Dependencies) mcp.ToolHandlerFor[createDimensionGroupInput, dimensionGroupOutput] {
	return func(ctx context.Context, req *mcp.CallToolRequest, in createDimensionGroupInput) (*mcp.CallToolResult, dimensionGroupOutput, error) {
		var out dimensionGroupOutput
		ctx, principal, err := authorize(ctx, req, service.ScopeConfigure)
		if err != nil {
			return nil, out, err
		}
		body, err := requestBody[dto.CreateDimensionGroupRequestModel](map[string]any{
			"name": in.Name, "description": in.Description, "config": in.Config,
		})
		if err != nil {
			return nil, out, err
		}

		// The same service call as POST .../dimension-groups.
		group, etag, err := deps.DimensionGroups.Create(ctx, principal.OrganizationID, body, in.DryRun)
		if err != nil {
			return nil, out, writeError(err, "get_dimension_group")
		}

		out = dimensionGroupDetail(group, etag)
		out.DryRun = in.DryRun
		if in.DryRun {
			// Nothing was stored, so there is nothing to name or write over.
			out.ID, out.ETag = "", ""
		}
		out.Summary = outcome(in.DryRun, fmt.Sprintf("Created dimension group %s. Put an application on it with create_application or reassign_dimension_group.", group.Name))
		return nil, out, nil
	}
}

func updateDimensionGroup(deps Dependencies) mcp.ToolHandlerFor[updateDimensionGroupInput, dimensionGroupOutput] {
	return func(ctx context.Context, req *mcp.CallToolRequest, in updateDimensionGroupInput) (*mcp.CallToolResult, dimensionGroupOutput, error) {
		var out dimensionGroupOutput
		ctx, principal, err := authorize(ctx, req, service.ScopeConfigure)
		if err != nil {
			return nil, out, err
		}
		ref, err := deps.DimensionGroups.Resolve(ctx, principal.OrganizationID, in.DimensionGroup)
		if err != nil {
			return nil, out, toolError(err)
		}
		if err := requireETag(in.ETag, "get_dimension_group"); err != nil {
			return nil, out, err
		}
		body, err := requestBody[dto.UpdateDimensionGroupRequestModel](withoutNil(map[string]any{
			"name": in.Name, "description": in.Description, "config": in.Config,
		}))
		if err != nil {
			return nil, out, err
		}

		// The same service call as PUT .../dimension-groups/{id}.
		group, etag, err := deps.DimensionGroups.Update(ctx, ref.ID, principal.OrganizationID, body, in.ETag, in.DryRun)
		if err != nil {
			return nil, out, writeError(err, "get_dimension_group")
		}

		out = dimensionGroupDetail(group, etagAfter(in.DryRun, in.ETag, etag))
		out.DryRun = in.DryRun
		out.Summary = outcome(in.DryRun, fmt.Sprintf("Saved dimension group %s. Send the returned etag with the next change.", group.Name))
		return nil, out, nil
	}
}

func deleteDimensionGroup(deps Dependencies) mcp.ToolHandlerFor[deleteDimensionGroupInput, dimensionGroupOutput] {
	return func(ctx context.Context, req *mcp.CallToolRequest, in deleteDimensionGroupInput) (*mcp.CallToolResult, dimensionGroupOutput, error) {
		var out dimensionGroupOutput
		ctx, principal, err := authorize(ctx, req, service.ScopeConfigure)
		if err != nil {
			return nil, out, err
		}
		ref, err := deps.DimensionGroups.Resolve(ctx, principal.OrganizationID, in.DimensionGroup)
		if err != nil {
			return nil, out, toolError(err)
		}
		if err := requireETag(in.ETag, "get_dimension_group"); err != nil {
			return nil, out, err
		}

		// The same service call as DELETE .../dimension-groups/{id}.
		if err := deps.DimensionGroups.Delete(ctx, ref.ID, principal.OrganizationID, in.ETag, in.DryRun); err != nil {
			return nil, out, writeError(err, "get_dimension_group")
		}

		out.dimensionGroupSummary = summarizeDimensionGroup(ref.ID, ref.Name, ref.Description, etagAfter(in.DryRun, in.ETag, ""))
		out.DryRun = in.DryRun
		out.Summary = outcome(in.DryRun, fmt.Sprintf("Deleted dimension group %s.", ref.Name))
		return nil, out, nil
	}
}

// previewReassignDimensionGroup returns the preview as REST does. It goes out
// as plain JSON, since the schema the SDK infers for a uuid.UUID is a byte
// array.
func previewReassignDimensionGroup(deps Dependencies) mcp.ToolHandlerFor[reassignInput, map[string]any] {
	return func(ctx context.Context, req *mcp.CallToolRequest, in reassignInput) (*mcp.CallToolResult, map[string]any, error) {
		ctx, principal, err := authorize(ctx, req, service.ScopeRead)
		if err != nil {
			return nil, nil, err
		}
		app, group, err := resolveReassign(ctx, deps, principal.OrganizationID, in)
		if err != nil {
			return nil, nil, err
		}
		preview, err := deps.Reassign.Preview(ctx, principal.OrganizationID, app.ApplicationGroupID, app.ID, group.ID)
		if err != nil {
			return nil, nil, toolError(err)
		}
		return nil, asJSON(preview), nil
	}
}

func reassignDimensionGroup(deps Dependencies) mcp.ToolHandlerFor[reassignDimensionGroupInput, applicationWriteOutput] {
	return func(ctx context.Context, req *mcp.CallToolRequest, in reassignDimensionGroupInput) (*mcp.CallToolResult, applicationWriteOutput, error) {
		var out applicationWriteOutput
		ctx, principal, err := authorize(ctx, req, service.ScopeConfigure)
		if err != nil {
			return nil, out, err
		}
		app, group, err := resolveReassign(ctx, deps, principal.OrganizationID, in.reassignInput)
		if err != nil {
			return nil, out, err
		}
		if err := requireETag(in.ETag, "get_application"); err != nil {
			return nil, out, err
		}

		// The same service call as POST .../reassign-dimension-group.
		detail, etag, err := deps.Reassign.Reassign(ctx, principal.OrganizationID, app.ApplicationGroupID, app.ID,
			dto.ReassignDimensionGroupRequestModel{DimensionGroupID: group.ID}, in.ETag, in.DryRun)
		if err != nil {
			return nil, out, writeError(err, "get_application")
		}

		out = applicationWritten(detail, &dto.ApplicationGroupListResponseModel{ID: app.ApplicationGroupID, Name: app.ApplicationGroupName}, etagAfter(in.DryRun, in.ETag, etag), in.DryRun)
		out.Summary = outcome(in.DryRun, fmt.Sprintf("Put %s on dimension group %s. Send the returned etag with the next change to the application.", app.Name, group.Name))
		return nil, out, nil
	}
}

func resolveReassign(ctx context.Context, deps Dependencies, org uuid.UUID, in reassignInput) (*service.ApplicationRef, *dto.DimensionGroupListResponseModel, error) {
	app, err := deps.Applications.Resolve(ctx, org, in.Application)
	if err != nil {
		return nil, nil, toolError(err)
	}
	group, err := deps.DimensionGroups.Resolve(ctx, org, in.DimensionGroup)
	if err != nil {
		return nil, nil, toolError(err)
	}
	return app, group, nil
}

func summarizeDimensionGroup(id uuid.UUID, name, description, etag string) dimensionGroupSummary {
	return dimensionGroupSummary{ID: id.String(), Name: name, Description: description, ETag: etag}
}

func dimensionGroupDetail(group *dto.DimensionGroupDetailResponseModel, etag string) dimensionGroupOutput {
	return dimensionGroupOutput{
		dimensionGroupSummary: summarizeDimensionGroup(group.ID, group.Name, group.Description, etag),
		Config:                asJSON(group.Config),
	}
}
