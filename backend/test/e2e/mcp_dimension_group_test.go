package e2e

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A connected app setting up dimension groups and reassigning an application
// to one through MCP, checked against what the REST API sees.

type toolDimensionGroup struct {
	ID          string         `json:"id"`
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Config      map[string]any `json:"config"`
	ETag        string         `json:"etag"`
	DryRun      bool           `json:"dry_run"`
	Summary     string         `json:"summary"`
}

type toolDimensionGroups struct {
	DimensionGroups []toolDimensionGroup `json:"dimension_groups"`
}

func (f *mcpFixture) dimensionGroupPath(tn *tenant, id string) string {
	return fmt.Sprintf("/api/v1/organizations/%s/dimension-groups/%s", tn.org.PublicID, id)
}

// restDimensionGroup reads a dimension group as the GUI does: its
// environments (nil when it is gone) and its ETag without quotes.
func (f *mcpFixture) restDimensionGroup(t *testing.T, tn *tenant, id string) ([]any, string) {
	t.Helper()
	resp := f.do(t, http.MethodGet, f.dimensionGroupPath(tn, id), bearer(f.userToken(t, tn)), nil)
	if resp.StatusCode == http.StatusNotFound {
		return nil, ""
	}
	require.Equal(t, http.StatusOK, resp.StatusCode)
	body := decodeJSON[map[string]any](t, resp)
	environments, _ := body["config"].(map[string]any)["dimensions"].(map[string]any)["environment"].([]any)
	return environments, strings.Trim(resp.Header.Get("ETag"), `"`)
}

func environmentsConfig(values ...string) map[string]any {
	listed := make([]any, len(values))
	for i, v := range values {
		listed[i] = v
	}
	return map[string]any{"dimensions": map[string]any{"environment": listed}, "rules": []any{}}
}

func TestMCP_DimensionGroups(t *testing.T) {
	f := setupMCP(t, true)
	session := f.configureSession(t, f.alpha)

	t.Run("a dry run creates nothing", func(t *testing.T) {
		dry := callToolOK[toolDimensionGroup](t, session, "create_dimension_group", map[string]any{
			"name": "stages", "description": "", "config": environmentsConfig("dev", "prod"), "dry_run": true,
		})
		assert.True(t, dry.DryRun)
		assert.Empty(t, dry.ID)
		listed := callToolOK[toolDimensionGroups](t, session, "list_dimension_groups", map[string]any{})
		for _, g := range listed.DimensionGroups {
			assert.NotEqual(t, "stages", g.Name)
		}
	})

	stages := callToolOK[toolDimensionGroup](t, session, "create_dimension_group", map[string]any{
		"name": "stages", "description": "dev and prod", "config": environmentsConfig("dev", "prod"),
	})

	t.Run("creating stores it, and reading gives the ETag REST gives", func(t *testing.T) {
		environments, etag := f.restDimensionGroup(t, f.alpha, stages.ID)
		assert.Equal(t, []any{"dev", "prod"}, environments)
		assert.Equal(t, etag, stages.ETag)

		got := callToolOK[toolDimensionGroup](t, f.readSession(t, f.alpha), "get_dimension_group", map[string]any{"dimension_group": "stages"})
		assert.Equal(t, etag, got.ETag)
		assert.Equal(t, stages.ID, got.ID)

		listed := callToolOK[toolDimensionGroups](t, session, "list_dimension_groups", map[string]any{})
		found := false
		for _, g := range listed.DimensionGroups {
			if g.ID == stages.ID {
				found = true
				assert.Equal(t, etag, g.ETag)
			}
		}
		assert.True(t, found)
	})

	t.Run("editing, with a dry run first", func(t *testing.T) {
		_, etag := f.restDimensionGroup(t, f.alpha, stages.ID)
		dry := callToolOK[toolDimensionGroup](t, session, "update_dimension_group", map[string]any{
			"dimension_group": stages.ID, "config": environmentsConfig("dev", "staging", "prod"), "etag": etag, "dry_run": true,
		})
		assert.Equal(t, etag, dry.ETag)
		environments, _ := f.restDimensionGroup(t, f.alpha, stages.ID)
		assert.Equal(t, []any{"dev", "prod"}, environments, "a dry run keeps nothing")

		saved := callToolOK[toolDimensionGroup](t, session, "update_dimension_group", map[string]any{
			"dimension_group": "stages", "config": environmentsConfig("dev", "staging", "prod"), "etag": etag,
		})
		environments, stored := f.restDimensionGroup(t, f.alpha, stages.ID)
		assert.Equal(t, []any{"dev", "staging", "prod"}, environments)
		assert.Equal(t, stored, saved.ETag)
	})

	t.Run("an edit over a changed group is refused, and says to read again", func(t *testing.T) {
		_, stale := f.restDimensionGroup(t, f.alpha, stages.ID)
		headers := conditionalJSON(f.userToken(t, f.alpha), stale)
		resp := f.do(t, http.MethodPut, f.dimensionGroupPath(f.alpha, stages.ID), headers,
			strings.NewReader(`{"config":{"dimensions":{"environment":["dev","prod"]},"rules":[]}}`))
		require.Equal(t, http.StatusOK, resp.StatusCode)

		msg := callToolErr(t, session, "update_dimension_group", map[string]any{
			"dimension_group": stages.ID, "config": environmentsConfig("mcp"), "etag": stale,
		})
		assert.Contains(t, msg, "changed since")
		assert.Contains(t, msg, "get_dimension_group")
		msg = callToolErr(t, session, "update_dimension_group", map[string]any{
			"dimension_group": stages.ID, "config": environmentsConfig("mcp"), "etag": "",
		})
		assert.Contains(t, msg, "etag is required")
	})

	t.Run("an invalid value is refused with REST's reason", func(t *testing.T) {
		_, etag := f.restDimensionGroup(t, f.alpha, stages.ID)
		headers := conditionalJSON(f.userToken(t, f.alpha), etag)
		resp := f.do(t, http.MethodPut, f.dimensionGroupPath(f.alpha, stages.ID)+"?dry_run=true", headers,
			strings.NewReader(`{"config":{"dimensions":{"environment":["Not A Label"]},"rules":[]}}`))
		require.Equal(t, http.StatusBadRequest, resp.StatusCode)
		reason := decodeJSON[map[string]any](t, resp)["detail"].(string)

		msg := callToolErr(t, session, "update_dimension_group", map[string]any{
			"dimension_group": stages.ID, "config": environmentsConfig("Not A Label"), "etag": etag, "dry_run": true,
		})
		assert.Contains(t, msg, reason)
	})

	t.Run("reassigning an application, previewed and dry-run first", func(t *testing.T) {
		preview := callToolOK[map[string]any](t, session, "preview_reassign_dimension_group", map[string]any{
			"application": "app-alpha", "dimension_group": "stages",
		})
		assert.Contains(t, preview, "invalid_combinations")

		app := callToolOK[toolApplicationWrite](t, session, "get_application", map[string]any{"application": "app-alpha"})
		dry := callToolOK[toolApplicationWrite](t, session, "reassign_dimension_group", map[string]any{
			"application": "app-alpha", "dimension_group": "stages", "etag": app.ETag, "dry_run": true,
		})
		assert.Equal(t, app.ETag, dry.ETag)
		body, _ := f.restApplication(t, f.alpha, app.Application.ID)
		assert.NotEqual(t, stages.ID, body["dimension_group_id"], "a dry run changes nothing")

		done := callToolOK[toolApplicationWrite](t, session, "reassign_dimension_group", map[string]any{
			"application": "app-alpha", "dimension_group": "stages", "etag": app.ETag,
		})
		body, etag := f.restApplication(t, f.alpha, app.Application.ID)
		assert.Equal(t, stages.ID, body["dimension_group_id"])
		assert.Equal(t, etag, done.ETag)

		msg := callToolErr(t, session, "reassign_dimension_group", map[string]any{
			"application": "app-alpha", "dimension_group": "dims-alpha", "etag": app.ETag,
		})
		assert.Contains(t, msg, "changed since")
		assert.Contains(t, msg, "get_application")
	})

	t.Run("deleting, with a dry run first", func(t *testing.T) {
		spare := callToolOK[toolDimensionGroup](t, session, "create_dimension_group", map[string]any{
			"name": "spare", "description": "", "config": environmentsConfig("dev"),
		})
		dry := callToolOK[toolDimensionGroup](t, session, "delete_dimension_group", map[string]any{
			"dimension_group": "spare", "etag": spare.ETag, "dry_run": true,
		})
		assert.Equal(t, spare.ETag, dry.ETag)
		environments, _ := f.restDimensionGroup(t, f.alpha, spare.ID)
		assert.NotNil(t, environments, "a dry run deletes nothing")

		callToolOK[toolDimensionGroup](t, session, "delete_dimension_group", map[string]any{"dimension_group": "spare", "etag": spare.ETag})
		environments, _ = f.restDimensionGroup(t, f.alpha, spare.ID)
		assert.Nil(t, environments)
	})

	t.Run("another organization's dimension groups are not there", func(t *testing.T) {
		msg := callToolErr(t, session, "get_dimension_group", map[string]any{"dimension_group": "dims-beta"})
		assert.Contains(t, msg, "dims-beta")
	})
}

func TestMCP_DimensionGroupWritesNeedConfigure(t *testing.T) {
	f := setupMCP(t, true)
	session := f.readSession(t, f.alpha)
	writes := map[string]map[string]any{
		"create_dimension_group":   {"name": "x", "description": "", "config": environmentsConfig("dev")},
		"update_dimension_group":   {"dimension_group": "dims-alpha", "config": environmentsConfig("dev"), "etag": "x"},
		"delete_dimension_group":   {"dimension_group": "dims-alpha", "etag": "x"},
		"reassign_dimension_group": {"application": "app-alpha", "dimension_group": "dims-alpha", "etag": "x"},
	}
	for tool, args := range writes {
		t.Run(tool, func(t *testing.T) {
			assert.Contains(t, callToolErr(t, session, tool, args), `"configure"`)
		})
	}
}

func TestMCP_DimensionGroupToolAnnotations(t *testing.T) {
	f := setupMCP(t, true)
	tools, err := f.readSession(t, f.alpha).ListTools(context.Background(), nil)
	require.NoError(t, err)
	byName := map[string]*mcp.Tool{}
	for _, tool := range tools.Tools {
		byName[tool.Name] = tool
	}

	for _, read := range []string{"list_dimension_groups", "get_dimension_group", "preview_reassign_dimension_group"} {
		require.Contains(t, byName, read)
		assert.True(t, byName[read].Annotations.ReadOnlyHint, read)
	}
	require.Contains(t, byName, "create_dimension_group")
	assert.False(t, byName["create_dimension_group"].Annotations.ReadOnlyHint)
	for _, destructive := range []string{"update_dimension_group", "delete_dimension_group", "reassign_dimension_group"} {
		require.Contains(t, byName, destructive)
		require.NotNil(t, byName[destructive].Annotations.DestructiveHint, destructive)
		assert.True(t, *byName[destructive].Annotations.DestructiveHint, destructive)
		assert.Contains(t, byName[destructive].Description, "invalid combination", destructive)
	}
	assert.Contains(t, byName["update_dimension_group"].Description, "every application on the group")
}
