package config

import (
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func loadWith(t *testing.T, env map[string]string) (*Config, error) {
	t.Helper()
	t.Setenv("JWT_SECRET", "test-secret")
	t.Setenv("API_ID", "test")
	for _, k := range []string{"MCP_ENABLED", "API_PUBLIC_URL"} {
		t.Setenv(k, "") // restores the original value when the test ends
		os.Unsetenv(k)
	}
	for k, v := range env {
		t.Setenv(k, v)
	}
	return Load()
}

func TestMCPIsOffByDefault(t *testing.T) {
	cfg, err := loadWith(t, nil)
	require.NoError(t, err)
	assert.False(t, cfg.MCPEnabled)
}

func TestMCPEnabledWithoutPublicURLIsAStartupError(t *testing.T) {
	_, err := loadWith(t, map[string]string{"MCP_ENABLED": "true"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "API_PUBLIC_URL")
}

func TestMCPEnabledWithPublicURL(t *testing.T) {
	cfg, err := loadWith(t, map[string]string{
		"MCP_ENABLED":    "true",
		"API_PUBLIC_URL": "https://launchbay-api.example.com/",
	})
	require.NoError(t, err)
	assert.Equal(t, "https://launchbay-api.example.com", cfg.APIPublicURL)
}

func TestAPIPublicURLMustBeABaseURL(t *testing.T) {
	for _, bad := range []string{"launchbay-api.example.com", "ftp://example.com", "https://example.com/api"} {
		_, err := loadWith(t, map[string]string{"MCP_ENABLED": "true", "API_PUBLIC_URL": bad})
		assert.Error(t, err, bad)
	}
}
