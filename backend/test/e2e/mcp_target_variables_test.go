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

// A connected app reading and saving an application's target variables
// through MCP, checked against what the REST API sees.

type toolTargetVariables struct {
	Application struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	} `json:"application"`
	Variables []map[string]any `json:"variables"`
	ETag      string           `json:"etag"`
	DryRun    bool             `json:"dry_run"`
	Summary   string           `json:"summary"`
}

func (f *mcpFixture) targetVariablesPath(tn *tenant, appID string) string {
	return fmt.Sprintf("/api/v1/organizations/%s/application-groups/%s/applications/%s/target-variables", tn.org.PublicID, tn.appGroup.PublicID, appID)
}

// restTargetVariables reads target variables as the GUI does: the value of
// target_server's first entry ("" when there is none) and the ETag without
// quotes.
func (f *mcpFixture) restTargetVariables(t *testing.T, tn *tenant, appID string) (string, string) {
	t.Helper()
	resp := f.do(t, http.MethodGet, f.targetVariablesPath(tn, appID), bearer(f.userToken(t, tn)), nil)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	body := decodeJSON[map[string]any](t, resp)
	value := ""
	for _, v := range body["variables"].([]any) {
		variable := v.(map[string]any)
		if variable["name"] == "target_server" {
			value, _ = variable["entries"].([]any)[0].(map[string]any)["value"].(string)
		}
	}
	return value, strings.Trim(resp.Header.Get("ETag"), `"`)
}

func targetServerVariables(value string) []any {
	return []any{map[string]any{"name": "target_server", "entries": []any{
		map[string]any{"value": value},
	}}}
}

func TestMCP_TargetVariables(t *testing.T) {
	f := setupMCP(t, true)
	session := f.configureSession(t, f.alpha)
	app := f.application(t, "app-alpha")
	appID := app.PublicID.String()

	t.Run("reading gives the ETag REST gives", func(t *testing.T) {
		got := callToolOK[toolTargetVariables](t, f.readSession(t, f.alpha), "get_target_variables", map[string]any{"application": "app-alpha"})
		_, etag := f.restTargetVariables(t, f.alpha, appID)
		assert.Equal(t, etag, got.ETag)
		assert.Empty(t, got.Variables)
	})

	t.Run("previewing resolves the document for every deploy target and changes nothing", func(t *testing.T) {
		preview := callToolOK[map[string]any](t, f.readSession(t, f.alpha), "preview_target_variables", map[string]any{
			"application": "app-alpha", "variables": targetServerVariables("previewed"),
		})
		raw, _ := json.Marshal(preview)
		assert.Contains(t, string(raw), "previewed")
		value, _ := f.restTargetVariables(t, f.alpha, appID)
		assert.Empty(t, value)
	})

	t.Run("saving, with a dry run first", func(t *testing.T) {
		_, etag := f.restTargetVariables(t, f.alpha, appID)
		dry := callToolOK[toolTargetVariables](t, session, "save_target_variables", map[string]any{
			"application": "app-alpha", "variables": targetServerVariables("dry"), "etag": etag, "dry_run": true,
		})
		assert.True(t, dry.DryRun)
		assert.Equal(t, etag, dry.ETag)
		value, _ := f.restTargetVariables(t, f.alpha, appID)
		assert.Empty(t, value, "a dry run keeps nothing")

		saved := callToolOK[toolTargetVariables](t, session, "save_target_variables", map[string]any{
			"application": "app-alpha", "variables": targetServerVariables("prod-server"), "etag": etag,
		})
		value, stored := f.restTargetVariables(t, f.alpha, appID)
		assert.Equal(t, "prod-server", value)
		assert.Equal(t, stored, saved.ETag)
	})

	t.Run("a save over changed target variables is refused, and says to read again", func(t *testing.T) {
		_, stale := f.restTargetVariables(t, f.alpha, appID)
		headers := conditionalJSON(f.userToken(t, f.alpha), stale)
		resp := f.do(t, http.MethodPut, f.targetVariablesPath(f.alpha, appID), headers,
			strings.NewReader(`{"variables":[{"name":"target_server","entries":[{"value":"gui"}]}]}`))
		require.Equal(t, http.StatusOK, resp.StatusCode)

		msg := callToolErr(t, session, "save_target_variables", map[string]any{
			"application": "app-alpha", "variables": targetServerVariables("mcp"), "etag": stale,
		})
		assert.Contains(t, msg, "changed since")
		assert.Contains(t, msg, "get_target_variables")
		msg = callToolErr(t, session, "save_target_variables", map[string]any{
			"application": "app-alpha", "variables": targetServerVariables("mcp"), "etag": "",
		})
		assert.Contains(t, msg, "etag is required")
		value, _ := f.restTargetVariables(t, f.alpha, appID)
		assert.Equal(t, "gui", value)
	})

	t.Run("a secret entry naming a secret nothing holds is refused with REST's reason", func(t *testing.T) {
		_, etag := f.restTargetVariables(t, f.alpha, appID)
		secretive := `{"variables":[{"name":"db_password","entries":[{"secret":"NO_SUCH_SECRET"}]}]}`
		headers := conditionalJSON(f.userToken(t, f.alpha), etag)
		resp := f.do(t, http.MethodPut, f.targetVariablesPath(f.alpha, appID)+"?dry_run=true", headers, strings.NewReader(secretive))
		require.Equal(t, http.StatusUnprocessableEntity, resp.StatusCode)
		reason := decodeJSON[map[string]any](t, resp)["detail"].(string)

		msg := callToolErr(t, session, "save_target_variables", map[string]any{
			"application": "app-alpha", "etag": etag,
			"variables": []any{map[string]any{"name": "db_password", "entries": []any{map[string]any{"secret": "NO_SUCH_SECRET"}}}},
		})
		assert.Contains(t, msg, reason)
	})
}

func TestMCP_TargetVariablesNeverShowASecretsValue(t *testing.T) {
	f := setupMCP(t, true)
	session := f.configureSession(t, f.alpha)
	appID := f.application(t, "app-alpha").PublicID.String()

	const value = "s3cr3t-value-never-shown"
	headers := bearer(f.userToken(t, f.alpha))
	headers["Content-Type"] = "application/json"
	resp := f.do(t, http.MethodPost, fmt.Sprintf("/api/v1/organizations/%s/secrets", f.alpha.org.PublicID), headers,
		strings.NewReader(`{"name":"DB_PASSWORD","value":"`+value+`"}`))
	require.Equal(t, http.StatusCreated, resp.StatusCode)

	variables := []any{map[string]any{"name": "db_password", "entries": []any{map[string]any{"secret": "DB_PASSWORD"}}}}
	_, etag := f.restTargetVariables(t, f.alpha, appID)
	outputs := []any{
		callToolOK[map[string]any](t, session, "save_target_variables", map[string]any{"application": "app-alpha", "variables": variables, "etag": etag}),
		callToolOK[map[string]any](t, session, "get_target_variables", map[string]any{"application": "app-alpha"}),
		callToolOK[map[string]any](t, session, "preview_target_variables", map[string]any{"application": "app-alpha", "variables": variables}),
	}
	for _, out := range outputs {
		raw, err := json.Marshal(out)
		require.NoError(t, err)
		assert.Contains(t, string(raw), "DB_PASSWORD", "the secret is named")
		assert.NotContains(t, string(raw), value, "its value never appears")
	}
}

func TestMCP_TargetVariablesSaveNeedsConfigure(t *testing.T) {
	f := setupMCP(t, true)
	msg := callToolErr(t, f.readSession(t, f.alpha), "save_target_variables", map[string]any{
		"application": "app-alpha", "variables": targetServerVariables("x"), "etag": "x",
	})
	assert.Contains(t, msg, `"configure"`)
}

func TestMCP_TargetVariablesToolAnnotations(t *testing.T) {
	f := setupMCP(t, true)
	tools, err := f.readSession(t, f.alpha).ListTools(context.Background(), nil)
	require.NoError(t, err)
	byName := map[string]*mcp.Tool{}
	for _, tool := range tools.Tools {
		byName[tool.Name] = tool
	}

	for _, read := range []string{"get_target_variables", "preview_target_variables"} {
		require.Contains(t, byName, read)
		assert.True(t, byName[read].Annotations.ReadOnlyHint, read)
	}
	save := byName["save_target_variables"]
	require.NotNil(t, save)
	require.NotNil(t, save.Annotations.DestructiveHint)
	assert.True(t, *save.Annotations.DestructiveHint)
	assert.Contains(t, save.Description, "replaces")
}
