package logic

import (
	"slices"
	"sort"
)

// MatchesDeployTarget reports whether a deploy target is among those that
// values names: for every dimension values names, the target's value must be
// one of the listed values. A dimension values does not name matches anything,
// so empty values match every deploy target. A dimension values names but the
// target lacks does not match. Deployment requirement rules and target variable
// entries name deploy targets this way; satellite targets do too, and may also use
// globs (see SatelliteMatchesDeployTarget).
func MatchesDeployTarget(values map[string][]string, target map[string]string) bool {
	for dimension, allowed := range values {
		value, ok := target[dimension]
		if !ok || !slices.Contains(allowed, value) {
			return false
		}
	}
	return true
}

// SatelliteMatchesDeployTarget is MatchesDeployTarget for a satellite's targets,
// where each listed value may also be a glob: "*" stands for any run of
// characters, so ["*"] matches every value on the dimension and
// ["feature-*"] every feature branch. A satellite declares its targets itself
// and may name any value, including one of an open dimension; it then takes
// only deploys to the values it names.
func SatelliteMatchesDeployTarget(satelliteTargets map[string][]string, target map[string]string) bool {
	for dimension, patterns := range satelliteTargets {
		value, ok := target[dimension]
		if !ok || !slices.ContainsFunc(patterns, func(pattern string) bool { return MatchesGlob(pattern, value) }) {
			return false
		}
	}
	return true
}

// MatchCombinations returns the valid combinations that agree with every
// dimension value in partial, in the order valid lists them. A partial with no
// values matches every valid combination; one naming every dimension matches
// at most one.
func MatchCombinations(valid []map[string]string, partial map[string]string) []map[string]string {
	matches := []map[string]string{}
	for _, combination := range valid {
		if agrees(combination, partial) {
			matches = append(matches, combination)
		}
	}
	return matches
}

func agrees(combination, partial map[string]string) bool {
	for dimension, value := range partial {
		if combination[dimension] != value {
			return false
		}
	}
	return true
}

// ValuesInCombinations returns, for each dimension, the values that occur in
// at least one of combinations, in the order the dimension group declares
// them. It is what a caller can still choose for each dimension when
// combinations are the ones left to choose from. A value declared does not
// list has no declared place: those come last, sorted.
func ValuesInCombinations(combinations []map[string]string, declared map[string][]string) map[string][]string {
	seen := make(map[string]map[string]struct{})
	for _, combination := range combinations {
		for dimension, value := range combination {
			if seen[dimension] == nil {
				seen[dimension] = make(map[string]struct{})
			}
			seen[dimension][value] = struct{}{}
		}
	}

	values := make(map[string][]string, len(seen))
	for dimension, set := range seen {
		list := make([]string, 0, len(set))
		for _, value := range declared[dimension] {
			if _, ok := set[value]; ok {
				list = append(list, value)
				delete(set, value)
			}
		}
		rest := make([]string, 0, len(set))
		for value := range set {
			rest = append(rest, value)
		}
		sort.Strings(rest)
		values[dimension] = append(list, rest...)
	}
	return values
}
