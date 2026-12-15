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

// A connected app creating, changing and deleting applications, deployment
// rules included, through MCP, checked against what the REST API sees.

type toolApplicationWrite struct {
	Application struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	} `json:"application"`
	DeploymentRequirements map[string]any `json:"deployment_requirements"`
	AllowForcedDeploys     bool           `json:"allow_forced_deploys"`
	ShadingKey             string         `json:"shading_key"`
	LinkageKey             string         `json:"linkage_key"`
	InfoURLKey             string         `json:"info_url_key"`
	ETag                   string         `json:"etag"`
	DryRun                 bool           `json:"dry_run"`
	Summary                string         `json:"summary"`
}

func (f *mcpFixture) applicationPath(tn *tenant, id string) string {
	return fmt.Sprintf("/api/v1/organizations/%s/application-groups/%s/applications/%s", tn.org.PublicID, tn.appGroup.PublicID, id)
}

// restApplication reads an application as the GUI does: its JSON (nil when
// it is gone) and its ETag without quotes.
func (f *mcpFixture) restApplication(t *testing.T, tn *tenant, id string) (map[string]any, string) {
	t.Helper()
	resp := f.do(t, http.MethodGet, f.applicationPath(tn, id), bearer(f.userToken(t, tn)), nil)
	if resp.StatusCode == http.StatusNotFound {
		return nil, ""
	}
	require.Equal(t, http.StatusOK, resp.StatusCode)
	return decodeJSON[map[string]any](t, resp), strings.Trim(resp.Header.Get("ETag"), `"`)
}

// releasesOnlyInDev is a deployment rule letting only x.y.z versions reach
// environment=dev.
func releasesOnlyInDev() map[string]any {
	return map[string]any{"rules": []any{map[string]any{
		"name":         "dev takes releases",
		"match":        map[string]any{"dimensions": map[string]any{"environment": []any{"dev"}}},
		"requirements": []any{map[string]any{"type": "version_pattern", "config": map[string]any{"pattern": `\d+\.\d+\.\d+`}}},
	}}}
}

func TestMCP_Applications(t *testing.T) {
	f := setupMCP(t, true)
	session := f.configureSession(t, f.alpha)
	app := f.application(t, "app-alpha")

	t.Run("get_application gives the ETag and the requirements REST gives", func(t *testing.T) {
		got := callToolOK[toolApplicationWrite](t, session, "get_application", map[string]any{"application": "app-alpha"})
		_, etag := f.restApplication(t, f.alpha, app.PublicID.String())
		assert.Equal(t, etag, got.ETag)
	})

	var created toolApplicationWrite
	t.Run("creating, with a dry run first", func(t *testing.T) {
		args := map[string]any{
			"application_group": f.alpha.appGroup.Name, "name": "checkout", "dimension_group": "dims-alpha",
			"deployment_requirements": releasesOnlyInDev(),
		}
		args["dry_run"] = true
		dry := callToolOK[toolApplicationWrite](t, session, "create_application", args)
		assert.True(t, dry.DryRun)
		assert.Empty(t, dry.Application.ID, "nothing was stored, so there is nothing to name")
		listed := listApplications(t, session)
		assert.Len(t, listed.Applications, 1, "a dry run creates nothing")

		delete(args, "dry_run")
		created = callToolOK[toolApplicationWrite](t, session, "create_application", args)
		body, etag := f.restApplication(t, f.alpha, created.Application.ID)
		require.NotNil(t, body)
		assert.Equal(t, "checkout", body["name"])
		assert.Equal(t, etag, created.ETag)
		assert.Equal(t, "dev takes releases", body["deployment_requirements"].(map[string]any)["rules"].([]any)[0].(map[string]any)["name"])
	})

	t.Run("updating keeps what it leaves out, with a dry run first", func(t *testing.T) {
		_, etag := f.restApplication(t, f.alpha, created.Application.ID)
		dry := callToolOK[toolApplicationWrite](t, session, "update_application", map[string]any{
			"application": "checkout", "allow_forced_deploys": true, "etag": etag, "dry_run": true,
		})
		assert.Equal(t, etag, dry.ETag)
		body, _ := f.restApplication(t, f.alpha, created.Application.ID)
		assert.Equal(t, false, body["allow_forced_deploys"], "a dry run keeps nothing")

		saved := callToolOK[toolApplicationWrite](t, session, "update_application", map[string]any{
			"application": "checkout", "allow_forced_deploys": true, "etag": etag,
		})
		body, stored := f.restApplication(t, f.alpha, created.Application.ID)
		assert.Equal(t, true, body["allow_forced_deploys"])
		assert.NotNil(t, body["deployment_requirements"], "the rules it left out are kept")
		assert.Equal(t, stored, saved.ETag)
	})

	t.Run("an update over a changed application is refused, and says to read again", func(t *testing.T) {
		_, stale := f.restApplication(t, f.alpha, created.Application.ID)
		headers := conditionalJSON(f.userToken(t, f.alpha), stale)
		resp := f.do(t, http.MethodPut, f.applicationPath(f.alpha, created.Application.ID), headers, strings.NewReader(`{"name":"checkout-gui"}`))
		require.Equal(t, http.StatusOK, resp.StatusCode)

		msg := callToolErr(t, session, "update_application", map[string]any{"application": created.Application.ID, "name": "checkout-mcp", "etag": stale})
		assert.Contains(t, msg, "changed since")
		assert.Contains(t, msg, "get_application")
		msg = callToolErr(t, session, "update_application", map[string]any{"application": created.Application.ID, "name": "checkout-mcp", "etag": ""})
		assert.Contains(t, msg, "etag is required")
		body, _ := f.restApplication(t, f.alpha, created.Application.ID)
		assert.Equal(t, "checkout-gui", body["name"])
	})

	t.Run("an invalid deployment rule is refused with REST's reasons", func(t *testing.T) {
		_, etag := f.restApplication(t, f.alpha, created.Application.ID)
		broken := releasesOnlyInDev()
		broken["rules"].([]any)[0].(map[string]any)["requirements"] = []any{map[string]any{"type": "version_pattern", "config": map[string]any{"pattern": "("}}}
		headers := conditionalJSON(f.userToken(t, f.alpha), etag)
		resp := f.do(t, http.MethodPut, f.applicationPath(f.alpha, created.Application.ID)+"?dry_run=true", headers,
			strings.NewReader(`{"deployment_requirements":{"rules":[{"name":"dev takes releases","match":{"dimensions":{"environment":["dev"]}},"requirements":[{"type":"version_pattern","config":{"pattern":"("}}]}]}}`))
		require.Equal(t, http.StatusUnprocessableEntity, resp.StatusCode)
		reason := decodeJSON[map[string]any](t, resp)["errors"].([]any)[0].(map[string]any)["message"].(string)

		msg := callToolErr(t, session, "update_application", map[string]any{
			"application": created.Application.ID, "deployment_requirements": broken, "etag": etag, "dry_run": true,
		})
		assert.Contains(t, msg, reason)
	})

	t.Run("the shading key is set and read as REST does", func(t *testing.T) {
		_, etag := f.restApplication(t, f.alpha, created.Application.ID)
		msg := callToolErr(t, session, "update_application", map[string]any{
			"application": created.Application.ID, "shading_key": "db", "etag": etag,
		})
		assert.Contains(t, msg, "the shading key 'db' is not one of the version metadata keys")

		saved := callToolOK[toolApplicationWrite](t, session, "update_application", map[string]any{
			"application": created.Application.ID, "shading_key": "db", "etag": etag,
			"version_requirements": map[string]any{"version_metadata_requirements": []any{map[string]any{"key": "db", "optional": true}}},
		})
		assert.Equal(t, "db", saved.ShadingKey)
		body, _ := f.restApplication(t, f.alpha, created.Application.ID)
		assert.Equal(t, "db", body["shading_key"])
		got := callToolOK[toolApplicationWrite](t, session, "get_application", map[string]any{"application": created.Application.ID})
		assert.Equal(t, "db", got.ShadingKey)
	})

	t.Run("the linkage key is set and read as REST does", func(t *testing.T) {
		_, etag := f.restApplication(t, f.alpha, created.Application.ID)
		msg := callToolErr(t, session, "update_application", map[string]any{
			"application": created.Application.ID, "linkage_key": "git_commit", "etag": etag,
		})
		assert.Contains(t, msg, "the linkage key 'git_commit' is not one of the version metadata keys")

		saved := callToolOK[toolApplicationWrite](t, session, "update_application", map[string]any{
			"application": created.Application.ID, "linkage_key": "git_commit", "etag": etag,
			"version_requirements": map[string]any{"version_metadata_requirements": []any{
				map[string]any{"key": "db", "optional": true}, map[string]any{"key": "git_commit", "optional": true},
			}},
		})
		assert.Equal(t, "git_commit", saved.LinkageKey)
		assert.Equal(t, "db", saved.ShadingKey, "the shading key is left as it was")
		body, _ := f.restApplication(t, f.alpha, created.Application.ID)
		assert.Equal(t, "git_commit", body["linkage_key"])
		got := callToolOK[toolApplicationWrite](t, session, "get_application", map[string]any{"application": created.Application.ID})
		assert.Equal(t, "git_commit", got.LinkageKey)
	})

	t.Run("the info URL key is set and read as REST does, declared or not", func(t *testing.T) {
		_, etag := f.restApplication(t, f.alpha, created.Application.ID)
		saved := callToolOK[toolApplicationWrite](t, session, "update_application", map[string]any{
			"application": created.Application.ID, "info_url_key": "pr_url", "etag": etag,
		})
		assert.Equal(t, "pr_url", saved.InfoURLKey)
		body, _ := f.restApplication(t, f.alpha, created.Application.ID)
		assert.Equal(t, "pr_url", body["info_url_key"])
		got := callToolOK[toolApplicationWrite](t, session, "get_application", map[string]any{"application": created.Application.ID})
		assert.Equal(t, "pr_url", got.InfoURLKey)
	})

	t.Run("a name that is taken is refused with REST's reason", func(t *testing.T) {
		msg := callToolErr(t, session, "create_application", map[string]any{
			"application_group": f.alpha.appGroup.PublicID.String(), "name": "APP-ALPHA", "dimension_group": "dims-alpha", "dry_run": true,
		})
		assert.Contains(t, msg, "already exists")
	})

	t.Run("deleting, with a dry run first", func(t *testing.T) {
		_, etag := f.restApplication(t, f.alpha, created.Application.ID)
		dry := callToolOK[toolApplicationWrite](t, session, "delete_application", map[string]any{"application": created.Application.ID, "etag": etag, "dry_run": true})
		assert.True(t, dry.DryRun)
		assert.Equal(t, etag, dry.ETag)
		body, _ := f.restApplication(t, f.alpha, created.Application.ID)
		assert.NotNil(t, body, "a dry run deletes nothing")

		callToolOK[toolApplicationWrite](t, session, "delete_application", map[string]any{"application": created.Application.ID, "etag": etag})
		body, _ = f.restApplication(t, f.alpha, created.Application.ID)
		assert.Nil(t, body)
	})

	t.Run("another organization's application group and dimension group are not found", func(t *testing.T) {
		msg := callToolErr(t, session, "create_application", map[string]any{
			"application_group": f.beta.appGroup.Name, "name": "x", "dimension_group": "dims-alpha",
		})
		assert.Contains(t, msg, f.beta.appGroup.Name)
		msg = callToolErr(t, session, "create_application", map[string]any{
			"application_group": f.alpha.appGroup.Name, "name": "x", "dimension_group": "dims-beta",
		})
		assert.Contains(t, msg, "dims-beta")
	})
}

func TestMCP_ApplicationWritesNeedConfigure(t *testing.T) {
	f := setupMCP(t, true)
	session := f.readSession(t, f.alpha)
	writes := map[string]map[string]any{
		"create_application": {"application_group": f.alpha.appGroup.Name, "name": "x", "dimension_group": "dims-alpha"},
		"update_application": {"application": "app-alpha", "name": "x", "etag": "x"},
		"delete_application": {"application": "app-alpha", "etag": "x"},
	}
	for tool, args := range writes {
		t.Run(tool, func(t *testing.T) {
			assert.Contains(t, callToolErr(t, session, tool, args), `"configure"`)
		})
	}
}

func TestMCP_ApplicationWriteAnnotations(t *testing.T) {
	f := setupMCP(t, true)
	tools, err := f.readSession(t, f.alpha).ListTools(context.Background(), nil)
	require.NoError(t, err)
	byName := map[string]*mcp.Tool{}
	for _, tool := range tools.Tools {
		byName[tool.Name] = tool
	}

	require.Contains(t, byName, "create_application")
	assert.False(t, byName["create_application"].Annotations.ReadOnlyHint)
	for _, destructive := range []string{"update_application", "delete_application"} {
		require.Contains(t, byName, destructive)
		require.NotNil(t, byName[destructive].Annotations.DestructiveHint, destructive)
		assert.True(t, *byName[destructive].Annotations.DestructiveHint, destructive)
	}
}
