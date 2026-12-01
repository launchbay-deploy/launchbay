package mcpserver

import (
	"context"

	"launchbay/ent"
	"launchbay/internal/dto"
	"launchbay/internal/service"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type getVersionInput struct {
	Application string `json:"application" jsonschema:"The application: its ID from list_applications, or its exact name"`
	Version     string `json:"version" jsonschema:"The version: its ID, or its exact version string such as 1.4.2"`
}

type getVersionOutput struct {
	Application applicationSummary `json:"application"`
	ID          string             `json:"id"`
	Version     string             `json:"version"`
	Draft       bool               `json:"draft" jsonschema:"Whether the version is a draft, which cannot be deployed until it is published"`
	CreatedAt   string             `json:"created_at"`
	Metadata    map[string]any     `json:"metadata" jsonschema:"The metadata the version was created or last updated with, such as a git SHA or build number"`
}

// lookupVersion finds a version by its ID or, failing that, its version
// string: a version string may itself look like an ID.
func lookupVersion(ctx context.Context, versions service.VersionService, org, appGroup, app uuid.UUID, idOrVersion string) (*dto.VersionDetailResponseModel, error) {
	if id, err := uuid.Parse(idOrVersion); err == nil {
		v, err := versions.GetByPublicID(ctx, id, org, appGroup, app)
		if err == nil || !ent.IsNotFound(err) {
			return v, err
		}
	}
	return versions.GetByVersion(ctx, idOrVersion, org, appGroup, app)
}

func getVersion(deps Dependencies) mcp.ToolHandlerFor[getVersionInput, getVersionOutput] {
	return func(ctx context.Context, req *mcp.CallToolRequest, in getVersionInput) (*mcp.CallToolResult, getVersionOutput, error) {
		var out getVersionOutput
		ctx, principal, err := authorize(ctx, req, service.ScopeRead)
		if err != nil {
			return nil, out, err
		}
		org := principal.OrganizationID

		ref, err := deps.Applications.Resolve(ctx, org, in.Application)
		if err != nil {
			return nil, out, toolError(err)
		}
		v, err := lookupVersion(ctx, deps.Versions, org, ref.ApplicationGroupID, ref.ID, in.Version)
		if err != nil {
			return nil, out, toolError(err)
		}

		out.Application = summarize(ref)
		out.ID = v.ID.String()
		out.Version = v.Version
		out.Draft = v.Draft
		out.CreatedAt = formatTime(v.CreatedAt)
		out.Metadata = v.Metadata
		return nil, out, nil
	}
}
