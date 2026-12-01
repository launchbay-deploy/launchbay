package secrets

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestFindReferences_WalksTheWholeStepSequence(t *testing.T) {
	definition := map[string]interface{}{
		"type": "StepSequence/v1",
		"name": "api",
		"spec": map[string]interface{}{
			"deploy": map[string]interface{}{
				"inputs": []interface{}{
					map[string]interface{}{"name": "environment", "default": "{{ secrets.DEFAULT_ENV }}"},
				},
				"hooks": map[string]interface{}{
					"execute": map[string]interface{}{
						"steps": []interface{}{
							map[string]interface{}{
								"name": "migrate",
								"type": "registry.docker",
								"if":   "{{ secrets.FLAG }} == 'on'",
								"spec": map[string]interface{}{
									"database_url": "postgres://app:{{ secrets.DB_PASSWORD }}@db/app",
									"replicas":     3,
									"env": map[string]interface{}{
										"TOKEN": "{{secrets.API_TOKEN}}",
										"PLAIN": "{{ version }}",
									},
								},
							},
						},
					},
				},
			},
		},
	}

	refs := FindReferences(definition)

	byPath := map[string]string{}
	for _, ref := range refs {
		byPath[ref.Path] = ref.Name
	}
	assert.Equal(t, map[string]string{
		"spec.deploy.inputs[0].default":                        "DEFAULT_ENV",
		"spec.deploy.hooks.execute.steps[0].if":                "FLAG",
		"spec.deploy.hooks.execute.steps[0].spec.database_url": "DB_PASSWORD",
		"spec.deploy.hooks.execute.steps[0].spec.env.TOKEN":    "API_TOKEN",
	}, byPath, "every reference is found with where it sits; other template expressions are ignored")
}

func TestFindReferences_SeveralInOneString(t *testing.T) {
	refs := FindReferences(map[string]interface{}{
		"cmd": "{{ secrets.A }} and {{ secrets.B }} and {{ secrets.A }}",
	})

	names := make([]string, 0, len(refs))
	for _, ref := range refs {
		assert.Equal(t, "cmd", ref.Path)
		names = append(names, ref.Name)
	}
	assert.Equal(t, []string{"A", "B", "A"}, names, "each occurrence is reported, in order")
}

func TestFindReferences_IgnoresWhatIsNotAReference(t *testing.T) {
	refs := FindReferences(map[string]interface{}{
		"a": "{{ version }}",
		"b": "{{ secrets }}",
		"c": "{{ secretsX.NAME }}",
		"d": "{{ secrets.lowercase }}",
		"e": "secrets.NAME without braces",
		"f": "{{ other.secrets.NAME }}",
		"g": 42,
		"h": true,
		"i": nil,
	})
	assert.Empty(t, refs)
}

func TestFindReferences_ToleratesWhitespace(t *testing.T) {
	refs := FindReferences(map[string]interface{}{
		"a": "{{secrets.A}}",
		"b": "{{   secrets.B   }}",
		"c": "{{\tsecrets.C }}",
	})
	names := map[string]bool{}
	for _, ref := range refs {
		names[ref.Name] = true
	}
	assert.Equal(t, map[string]bool{"A": true, "B": true, "C": true}, names)
}

func TestReferenceNames_DedupesAndSorts(t *testing.T) {
	refs := []Reference{{Name: "B"}, {Name: "A"}, {Name: "B"}}
	assert.Equal(t, []string{"A", "B"}, ReferenceNames(refs))
	assert.Empty(t, ReferenceNames(nil))
}

func TestReplaceReferences_SubstitutesInPlace(t *testing.T) {
	tokens := map[string]string{"DB_PASSWORD": "__LB_SECRET_1__", "API_TOKEN": "__LB_SECRET_2__"}

	out := ReplaceReferences("postgres://app:{{ secrets.DB_PASSWORD }}@db/{{ version }}?t={{secrets.API_TOKEN}}", tokens)

	assert.Equal(t, "postgres://app:__LB_SECRET_1__@db/{{ version }}?t=__LB_SECRET_2__", out,
		"references become tokens; other template expressions are left for the renderer")
}

func TestReplaceReferences_LeavesAnUnknownNameAlone(t *testing.T) {
	out := ReplaceReferences("{{ secrets.MISSING }}", map[string]string{"OTHER": "__LB_SECRET_1__"})
	assert.Equal(t, "{{ secrets.MISSING }}", out,
		"a reference with no token is not this function's problem to hide")
}

func TestTokenizeConfig_ReplacesEveryStringLeaf(t *testing.T) {
	config := map[string]interface{}{
		"database_url": "postgres://app:{{ secrets.DB_PASSWORD }}@db/app",
		"replicas":     3,
		"env": map[string]interface{}{
			"TOKEN": "{{ secrets.API_TOKEN }}",
			"PLAIN": "{{ version }}",
		},
		"args": []interface{}{"--pw={{ secrets.DB_PASSWORD }}", 7},
	}
	tokens := map[string]string{"DB_PASSWORD": "__LB_SECRET_1__", "API_TOKEN": "__LB_SECRET_2__"}

	out := TokenizeConfig(config, tokens)

	assert.Equal(t, map[string]interface{}{
		"database_url": "postgres://app:__LB_SECRET_1__@db/app",
		"replicas":     3,
		"env": map[string]interface{}{
			"TOKEN": "__LB_SECRET_2__",
			"PLAIN": "{{ version }}",
		},
		"args": []interface{}{"--pw=__LB_SECRET_1__", 7},
	}, out)

	assert.Equal(t, "postgres://app:{{ secrets.DB_PASSWORD }}@db/app", config["database_url"],
		"the input is not mutated")
}

// TestFindMalformed catches every spelling the renderer would silently empty.
func TestFindMalformed(t *testing.T) {
	found := FindMalformed(map[string]interface{}{
		"ok":       "{{ secrets.DB_PASSWORD }} and {{ version.name }}",
		"bracket":  "{{ secrets[\"DB_PASSWORD\"] }}",
		"filter":   "{{ secrets.DB_PASSWORD|upper }}",
		"tag":      "{% if secrets.FLAG %}on{% endif %}",
		"lower":    "{{ secrets.db_password }}",
		"bare":     "{{ secrets }}",
		"notabout": "{{ mysecrets.X }} {{ secretsauce }}",
		// A dimension, metadata key or artifact may be called secrets: it
		// sits under its own namespace, not at the top level.
		"attribute": "{{ target.secrets }} {{ version.metadata.secrets.x|upper }} {% if version.artifacts.secrets %}{% endif %}",
	})

	byPath := map[string]string{}
	for _, m := range found {
		byPath[m.Path] = m.Expression
	}
	assert.Equal(t, map[string]string{
		"bracket": "{{ secrets[\"DB_PASSWORD\"] }}",
		"filter":  "{{ secrets.DB_PASSWORD|upper }}",
		"tag":     "{% if secrets.FLAG %}",
		"lower":   "{{ secrets.db_password }}",
		"bare":    "{{ secrets }}",
	}, byPath, "canonical references and unrelated words are not malformed")

	assert.Contains(t, DescribeMalformed(found), "at filter")
}

func TestContains(t *testing.T) {
	config := map[string]interface{}{
		"a": "x__TOK__y",
		"b": []interface{}{1, map[string]interface{}{"c": "__OTHER__"}},
	}
	assert.True(t, Contains(config, "__TOK__"))
	assert.True(t, Contains(config, "__OTHER__"))
	assert.False(t, Contains(config, "__NOPE__"))
}

// TestWalk_HandlesGoBuiltMaps: a job config assembled in Go carries its
// environment as map[string]string, not the map[string]interface{} JSON
// decoding produces. Both must be seen, or a token map computed from the final
// job config would miss every environment variable.
func TestWalk_HandlesGoBuiltMaps(t *testing.T) {
	config := map[string]interface{}{
		"image":       "alpine",
		"environment": map[string]string{"PW": "{{ secrets.DB_PASSWORD }}", "PLAIN": "x"},
		"command":     []string{"--pw={{ secrets.DB_PASSWORD }}"},
	}

	refs := FindReferences(config)
	paths := map[string]bool{}
	for _, ref := range refs {
		paths[ref.Path] = true
	}
	assert.Equal(t, map[string]bool{"environment.PW": true, "command[0]": true}, paths)

	out := TokenizeConfig(config, map[string]string{"DB_PASSWORD": "__T__"})
	assert.Equal(t, map[string]string{"PW": "__T__", "PLAIN": "x"}, out["environment"])
	assert.Equal(t, []string{"--pw=__T__"}, out["command"])
	assert.True(t, Contains(out, "__T__"))
	assert.Equal(t, "{{ secrets.DB_PASSWORD }}", config["environment"].(map[string]string)["PW"], "input untouched")
}

// TestReplaceTokens is the inverse of TokenizeConfig, and the two are easy to
// confuse: one is keyed by secret name and the other by placeholder token.
func TestReplaceTokens(t *testing.T) {
	config := map[string]interface{}{
		"message": "connecting with __LB_SECRET_1__ now",
		"env":     map[string]string{"PW": "__LB_SECRET_1__", "PLAIN": "x"},
		"count":   3,
	}

	out := ReplaceTokens(config, map[string]string{"__LB_SECRET_1__": "hunter2"})

	assert.Equal(t, "connecting with hunter2 now", out["message"])
	assert.Equal(t, map[string]string{"PW": "hunter2", "PLAIN": "x"}, out["env"])
	assert.Equal(t, 3, out["count"])
	assert.Equal(t, "connecting with __LB_SECRET_1__ now", config["message"], "the input is not modified")

	assert.Equal(t, config, ReplaceTokens(config, nil), "nothing to replace leaves the config alone")
}
