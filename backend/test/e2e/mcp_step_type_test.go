package e2e

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A connected app working with the organization's step types through MCP,
// checked against what the REST API sees.

type toolStepType struct {
	ID        string         `json:"id"`
	Name      string         `json:"name"`
	Version   string         `json:"version"`
	Type      string         `json:"type"`
	EntrySpec map[string]any `json:"entry_spec"`
	ETag      string         `json:"etag"`
	DryRun    bool           `json:"dry_run"`
	Summary   string         `json:"summary"`
}

type toolStepTypes struct {
	StepTypes []toolStepType `json:"step_types"`
}

func echoEntry(image string) map[string]any {
	return map[string]any{
		"inputDefinition": []any{map[string]any{"name": "message", "type": "string", "required": true, "renderable": false}},
		"spec":            map[string]any{"type": "RunDockerContainerV1", "dockerImage": image},
	}
}

func (f *mcpFixture) stepTypesPath(tn *tenant) string {
	return fmt.Sprintf("/api/v1/organizations/%s/step-type-registry", tn.org.PublicID)
}

// restStepType reads a step type as the GUI does: its image (or "" when it
// is gone) and its ETag without quotes.
func (f *mcpFixture) restStepType(t *testing.T, tn *tenant, id string) (string, string) {
	t.Helper()
	resp := f.do(t, http.MethodGet, f.stepTypesPath(tn)+"/"+id, bearer(f.userToken(t, tn)), nil)
	if resp.StatusCode == http.StatusNotFound {
		return "", ""
	}
	require.Equal(t, http.StatusOK, resp.StatusCode)
	body := decodeJSON[map[string]any](t, resp)
	image := body["entrySpec"].(map[string]any)["spec"].(map[string]any)["dockerImage"].(string)
	return image, strings.Trim(resp.Header.Get("ETag"), `"`)
}

// restWriteStepType sends a step type write as the GUI does.
func (f *mcpFixture) restWriteStepType(t *testing.T, tn *tenant, method, path, etag string, body any) (int, map[string]any) {
	t.Helper()
	headers := bearer(f.userToken(t, tn))
	headers["Content-Type"] = "application/json"
	if etag != "" {
		headers["If-Match"] = quoted(etag)
	}
	encoded, err := json.Marshal(body)
	require.NoError(t, err)
	resp := f.do(t, method, f.stepTypesPath(tn)+path, headers, strings.NewReader(string(encoded)))
	var out map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, out
}

func TestMCP_StepTypes(t *testing.T) {
	f := setupMCP(t, true)
	session := f.configureSession(t, f.alpha)
	register := func(name, version, image string, dryRun bool) toolStepType {
		return callToolOK[toolStepType](t, session, "register_step_type", map[string]any{
			"name": name, "version": version, "type": "RunDockerContainerV1", "entry_spec": echoEntry(image), "dry_run": dryRun,
		})
	}

	t.Run("a dry run registers nothing", func(t *testing.T) {
		dry := register("custom.echo", "1", "alpine:3", true)
		assert.True(t, dry.DryRun)
		assert.Contains(t, dry.Summary, "nothing was changed")
		listed := callToolOK[toolStepTypes](t, session, "list_step_types", map[string]any{})
		assert.Empty(t, listed.StepTypes)
	})

	echo := register("custom.echo", "1", "alpine:3", false)

	t.Run("registering stores the step type, as REST sees it", func(t *testing.T) {
		image, etag := f.restStepType(t, f.alpha, echo.ID)
		assert.Equal(t, "alpine:3", image)
		assert.Equal(t, etag, echo.ETag)
	})

	t.Run("listing and reading give the ETag REST gives", func(t *testing.T) {
		_, etag := f.restStepType(t, f.alpha, echo.ID)
		listed := callToolOK[toolStepTypes](t, f.readSession(t, f.alpha), "list_step_types", map[string]any{})
		require.Len(t, listed.StepTypes, 1)
		assert.Equal(t, "custom.echo", listed.StepTypes[0].Name)
		assert.Equal(t, etag, listed.StepTypes[0].ETag)

		byName := callToolOK[toolStepType](t, session, "get_step_type", map[string]any{"step_type": "custom.echo"})
		assert.Equal(t, echo.ID, byName.ID)
		assert.Equal(t, etag, byName.ETag)
		assert.Equal(t, "alpine:3", byName.EntrySpec["spec"].(map[string]any)["dockerImage"])
	})

	t.Run("a name with several versions needs the version", func(t *testing.T) {
		register("custom.echo", "2", "alpine:3.20", false)
		msg := callToolErr(t, session, "get_step_type", map[string]any{"step_type": "custom.echo"})
		assert.Contains(t, msg, "1")
		assert.Contains(t, msg, "2")

		got := callToolOK[toolStepType](t, session, "get_step_type", map[string]any{"step_type": "custom.echo", "version": "1"})
		assert.Equal(t, echo.ID, got.ID)
	})

	t.Run("registering a name and version that exist is refused with REST's reason", func(t *testing.T) {
		status, body := f.restWriteStepType(t, f.alpha, http.MethodPost, "", "", map[string]any{
			"name": "custom.echo", "version": "1", "type": "RunDockerContainerV1", "entrySpec": echoEntry("other:1"),
		})
		require.Equal(t, http.StatusBadRequest, status, "%v", body)
		msg := callToolErr(t, session, "register_step_type", map[string]any{
			"name": "custom.echo", "version": "1", "type": "RunDockerContainerV1", "entry_spec": echoEntry("other:1"),
		})
		assert.Contains(t, msg, body["detail"].(string))
	})

	t.Run("what REST's request schema refuses is refused the same way", func(t *testing.T) {
		loose := echoEntry("alpine:3")
		loose["inputDefinition"] = []any{map[string]any{"name": "message", "type": "string", "required": true}}
		status, body := f.restWriteStepType(t, f.alpha, http.MethodPost, "", "", map[string]any{
			"name": "custom.loose", "version": "1", "type": "RunDockerContainerV1", "entrySpec": loose,
		})
		require.Equal(t, http.StatusUnprocessableEntity, status, "%v", body)
		reason := body["errors"].([]any)[0].(map[string]any)["message"].(string)

		msg := callToolErr(t, session, "register_step_type", map[string]any{
			"name": "custom.loose", "version": "1", "type": "RunDockerContainerV1", "entry_spec": loose, "dry_run": true,
		})
		assert.Contains(t, msg, reason)

		msg = callToolErr(t, session, "register_step_type", map[string]any{
			"name": "custom.loose", "version": "1", "type": "NotAThing", "entry_spec": echoEntry("alpine:3"), "dry_run": true,
		})
		assert.Contains(t, msg, "type")
	})

	t.Run("editing in place, with a dry run first", func(t *testing.T) {
		_, etag := f.restStepType(t, f.alpha, echo.ID)
		dry := callToolOK[toolStepType](t, session, "update_step_type", map[string]any{
			"step_type": echo.ID, "entry_spec": echoEntry("alpine:3.21"), "etag": etag, "dry_run": true,
		})
		assert.Equal(t, etag, dry.ETag)
		image, _ := f.restStepType(t, f.alpha, echo.ID)
		assert.Equal(t, "alpine:3", image, "a dry run keeps nothing")

		saved := callToolOK[toolStepType](t, session, "update_step_type", map[string]any{
			"step_type": "custom.echo", "version": "1", "entry_spec": echoEntry("alpine:3.21"), "etag": etag,
		})
		image, stored := f.restStepType(t, f.alpha, echo.ID)
		assert.Equal(t, "alpine:3.21", image)
		assert.Equal(t, stored, saved.ETag)
	})

	t.Run("an edit over a changed step type is refused, and says to read again", func(t *testing.T) {
		_, stale := f.restStepType(t, f.alpha, echo.ID)
		status, _ := f.restWriteStepType(t, f.alpha, http.MethodPut, "/"+echo.ID, stale, map[string]any{"entrySpec": echoEntry("gui:1")})
		require.Equal(t, http.StatusOK, status)

		msg := callToolErr(t, session, "update_step_type", map[string]any{
			"step_type": echo.ID, "entry_spec": echoEntry("mcp:1"), "etag": stale,
		})
		assert.Contains(t, msg, "changed since")
		assert.Contains(t, msg, "get_step_type")
		msg = callToolErr(t, session, "delete_step_type", map[string]any{"step_type": echo.ID, "etag": stale})
		assert.Contains(t, msg, "changed since")

		msg = callToolErr(t, session, "update_step_type", map[string]any{
			"step_type": echo.ID, "entry_spec": echoEntry("mcp:1"), "etag": "",
		})
		assert.Contains(t, msg, "etag is required")
		image, _ := f.restStepType(t, f.alpha, echo.ID)
		assert.Equal(t, "gui:1", image)
	})

	t.Run("an invalid entry spec is refused with REST's reason", func(t *testing.T) {
		_, etag := f.restStepType(t, f.alpha, echo.ID)
		invalid := echoEntry("alpine:3")
		invalid["inputDefinition"] = []any{map[string]any{"name": "message", "type": "string", "required": false, "renderable": false}}
		status, body := f.restWriteStepType(t, f.alpha, http.MethodPut, "/"+echo.ID, etag, map[string]any{"entrySpec": invalid})
		require.Equal(t, http.StatusBadRequest, status)

		msg := callToolErr(t, session, "update_step_type", map[string]any{
			"step_type": echo.ID, "entry_spec": invalid, "etag": etag, "dry_run": true,
		})
		assert.Contains(t, msg, body["detail"].(string))
	})

	t.Run("deleting, with a dry run first", func(t *testing.T) {
		_, etag := f.restStepType(t, f.alpha, echo.ID)
		dry := callToolOK[toolStepType](t, session, "delete_step_type", map[string]any{"step_type": echo.ID, "etag": etag, "dry_run": true})
		assert.True(t, dry.DryRun)
		assert.Equal(t, etag, dry.ETag, "the etag to delete with is still the one sent")
		image, _ := f.restStepType(t, f.alpha, echo.ID)
		assert.Equal(t, "gui:1", image, "a dry run deletes nothing")

		callToolOK[toolStepType](t, session, "delete_step_type", map[string]any{"step_type": echo.ID, "etag": etag})
		image, _ = f.restStepType(t, f.alpha, echo.ID)
		assert.Empty(t, image)
	})

	t.Run("another organization's step types are not there", func(t *testing.T) {
		other := callToolOK[toolStepTypes](t, f.configureSession(t, f.beta), "list_step_types", map[string]any{})
		assert.Empty(t, other.StepTypes)
	})
}

func TestMCP_StepTypeWritesNeedConfigure(t *testing.T) {
	f := setupMCP(t, true)
	session := f.readSession(t, f.alpha)

	writes := map[string]map[string]any{
		"register_step_type": {"name": "custom.echo", "version": "1", "type": "RunDockerContainerV1", "entry_spec": echoEntry("alpine:3")},
		"update_step_type":   {"step_type": "custom.echo", "entry_spec": echoEntry("alpine:3"), "etag": "x"},
		"delete_step_type":   {"step_type": "custom.echo", "etag": "x"},
	}
	for tool, args := range writes {
		t.Run(tool, func(t *testing.T) {
			assert.Contains(t, callToolErr(t, session, tool, args), `"configure"`)
		})
	}
}

func TestMCP_StepTypeToolAnnotations(t *testing.T) {
	f := setupMCP(t, true)
	tools, err := f.readSession(t, f.alpha).ListTools(context.Background(), nil)
	require.NoError(t, err)
	byName := map[string]*mcp.Tool{}
	for _, tool := range tools.Tools {
		byName[tool.Name] = tool
	}

	for _, read := range []string{"list_step_types", "get_step_type"} {
		require.Contains(t, byName, read)
		assert.True(t, byName[read].Annotations.ReadOnlyHint, read)
	}
	require.Contains(t, byName, "register_step_type")
	assert.False(t, byName["register_step_type"].Annotations.ReadOnlyHint)
	for _, destructive := range []string{"update_step_type", "delete_step_type"} {
		require.Contains(t, byName, destructive)
		tool := byName[destructive]
		require.NotNil(t, tool.Annotations.DestructiveHint, destructive)
		assert.True(t, *tool.Annotations.DestructiveHint, destructive)
		assert.Contains(t, tool.Description, "every step sequence", destructive)
	}
}
