package logic

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// region applies only in prod.
var regionOnlyInProd = DimensionConfig{
	Dimensions: map[string][]string{
		"environment": {"dev", "prod"},
		"region":      {"us", "eu"},
	},
	Rules: []DimensionRule{{
		RuleType:  RuleTypeApplies,
		Dimension: "region",
		When:      map[string][]string{"environment": {"prod"}},
	}},
}

func TestAValidCombinationLeavesOutADimensionThatDoesNotApply(t *testing.T) {
	combinations := NewDimensionValidatorFromConfig(&regionOnlyInProd).GetAllValidCombinations()

	assert.Equal(t, []map[string]string{
		{"environment": "dev"},
		{"environment": "prod", "region": "us"},
		{"environment": "prod", "region": "eu"},
	}, combinations)
}

func TestAppliesRulesUseWhenMatchingWithNegationAndGlobs(t *testing.T) {
	config := DimensionConfig{
		Dimensions: map[string][]string{
			"environment": {"dev", "prod-us", "prod-eu"},
			"slot":        {"a", "b"},
		},
		Rules: []DimensionRule{{
			RuleType:  RuleTypeApplies,
			Dimension: "slot",
			When:      map[string][]string{"environment": {"!dev"}},
		}},
	}
	withGlob := config
	withGlob.Rules = []DimensionRule{{
		RuleType:  RuleTypeApplies,
		Dimension: "slot",
		When:      map[string][]string{"environment": {"prod-*"}},
	}}

	want := []map[string]string{
		{"environment": "dev"},
		{"environment": "prod-us", "slot": "a"},
		{"environment": "prod-us", "slot": "b"},
		{"environment": "prod-eu", "slot": "a"},
		{"environment": "prod-eu", "slot": "b"},
	}
	assert.Equal(t, want, NewDimensionValidatorFromConfig(&config).GetAllValidCombinations())
	assert.Equal(t, want, NewDimensionValidatorFromConfig(&withGlob).GetAllValidCombinations())
}

func TestADimensionAppliesWhereAnyOfItsAppliesRulesMatch(t *testing.T) {
	config := DimensionConfig{
		Dimensions: map[string][]string{
			"environment": {"dev", "staging", "prod"},
			"region":      {"us"},
		},
		Rules: []DimensionRule{
			{RuleType: RuleTypeApplies, Dimension: "region", When: map[string][]string{"environment": {"staging"}}},
			{RuleType: RuleTypeApplies, Dimension: "region", When: map[string][]string{"environment": {"prod"}}},
		},
	}

	assert.Equal(t, []map[string]string{
		{"environment": "dev"},
		{"environment": "staging", "region": "us"},
		{"environment": "prod", "region": "us"},
	}, NewDimensionValidatorFromConfig(&config).GetAllValidCombinations())
}

func TestAppliesRulesChain(t *testing.T) {
	// tenant applies only where region does, which is only in prod.
	config := DimensionConfig{
		Dimensions: map[string][]string{
			"environment": {"dev", "prod"},
			"region":      {"us", "eu"},
			"tenant":      {"t1"},
		},
		Rules: []DimensionRule{
			{RuleType: RuleTypeApplies, Dimension: "region", When: map[string][]string{"environment": {"prod"}}},
			{RuleType: RuleTypeApplies, Dimension: "tenant", When: map[string][]string{"region": {"us"}}},
		},
	}

	assert.Equal(t, []map[string]string{
		{"environment": "dev"},
		{"environment": "prod", "region": "us", "tenant": "t1"},
		{"environment": "prod", "region": "eu"},
	}, NewDimensionValidatorFromConfig(&config).GetAllValidCombinations())
}

func TestRestrictRulesStillNarrowWhereADimensionApplies(t *testing.T) {
	config := regionOnlyInProd
	config.Rules = append([]DimensionRule{{
		RuleType: RuleTypeRestrict,
		When:     map[string][]string{"environment": {"prod"}},
		Then:     map[string][]string{"region": {"eu"}},
	}}, regionOnlyInProd.Rules...)

	assert.Equal(t, []map[string]string{
		{"environment": "dev"},
		{"environment": "prod", "region": "eu"},
	}, NewDimensionValidatorFromConfig(&config).GetAllValidCombinations())
}

func TestCheckRefusesAValueOnADimensionThatDoesNotApply(t *testing.T) {
	check := NewDeployTargetChecker(regionOnlyInProd).Check(map[string]string{"environment": "dev", "region": "us"})

	assert.False(t, check.Valid)
	assert.Equal(t, []DeployTargetProblem{{
		Dimension: "region", Value: "us", Reason: ReasonDoesNotApply,
	}}, check.Problems)
	assert.Equal(t, "region does not apply to this deploy target", check.Problems[0].Describe())
}

func TestCheckRefusesALeftOutDimensionThatApplies(t *testing.T) {
	check := NewDeployTargetChecker(regionOnlyInProd).Check(map[string]string{"environment": "prod"})

	assert.False(t, check.Valid)
	assert.Equal(t, []DeployTargetProblem{{
		Dimension: "region", Reason: ReasonAppliesButMissing, ValidValues: []string{"us", "eu"},
	}}, check.Problems)
	assert.Equal(t, "region applies to this deploy target and needs a value", check.Problems[0].Describe())
}

func TestCheckAcceptsATargetWithoutADimensionThatDoesNotApply(t *testing.T) {
	checker := NewDeployTargetChecker(regionOnlyInProd)

	assert.True(t, checker.Check(map[string]string{"environment": "dev"}).Valid)
	assert.True(t, checker.Check(map[string]string{"environment": "prod", "region": "eu"}).Valid)
}

func TestInvalidCombinationsFollowAppliesRules(t *testing.T) {
	used := []map[string]string{{"environment": "dev"}, {"environment": "prod", "region": "us"}}
	withoutApplies := regionOnlyInProd
	withoutApplies.Rules = nil

	assert.Empty(t, InvalidCombinations(NewDeployTargetChecker(regionOnlyInProd), used))
	assert.Equal(t, []map[string]string{{"environment": "dev"}},
		InvalidCombinations(NewDeployTargetChecker(withoutApplies), used))
}

func TestValidateRulesRefusesAnAppliesRuleNamingAnUndeclaredDimension(t *testing.T) {
	for name, rule := range map[string]DimensionRule{
		"its dimension": {RuleType: RuleTypeApplies, Dimension: "tenant", When: map[string][]string{"environment": {"prod"}}},
		"its condition": {RuleType: RuleTypeApplies, Dimension: "region", When: map[string][]string{"stage": {"prod"}}},
	} {
		t.Run(name, func(t *testing.T) {
			config := regionOnlyInProd
			config.Rules = []DimensionRule{rule}
			err := config.ValidateRules()
			require.Error(t, err)
			assert.Contains(t, err.Error(), "does not exist")
		})
	}
}

func TestValidateRulesRefusesAMalformedAppliesRule(t *testing.T) {
	for name, rule := range map[string]DimensionRule{
		"no dimension":       {RuleType: RuleTypeApplies, When: map[string][]string{"environment": {"prod"}}},
		"no condition":       {RuleType: RuleTypeApplies, Dimension: "region"},
		"on itself":          {RuleType: RuleTypeApplies, Dimension: "region", When: map[string][]string{"region": {"us"}}},
		"with then":          {RuleType: RuleTypeApplies, Dimension: "region", When: map[string][]string{"environment": {"prod"}}, Then: map[string][]string{"region": {"us"}}},
		"dimension on other": {RuleType: RuleTypeRestrict, Dimension: "region", When: map[string][]string{"environment": {"prod"}}, Then: map[string][]string{"region": {"us"}}},
	} {
		t.Run(name, func(t *testing.T) {
			config := regionOnlyInProd
			config.Rules = []DimensionRule{rule}
			assert.Error(t, config.ValidateRules())
		})
	}
}

func TestValidateRulesAcceptsGroupsWithoutAppliesRules(t *testing.T) {
	assert.NoError(t, regionOnlyInProd.ValidateRules())
	assert.NoError(t, checkedConfig.ValidateRules())
}

// tenant applies only where region is us; region applies only in prod.
var chained = DimensionConfig{
	Dimensions: map[string][]string{
		"environment": {"dev", "prod"},
		"region":      {"us", "eu"},
		"tenant":      {"t1"},
	},
	Rules: []DimensionRule{
		{RuleType: RuleTypeApplies, Dimension: "region", When: map[string][]string{"environment": {"prod"}}},
		{RuleType: RuleTypeApplies, Dimension: "tenant", When: map[string][]string{"region": {"us"}}},
	},
}

func TestCheckJudgesChainedAppliesRulesOnTheDimensionsThatApply(t *testing.T) {
	// region does not apply to dev, so neither does tenant, which hangs off it.
	check := NewDeployTargetChecker(chained).Check(map[string]string{"environment": "dev", "region": "us"})

	assert.Equal(t, []DeployTargetProblem{{Dimension: "region", Value: "us", Reason: ReasonDoesNotApply}}, check.Problems)
}

func TestCheckRefusesAValueHangingOffADimensionThatDoesNotApply(t *testing.T) {
	check := NewDeployTargetChecker(chained).Check(map[string]string{"environment": "dev", "region": "us", "tenant": "t1"})

	assert.ElementsMatch(t, []DeployTargetProblem{
		{Dimension: "region", Value: "us", Reason: ReasonDoesNotApply},
		{Dimension: "tenant", Value: "t1", Reason: ReasonDoesNotApply},
	}, check.Problems)
}

func TestValidateRulesRefusesAppliesRulesThatDependOnEachOther(t *testing.T) {
	config := chained
	config.Rules = []DimensionRule{
		{RuleType: RuleTypeApplies, Dimension: "region", When: map[string][]string{"tenant": {"t1"}}},
		{RuleType: RuleTypeApplies, Dimension: "tenant", When: map[string][]string{"region": {"us"}}},
	}

	err := config.ValidateRules()
	require.Error(t, err)
	assert.Contains(t, err.Error(), "depend on each other")
	assert.NoError(t, chained.ValidateRules(), "a chain is not a cycle")
}

func TestPossibleValuesLeaveOutADimensionThatDoesNotApply(t *testing.T) {
	validator := NewDimensionValidatorFromConfig(&regionOnlyInProd)

	assert.Equal(t, []string{}, validator.PossibleValues(map[string]string{"environment": "dev"})["region"])
	assert.Equal(t, []string{"us", "eu"}, validator.PossibleValues(map[string]string{"environment": "prod"})["region"])
}

func TestPossibleValuesAreUnchangedWithoutAppliesRules(t *testing.T) {
	validator := NewDimensionValidatorFromConfig(&checkedConfig)

	for _, filters := range []map[string]string{{}, {"environment": "prod"}, {"environment": "dev"}} {
		assert.Equal(t, validator.GetAllPossibleValues(filters), validator.PossibleValues(filters))
	}
}
