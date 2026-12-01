package logic

import (
	"launchbay/internal/targetvar"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestUndeclaredDimensionValues(t *testing.T) {
	declared := map[string][]string{"env": {"dev", "prod"}}

	assert.Empty(t, UndeclaredDimensionValues(nil, declared))
	assert.Empty(t, UndeclaredDimensionValues(map[string][]string{"env": {"prod"}}, declared))
	assert.Empty(t, UndeclaredDimensionValues(map[string][]string{"env": {}}, declared),
		"a dimension listing no values names no value")

	got := UndeclaredDimensionValues(map[string][]string{
		"region": {"eu"},
		"env":    {"prod", "qa", "staging"},
	}, declared)
	assert.Equal(t, []UndeclaredDimensionValue{
		{Dimension: "env", Value: "qa", IsValue: true},
		{Dimension: "env", Value: "staging", IsValue: true},
		{Dimension: "region"},
	}, got, "in dimension name order")
	assert.Equal(t, []string{
		`"qa" is not a value of dimension "env"`,
		`"staging" is not a value of dimension "env"`,
		`dimension "region" is not declared`,
	}, []string{got[0].String(), got[1].String(), got[2].String()})

	// An empty value is still a value, not the dimension.
	assert.Equal(t, []UndeclaredDimensionValue{{Dimension: "env", Value: "", IsValue: true}},
		UndeclaredDimensionValues(map[string][]string{"env": {""}}, declared))
}

func TestNewlyUndeclared_OnlyWhatTheTargetIntroduces(t *testing.T) {
	current := map[string][]string{"env": {"dev", "prod"}, "provider": {"aws", "azure"}}
	target := map[string][]string{"env": {"dev"}}

	assert.Equal(t, []UndeclaredDimensionValue{
		{Dimension: "env", Value: "prod", IsValue: true},
		{Dimension: "provider"},
	}, NewlyUndeclared(map[string][]string{
		"env":      {"prod", "staging"}, // staging is undeclared either way
		"provider": {"azure"},
		"region":   {"eu"}, // undeclared either way
	}, current, target))

	assert.Empty(t, NewlyUndeclared(map[string][]string{"env": {"dev"}}, current, target))
	assert.Empty(t, NewlyUndeclared(map[string][]string{"region": {"eu"}}, current, target))
}

func TestStrandedTargetVariableEntries(t *testing.T) {
	current := map[string][]string{"env": {"dev", "prod"}, "provider": {"aws", "azure"}}
	target := map[string][]string{"env": {"dev", "prod"}}

	variables := []targetvar.TargetVariable{
		{Name: "target_server", Entries: []targetvar.Entry{
			{Value: "default"},
			{Dimensions: map[string][]string{"env": {"prod"}}, Value: "prod"},
			{Dimensions: map[string][]string{"provider": {"azure"}, "env": {"qa"}}, Value: "azure"},
		}},
		{Name: "region", Entries: []targetvar.Entry{
			// Already names something the current group does not declare.
			{Dimensions: map[string][]string{"zone": {"a"}}, Value: "a"},
		}},
		{Name: "empty"},
	}

	assert.Equal(t, []StrandedTargetVariableEntry{
		{Name: "target_server", Entry: 3, Reason: `dimension "provider" is not declared`},
	}, StrandedTargetVariableEntries(variables, current, target))

	assert.Empty(t, StrandedTargetVariableEntries(variables, current, current))
	assert.Empty(t, StrandedTargetVariableEntries(nil, current, target))
}
