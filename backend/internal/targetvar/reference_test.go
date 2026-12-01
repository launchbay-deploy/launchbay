package targetvar

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestNamesIn_EveryFormThatReadsAVariableCounts(t *testing.T) {
	cases := map[string]string{
		"bare":                    "{{ vars.name }}",
		"no spaces":               "{{vars.name}}",
		"filter":                  "{{ vars.name|upper }}",
		"filter with argument":    `{{ vars.name|default:"x" }}`,
		"expression":              "{{ vars.name ~ '-suffix' }}",
		"second operand":          "{{ environment == vars.name }}",
		"if tag":                  "{% if vars.name %}yes{% endif %}",
		"for tag":                 "{% for c in vars.name %}{{ c }}{% endfor %}",
		"double-quoted subscript": `{{ vars["name"] }}`,
		"single-quoted subscript": "{{ vars['name'] }}",
	}
	for label, template := range cases {
		t.Run(label, func(t *testing.T) {
			assert.Equal(t, []string{"name"}, NamesIn(template))
		})
	}
}

func TestNamesIn_WhatDoesNotReadATargetVariable(t *testing.T) {
	cases := map[string]string{
		"plain text outside a tag": "set vars.name before running",
		"a flat variable":          "{{ name }}",
		"an attribute of another":  "{{ artifacts.vars.url }}",
		"a longer variable name":   "{{ myvars.name }}",
		"a comment":                "{# vars.name #}",
		"secrets":                  "{{ secrets.NAME }}",
		"vars on its own":          "{{ vars }}",
	}
	for label, template := range cases {
		t.Run(label, func(t *testing.T) {
			assert.Empty(t, NamesIn(template))
		})
	}
}

func TestNamesIn_InTheOrderRead(t *testing.T) {
	assert.Equal(t, []string{"b", "a", "b"}, NamesIn("{{ vars.b }} {{ vars.a }} {{ vars.b|lower }}"))
}
