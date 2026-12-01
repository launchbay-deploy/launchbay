package logic

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// branchOnlyInDevConfig has an open branch dimension that applies only in dev.
func branchOnlyInDevConfig() DimensionConfig {
	return DimensionConfig{
		Dimensions: map[string][]string{
			"environment": {"dev", "prod"},
			"branch":      {},
		},
		DimensionTypes: map[string]DimensionType{"branch": DimensionTypeOpen},
		Rules: []DimensionRule{{
			RuleType:  RuleTypeApplies,
			Dimension: "branch",
			When:      map[string][]string{"environment": {"dev"}},
		}},
	}
}

func TestDimensionConfig_TypeOfReadsAMissingTypeAsFixed(t *testing.T) {
	config := branchOnlyInDevConfig()
	assert.Equal(t, DimensionTypeFixed, config.TypeOf("environment"))
	assert.Equal(t, DimensionTypeOpen, config.TypeOf("branch"))
	assert.True(t, config.IsOpen("branch"))
	assert.False(t, config.IsOpen("environment"))
	assert.Equal(t, []string{"branch"}, config.OpenDimensions())
}

func TestDimensionConfig_WithDimensionTypesFillsFixed(t *testing.T) {
	config := branchOnlyInDevConfig()
	filled := config.WithDimensionTypes()
	assert.Equal(t, map[string]DimensionType{"environment": DimensionTypeFixed, "branch": DimensionTypeOpen}, filled.DimensionTypes)
	assert.Nil(t, (*DimensionConfig)(nil).WithDimensionTypes())
}

func TestDimensionConfig_WithValueColorsGivesAnOpenDimensionNone(t *testing.T) {
	config := branchOnlyInDevConfig()
	filled := config.WithValueColors()
	_, has := filled.ValueColors["branch"]
	assert.False(t, has)
	assert.NotEmpty(t, filled.ValueColors["environment"])
}

func TestDimensionConfig_ValidateDimensionTypes(t *testing.T) {
	good := branchOnlyInDevConfig()
	require.NoError(t, good.ValidateDimensionTypes())

	for name, tc := range map[string]struct {
		mutate func(*DimensionConfig)
		want   string
	}{
		"unknown type": {func(c *DimensionConfig) { c.DimensionTypes["branch"] = "shuffled" }, "not a dimension type"},
		"undeclared dimension": {func(c *DimensionConfig) {
			c.DimensionTypes["tenant"] = DimensionTypeOpen
		}, "does not have"},
		"open with values": {func(c *DimensionConfig) { c.Dimensions["branch"] = []string{"main"} }, "declares no values"},
		"open with colors": {func(c *DimensionConfig) {
			c.ValueColors = map[string]map[string]string{"branch": {"main": "blue"}}
		}, "no value colors"},
	} {
		t.Run(name, func(t *testing.T) {
			config := branchOnlyInDevConfig()
			tc.mutate(&config)
			err := config.ValidateDimensionTypes()
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.want)
		})
	}
}

func TestDimensionConfig_ChangedTypesSaysWhichExistingDimensionsMove(t *testing.T) {
	previous := DimensionConfig{Dimensions: map[string][]string{"environment": {"dev"}, "branch": {"main"}}}

	opened, fixed := ptr(branchOnlyInDevConfig()).ChangedTypes(&previous)
	assert.Equal(t, []string{"branch"}, opened)
	assert.Empty(t, fixed)

	back := previous
	opened, fixed = back.ChangedTypes(ptr(branchOnlyInDevConfig()))
	assert.Empty(t, opened)
	assert.Equal(t, []string{"branch"}, fixed)

	// A dimension that is new may be created with any type: no change.
	added := branchOnlyInDevConfig()
	opened, fixed = added.ChangedTypes(&DimensionConfig{Dimensions: map[string][]string{"environment": {"dev"}}})
	assert.Empty(t, opened)
	assert.Empty(t, fixed)
	// Saving the same types again is no change.
	opened, fixed = added.ChangedTypes(&added)
	assert.Empty(t, opened)
	assert.Empty(t, fixed)
	// Spelling out fixed where it was implied is no change either.
	explicit := previous
	explicit.DimensionTypes = map[string]DimensionType{"environment": DimensionTypeFixed, "branch": DimensionTypeFixed}
	opened, fixed = explicit.ChangedTypes(&previous)
	assert.Empty(t, opened)
	assert.Empty(t, fixed)
	opened, fixed = added.ChangedTypes(nil)
	assert.Empty(t, opened)
	assert.Empty(t, fixed)
}

func TestRulesNamingValuesOf(t *testing.T) {
	rules := []DimensionRule{
		{RuleType: RuleTypeApplies, Dimension: "branch", When: map[string][]string{"environment": {"dev"}}},
		{RuleType: RuleTypeForbid, When: map[string][]string{"branch": {"main"}}, Then: map[string][]string{"environment": {"prod"}}},
		{RuleType: RuleTypeRestrict, When: map[string][]string{"environment": {"dev"}}, Then: map[string][]string{"branch": {"main"}}},
		{RuleType: RuleTypeApplies, Dimension: "slot", When: map[string][]string{"branch": {"main"}}},
	}
	// An applies rule about branch names no value of it; the others do.
	assert.Equal(t, []int{1, 2, 3}, RulesNamingValuesOf(rules, "branch"))
	assert.Empty(t, RulesNamingValuesOf(rules, "region"))
}

func ptr[T any](v T) *T { return &v }

func TestValidateOpenValue(t *testing.T) {
	for _, ok := range []string{"feature-login", "a", "x1", "a-b-c", strings.Repeat("a", 63)} {
		assert.NoError(t, ValidateOpenValue(ok), ok)
	}
	for _, bad := range []string{"", "Feature/Login", "-x", "1abc", "x-", "a_b", "a.b", strings.Repeat("a", 64)} {
		assert.Error(t, ValidateOpenValue(bad), bad)
	}
}

func TestValidateRules_RefusesRulesNamingAnOpenDimension(t *testing.T) {
	for name, rule := range map[string]DimensionRule{
		"restrict then": {RuleType: RuleTypeRestrict, When: map[string][]string{"environment": {"dev"}}, Then: map[string][]string{"branch": {"main"}}},
		"forbid when":   {RuleType: RuleTypeForbid, When: map[string][]string{"branch": {"main"}}, Then: map[string][]string{"environment": {"prod"}}},
		"applies when":  {RuleType: RuleTypeApplies, Dimension: "environment", When: map[string][]string{"branch": {"*"}}},
	} {
		t.Run(name, func(t *testing.T) {
			config := branchOnlyInDevConfig()
			config.Rules = append(config.Rules, rule)
			err := config.ValidateRules()
			require.Error(t, err)
			assert.Contains(t, err.Error(), `"branch" is open`)
		})
	}
}

func TestValidCombinations_LeaveOutOpenDimensions(t *testing.T) {
	config := branchOnlyInDevConfig()
	validator := NewDimensionValidatorFromConfig(&config)
	combinations := validator.GetAllValidCombinations()
	assert.ElementsMatch(t, []map[string]string{{"environment": "dev"}, {"environment": "prod"}}, combinations)
	assert.Equal(t, []string{"branch"}, validator.OpenDimensionsThatApply(map[string]string{"environment": "dev"}))
	assert.Empty(t, validator.OpenDimensionsThatApply(map[string]string{"environment": "prod"}))
}

func TestValidCombinations_OnlyOpenDimensionsIsOneTargetWithNoFixedValues(t *testing.T) {
	config := DimensionConfig{
		Dimensions:     map[string][]string{"branch": {}},
		DimensionTypes: map[string]DimensionType{"branch": DimensionTypeOpen},
	}
	assert.Equal(t, []map[string]string{{}}, NewDimensionValidatorFromConfig(&config).GetAllValidCombinations())

	checker := NewDeployTargetChecker(config)
	assert.True(t, checker.PermitsAny())
	assert.True(t, checker.Check(map[string]string{"branch": "x"}).Valid)
	assert.False(t, checker.Check(map[string]string{}).Valid)
}

func TestDeployTargetChecker_OpenValues(t *testing.T) {
	checker := NewDeployTargetChecker(branchOnlyInDevConfig())

	t.Run("any well-formed value where it applies is valid", func(t *testing.T) {
		check := checker.Check(map[string]string{"environment": "dev", "branch": "feature-login"})
		assert.True(t, check.Valid)
		assert.Equal(t, map[string]string{"environment": "dev", "branch": "feature-login"}, check.Combination)
	})

	t.Run("where it does not apply a value is refused", func(t *testing.T) {
		check := checker.Check(map[string]string{"environment": "prod", "branch": "x"})
		require.False(t, check.Valid)
		require.Len(t, check.Problems, 1)
		assert.Equal(t, ReasonDoesNotApply, check.Problems[0].Reason)
		assert.Equal(t, "branch", check.Problems[0].Dimension)
	})

	t.Run("where it applies leaving it out is refused", func(t *testing.T) {
		check := checker.Check(map[string]string{"environment": "dev"})
		require.False(t, check.Valid)
		require.Len(t, check.Problems, 1)
		assert.Equal(t, ReasonAppliesButMissing, check.Problems[0].Reason)
	})

	t.Run("a badly formed value is refused and not rewritten", func(t *testing.T) {
		for _, bad := range []string{"Feature/Login", "-x", strings.Repeat("a", 64)} {
			check := checker.Check(map[string]string{"environment": "dev", "branch": bad})
			require.False(t, check.Valid, bad)
			require.Len(t, check.Problems, 1, bad)
			assert.Equal(t, ReasonOpenValueFormat, check.Problems[0].Reason)
			assert.True(t, check.Problems[0].AboutOpenValue())
			assert.Contains(t, check.Problems[0].Describe(), "lowercase letters")
		}
	})

	t.Run("a fixed value problem is still reported", func(t *testing.T) {
		check := checker.Check(map[string]string{"environment": "staging", "branch": "x"})
		require.False(t, check.Valid)
		reasons := map[string]string{}
		for _, p := range check.Problems {
			reasons[p.Dimension] = p.Reason
		}
		assert.Equal(t, ReasonUndeclared, reasons["environment"])
	})

	t.Run("an open dimension applying everywhere is missing like any dimension", func(t *testing.T) {
		config := branchOnlyInDevConfig()
		config.Rules = nil
		check := NewDeployTargetChecker(config).Check(map[string]string{"environment": "prod"})
		require.Len(t, check.Problems, 1)
		assert.Equal(t, ReasonMissing, check.Problems[0].Reason)
		assert.Empty(t, check.Problems[0].ValidValues)
	})
}

func TestInvalidCombinations_NeverReportsAnOpenValue(t *testing.T) {
	checker := NewDeployTargetChecker(branchOnlyInDevConfig())
	used := []map[string]string{
		{"environment": "dev", "branch": "feature-login"},
		{"environment": "dev", "branch": "retired-long-ago"},
		{"environment": "prod", "branch": "x"},
		// The format is for new values; one deployed before it was checked
		// is still where it was deployed.
		{"environment": "dev", "branch": "Old_Branch"},
	}
	assert.Equal(t, []map[string]string{{"environment": "prod", "branch": "x"}}, InvalidCombinations(checker, used))
}

func TestNamedOpenDimensions(t *testing.T) {
	config := branchOnlyInDevConfig()
	assert.Equal(t, []string{"branch"}, config.NamedOpenDimensions(map[string][]string{"branch": {"x"}, "environment": {"dev"}}))
	assert.Empty(t, config.NamedOpenDimensions(map[string][]string{"environment": {"dev"}}))
}

func TestDeployTargetChecker_AcceptsAGrandfatheredValueThatIsNotADNSLabel(t *testing.T) {
	checker := NewDeployTargetChecker(branchOnlyInDevConfig())
	target := map[string]string{"environment": "dev", "branch": "Feature_X"}
	require.False(t, checker.Check(target).Valid, "not a DNS label")

	grandfathered := checker.Grandfathering(map[string][]string{"branch": {"Feature_X"}})
	assert.True(t, grandfathered.Check(target).Valid)
	assert.False(t, grandfathered.Check(map[string]string{"environment": "dev", "branch": "Feature_Y"}).Valid,
		"only the values it was given")
	assert.False(t, checker.Check(target).Valid, "the original checker is unchanged")
}
