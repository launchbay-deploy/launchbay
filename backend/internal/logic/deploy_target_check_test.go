package logic

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// prod runs only in us; dev runs anywhere.
var checkedConfig = DimensionConfig{
	Dimensions: map[string][]string{
		"environment": {"dev", "prod"},
		"region":      {"us", "eu"},
	},
	Rules: []DimensionRule{{
		When:     map[string][]string{"environment": {"prod"}},
		Then:     map[string][]string{"region": {"us"}},
		RuleType: RuleTypeRestrict,
	}},
}

func TestCheckDeployTargetAcceptsAValidCombination(t *testing.T) {
	check := NewDeployTargetChecker(checkedConfig).Check(map[string]string{"environment": "prod", "region": "us"})

	assert.True(t, check.Valid)
	assert.Equal(t, map[string]string{"environment": "prod", "region": "us"}, check.Combination)
	assert.Empty(t, check.Problems)
}

func TestCheckDeployTargetExplainsAMissingDimension(t *testing.T) {
	check := NewDeployTargetChecker(checkedConfig).Check(map[string]string{"environment": "dev"})

	assert.False(t, check.Valid)
	assert.Nil(t, check.Combination)
	assert.Equal(t, []DeployTargetProblem{
		{Dimension: "region", Reason: "Missing required attribute", ValidValues: []string{"us", "eu"}},
	}, check.Problems)
}

func TestCheckDeployTargetExplainsAnUnknownDimension(t *testing.T) {
	check := NewDeployTargetChecker(checkedConfig).Check(map[string]string{"environment": "dev", "region": "us", "tenant": "a"})

	assert.False(t, check.Valid)
	assert.Equal(t, []DeployTargetProblem{
		{Dimension: "tenant", Value: "a", Reason: "Unknown attribute - not defined in dimension group"},
	}, check.Problems)
}

func TestCheckDeployTargetExplainsAnUndeclaredValue(t *testing.T) {
	check := NewDeployTargetChecker(checkedConfig).Check(map[string]string{"environment": "qa", "region": "us"})

	assert.False(t, check.Valid)
	assert.Contains(t, check.Problems, DeployTargetProblem{
		Dimension: "environment", Value: "qa", Reason: "Invalid value for attribute", ValidValues: []string{"dev", "prod"},
	})
}

func TestCheckDeployTargetExplainsValuesTheRulesDoNotPermitTogether(t *testing.T) {
	check := NewDeployTargetChecker(checkedConfig).Check(map[string]string{"environment": "prod", "region": "eu"})

	// Each value is declared; the pairing is not. Both sides say what would
	// pair with the other.
	assert.False(t, check.Valid)
	assert.ElementsMatch(t, []DeployTargetProblem{
		{Dimension: "region", Value: "eu", Reason: "Value is incompatible with other provided targets", ValidValues: []string{"us"}},
		{Dimension: "environment", Value: "prod", Reason: "Value is incompatible with other provided targets", ValidValues: []string{"dev"}},
	}, check.Problems)
}

func TestCheckDeployTargetRefusesATargetNamingNoDimensions(t *testing.T) {
	assert.False(t, NewDeployTargetChecker(checkedConfig).Check(map[string]string{}).Valid)
}

func TestCheckDeployTargetRefusesEverythingWhenTheGroupPermitsNothing(t *testing.T) {
	checker := NewDeployTargetChecker(DimensionConfig{})

	assert.False(t, checker.PermitsAny())
	assert.False(t, checker.Check(map[string]string{"environment": "prod"}).Valid)
}
