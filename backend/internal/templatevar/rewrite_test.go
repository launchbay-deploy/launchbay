package templatevar

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// dimensions is the application's dimension group in these tests.
var dimensions = []string{"environment", "region"}

// rewritten is one template as the rewrite leaves it.
func rewritten(template string) string {
	out := RewriteFlatNames(map[string]interface{}{"v": template}, dimensions)
	return out["v"].(string)
}

func TestRewriteFlatNames_EachSourceMovesToItsNamespace(t *testing.T) {
	cases := map[string]string{
		"{{ environment }}":       "{{ target.environment }}",
		"{{ region }}":            "{{ target.region }}",
		"{{ version }}":           "{{ version.name }}",
		"{{ previous_version }}":  "{{ deploy.previous_version }}",
		"{{ deployed_by }}":       "{{ deploy.deployed_by }}",
		"{{ artifacts.app.url }}": "{{ version.artifacts.app.url }}",
		`{{ artifacts["app"] }}`:  `{{ version.artifacts["app"] }}`,
		"{{ git_sha }}":           "{{ version.metadata.git_sha }}",
		"{{ build.number }}":      "{{ version.metadata.build.number }}",
	}
	for template, want := range cases {
		t.Run(template, func(t *testing.T) {
			assert.Equal(t, want, rewritten(template))
		})
	}
}

func TestRewriteFlatNames_TargetVariablesAndSecretsAreLeftAlone(t *testing.T) {
	for _, template := range []string{
		"{{ vars.target_server }}",
		`{{ vars["target_server"] }}`,
		"{{ secrets.DB_PASSWORD }}",
		"{% if vars.enabled %}on{% endif %}",
	} {
		t.Run(template, func(t *testing.T) {
			assert.Equal(t, template, rewritten(template))
		})
	}
}

func TestRewriteFlatNames_InsideTagsAndAroundFilters(t *testing.T) {
	cases := map[string]string{
		"{{ environment|upper }}":       "{{ target.environment|upper }}",
		`{{ git_sha|default:"none" }}`:  `{{ version.metadata.git_sha|default:"none" }}`,
		"{{ git_sha|default:version }}": "{{ version.metadata.git_sha|default:version.name }}",
		"{{environment}}":               "{{target.environment}}",
		"{{- environment -}}":           "{{- target.environment -}}",
		"{% if previous_version %}--from {{ previous_version }}{% endif %}":            "{% if deploy.previous_version %}--from {{ deploy.previous_version }}{% endif %}",
		"{% if environment == 'prod' and not dry_run %}x{% elif region %}y{% endif %}": "{% if target.environment == 'prod' and not version.metadata.dry_run %}x{% elif target.region %}y{% endif %}",
		"{{ environment + '-' + region }}":                                             "{{ target.environment + '-' + target.region }}",
		"{% if 'eu' in region %}x{% endif %}":                                          "{% if 'eu' in target.region %}x{% endif %}",
		"{{ true }} {{ false }} {{ 3 }}":                                               "{{ true }} {{ false }} {{ 3 }}",
		"https://{{ environment }}.example.com/{{ version }}":                          "https://{{ target.environment }}.example.com/{{ version.name }}",
		"line one\n{{ environment }}\nline three":                                      "line one\n{{ target.environment }}\nline three",
		"héllø {{ environment }} ✓ {{ region }}":                                       "héllø {{ target.environment }} ✓ {{ target.region }}",
	}
	for template, want := range cases {
		t.Run(template, func(t *testing.T) {
			assert.Equal(t, want, rewritten(template))
		})
	}
}

func TestRewriteFlatNames_NamesATemplateBindsAreLocal(t *testing.T) {
	cases := map[string]string{
		"{% for host in hosts %}{{ host }}:{{ forloop.Counter }}{% endfor %}":                      "{% for host in version.metadata.hosts %}{{ host }}:{{ forloop.Counter }}{% endfor %}",
		"{% for k, v in labels %}{{ k }}={{ v }}{% endfor %}":                                      "{% for k, v in version.metadata.labels %}{{ k }}={{ v }}{% endfor %}",
		"{% for h in hosts reversed %}{{ h }}{% endfor %}":                                         "{% for h in version.metadata.hosts reversed %}{{ h }}{% endfor %}",
		"{% for h in hosts %}{{ h }}{% endfor %}{{ h }}":                                           "{% for h in version.metadata.hosts %}{{ h }}{% endfor %}{{ version.metadata.h }}",
		"{% with env=environment %}{{ env }}{% endwith %}":                                         "{% with env=target.environment %}{{ env }}{% endwith %}",
		"{% with environment as env %}{{ env }}{% endwith %}":                                      "{% with target.environment as env %}{{ env }}{% endwith %}",
		"{% macro greet(who) %}hi {{ who }} in {{ region }}{% endmacro %}{{ greet(environment) }}": "{% macro greet(who) %}hi {{ who }} in {{ target.region }}{% endmacro %}{{ greet(target.environment) }}",
		"{% macro greet(who, where=region) %}{{ who }} in {{ where }}{% endmacro %}":               "{% macro greet(who, where=target.region) %}{{ who }} in {{ where }}{% endmacro %}",
		"{% cycle environment region as place %}{{ place }}":                                       "{% cycle target.environment target.region as place %}{{ place }}",
		"{% set name = environment|upper %}{{ name }}":                                             "{% set name = target.environment|upper %}{{ name }}",
		"{% for environment in environments %}{{ environment }}{% endfor %}{{ environment }}":      "{% for environment in version.metadata.environments %}{{ environment }}{% endfor %}{{ target.environment }}",
	}
	for template, want := range cases {
		t.Run(template, func(t *testing.T) {
			assert.Equal(t, want, rewritten(template))
		})
	}
}

// Old deploys put target variables last and dimensions over metadata and
// built-ins, so a dimension named like a built-in meant the dimension, and
// vars always meant the target variables.
func TestRewriteFlatNames_WhatANameMeantBeforeDecides(t *testing.T) {
	out := RewriteFlatNames(map[string]interface{}{
		"a": "{{ version }}",
		"b": "{{ artifacts }}",
		"c": "{{ vars.x }}",
	}, []string{"version", "artifacts", "vars"})
	assert.Equal(t, "{{ target.version }}", out["a"])
	assert.Equal(t, "{{ target.artifacts }}", out["b"])
	assert.Equal(t, "{{ vars.x }}", out["c"])
}

func TestRewriteFlatNames_WhatIsNotATemplateIsLeftAlone(t *testing.T) {
	for _, template := range []string{
		"deploying environment to region",
		"{# environment #}",
		"{% comment %}{{ environment }}{% endcomment %}",
		"{% verbatim %}{{ environment }}{% endverbatim %}",
		"{% filter upper %}hello{% endfilter %}",
	} {
		t.Run(template, func(t *testing.T) {
			assert.Equal(t, template, rewritten(template))
		})
	}
}

func TestRewriteFlatNames_ATemplateThatDoesNotParseIsLeftAlone(t *testing.T) {
	for _, template := range []string{
		"{{ environment",
		"{% if environment %}no end",
		"{{ environment|nosuchfilter }}",
		"{{ 'unclosed }}",
		"{{.environment}}",
	} {
		t.Run(template, func(t *testing.T) {
			assert.Equal(t, template, rewritten(template))
		})
	}
}

func TestRewriteFlatNames_WalksEveryStringButNoKey(t *testing.T) {
	document := map[string]interface{}{
		"type": "StepSequence/v1",
		"spec": map[string]interface{}{
			"deploy": map[string]interface{}{
				"hooks": map[string]interface{}{
					"execute": map[string]interface{}{
						"steps": []interface{}{
							map[string]interface{}{
								"name": "deploy {{ version }}",
								"type": "stdlib.log",
								"if":   "{{ environment }} == 'prod'",
								"spec": map[string]interface{}{
									"replicas":          3,
									"enabled":           true,
									"{{ environment }}": "key is not a template",
									"args":              []interface{}{"--region={{ region }}", 7},
								},
							},
						},
					},
				},
			},
		},
	}

	want := map[string]interface{}{
		"type": "StepSequence/v1",
		"spec": map[string]interface{}{
			"deploy": map[string]interface{}{
				"hooks": map[string]interface{}{
					"execute": map[string]interface{}{
						"steps": []interface{}{
							map[string]interface{}{
								"name": "deploy {{ version.name }}",
								"type": "stdlib.log",
								"if":   "{{ target.environment }} == 'prod'",
								"spec": map[string]interface{}{
									"replicas":          3,
									"enabled":           true,
									"{{ environment }}": "key is not a template",
									"args":              []interface{}{"--region={{ target.region }}", 7},
								},
							},
						},
					},
				},
			},
		},
	}
	assert.Equal(t, want, RewriteFlatNames(document, dimensions))
	assert.Equal(t, "deploy {{ version }}",
		document["spec"].(map[string]interface{})["deploy"].(map[string]interface{})["hooks"].(map[string]interface{})["execute"].(map[string]interface{})["steps"].([]interface{})[0].(map[string]interface{})["name"],
		"the document given is not modified")
}

func TestRewriteFlatNames_NoDocument(t *testing.T) {
	assert.Nil(t, RewriteFlatNames(nil, dimensions))
}
