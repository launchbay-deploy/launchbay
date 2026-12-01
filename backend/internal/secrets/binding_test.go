package secrets

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestBindingIsAllValues(t *testing.T) {
	cases := []struct {
		name    string
		binding map[string][]string
		all     bool
	}{
		{name: "nil", binding: nil, all: true},
		{name: "empty", binding: map[string][]string{}, all: true},
		{name: "star", binding: map[string][]string{"environment": {"*"}}, all: true},
		{name: "star among others", binding: map[string][]string{"environment": {"prod", "*"}}, all: true},
		{name: "star on every dimension", binding: map[string][]string{"environment": {"*"}, "region": {"*"}}, all: true},
		{name: "one value", binding: map[string][]string{"environment": {"prod"}}},
		{name: "a glob that is not a star", binding: map[string][]string{"environment": {"prod*"}}},
		{name: "a negation", binding: map[string][]string{"environment": {"!prod"}}},
		{name: "no patterns", binding: map[string][]string{"environment": {}}},
		{name: "star on one dimension only", binding: map[string][]string{"environment": {"*"}, "region": {"eu"}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.all, BindingIsAllValues(tc.binding))
		})
	}
}
