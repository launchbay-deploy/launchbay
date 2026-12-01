package mcpserver

import (
	"context"
	"os"
	"slices"
	"strings"
	"testing"

	"launchbay/internal/service"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func readGrant() *service.GrantPrincipal {
	return &service.GrantPrincipal{
		GrantID:        uuid.New(),
		UserID:         uuid.New(),
		OrganizationID: uuid.New(),
		Scopes:         []string{service.ScopeRead},
	}
}

func TestGetGuide(t *testing.T) {
	deps := Dependencies{Version: "1.4.0"}

	t.Run("every other topic is its human doc", func(t *testing.T) {
		for _, topic := range []string{"dimension-groups", "target-variables"} {
			want, err := os.ReadFile("../../../docs/" + topic + ".md")
			require.NoError(t, err)

			_, out, err := getGuide(deps)(context.Background(), callWith(readGrant()), getGuideInput{Topic: topic})
			require.NoError(t, err, topic)
			assert.Equal(t, string(want), out.Content, topic)
		}
	})

	t.Run("deployment-requirements is the human deployment requirements doc", func(t *testing.T) {
		want, err := os.ReadFile("../../../docs/deployment-requirements.md")
		require.NoError(t, err)

		_, out, err := getGuide(deps)(context.Background(), callWith(readGrant()), getGuideInput{Topic: "deployment-requirements"})
		require.NoError(t, err)
		assert.Equal(t, string(want), out.Content)
	})

	t.Run("step-types is the human step type doc", func(t *testing.T) {
		want, err := os.ReadFile("../../../docs/step-types.md")
		require.NoError(t, err)

		_, out, err := getGuide(deps)(context.Background(), callWith(readGrant()), getGuideInput{Topic: "step-types"})
		require.NoError(t, err)
		assert.Equal(t, string(want), out.Content)
	})

	t.Run("step-sequences is the human step sequence doc, with the installation's version", func(t *testing.T) {
		want, err := os.ReadFile("../../../docs/step-sequences.md")
		require.NoError(t, err)

		_, out, err := getGuide(deps)(context.Background(), callWith(readGrant()), getGuideInput{Topic: "step-sequences"})
		require.NoError(t, err)
		assert.Equal(t, "step-sequences", out.Topic)
		assert.Equal(t, "1.4.0", out.Version)
		assert.Equal(t, string(want), out.Content)
	})

	t.Run("an unknown topic is an error listing the topics there are", func(t *testing.T) {
		_, _, err := getGuide(deps)(context.Background(), callWith(readGrant()), getGuideInput{Topic: "no-such-topic"})
		require.Error(t, err)
		assert.Contains(t, err.Error(), `"no-such-topic"`)
		assert.Contains(t, err.Error(), "step-sequences")
	})

	t.Run("a call without a grant is refused", func(t *testing.T) {
		_, _, err := getGuide(deps)(context.Background(), &mcp.CallToolRequest{}, getGuideInput{Topic: "step-sequences"})
		assert.Error(t, err)
	})
}

func TestGetSkill(t *testing.T) {
	deps := Dependencies{Version: "1.4.0"}

	_, out, err := getSkill(deps)(context.Background(), callWith(readGrant()), getSkillInput{})
	require.NoError(t, err)

	assert.Equal(t, "launchbay", out.Name)
	assert.Equal(t, "1.4.0", out.Version)
	paths := []string{}
	for _, f := range out.Files {
		paths = append(paths, f.Path)
	}
	assert.Contains(t, paths, "SKILL.md")

	t.Run("SKILL.md's frontmatter records the version it was served for", func(t *testing.T) {
		i := slices.IndexFunc(out.Files, func(f skillFile) bool { return f.Path == "SKILL.md" })
		require.GreaterOrEqual(t, i, 0)
		skillMD := out.Files[i].Content
		frontmatter, _, found := strings.Cut(strings.TrimPrefix(skillMD, "---\n"), "\n---\n")
		require.True(t, found, "SKILL.md starts with frontmatter")
		assert.Contains(t, frontmatter, "name: launchbay")
		assert.Contains(t, frontmatter, `launchbay-version: "1.4.0"`)
		assert.NotContains(t, skillMD, "LAUNCHBAY_VERSION", "no placeholder is left unstamped")
	})

	t.Run("a call without a grant is refused", func(t *testing.T) {
		_, _, err := getSkill(deps)(context.Background(), &mcp.CallToolRequest{}, getSkillInput{})
		assert.Error(t, err)
	})
}
