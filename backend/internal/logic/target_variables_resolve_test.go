package logic

import (
	"launchbay/internal/targetvar"
	"testing"

	"github.com/stretchr/testify/assert"
)

var prodAWS = map[string]string{"env": "prod", "provider": "aws"}

func entry(value string, priority int, dimensions map[string][]string) targetvar.Entry {
	return targetvar.Entry{Dimensions: dimensions, Value: value, Priority: priority}
}

func TestApplicableEntry_PriorityBeatsSpecificity(t *testing.T) {
	entries := []targetvar.Entry{
		entry("specific", 50, map[string][]string{"env": {"prod"}, "provider": {"aws"}}),
		entry("override", 60, nil),
	}
	index, _, ok := ApplicableEntry(entries, prodAWS)
	assert.True(t, ok)
	assert.Equal(t, 1, index, "the higher priority applies though it names fewer dimensions")
}

func TestApplicableEntry_SpecificityBreaksAPriorityTie(t *testing.T) {
	entries := []targetvar.Entry{
		entry("env only", 50, map[string][]string{"env": {"prod"}}),
		entry("env and provider", 50, map[string][]string{"env": {"prod"}, "provider": {"aws", "azure"}}),
		entry("default", 50, nil),
	}
	index, _, ok := ApplicableEntry(entries, prodAWS)
	assert.True(t, ok)
	assert.Equal(t, 1, index)
}

func TestApplicableEntry_AnEntryNamingNoDimensionsIsTheDefault(t *testing.T) {
	entries := []targetvar.Entry{
		entry("prod-server", 50, map[string][]string{"env": {"prod"}}),
		entry("non-prod-server", 50, nil),
	}

	index, _, ok := ApplicableEntry(entries, map[string]string{"env": "dev", "provider": "aws"})
	assert.True(t, ok)
	assert.Equal(t, 1, index, "the default applies where nothing more specific does")

	index, _, ok = ApplicableEntry(entries, prodAWS)
	assert.True(t, ok)
	assert.Equal(t, 0, index, "and gives way where something does")
}

func TestApplicableEntry_NoMatchMeansNoValue(t *testing.T) {
	entries := []targetvar.Entry{
		entry("prod-server", 99, map[string][]string{"env": {"prod"}}),
	}
	_, _, ok := ApplicableEntry(entries, map[string]string{"env": "dev", "provider": "aws"})
	assert.False(t, ok)

	_, _, ok = ApplicableEntry(nil, prodAWS)
	assert.False(t, ok, "a variable with no entries has no value anywhere")
}

func TestApplicableEntry_ATieWithDifferentValuesIsReported(t *testing.T) {
	entries := []targetvar.Entry{
		entry("default", 50, nil),
		entry("from env", 50, map[string][]string{"env": {"prod"}}),
		entry("from provider", 50, map[string][]string{"provider": {"aws"}}),
		entry("lower", 40, map[string][]string{"env": {"prod"}, "provider": {"aws"}}),
	}
	index, tied, ok := ApplicableEntry(entries, prodAWS)
	assert.True(t, ok)
	assert.Equal(t, 1, index, "the first of the tied entries, so there is still one to show")
	assert.Equal(t, []int{1, 2}, tied,
		"same priority and as many dimensions named; the default and the lower priority do not tie")
}

func TestApplicableEntry_ATieWithEqualValuesIsNoConflict(t *testing.T) {
	entries := []targetvar.Entry{
		entry("prod-server", 50, map[string][]string{"env": {"prod"}}),
		entry("prod-server", 50, map[string][]string{"provider": {"aws"}}),
	}
	index, tied, ok := ApplicableEntry(entries, prodAWS)
	assert.True(t, ok)
	assert.Equal(t, 0, index)
	assert.Nil(t, tied)
}

func TestApplicableEntry_EveryTiedEntryIsReportedWhenAnyValueDiffers(t *testing.T) {
	entries := []targetvar.Entry{
		entry("a", 50, map[string][]string{"env": {"prod"}}),
		entry("a", 50, map[string][]string{"provider": {"aws"}}),
		entry("b", 50, map[string][]string{"region": {"eu"}}),
		entry("b", 50, map[string][]string{"env": {"prod", "dev"}}),
	}
	_, tied, _ := ApplicableEntry(entries, prodAWS)
	assert.Equal(t, []int{0, 1, 3}, tied, "the region entry does not match, so it is not in the tie")
}

func TestApplicableEntry_AWinnerAfterATieIsNoConflict(t *testing.T) {
	entries := []targetvar.Entry{
		entry("from env", 50, map[string][]string{"env": {"prod"}}),
		entry("from provider", 50, map[string][]string{"provider": {"aws"}}),
		entry("both", 50, map[string][]string{"env": {"prod"}, "provider": {"aws"}}),
	}
	index, tied, ok := ApplicableEntry(entries, prodAWS)
	assert.True(t, ok)
	assert.Equal(t, 2, index)
	assert.Nil(t, tied, "a tie below the entry that applies does not matter")
}

func TestResolveTargetVariables_ReportsConflictingTies(t *testing.T) {
	variables := []targetvar.TargetVariable{
		{Name: "fine", Entries: []targetvar.Entry{entry("x", 50, nil)}},
		{Name: "target_server", Entries: []targetvar.Entry{
			entry("from env", 50, map[string][]string{"env": {"prod"}}),
			entry("from provider", 50, map[string][]string{"provider": {"aws"}}),
		}},
	}
	values, ties := ResolveTargetVariables(variables, prodAWS)
	assert.Equal(t, []TargetVariableTie{{Name: "target_server", Entries: []int{0, 1}}}, ties)
	assert.Equal(t, "from env", values["target_server"], "a value is still given, for whoever shows it")
	assert.Equal(t, "x", values["fine"])
}

func TestTargetVariableTieProblems(t *testing.T) {
	combinations := []map[string]string{
		{"env": "dev", "provider": "aws"},
		{"env": "prod", "provider": "aws"},
		{"env": "prod", "provider": "azure"},
	}
	variables := []targetvar.TargetVariable{
		{Name: "target_server", Entries: []targetvar.Entry{
			entry("non-prod", 50, nil),
			entry("from env", 50, map[string][]string{"env": {"prod"}}),
			entry("from provider", 50, map[string][]string{"provider": {"aws"}}),
		}},
		{Name: "equal", Entries: []targetvar.Entry{
			entry("same", 50, map[string][]string{"env": {"prod"}}),
			entry("same", 50, map[string][]string{"provider": {"aws"}}),
		}},
		{Name: "forbidden_only", Entries: []targetvar.Entry{
			entry("a", 50, map[string][]string{"env": {"dev"}}),
			entry("b", 50, map[string][]string{"provider": {"azure"}}),
		}},
	}
	assert.Equal(t, []string{
		`target variable "target_server": entries 2 and 3 tie with different values on (env=prod, provider=aws); give one a higher priority or make one name more dimensions`,
	}, TargetVariableTieProblems(variables, combinations),
		"equal values are no conflict, and dev on azure is not a valid combination")
}

func TestTargetVariableTieProblems_NamesATieOnceWithItsCombinations(t *testing.T) {
	var combinations []map[string]string
	for _, region := range []string{"r1", "r2", "r3", "r4", "r5"} {
		combinations = append(combinations, map[string]string{"env": "prod", "region": region})
	}
	variables := []targetvar.TargetVariable{
		{Name: "a", Entries: []targetvar.Entry{
			entry("x", 50, nil),
			entry("y", 50, nil),
		}},
		{Name: "b", Entries: []targetvar.Entry{
			entry("x", 50, map[string][]string{"region": {"r1", "r2"}}),
			entry("y", 50, map[string][]string{"env": {"prod"}}),
		}},
	}
	assert.Equal(t, []string{
		`target variable "a": entries 1 and 2 tie with different values on 5 valid combinations: (env=prod, region=r1), (env=prod, region=r2), (env=prod, region=r3) and 2 more; give one a higher priority or make one name more dimensions`,
		`target variable "b": entries 1 and 2 tie with different values on 2 valid combinations: (env=prod, region=r1), (env=prod, region=r2); give one a higher priority or make one name more dimensions`,
	}, TargetVariableTieProblems(variables, combinations))
}

func TestTargetVariableTieProblems_ADimensionGroupWithNoDimensions(t *testing.T) {
	variables := []targetvar.TargetVariable{
		{Name: "a", Entries: []targetvar.Entry{entry("x", 50, nil), entry("y", 50, nil), entry("z", 50, nil)}},
	}
	assert.Equal(t, []string{
		`target variable "a": entries 1, 2 and 3 tie with different values on (the default target); give one a higher priority or make one name more dimensions`,
	}, TargetVariableTieProblems(variables, []map[string]string{{}}))
}

func TestDescribeTiedEntries(t *testing.T) {
	assert.Equal(t, "entries 2 and 5", DescribeTiedEntries([]int{1, 4}))
	assert.Equal(t, "entries 1, 2 and 3", DescribeTiedEntries([]int{0, 1, 2}))
}

func TestResolveTargetVariables(t *testing.T) {
	variables := []targetvar.TargetVariable{
		{Name: "target_server", Entries: []targetvar.Entry{
			entry("non-prod-server", 50, nil),
			entry("prod-server", 50, map[string][]string{"env": {"prod"}}),
		}},
		{Name: "empty", Entries: []targetvar.Entry{entry("", 50, nil)}},
		{Name: "azure_only", Entries: []targetvar.Entry{
			entry("x", 50, map[string][]string{"provider": {"azure"}}),
		}},
	}

	values, ties := ResolveTargetVariables(variables, prodAWS)
	assert.Equal(t, map[string]string{"target_server": "prod-server", "empty": ""}, values,
		"an empty string is a value; a variable with no matching entry has no entry here")
	assert.Empty(t, ties)

	values, ties = ResolveTargetVariables(nil, prodAWS)
	assert.Equal(t, map[string]string{}, values)
	assert.Empty(t, ties)
}

func TestTargetVariablesWithNoValue_SplitsUndefinedFromUnmatched(t *testing.T) {
	variables := []targetvar.TargetVariable{
		{Name: "target_server", Entries: []targetvar.Entry{entry("prod-server", 50, map[string][]string{"env": {"prod"}})}},
		{Name: "empty", Entries: []targetvar.Entry{entry("", 50, nil)}},
		{Name: "gappy_unread", Entries: []targetvar.Entry{entry("x", 50, map[string][]string{"env": {"dev"}})}},
		{Name: "eu_only", Entries: []targetvar.Entry{entry("in-eu", 50, map[string][]string{"region": {"eu"}})}},
	}
	values, _ := ResolveTargetVariables(variables, prodAWS)

	undefined, unmatched := TargetVariablesWithNoValue(variables, values,
		[]string{"db_host", "empty", "eu_only", "target_server", "zone"})

	assert.Equal(t, []string{"db_host", "zone"}, undefined, "not declared by the application")
	assert.Equal(t, []string{"eu_only"}, unmatched,
		"declared with no entry for the target; an empty string is a value, and an unread gap is not asked about")
}

func TestTargetVariablesWithNoValue_NothingReferenced(t *testing.T) {
	variables := []targetvar.TargetVariable{{Name: "gappy", Entries: []targetvar.Entry{}}}
	undefined, unmatched := TargetVariablesWithNoValue(variables, map[string]string{}, nil)
	assert.Empty(t, undefined)
	assert.Empty(t, unmatched)
}
