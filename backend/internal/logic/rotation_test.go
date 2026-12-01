package logic

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// slotConfig has environment and region fixed, and a rotating slot a, b, c
// that applies only in prod.
func slotConfig() DimensionConfig {
	return DimensionConfig{
		Dimensions: map[string][]string{
			"environment": {"dev", "prod"},
			"region":      {"us", "eu"},
			"slot":        {"a", "b", "c"},
		},
		DimensionTypes: map[string]DimensionType{"slot": DimensionTypeRotating},
		Rules: []DimensionRule{{
			RuleType:  RuleTypeApplies,
			Dimension: "slot",
			When:      map[string][]string{"environment": {"prod"}},
		}},
	}
}

func TestRotating_ValidatesAndDefaultsToCycle(t *testing.T) {
	config := slotConfig()
	require.NoError(t, config.ValidateDimensionTypes())

	filled := config.WithDimensionTypes()
	assert.Equal(t, DimensionTypeRotating, filled.TypeOf("slot"))
	assert.Equal(t, map[string]RotationMode{"slot": RotationModeCycle}, filled.RotationModes)

	dimension, ok := filled.RotatingDimension()
	assert.True(t, ok)
	assert.Equal(t, "slot", dimension)
	_, ok = ptr(branchOnlyInDevConfig()).RotatingDimension()
	assert.False(t, ok)
}

func TestRotating_RefusesTwoRotatingDimensions(t *testing.T) {
	config := slotConfig()
	config.DimensionTypes["region"] = DimensionTypeRotating
	err := config.ValidateDimensionTypes()
	require.Error(t, err)
	assert.Contains(t, err.Error(), "at most one rotating dimension")
}

func TestRotating_RefusesARotationModeThatIsNotOne(t *testing.T) {
	for name, tc := range map[string]struct {
		modes map[string]RotationMode
		want  string
	}{
		"unknown mode":         {map[string]RotationMode{"slot": "shuffle"}, `"shuffle" is not a rotation mode`},
		"fill on a fixed one":  {map[string]RotationMode{"region": RotationModeFill}, `"region", which is not rotating`},
		"on a fixed dimension": {map[string]RotationMode{"region": RotationModeCycle}, `"region", which is not rotating`},
	} {
		t.Run(name, func(t *testing.T) {
			config := slotConfig()
			config.RotationModes = tc.modes
			err := config.ValidateDimensionTypes()
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.want)
		})
	}
}

func TestRotating_ChangingBetweenFixedAndRotatingIsNoTypeChangeToCheck(t *testing.T) {
	fixed := slotConfig()
	fixed.DimensionTypes = nil
	opened, fixedNow := ptr(slotConfig()).ChangedTypes(&fixed)
	assert.Empty(t, opened)
	assert.Empty(t, fixedNow)
	opened, fixedNow = fixed.ChangedTypes(ptr(slotConfig()))
	assert.Empty(t, opened)
	assert.Empty(t, fixedNow)
}

func TestRotating_AValueIsValidLikeAFixedOne(t *testing.T) {
	checker := NewDeployTargetChecker(slotConfig())
	assert.True(t, checker.Check(map[string]string{"environment": "prod", "region": "us", "slot": "b"}).Valid)
	assert.False(t, checker.Check(map[string]string{"environment": "prod", "region": "us", "slot": "z"}).Valid)
	assert.False(t, checker.Check(map[string]string{"environment": "prod", "region": "us"}).Valid, "the slot is still needed")
}

// rotation is what a pick is made from.
type rotation struct {
	lastSucceeded map[string]time.Time
	live          map[string]LiveSibling
	current       map[string]int
	mode          RotationMode
	version       int
}

func (r rotation) pick(target map[string]string) (RotationPick, error) {
	config := slotConfig()
	if r.mode != "" {
		config.RotationModes = map[string]RotationMode{"slot": r.mode}
	}
	return PickRotatingValue(&config, NewDeployTargetChecker(config), target,
		RotationHistory{LastSucceeded: r.lastSucceeded, CurrentVersion: r.current, Live: r.live}, r.version)
}

func prodUS(slot string) map[string]string {
	if slot == "" {
		return map[string]string{"environment": "prod", "region": "us"}
	}
	return map[string]string{"environment": "prod", "region": "us", "slot": slot}
}

func at(minute int) time.Time { return time.Date(2026, 10, 1, 12, minute, 0, 0, time.UTC) }

func TestPickRotatingValue_StartsOnTheFirstValue(t *testing.T) {
	got, err := rotation{}.pick(prodUS(""))
	require.NoError(t, err)
	assert.True(t, got.Picked)
	assert.Equal(t, prodUS("a"), got.Target)
}

func TestPickRotatingValue_TakesTheValueAfterTheMostRecentSuccessWrappingAround(t *testing.T) {
	for after, want := range map[string]string{"a": "b", "b": "c", "c": "a"} {
		got, err := rotation{lastSucceeded: map[string]time.Time{
			CombinationKey(prodUS("a")):   at(1),
			CombinationKey(prodUS("b")):   at(2),
			CombinationKey(prodUS("c")):   at(3),
			CombinationKey(prodUS(after)): at(9),
		}}.pick(prodUS(""))
		require.NoError(t, err)
		assert.Equal(t, prodUS(want), got.Target, "after %s", after)
	}
}

func TestPickRotatingValue_RetriesAValueWhoseDeployFailed(t *testing.T) {
	// a and b run v1, b last; v2 went to c and failed, so c has no newer
	// success than b and is picked again.
	got, err := rotation{lastSucceeded: map[string]time.Time{
		CombinationKey(prodUS("a")): at(1),
		CombinationKey(prodUS("b")): at(2),
	}}.pick(prodUS(""))
	require.NoError(t, err)
	assert.Equal(t, prodUS("c"), got.Target)
}

func TestPickRotatingValue_OnlySiblingsCount(t *testing.T) {
	// A success in eu says nothing about where us goes next.
	got, err := rotation{lastSucceeded: map[string]time.Time{
		CombinationKey(map[string]string{"environment": "prod", "region": "eu", "slot": "a"}): at(5),
	}}.pick(prodUS(""))
	require.NoError(t, err)
	assert.Equal(t, prodUS("a"), got.Target)
}

func TestPickRotatingValue_RefusesWhileASiblingIsDeploying(t *testing.T) {
	_, err := rotation{live: map[string]LiveSibling{
		CombinationKey(prodUS("a")): {DeployID: "d-1", Status: "running"},
	}}.pick(prodUS(""))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "slot=a")
	assert.Contains(t, err.Error(), "d-1")
	assert.Contains(t, err.Error(), "running")
}

func TestPickRotatingValue_LeavesTargetsItDoesNotApplyToAlone(t *testing.T) {
	for name, target := range map[string]map[string]string{
		"a value is named":               prodUS("b"),
		"the dimension does not apply":   {"environment": "dev", "region": "us"},
		"another dimension is left out":  {"environment": "prod"},
		"the target is not valid anyway": {"environment": "staging", "region": "us"},
	} {
		t.Run(name, func(t *testing.T) {
			// An explicit slot is never refused for a live sibling either.
			got, err := rotation{live: map[string]LiveSibling{
				CombinationKey(prodUS("a")): {DeployID: "d-1", Status: "running"},
			}}.pick(target)
			require.NoError(t, err)
			assert.False(t, got.Picked)
			assert.Equal(t, target, got.Target)
		})
	}
}

func TestPickRotatingValue_DoesNothingWithoutARotatingDimension(t *testing.T) {
	config := branchOnlyInDevConfig()
	got, err := PickRotatingValue(&config, NewDeployTargetChecker(config), map[string]string{"environment": "prod"}, RotationHistory{}, 0)
	require.NoError(t, err)
	assert.False(t, got.Picked)
}

func TestRotating_FillIsAMode(t *testing.T) {
	config := slotConfig()
	config.RotationModes = map[string]RotationMode{"slot": RotationModeFill}
	require.NoError(t, config.ValidateDimensionTypes())
	assert.Equal(t, RotationModeFill, config.RotationModeOf("slot"))
}

func TestPickRotatingValue_FillTakesTheFirstSlotNotRunningTheVersion(t *testing.T) {
	const v1, v2 = 1, 2
	for name, tc := range map[string]struct {
		current map[string]int
		want    string
	}{
		"all on v1":            {map[string]int{"a": v1, "b": v1, "c": v1}, "a"},
		"a on v2":              {map[string]int{"a": v2, "b": v1, "c": v1}, "b"},
		"a and b on v2":        {map[string]int{"a": v2, "b": v2, "c": v1}, "c"},
		"b never deployed":     {map[string]int{"a": v2, "c": v1}, "b"},
		"a's v2 deploy failed": {map[string]int{"a": v1, "b": v2, "c": v2}, "a"},
	} {
		t.Run(name, func(t *testing.T) {
			current := map[string]int{}
			for slot, version := range tc.current {
				current[CombinationKey(prodUS(slot))] = version
			}
			got, err := rotation{mode: RotationModeFill, version: v2, current: current}.pick(prodUS(""))
			require.NoError(t, err)
			assert.Equal(t, prodUS(tc.want), got.Target)
		})
	}
}

func TestPickRotatingValue_FillRefusesWhenEverySlotRunsTheVersion(t *testing.T) {
	current := map[string]int{
		CombinationKey(prodUS("a")): 2, CombinationKey(prodUS("b")): 2, CombinationKey(prodUS("c")): 2,
	}
	_, err := rotation{mode: RotationModeFill, version: 2, current: current}.pick(prodUS(""))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "nothing to do")
}

func TestPickRotatingValue_FillStillRefusesWhileASiblingIsDeploying(t *testing.T) {
	_, err := rotation{mode: RotationModeFill, version: 2, live: map[string]LiveSibling{
		CombinationKey(prodUS("b")): {DeployID: "d-1", Status: "pending"},
	}}.pick(prodUS(""))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "slot=b")
}
