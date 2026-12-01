package e2e

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// What the About dialog shows: facts about the installation, for anyone who
// can sign in to it or holds one of its API keys.
func TestInstallation(t *testing.T) {
	get := func(t *testing.T, f *mcpFixture, headers map[string]string) (int, map[string]any) {
		resp := f.do(t, http.MethodGet, "/api/v1/installation", headers, nil)
		if resp.StatusCode != http.StatusOK {
			return resp.StatusCode, nil
		}
		return resp.StatusCode, decodeJSON[map[string]any](t, resp)
	}

	t.Run("a signed-in user sees the version and where the MCP server is", func(t *testing.T) {
		f := setupMCP(t, true)

		status, body := get(t, f, bearer(f.userToken(t, f.alpha)))

		require.Equal(t, http.StatusOK, status)
		assert.Equal(t, mcpFixtureVersion, body["version"])
		assert.Equal(t, f.mcpURL(), body["mcp_url"])
	})

	t.Run("the MCP URL is null when the installation has no MCP server", func(t *testing.T) {
		f := setupMCP(t, false)

		status, body := get(t, f, bearer(f.userToken(t, f.alpha)))

		require.Equal(t, http.StatusOK, status)
		assert.Equal(t, mcpFixtureVersion, body["version"])
		require.Contains(t, body, "mcp_url")
		assert.Nil(t, body["mcp_url"])
	})

	t.Run("an API key can read it, for scripts", func(t *testing.T) {
		f := setupMCP(t, true)

		status, body := get(t, f, map[string]string{"X-API-Key": f.apiKey(t, f.alpha)})

		require.Equal(t, http.StatusOK, status)
		assert.Equal(t, mcpFixtureVersion, body["version"])
	})

	t.Run("nobody else learns the version", func(t *testing.T) {
		f := setupMCP(t, true)

		status, _ := get(t, f, nil)

		assert.Equal(t, http.StatusUnauthorized, status)
	})
}
