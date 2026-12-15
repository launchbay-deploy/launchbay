package logic

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// The Info URL Key (backend/CONTEXT.md): only an http or https address counts.
func TestInfoURL(t *testing.T) {
	cases := []struct {
		name     string
		metadata map[string]interface{}
		key      string
		want     string
	}{
		{"https address", map[string]interface{}{"pr": "https://github.com/acme/shop/pull/7"}, "pr", "https://github.com/acme/shop/pull/7"},
		{"http address", map[string]interface{}{"ci": "http://ci.example.com/runs/42?attempt=2"}, "ci", "http://ci.example.com/runs/42?attempt=2"},
		{"scheme in any case", map[string]interface{}{"pr": "HTTPS://example.com/x"}, "pr", "HTTPS://example.com/x"},
		{"surrounding whitespace is trimmed", map[string]interface{}{"pr": "  https://example.com/x \n"}, "pr", "https://example.com/x"},
		{"no info url key", map[string]interface{}{"pr": "https://example.com/x"}, "", ""},
		{"no value", map[string]interface{}{"ci": "https://example.com/x"}, "pr", ""},
		{"no metadata", nil, "pr", ""},
		{"empty value", map[string]interface{}{"pr": ""}, "pr", ""},
		{"javascript address", map[string]interface{}{"pr": "javascript:alert(1)"}, "pr", ""},
		{"data address", map[string]interface{}{"pr": "data:text/html,hi"}, "pr", ""},
		{"relative address", map[string]interface{}{"pr": "/pull/7"}, "pr", ""},
		{"scheme-relative address", map[string]interface{}{"pr": "//example.com/x"}, "pr", ""},
		{"no host", map[string]interface{}{"pr": "https:///x"}, "pr", ""},
		{"unparsable", map[string]interface{}{"pr": "https://exa mple.com/%zz"}, "pr", ""},
		{"not a string", map[string]interface{}{"pr": float64(7)}, "pr", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			assert.Equal(t, c.want, InfoURL(c.metadata, c.key))
		})
	}
}
