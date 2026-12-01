package e2e

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"launchbay/ent"
	"launchbay/ent/application"
	"launchbay/internal/service"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A connected app reading and saving an application's step sequence through
// MCP, checked against what the REST API sees.

type toolStepSequence struct {
	Application struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	} `json:"application"`
	StepSequence map[string]any `json:"step_sequence"`
	ETag         string         `json:"etag"`
	DryRun       bool           `json:"dry_run"`
	Summary      string         `json:"summary"`
}

// configureSession is a connected app granted read and configure.
func (f *mcpFixture) configureSession(t *testing.T, tn *tenant) *mcp.ClientSession {
	t.Helper()
	access, _ := f.connectTokensWithScopes(t, tn, f.register(t, "Claude Code"), service.ScopeRead, service.ScopeConfigure)
	session, err := f.mcpSession(t, access)
	require.NoError(t, err)
	return session
}

func (f *mcpFixture) application(t *testing.T, name string) *ent.Application {
	t.Helper()
	app, err := f.client.Application.Query().Where(application.Name(name)).Only(context.Background())
	require.NoError(t, err)
	return app
}

func (f *mcpFixture) stepSequencePath(tn *tenant, app *ent.Application) string {
	return fmt.Sprintf("/api/v1/organizations/%s/application-groups/%s/applications/%s/step-sequence-definition",
		tn.org.PublicID, tn.appGroup.PublicID, app.PublicID)
}

// restStepSequence reads the step sequence as the GUI does, and its ETag
// without the quotes HTTP puts around it.
func (f *mcpFixture) restStepSequence(t *testing.T, tn *tenant, app *ent.Application) (map[string]any, string) {
	t.Helper()
	resp := f.do(t, http.MethodGet, f.stepSequencePath(tn, app), bearer(f.userToken(t, tn)), nil)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	body := decodeJSON[map[string]any](t, resp)
	definition, _ := body["step_sequence_definition"].(map[string]any)
	return definition, strings.Trim(resp.Header.Get("ETag"), `"`)
}

// restSaveStepSequence saves as the GUI does and returns the response.
func (f *mcpFixture) restSaveStepSequence(t *testing.T, tn *tenant, app *ent.Application, etag string, definition map[string]any) (int, map[string]any) {
	t.Helper()
	body, err := json.Marshal(map[string]any{"step_sequence_definition": definition})
	require.NoError(t, err)
	headers := bearer(f.userToken(t, tn))
	headers["Content-Type"] = "application/json"
	headers["If-Match"] = quoted(etag)
	resp := f.do(t, http.MethodPut, f.stepSequencePath(tn, app), headers, strings.NewReader(string(body)))
	return resp.StatusCode, decodeJSON[map[string]any](t, resp)
}

// loggingSequence is a step sequence with one log step, told apart by its
// message.
func loggingSequence(message string) map[string]any {
	raw, _ := json.Marshal(sequenceWith(message).StepSequenceDefinition)
	var definition map[string]any
	_ = json.Unmarshal(raw, &definition)
	return definition
}

func TestMCP_StepSequence(t *testing.T) {
	f := setupMCP(t, true)
	app := f.application(t, "app-alpha")
	_, etag := f.restStepSequence(t, f.alpha, app)
	status, _ := f.restSaveStepSequence(t, f.alpha, app, etag, loggingSequence("from the GUI"))
	require.Equal(t, http.StatusOK, status)

	session := f.configureSession(t, f.alpha)

	t.Run("reading returns the stored step sequence and the ETag REST gives it", func(t *testing.T) {
		got := callToolOK[toolStepSequence](t, session, "get_step_sequence", map[string]any{"application": "app-alpha"})
		stored, etag := f.restStepSequence(t, f.alpha, app)
		assert.Equal(t, app.PublicID.String(), got.Application.ID)
		assert.Equal(t, stored, got.StepSequence)
		assert.Equal(t, etag, got.ETag)
	})

	t.Run("reading needs only read", func(t *testing.T) {
		got := callToolOK[toolStepSequence](t, f.readSession(t, f.alpha), "get_step_sequence", map[string]any{"application": "app-alpha"})
		assert.Equal(t, "from the GUI", loggedMessage(got.StepSequence))
	})

	t.Run("a dry run checks the save and changes nothing", func(t *testing.T) {
		read := callToolOK[toolStepSequence](t, session, "get_step_sequence", map[string]any{"application": "app-alpha"})
		got := callToolOK[toolStepSequence](t, session, "save_step_sequence", map[string]any{
			"application": "app-alpha", "step_sequence": loggingSequence("dry"), "etag": read.ETag, "dry_run": true,
		})
		assert.True(t, got.DryRun)
		assert.Equal(t, "dry", loggedMessage(got.StepSequence))
		assert.Equal(t, read.ETag, got.ETag, "nothing was saved, so the etag to save with is still the one read")

		quoted := callToolOK[toolStepSequence](t, session, "save_step_sequence", map[string]any{
			"application": "app-alpha", "step_sequence": loggingSequence("dry"), "etag": `W/"` + read.ETag + `"`, "dry_run": true,
		})
		assert.Equal(t, read.ETag, quoted.ETag, "an etag sent as HTTP writes it comes back as get_step_sequence gives it")
		assert.Contains(t, got.Summary, "nothing was changed")

		stored, etag := f.restStepSequence(t, f.alpha, app)
		assert.Equal(t, "from the GUI", loggedMessage(stored))
		assert.Equal(t, read.ETag, etag)
	})

	t.Run("saving replaces the step sequence, as REST sees it", func(t *testing.T) {
		read := callToolOK[toolStepSequence](t, session, "get_step_sequence", map[string]any{"application": "app-alpha"})
		got := callToolOK[toolStepSequence](t, session, "save_step_sequence", map[string]any{
			"application": "app-alpha", "step_sequence": loggingSequence("from MCP"), "etag": read.ETag,
		})
		assert.False(t, got.DryRun)

		stored, etag := f.restStepSequence(t, f.alpha, app)
		assert.Equal(t, "from MCP", loggedMessage(stored))
		assert.Equal(t, etag, got.ETag, "the etag returned is the one to save with next")
		assert.NotEqual(t, read.ETag, got.ETag)
	})

	t.Run("an etag from before a GUI edit is refused, and says to read again", func(t *testing.T) {
		read := callToolOK[toolStepSequence](t, session, "get_step_sequence", map[string]any{"application": "app-alpha"})
		status, _ := f.restSaveStepSequence(t, f.alpha, app, read.ETag, loggingSequence("edited in the GUI"))
		require.Equal(t, http.StatusOK, status)

		for _, dryRun := range []bool{true, false} {
			msg := callToolErr(t, session, "save_step_sequence", map[string]any{
				"application": "app-alpha", "step_sequence": loggingSequence("stale"), "etag": read.ETag, "dry_run": dryRun,
			})
			assert.Contains(t, msg, "changed since")
			assert.Contains(t, msg, "get_step_sequence")
		}
		stored, _ := f.restStepSequence(t, f.alpha, app)
		assert.Equal(t, "edited in the GUI", loggedMessage(stored))
	})

	t.Run("a save without an etag is refused, and says where to get one", func(t *testing.T) {
		for _, dryRun := range []bool{true, false} {
			msg := callToolErr(t, session, "save_step_sequence", map[string]any{
				"application": "app-alpha", "step_sequence": loggingSequence("blind"), "etag": "", "dry_run": dryRun,
			})
			assert.Contains(t, msg, "etag is required")
			assert.Contains(t, msg, "get_step_sequence")

			msg = callToolErr(t, session, "save_step_sequence", map[string]any{
				"application": "app-alpha", "step_sequence": loggingSequence("blind"), "dry_run": dryRun,
			})
			assert.Contains(t, msg, "etag")
		}
		stored, _ := f.restStepSequence(t, f.alpha, app)
		assert.Equal(t, "edited in the GUI", loggedMessage(stored))
	})

	t.Run("an invalid step sequence is refused with the reason REST gives", func(t *testing.T) {
		_, etag := f.restStepSequence(t, f.alpha, app)
		invalid := map[string]any{"type": "StepSequence/v1", "name": "broken", "spec": "not an object"}
		status, body := f.restSaveStepSequence(t, f.alpha, app, etag, invalid)
		require.Equal(t, http.StatusBadRequest, status)
		reason := body["errors"].([]any)[0].(map[string]any)["message"].(string)

		for _, dryRun := range []bool{true, false} {
			msg := callToolErr(t, session, "save_step_sequence", map[string]any{
				"application": "app-alpha", "step_sequence": invalid, "etag": etag, "dry_run": dryRun,
			})
			assert.Contains(t, msg, "invalid step sequence definition")
			assert.Contains(t, msg, reason)
		}
	})

	t.Run("a secret the application cannot use is refused with the reason REST gives", func(t *testing.T) {
		_, etag := f.restStepSequence(t, f.alpha, app)
		secretive := loggingSequence("{{ secrets.NO_SUCH_SECRET }}")
		status, body := f.restSaveStepSequence(t, f.alpha, app, etag, secretive)
		require.Equal(t, http.StatusBadRequest, status)
		reason := body["detail"].(string)

		msg := callToolErr(t, session, "save_step_sequence", map[string]any{
			"application": "app-alpha", "step_sequence": secretive, "etag": etag,
		})
		assert.Contains(t, msg, reason)
	})

	t.Run("another organization's application is not found", func(t *testing.T) {
		msg := callToolErr(t, session, "get_step_sequence", map[string]any{"application": "app-beta"})
		assert.Contains(t, msg, "app-beta")
	})
}

func TestMCP_StepSequenceSaveNeedsConfigure(t *testing.T) {
	f := setupMCP(t, true)
	app := f.application(t, "app-alpha")
	_, etag := f.restStepSequence(t, f.alpha, app)

	for name, session := range map[string]*mcp.ClientSession{
		"read":   f.readSession(t, f.alpha),
		"deploy": f.deploySession(t, f.alpha, "Claude"),
	} {
		t.Run("a grant with "+name+" but not configure", func(t *testing.T) {
			msg := callToolErr(t, session, "save_step_sequence", map[string]any{
				"application": "app-alpha", "step_sequence": loggingSequence("unscoped"), "etag": etag,
			})
			assert.Contains(t, msg, `"configure"`)
		})
	}
	_, after := f.restStepSequence(t, f.alpha, app)
	assert.Equal(t, etag, after, "nothing was changed")
}

func TestMCP_StepSequenceToolAnnotations(t *testing.T) {
	f := setupMCP(t, true)
	tools, err := f.readSession(t, f.alpha).ListTools(context.Background(), nil)
	require.NoError(t, err)

	byName := map[string]*mcp.Tool{}
	for _, tool := range tools.Tools {
		byName[tool.Name] = tool
	}
	require.Contains(t, byName, "get_step_sequence")
	require.Contains(t, byName, "save_step_sequence")

	assert.True(t, byName["get_step_sequence"].Annotations.ReadOnlyHint)
	save := byName["save_step_sequence"]
	assert.False(t, save.Annotations.ReadOnlyHint)
	require.NotNil(t, save.Annotations.DestructiveHint)
	assert.True(t, *save.Annotations.DestructiveHint)
	assert.Contains(t, save.Description, "replaces")
}
