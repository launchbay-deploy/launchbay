package logic

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// A deploy keeps the dimensions it ran with, so an application whose dimension
// group has changed can carry deploys against combinations that are no longer
// valid. Those combinations are not deploy targets any more: nothing can
// deploy to them and nothing can supersede what is there.

func TestInvalidCombinationsFindsOneWithADimensionTheGroupNoLongerDeclares(t *testing.T) {
	// The case from the live instance: the group used to have a provider
	// dimension and no longer does.
	valid := []map[string]string{
		{"environment": "staging"},
		{"environment": "prod"},
	}
	used := []map[string]string{
		{"environment": "staging"},
		{"environment": "staging", "provider": "azure"},
		{"environment": "prod"},
	}

	assert.Equal(t, []map[string]string{{"environment": "staging", "provider": "azure"}},
		InvalidCombinations(checkerFor(valid), used))
}

func TestInvalidCombinationsFindsAValueTheDimensionNoLongerHas(t *testing.T) {
	valid := []map[string]string{{"environment": "staging"}, {"environment": "prod"}}
	used := []map[string]string{{"environment": "qa"}, {"environment": "prod"}}

	assert.Equal(t, []map[string]string{{"environment": "qa"}}, InvalidCombinations(checkerFor(valid), used))
}

func TestInvalidCombinationsFindsACombinationTheRulesNoLongerPermit(t *testing.T) {
	// Both keys and both values still exist; the pairing does not.
	valid := []map[string]string{
		{"environment": "prod", "region": "eu"},
		{"environment": "staging", "region": "eu"},
		{"environment": "staging", "region": "us"},
	}
	used := []map[string]string{
		{"environment": "prod", "region": "us"},
		{"environment": "prod", "region": "eu"},
	}

	assert.Equal(t, []map[string]string{{"environment": "prod", "region": "us"}},
		InvalidCombinations(checkerFor(valid), used))
}

func TestInvalidCombinationsReportsEachOnceInTheOrderFirstSeen(t *testing.T) {
	valid := []map[string]string{{"environment": "prod"}}
	used := []map[string]string{
		{"environment": "qa"},
		{"environment": "dev"},
		{"environment": "qa"},
		{"environment": "prod"},
		{"environment": "dev"},
	}

	assert.Equal(t, []map[string]string{{"environment": "qa"}, {"environment": "dev"}},
		InvalidCombinations(checkerFor(valid), used))
}

func TestInvalidCombinationsReportsNoneWhenEveryCombinationIsStillValid(t *testing.T) {
	valid := []map[string]string{{"environment": "prod"}, {"environment": "staging"}}
	used := []map[string]string{{"environment": "prod"}, {"environment": "staging"}}

	assert.Empty(t, InvalidCombinations(checkerFor(valid), used))
}

// Deliberate: with no valid combinations to compare against, every deploy
// would be called invalid and the application would report healthy however
// badly it is failing. A group that declares nothing, or whose rules forbid
// everything, is not evidence that its deploys went nowhere.
func TestInvalidCombinationsReportsNoneWhenThereAreNoValidCombinationsAtAll(t *testing.T) {
	used := []map[string]string{{"environment": "prod"}, {"environment": "qa"}}

	assert.Empty(t, InvalidCombinations(nil, used))
	assert.Empty(t, InvalidCombinations(checkerFor([]map[string]string{}), used))
}

func TestInvalidCombinationsIgnoresEmptyDeployCombinations(t *testing.T) {
	// A deploy with no dimensions at all says nothing about a target.
	valid := []map[string]string{{"environment": "prod"}}
	used := []map[string]string{{}, nil, {"environment": "prod"}}

	assert.Empty(t, InvalidCombinations(checkerFor(valid), used))
}

func TestCombinationSet(t *testing.T) {
	set := NewCombinationSet([]map[string]string{{"env": "prod", "provider": "azure"}})

	assert.True(t, set.Contains(map[string]string{"provider": "azure", "env": "prod"}))
	assert.False(t, set.Contains(map[string]string{"env": "prod"}))
	// A deploy with no dimensions names no target, so it is in no set.
	assert.False(t, NewCombinationSet([]map[string]string{{}}).Contains(map[string]string{}))
}

// checkerFor is a checker whose group permits exactly the valid combinations.
func checkerFor(valid []map[string]string) *DeployTargetChecker {
	return &DeployTargetChecker{validator: NewDimensionValidator(nil, nil), valid: valid, validSet: NewCombinationSet(valid)}
}
