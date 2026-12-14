package logic

import (
	"sort"
	"strings"
)

// CombinationKey names a deploy target in a way two maps with the same
// contents always share, so combinations can be compared and counted.
func CombinationKey(combination map[string]string) string {
	dimensions := make([]string, 0, len(combination))
	for dimension := range combination {
		dimensions = append(dimensions, dimension)
	}
	sort.Strings(dimensions)

	var key strings.Builder
	for _, dimension := range dimensions {
		key.WriteString(dimension)
		key.WriteByte('=')
		key.WriteString(combination[dimension])
		key.WriteByte('\x00')
	}
	return key.String()
}

// CombinationSet is a set of deploy targets, compared by contents.
type CombinationSet map[string]struct{}

// NewCombinationSet returns the set of the combinations.
func NewCombinationSet(combinations []map[string]string) CombinationSet {
	set := make(CombinationSet, len(combinations))
	for _, combination := range combinations {
		set[CombinationKey(combination)] = struct{}{}
	}
	return set
}

// Contains reports whether the combination is in the set. A combination with
// no dimensions names no target and is in no set.
func (s CombinationSet) Contains(combination map[string]string) bool {
	if len(combination) == 0 {
		return false
	}
	_, ok := s[CombinationKey(combination)]
	return ok
}

// InvalidCombinations returns the combinations in used that checker does not
// find valid, each once, in the order first seen.
//
// A deploy keeps the dimensions it ran with, so an application whose dimension
// group has changed since can carry deploys against combinations that are no
// longer deploy targets: nothing can deploy to them and nothing can supersede
// what is already there.
//
// With no checker, or one whose group permits nothing, nothing is reported.
// Every combination would otherwise be called invalid and the application
// would read as healthy however badly it is failing, and a group that declares
// nothing, or whose rules forbid everything, is not evidence that its deploys
// went nowhere.
func InvalidCombinations(checker *DeployTargetChecker, used []map[string]string) []map[string]string {
	if checker == nil || !checker.PermitsAny() {
		return nil
	}

	var invalid []map[string]string
	seen := make(map[string]struct{})
	for _, combination := range used {
		// A deploy with no dimensions names no target.
		if len(combination) == 0 {
			continue
		}
		if checker.IsValidCombination(combination) {
			continue
		}
		key := CombinationKey(combination)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		invalid = append(invalid, combination)
	}

	return invalid
}

// IsValidCombination reports whether a combination something was deployed to
// is still a deploy target of the group. Unlike Check, which judges a new
// deploy, an open value already deployed to counts whatever its form.
func (c *DeployTargetChecker) IsValidCombination(combination map[string]string) bool {
	if len(combination) == 0 {
		return false
	}
	check := c.Check(combination)
	return check.Valid || problemsAreOnlyOpenValueFormat(check.Problems)
}

// problemsAreOnlyOpenValueFormat reports whether every problem is an open value's
// format. The format is for new values: a value deployed to before it was
// checked is still where it was deployed, and any value on an open dimension
// that applies is a valid combination.
func problemsAreOnlyOpenValueFormat(problems []DeployTargetProblem) bool {
	for _, problem := range problems {
		if !problem.AboutOpenValue() {
			return false
		}
	}
	return len(problems) > 0
}
