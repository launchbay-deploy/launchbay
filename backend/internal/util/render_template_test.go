package util

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// secretValue stands in for a resolved secret. The variables carry whatever a
// secret reference resolved to, so no error may ever quote a variable's value.
const secretValue = "SECRET_VALUE_XYZ"

func TestRenderTemplates_RendersVariables(t *testing.T) {
	rendered, err := RenderTemplates(
		map[string]interface{}{"message": "env={{ environment }}", "nested": map[string]interface{}{"n": "{{ count }}"}},
		map[string]any{"environment": "prod", "count": 3},
	)
	require.NoError(t, err)
	assert.Equal(t, "env=prod", rendered["message"])
	assert.Equal(t, map[string]interface{}{"n": "3"}, rendered["nested"])
}

func TestRenderTemplates_NamesAContextKeyThatIsNotAnIdentifier(t *testing.T) {
	_, err := RenderTemplates(
		map[string]interface{}{"message": "env={{ environment }}"},
		map[string]any{"environment": "prod", "cloud-provider": secretValue, "build.number": secretValue},
	)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "build.number")
	assert.Contains(t, err.Error(), "cloud-provider")
	assert.Contains(t, err.Error(), "letters, digits and underscores")
	assert.NotContains(t, err.Error(), secretValue)
}

func TestRenderTemplates_SaysWhatIsMalformed(t *testing.T) {
	_, err := RenderTemplates(
		map[string]interface{}{"message": "{{ environment|nosuchfilter }}"},
		map[string]any{"environment": secretValue},
	)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "failed to parse template")
	assert.Contains(t, err.Error(), "Filter 'nosuchfilter' does not exist")
	assert.NotContains(t, err.Error(), secretValue)
}

func TestRenderTemplates_SaysWhatFailedToExecute(t *testing.T) {
	_, err := RenderTemplates(
		map[string]interface{}{"message": "{{ environment() }}"},
		map[string]any{"environment": secretValue},
	)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "failed to execute template")
	assert.Contains(t, err.Error(), "'environment' is not a function")
	assert.NotContains(t, err.Error(), secretValue)
}

// The yesno filter quotes its argument when it is given too many options, and
// the argument can be a variable.
func TestRenderTemplates_NeverQuotesAVariableValueInAnExecutionError(t *testing.T) {
	_, err := RenderTemplates(
		map[string]interface{}{"message": "{{ flag|yesno:options }}"},
		map[string]any{
			"flag":    true,
			"options": secretValue + ",b,c,d",
			"nested":  map[string]any{"deeper": []any{secretValue + ",b,c,d"}},
		},
	)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "yesno")
	// pongo2 did quote it: it was there to redact.
	assert.Contains(t, err.Error(), "[redacted]")
	assert.NotContains(t, err.Error(), secretValue)
}

// awkward is every character HTML-escaping used to rewrite, plus the ones
// that would break a JSON document if inserted into one unescaped.
const awkward = "say \"hi\" & <b>it's</b> C:\\path\nnext line\ttab"

func TestRenderTemplates_InsertsAValueExactlyAsItIs(t *testing.T) {
	rendered, err := RenderTemplates(
		map[string]interface{}{"message": "note={{ note }}"},
		map[string]any{"note": awkward},
	)
	require.NoError(t, err)
	assert.Equal(t, "note="+awkward, rendered["message"])
}

func TestRenderTemplates_EscapesNothingAFilterOrTagProduces(t *testing.T) {
	rendered, err := RenderTemplates(
		map[string]interface{}{
			"filtered": "{{ note|upper }}",
			"nested":   "{{ deploy.note }}",
			"firstof":  "{% firstof missing note %}",
			"branch":   "{% if note %}{{ note }}{% endif %}",
		},
		map[string]any{"note": "a\"b&c<d>'e", "deploy": map[string]any{"note": "a\"b&c<d>'e"}},
	)
	require.NoError(t, err)
	assert.Equal(t, map[string]interface{}{
		"filtered": "A\"B&C<D>'E",
		"nested":   "a\"b&c<d>'e",
		"firstof":  "a\"b&c<d>'e",
		"branch":   "a\"b&c<d>'e",
	}, rendered)
}

// Templates used to be rendered inside the config serialized as JSON, where a
// quote in a template was \" and a < was <.
func TestRenderTemplates_ATemplateMayContainQuotesAndComparisons(t *testing.T) {
	rendered, err := RenderTemplates(
		map[string]interface{}{
			"defaulted": `{{ missing|default:"fallback" }}`,
			"compared":  "{% if count < 5 %}few{% else %}many{% endif %}",
		},
		map[string]any{"count": 3},
	)
	require.NoError(t, err)
	assert.Equal(t, "fallback", rendered["defaulted"])
	assert.Equal(t, "few", rendered["compared"])
}

func TestRenderTemplates_KeepsEverythingThatIsNotATemplate(t *testing.T) {
	config := map[string]interface{}{
		"{{ key }}": "keys are not templates",
		"count":     3,
		"ratio":     1.5,
		"enabled":   true,
		"nothing":   nil,
		"list":      []interface{}{"{{ env }}", 2, map[string]interface{}{"deep": "{{ env }}"}},
		"strings":   []string{"{{ env }}"},
		"plain":     "no braces here: \" & < \\",
	}
	rendered, err := RenderTemplates(config, map[string]any{"env": "prod", "key": "k"})
	require.NoError(t, err)
	assert.Equal(t, map[string]interface{}{
		"{{ key }}": "keys are not templates",
		"count":     float64(3),
		"ratio":     1.5,
		"enabled":   true,
		"nothing":   nil,
		"list":      []interface{}{"prod", float64(2), map[string]interface{}{"deep": "prod"}},
		"strings":   []interface{}{"prod"},
		"plain":     "no braces here: \" & < \\",
	}, rendered)
	assert.Equal(t, "{{ env }}", config["list"].([]interface{})[0], "the config is not modified")
}

func TestRenderTemplates_SaysWhereATemplateIsMalformed(t *testing.T) {
	_, err := RenderTemplates(
		map[string]interface{}{"spec": map[string]interface{}{"args": []interface{}{"ok", "x {{ environment|nosuchfilter }}"}}},
		map[string]any{"environment": secretValue},
	)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "at spec.args[1]")
	assert.Contains(t, err.Error(), "Line 1 Col 18", "where the filter name starts in the string as written")
	assert.NotContains(t, err.Error(), secretValue)
}

// Nothing is ever escaped, so there is no escaping to switch on or off.
func TestRenderTemplates_RefusesAnAutoescapeTag(t *testing.T) {
	for _, template := range []string{
		"{% endautoescape %}{{ note }}",
		"{% autoescape on %}{{ note }}{% endautoescape %}",
		"{%- autoescape off -%}{{ note }}{%- endautoescape -%}",
	} {
		_, err := RenderTemplates(
			map[string]interface{}{"spec": map[string]interface{}{"message": template}},
			map[string]any{"note": "a\"b"},
		)
		require.Error(t, err, template)
		assert.Contains(t, err.Error(), "failed to parse template at spec.message")
		assert.Contains(t, err.Error(), "autoescape", template)
	}
}
