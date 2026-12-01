package e2e

import (
	"context"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The skill and its guides, fetched the way a connected app installing the
// skill fetches them: over HTTP with a grant's access token.

type toolSkill struct {
	Name    string `json:"name"`
	Version string `json:"version"`
	Files   []struct {
		Path    string `json:"path"`
		Content string `json:"content"`
	} `json:"files"`
}

type toolGuide struct {
	Topic   string `json:"topic"`
	Version string `json:"version"`
	Content string `json:"content"`
}

func TestMCP_GetSkill(t *testing.T) {
	f := setupMCP(t, true)
	session := f.readSession(t, f.alpha)

	s := callToolOK[toolSkill](t, session, "get_skill", map[string]any{})
	assert.Equal(t, "launchbay", s.Name)
	assert.Equal(t, mcpFixtureVersion, s.Version)

	var skillMD string
	for _, file := range s.Files {
		if file.Path == "SKILL.md" {
			skillMD = file.Content
		}
	}
	require.NotEmpty(t, skillMD, "the skill has a SKILL.md")
	assert.Contains(t, skillMD, `launchbay-version: "`+mcpFixtureVersion+`"`)
	assert.Contains(t, skillMD, "get_guide")
	assert.Contains(t, skillMD, "save_step_sequence", "the skill saves through MCP")
	assert.Contains(t, skillMD, "dry_run")
}

func TestMCP_GetGuide(t *testing.T) {
	f := setupMCP(t, true)
	session := f.readSession(t, f.alpha)

	doc, err := os.ReadFile("../../../docs/step-sequences.md")
	require.NoError(t, err)

	g := callToolOK[toolGuide](t, session, "get_guide", map[string]any{"topic": "step-sequences"})
	assert.Equal(t, "step-sequences", g.Topic)
	assert.Equal(t, mcpFixtureVersion, g.Version)
	assert.Equal(t, string(doc), g.Content)

	msg := callToolErr(t, session, "get_guide", map[string]any{"topic": "targets"})
	assert.Contains(t, msg, `"targets"`)
	assert.Contains(t, msg, "step-sequences")

	t.Run("the topics are in the tool's description", func(t *testing.T) {
		tools, err := session.ListTools(context.Background(), nil)
		require.NoError(t, err)
		for _, tool := range tools.Tools {
			if tool.Name == "get_guide" {
				assert.Contains(t, tool.Description, "step-sequences")
				return
			}
		}
		t.Fatal("get_guide is not listed")
	})
}
