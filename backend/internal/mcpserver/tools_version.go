package mcpserver

import (
	"context"
	"fmt"
	"strings"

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

// maxListedVersionsInError bounds the versions an unknown-version error names.
const maxListedVersionsInError = 10

// resolveVersion finds one of the application's versions, drafts included, by
// its ID or, failing that, its version string: a version string may itself
// look like an ID. Both are single-row lookups; the application's versions are
// only listed to name the recent ones when neither finds it.
func resolveVersion(ctx context.Context, deps Dependencies, org uuid.UUID, ref *service.ApplicationRef, version string) (*dto.VersionDetailResponseModel, error) {
	version = strings.TrimSpace(version)
	if version == "" {
		return nil, fmt.Errorf("version is required: a version string or ID of %s, from get_application", ref.Name)
	}
	if id, err := uuid.Parse(version); err == nil {
		v, err := deps.Versions.GetByPublicID(ctx, id, org, ref.ApplicationGroupID, ref.ID)
		if err == nil {
			return v, nil
		}
		if !ent.IsNotFound(err) {
			return nil, toolError(err)
		}
	}
	v, err := deps.Versions.GetByVersion(ctx, version, org, ref.ApplicationGroupID, ref.ID)
	if err == nil {
		return v, nil
	}
	if !ent.IsNotFound(err) {
		return nil, toolError(err)
	}

	recent, err := deps.Versions.GetAllByApplicationPublicIDPaginated(ctx, org, ref.ApplicationGroupID, ref.ID,
		service.VersionQueryParams{IncludeDrafts: true, Limit: maxListedVersionsInError})
	if err != nil {
		return nil, toolError(err)
	}
	if len(recent.Data) == 0 {
		return nil, fmt.Errorf("version %q not found: %s has no versions", version, ref.Name)
	}
	names := make([]string, len(recent.Data))
	for i, v := range recent.Data {
		names[i] = v.Version
	}
	return nil, fmt.Errorf("version %q not found in %s; its most recent versions are: %s", version, ref.Name, strings.Join(names, ", "))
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
		v, err := resolveVersion(ctx, deps, org, ref, in.Version)
		if err != nil {
			return nil, out, err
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
