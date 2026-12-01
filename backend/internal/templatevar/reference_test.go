package templatevar

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// found is what the walk reports for a reference, without its path.
type found struct {
	Name    string
	Default bool
	InTag   bool
	Guarded bool
}

// foundIn is every reference in one template.
func foundIn(template string) []found {
	var out []found
	for _, ref := range FindReferences(map[string]interface{}{"v": template}) {
		out = append(out, found{Name: ref.Name(), Default: ref.Default, InTag: ref.InTag, Guarded: ref.Guarded})
	}
	return out
}

func TestFindReferences_ANameAndTheAttributesReadFromIt(t *testing.T) {
	cases := map[string][]found{
		"{{ target.environment }}":                    {{Name: "target.environment"}},
		"{{ version.metadata.build.number }}":         {{Name: "version.metadata.build.number"}},
		"{{ version.artifacts.app.url }}":             {{Name: "version.artifacts.app.url"}},
		`{{ vars["target_server"] }}`:                 {{Name: "vars.target_server"}},
		"{{ version }}":                               {{Name: "version"}},
		"{{ git_sha }}":                               {{Name: "git_sha"}},
		"{{target.region}}{{- deploy.deployed_by -}}": {{Name: "target.region"}, {Name: "deploy.deployed_by"}},
		"{{ target.environment + '-' + target.region }}": {
			{Name: "target.environment"}, {Name: "target.region"},
		},
		"plain text, no template": nil,
		"{{ 'a literal' }}":       nil,
	}
	for template, want := range cases {
		t.Run(template, func(t *testing.T) {
			assert.Equal(t, want, foundIn(template))
		})
	}
}

func TestFindReferences_FiltersAndTheirArguments(t *testing.T) {
	cases := map[string][]found{
		"{{ target.environment|upper }}":                 {{Name: "target.environment"}},
		`{{ version.metadata.sha|default:"none" }}`:      {{Name: "version.metadata.sha", Default: true}},
		`{{ version.metadata.sha|upper|default:"x" }}`:   {{Name: "version.metadata.sha", Default: true}},
		`{{ version.metadata.sha|default_if_none:"x" }}`: {{Name: "version.metadata.sha", Default: true}},
		// The fallback is read like any other name: it is not optional.
		"{{ version.metadata.sha|default:version.name }}": {
			{Name: "version.metadata.sha", Default: true}, {Name: "version.name"},
		},
		// A default only covers what it filters.
		`{{ target.region + version.metadata.sha|default:"x" }}`: {
			{Name: "target.region"}, {Name: "version.metadata.sha", Default: true},
		},
	}
	for template, want := range cases {
		t.Run(template, func(t *testing.T) {
			assert.Equal(t, want, foundIn(template))
		})
	}
}

func TestFindReferences_NamesInsideTags(t *testing.T) {
	cases := map[string][]found{
		"{% if version.metadata.canary %}x{% endif %}": {{Name: "version.metadata.canary", InTag: true}},
		"{% if a == 'b' and not c %}x{% elif d %}y{% endif %}": {
			{Name: "a", InTag: true}, {Name: "c", InTag: true}, {Name: "d", InTag: true},
		},
		"{% for host in version.metadata.hosts %}{{ host }} {{ forloop.Counter }}{% endfor %}": {
			{Name: "version.metadata.hosts", InTag: true},
		},
		"{% with name=target.environment %}{{ name }}{% endwith %}{{ name }}": {
			{Name: "target.environment", InTag: true}, {Name: "name"},
		},
		"{% comment %}{{ nothing }}{% endcomment %}{# {{ nor_this }} #}": nil,
	}
	for template, want := range cases {
		t.Run(template, func(t *testing.T) {
			assert.Equal(t, want, foundIn(template))
		})
	}
}

// A name read inside an {% if %} that tests it is only rendered when it is
// there, so it is as optional as the test.
func TestFindReferences_ANameGuardedByAnIfThatTestsIt(t *testing.T) {
	cases := map[string][]found{
		"{% if version.metadata.flag %}--flag={{ version.metadata.flag }}{% endif %}": {
			{Name: "version.metadata.flag", InTag: true}, {Name: "version.metadata.flag", Guarded: true},
		},
		// A test proves the name tested is there, not what is inside it.
		"{% if version.metadata.build %}{{ version.metadata.build.number }}{% endif %}": {
			{Name: "version.metadata.build", InTag: true}, {Name: "version.metadata.build.number"},
		},
		// Both are there when both are tested with and.
		"{% if a and b == 'x' %}{{ a }}{{ b }}{% endif %}": {
			{Name: "a", InTag: true}, {Name: "b", InTag: true}, {Name: "a", Guarded: true}, {Name: "b", Guarded: true},
		},
		// A condition that can be true without the name guards nothing.
		"{% if not a %}{{ a }}{% endif %}":    {{Name: "a", InTag: true}, {Name: "a"}},
		"{% if a or b %}{{ b }}{% endif %}":   {{Name: "a", InTag: true}, {Name: "b", InTag: true}, {Name: "b"}},
		"{% if a != 'x' %}{{ a }}{% endif %}": {{Name: "a", InTag: true}, {Name: "a"}},
		// Only inside the block, and only the name tested.
		"{% if version.metadata.flag %}{{ target.region }}{% endif %}{{ version.metadata.flag }}": {
			{Name: "version.metadata.flag", InTag: true}, {Name: "target.region"}, {Name: "version.metadata.flag"},
		},
		// The else branch is where it is absent.
		"{% if version.metadata.flag %}x{% else %}{{ version.metadata.flag }}{% endif %}": {
			{Name: "version.metadata.flag", InTag: true}, {Name: "version.metadata.flag"},
		},
		"{% if a %}{% if b %}{{ a }}{{ b }}{% endif %}{{ b }}{% endif %}": {
			{Name: "a", InTag: true}, {Name: "b", InTag: true},
			{Name: "a", Guarded: true}, {Name: "b", Guarded: true}, {Name: "b"},
		},
	}
	for template, want := range cases {
		t.Run(template, func(t *testing.T) {
			assert.Equal(t, want, foundIn(template))
		})
	}
}

func TestFindReferences_WhereEachSitsInTheDocument(t *testing.T) {
	document := map[string]interface{}{
		"spec": map[string]interface{}{
			"deploy": map[string]interface{}{
				"hooks": map[string]interface{}{
					"execute": map[string]interface{}{
						"steps": []interface{}{
							map[string]interface{}{
								"name": "{{ not_a_template_key_is_still_a_value }}",
								"spec": map[string]interface{}{"{{ key }}": "{{ target.region }}"},
							},
						},
					},
				},
			},
		},
	}
	var got []string
	for _, ref := range FindReferences(document) {
		got = append(got, ref.Path+" "+ref.Name())
	}
	assert.Equal(t, []string{
		"spec.deploy.hooks.execute.steps[0].name not_a_template_key_is_still_a_value",
		"spec.deploy.hooks.execute.steps[0].spec.{{ key }} target.region",
	}, got)
}

func TestFindReferences_AStringThatIsNotATemplateHasNone(t *testing.T) {
	assert.Empty(t, foundIn("{{ unclosed"))
	assert.Empty(t, foundIn("{% if x %}never closed"))
}
