package logic

import (
	"launchbay/internal/targetvar"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var targetVariableDimensions = map[string][]string{
	"env":      {"dev", "prod"},
	"provider": {"aws", "azure"},
}

func TestTargetVariablesProblems_AcceptsWhatCanWork(t *testing.T) {
	variables := []targetvar.TargetVariable{
		{Name: "target_server", Entries: []targetvar.Entry{
			{Value: "non-prod-server", Priority: targetvar.DefaultPriority},
			{Dimensions: map[string][]string{"env": {"prod"}}, Value: "prod-server", Priority: 99},
			{Dimensions: map[string][]string{"env": {"dev"}, "provider": {"aws", "azure"}}, Value: "", Priority: 0},
		}},
		{Name: "Region2", Entries: nil},
	}
	assert.Empty(t, TargetVariablesProblems(variables, DimensionConfig{Dimensions: targetVariableDimensions}))
	assert.Empty(t, TargetVariablesProblems(nil, DimensionConfig{}))
}

func TestTargetVariablesProblems_NamesEachProblem(t *testing.T) {
	cases := []struct {
		name      string
		variables []targetvar.TargetVariable
		want      string
	}{
		{
			name:      "name that cannot be a variable name",
			variables: []targetvar.TargetVariable{{Name: "target-server"}},
			want:      `target variable "target-server": names may only contain letters, digits and underscores`,
		},
		{
			name:      "empty name",
			variables: []targetvar.TargetVariable{{Name: ""}},
			want:      `target variable "": names may only contain letters, digits and underscores`,
		},
		{
			name:      "duplicate name",
			variables: []targetvar.TargetVariable{{Name: "server"}, {Name: "other"}, {Name: "server"}},
			want:      `target variable "server": declared 2 times; names are unique within an application`,
		},
		{
			name: "priority above 99",
			variables: []targetvar.TargetVariable{{Name: "server", Entries: []targetvar.Entry{
				{Value: "a", Priority: 50}, {Value: "b", Priority: 100},
			}}},
			want: `target variable "server", entry 2: priority 100 is outside 0-99`,
		},
		{
			name: "negative priority",
			variables: []targetvar.TargetVariable{{Name: "server", Entries: []targetvar.Entry{
				{Value: "a", Priority: -1},
			}}},
			want: `target variable "server", entry 1: priority -1 is outside 0-99`,
		},
		{
			name: "undeclared dimension",
			variables: []targetvar.TargetVariable{{Name: "server", Entries: []targetvar.Entry{
				{Dimensions: map[string][]string{"region": {"eu"}}, Value: "a", Priority: 50},
			}}},
			want: `target variable "server", entry 1: dimension "region" is not declared by the application's dimension group`,
		},
		{
			name: "dimension listing no values",
			variables: []targetvar.TargetVariable{{Name: "server", Entries: []targetvar.Entry{
				{Value: "a", Priority: 50},
				{Dimensions: map[string][]string{"env": {}}, Value: "b", Priority: 50},
			}}},
			want: `target variable "server", entry 2: dimension "env" lists no values, so the entry can never apply; list at least one value or leave the dimension out`,
		},
		{
			name: "undeclared value",
			variables: []targetvar.TargetVariable{{Name: "server", Entries: []targetvar.Entry{
				{Dimensions: map[string][]string{"env": {"prod", "qa"}}, Value: "a", Priority: 50},
			}}},
			want: `target variable "server", entry 1: dimension "env" has no value "qa" in the application's dimension group`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			problems := TargetVariablesProblems(tc.variables, DimensionConfig{Dimensions: targetVariableDimensions})
			require.Len(t, problems, 1, "%v", problems)
			assert.Contains(t, problems[0], tc.want)
		})
	}
}

func TestTargetVariablesProblems_ReportsEveryProblemInOrder(t *testing.T) {
	variables := []targetvar.TargetVariable{
		{Name: "bad-name", Entries: []targetvar.Entry{
			{Dimensions: map[string][]string{"region": {"eu"}, "env": {"qa"}}, Value: "a", Priority: 120},
		}},
	}
	assert.Equal(t, []string{
		`target variable "bad-name": names may only contain letters, digits and underscores, because each becomes a template variable`,
		`target variable "bad-name", entry 1: priority 120 is outside 0-99`,
		`target variable "bad-name", entry 1: dimension "env" has no value "qa" in the application's dimension group`,
		`target variable "bad-name", entry 1: dimension "region" is not declared by the application's dimension group`,
	}, TargetVariablesProblems(variables, DimensionConfig{Dimensions: targetVariableDimensions}))
}

func TestTargetVariablesProblems_GroupDeclaringNothing(t *testing.T) {
	variables := []targetvar.TargetVariable{{Name: "server", Entries: []targetvar.Entry{
		{Value: "default", Priority: 50},
		{Dimensions: map[string][]string{"env": {"prod"}}, Value: "a", Priority: 50},
	}}}
	assert.Equal(t, []string{
		`target variable "server", entry 2: dimension "env" is not declared by the application's dimension group`,
	}, TargetVariablesProblems(variables, DimensionConfig{}))
}

func TestTargetVariablesProblems_RefusesAnEntryNamingAnOpenDimension(t *testing.T) {
	config := branchOnlyInDevConfig()
	variables := []targetvar.TargetVariable{{Name: "url", Entries: []targetvar.Entry{
		{Dimensions: map[string][]string{"environment": {"dev"}}, Value: "dev", Priority: 50},
		{Dimensions: map[string][]string{"environment": {"dev"}, "branch": {"x"}}, Value: "x", Priority: 50},
	}}}
	assert.Equal(t, []string{
		`target variable "url", entry 2: dimension "branch" is open, so nothing can name one of its values; leave it out to match every value`,
	}, TargetVariablesProblems(variables, config))
}
