package mcpserver

import (
	"context"
	"fmt"

	"launchbay/internal/dto"
	"launchbay/internal/service"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Creating, updating and deleting applications. An application's settings
// are its name, its version and deployment requirements, whether it allows
// forced deploys, its shading key, its linkage key and its info URL key; its step sequence and target variables have tools of their
// own.

type createApplicationInput struct {
	ApplicationGroup       string         `json:"application_group" jsonschema:"The application group to create it in: its ID or its exact name"`
	Name                   string         `json:"name" jsonschema:"The application's name, unique within its application group ignoring case"`
	DimensionGroup         string         `json:"dimension_group" jsonschema:"The dimension group whose valid combinations are its deploy targets: its ID or its exact name"`
	VersionRequirements    map[string]any `json:"version_requirements,omitempty" jsonschema:"What a version must be to be created; see get_guide topic deployment-requirements"`
	DeploymentRequirements map[string]any `json:"deployment_requirements,omitempty" jsonschema:"The deployment rules; see get_guide topic deployment-requirements"`
	AllowForcedDeploys     *bool          `json:"allow_forced_deploys,omitempty" jsonschema:"Whether a deploy may be forced past the deployment requirements, with a reason. Off when left out"`
	ShadingKey             *string        `json:"shading_key,omitempty" jsonschema:"The version metadata key the release tree shades versions by: one of the keys version_requirements declares, optional ones included. No shading when left out"`
	LinkageKey             *string        `json:"linkage_key,omitempty" jsonschema:"The version metadata key whose equal values mark two versions as the same build, such as the commit they were built from, which the release tree links: one of the keys version_requirements declares, optional ones included. No linkage when left out"`
	InfoURLKey             *string        `json:"info_url_key,omitempty" jsonschema:"The version metadata key whose value, an http or https address, has more about a version, such as its pull request or build. Free text: it need not be a declared key. None when left out"`
	DryRun                 bool           `json:"dry_run,omitempty" jsonschema:"Check the application without creating it"`
}

type updateApplicationInput struct {
	Application            string         `json:"application" jsonschema:"The application: its ID from list_applications, or its exact name"`
	Name                   *string        `json:"name,omitempty" jsonschema:"A new name; leave out to keep it"`
	VersionRequirements    map[string]any `json:"version_requirements,omitempty" jsonschema:"The whole version requirements, which replace the stored ones; leave out to keep them"`
	DeploymentRequirements map[string]any `json:"deployment_requirements,omitempty" jsonschema:"The whole deployment requirements, every deployment rule, which replace the stored ones; leave out to keep them. Start from what get_application returns"`
	AllowForcedDeploys     *bool          `json:"allow_forced_deploys,omitempty" jsonschema:"Whether a deploy may be forced past the deployment requirements; leave out to keep it"`
	ShadingKey             *string        `json:"shading_key,omitempty" jsonschema:"The version metadata key the release tree shades versions by: one of the keys the version requirements declare, optional ones included. An empty string turns shading off; leave out to keep it. Version requirements that stop declaring the shading key are refused unless this changes it too"`
	LinkageKey             *string        `json:"linkage_key,omitempty" jsonschema:"The version metadata key whose equal values mark two versions as the same build, which the release tree links: one of the keys the version requirements declare, optional ones included. An empty string turns linkage off; leave out to keep it. Version requirements that stop declaring the linkage key are refused unless this changes it too"`
	InfoURLKey             *string        `json:"info_url_key,omitempty" jsonschema:"The version metadata key whose value, an http or https address, has more about a version. Free text: it need not be a declared key. An empty string turns it off; leave out to keep it"`
	ETag                   string         `json:"etag" jsonschema:"The etag get_application returned. The update is refused when the application has changed since"`
	DryRun                 bool           `json:"dry_run,omitempty" jsonschema:"Check the update, including the etag, without saving anything"`
}

type deleteApplicationInput struct {
	Application string `json:"application" jsonschema:"The application: its ID from list_applications, or its exact name"`
	ETag        string `json:"etag" jsonschema:"The etag get_application returned. The delete is refused when the application has changed since"`
	DryRun      bool   `json:"dry_run,omitempty" jsonschema:"Check the delete, including the etag, without deleting anything"`
}

type applicationWriteOutput struct {
	Application            applicationSummary          `json:"application"`
	VersionRequirements    *dto.VersionRequirements    `json:"version_requirements,omitempty"`
	DeploymentRequirements *dto.DeploymentRequirements `json:"deployment_requirements,omitempty"`
	AllowForcedDeploys     bool                        `json:"allow_forced_deploys"`
	ShadingKey             string                      `json:"shading_key,omitempty" jsonschema:"The version metadata key the release tree shades versions by; absent for no shading"`
	LinkageKey             string                      `json:"linkage_key,omitempty" jsonschema:"The version metadata key whose equal values the release tree links versions by; absent for no linkage"`
	InfoURLKey             string                      `json:"info_url_key,omitempty" jsonschema:"The version metadata key whose http or https value has more about a version; absent for none"`
	ETag                   string                      `json:"etag" jsonschema:"The application's settings as now stored, to send as etag with the next update_application or delete_application"`
	DryRun                 bool                        `json:"dry_run,omitempty" jsonschema:"Set when this was a dry run, which changed nothing"`
	Summary                string                      `json:"summary" jsonschema:"One line saying what happened and what to do next"`
}

func createApplication(deps Dependencies) mcp.ToolHandlerFor[createApplicationInput, applicationWriteOutput] {
	return func(ctx context.Context, req *mcp.CallToolRequest, in createApplicationInput) (*mcp.CallToolResult, applicationWriteOutput, error) {
		var out applicationWriteOutput
		ctx, principal, err := authorize(ctx, req, service.ScopeConfigure)
		if err != nil {
			return nil, out, err
		}
		org := principal.OrganizationID
		group, err := deps.ApplicationGroup.Resolve(ctx, org, in.ApplicationGroup)
		if err != nil {
			return nil, out, toolError(err)
		}
		dimensionGroup, err := deps.DimensionGroups.Resolve(ctx, org, in.DimensionGroup)
		if err != nil {
			return nil, out, toolError(err)
		}
		body, err := requestBody[dto.CreateApplicationRequestModel](withoutNil(map[string]any{
			"name":                    in.Name,
			"dimension_group_id":      dimensionGroup.ID.String(),
			"version_requirements":    in.VersionRequirements,
			"deployment_requirements": in.DeploymentRequirements,
			"allow_forced_deploys":    in.AllowForcedDeploys,
			"shading_key":             in.ShadingKey,
			"linkage_key":             in.LinkageKey,
			"info_url_key":            in.InfoURLKey,
		}))
		if err != nil {
			return nil, out, err
		}

		// The same service call as POST .../applications.
		app, etag, err := deps.Applications.Create(ctx, org, group.ID, body, in.DryRun)
		if err != nil {
			return nil, out, writeError(err, "get_application")
		}

		out = applicationWritten(app, group, etag, in.DryRun)
		if in.DryRun {
			// Nothing was stored, so there is nothing to name or write over.
			out.Application.ID, out.ETag = "", ""
		}
		out.Summary = outcome(in.DryRun, fmt.Sprintf("Created %s in %s, with an example step sequence that waits a second. Replace it with save_step_sequence.", app.Name, group.Name))
		return nil, out, nil
	}
}

func updateApplication(deps Dependencies) mcp.ToolHandlerFor[updateApplicationInput, applicationWriteOutput] {
	return func(ctx context.Context, req *mcp.CallToolRequest, in updateApplicationInput) (*mcp.CallToolResult, applicationWriteOutput, error) {
		var out applicationWriteOutput
		ctx, principal, err := authorize(ctx, req, service.ScopeConfigure)
		if err != nil {
			return nil, out, err
		}
		ref, err := deps.Applications.Resolve(ctx, principal.OrganizationID, in.Application)
		if err != nil {
			return nil, out, toolError(err)
		}
		if err := requireETag(in.ETag, "get_application"); err != nil {
			return nil, out, err
		}
		body, err := requestBody[dto.UpdateApplicationRequestModel](withoutNil(map[string]any{
			"name":                    in.Name,
			"version_requirements":    in.VersionRequirements,
			"deployment_requirements": in.DeploymentRequirements,
			"allow_forced_deploys":    in.AllowForcedDeploys,
			"shading_key":             in.ShadingKey,
			"linkage_key":             in.LinkageKey,
			"info_url_key":            in.InfoURLKey,
		}))
		if err != nil {
			return nil, out, err
		}

		// The same service call as PUT .../applications/{id}.
		app, etag, err := deps.Applications.Update(ctx, ref.ID, principal.OrganizationID, ref.ApplicationGroupID, body, in.ETag, in.DryRun)
		if err != nil {
			return nil, out, writeError(err, "get_application")
		}

		out = applicationWritten(app, &dto.ApplicationGroupListResponseModel{ID: ref.ApplicationGroupID, Name: ref.ApplicationGroupName}, etagAfter(in.DryRun, in.ETag, etag), in.DryRun)
		out.Summary = outcome(in.DryRun, fmt.Sprintf("Saved %s's settings. Send the returned etag with the next change.", app.Name))
		return nil, out, nil
	}
}

func deleteApplication(deps Dependencies) mcp.ToolHandlerFor[deleteApplicationInput, applicationWriteOutput] {
	return func(ctx context.Context, req *mcp.CallToolRequest, in deleteApplicationInput) (*mcp.CallToolResult, applicationWriteOutput, error) {
		var out applicationWriteOutput
		ctx, principal, err := authorize(ctx, req, service.ScopeConfigure)
		if err != nil {
			return nil, out, err
		}
		ref, err := deps.Applications.Resolve(ctx, principal.OrganizationID, in.Application)
		if err != nil {
			return nil, out, toolError(err)
		}
		if err := requireETag(in.ETag, "get_application"); err != nil {
			return nil, out, err
		}

		// The same service call as DELETE .../applications/{id}.
		if err := deps.Applications.Delete(ctx, ref.ID, principal.OrganizationID, ref.ApplicationGroupID, in.ETag, in.DryRun); err != nil {
			return nil, out, writeError(err, "get_application")
		}

		out = applicationWriteOutput{Application: summarize(ref), ETag: etagAfter(in.DryRun, in.ETag, ""), DryRun: in.DryRun}
		out.Summary = outcome(in.DryRun, fmt.Sprintf("Deleted %s.", ref.Name))
		return nil, out, nil
	}
}

func applicationWritten(app *dto.ApplicationDetailResponseModel, group *dto.ApplicationGroupListResponseModel, etag string, dryRun bool) applicationWriteOutput {
	return applicationWriteOutput{
		Application: applicationSummary{
			ID: app.ID.String(), Name: app.Name, ApplicationGroup: group.Name, ApplicationGroupID: group.ID.String(),
		},
		VersionRequirements:    app.VersionRequirements,
		DeploymentRequirements: app.DeploymentRequirements,
		AllowForcedDeploys:     app.AllowForcedDeploys,
		ShadingKey:             app.ShadingKey,
		LinkageKey:             app.LinkageKey,
		InfoURLKey:             app.InfoURLKey,
		ETag:                   etag,
		DryRun:                 dryRun,
	}
}

// withoutNil is a request body without the fields a tool's caller left out,
// so that REST's "omit to keep it" applies to them, and with the ones given
// as plain JSON values, as REST decodes them.
func withoutNil(body map[string]any) map[string]any {
	present := make(map[string]any, len(body))
	for key, value := range body {
		switch v := value.(type) {
		case *string:
			if v != nil {
				present[key] = *v
			}
		case *bool:
			if v != nil {
				present[key] = *v
			}
		case map[string]any:
			if v != nil {
				present[key] = v
			}
		case string:
			present[key] = v
		}
	}
	return present
}
