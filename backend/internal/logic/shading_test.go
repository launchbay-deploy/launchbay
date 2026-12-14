package logic

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestShadingValue(t *testing.T) {
	cases := []struct {
		name     string
		metadata map[string]interface{}
		key      string
		value    string
		ok       bool
	}{
		{"string value", map[string]interface{}{"db": "9b2d4a"}, "db", "9b2d4a", true},
		{"no shading key", map[string]interface{}{"db": "9b2d4a"}, "", "", false},
		{"missing value", map[string]interface{}{"git_commit": "abc"}, "db", "", false},
		{"no metadata", nil, "db", "", false},
		{"null value", map[string]interface{}{"db": nil}, "db", "", false},
		{"empty string is no value", map[string]interface{}{"db": ""}, "db", "", false},
		{"non-string value as JSON", map[string]interface{}{"db": float64(7)}, "db", "7", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			value, ok := ShadingValue(c.metadata, c.key)
			assert.Equal(t, c.ok, ok)
			assert.Equal(t, c.value, value)
		})
	}
}
