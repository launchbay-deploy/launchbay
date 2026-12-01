package logic

import (
	"fmt"
	"launchbay/internal/targetvar"
	"sort"
	"strconv"
	"strings"
)

// ApplicableEntry returns the position in entries of the entry that applies
// to a deploy target, and false when no entry matches it. Of the entries that
// match (see MatchesDeployTarget), the one with the highest priority applies,
// and among those the one naming the most dimensions, so an entry naming no
// dimensions is the default.
//
// Entries that still tie (same priority, as many dimensions named) conflict
// when their values differ (two secret entries naming the same secret are
// equal values): tied is then the position of every one of them, in
// order, and index is the first. A tie between equal values is no conflict, so
// tied is nil and any of them gives the value. A conflicting tie must never be
// settled silently: callers refuse it. See adr/target-variables/target-variables.md.
func ApplicableEntry(entries []targetvar.Entry, target map[string]string) (index int, tied []int, ok bool) {
	best := -1
	var top []int
	for i, entry := range entries {
		if !MatchesDeployTarget(entry.Dimensions, target) {
			continue
		}
		switch {
		case best < 0 || outranks(entry, entries[best]):
			best = i
			top = []int{i}
		case !outranks(entries[best], entry):
			top = append(top, i)
		}
	}
	if best < 0 {
		return -1, nil, false
	}
	for _, i := range top[1:] {
		if !entries[i].SameValue(entries[best]) {
			return best, top, true
		}
	}
	return best, nil, true
}

// outranks reports whether a applies over b when both match: a higher
// priority, or an equal one naming more dimensions.
func outranks(a, b targetvar.Entry) bool {
	if a.Priority != b.Priority {
		return a.Priority > b.Priority
	}
	return len(a.Dimensions) > len(b.Dimensions)
}

// TargetVariableTie is a target variable whose entries tie with different
// values on a deploy target: Entries are their positions, in order.
type TargetVariableTie struct {
	Name    string
	Entries []int
}

// ResolveTargetVariables returns each target variable's value for a deploy
// target, by name. A variable with no entry for the target has no value, and
// so no key: an empty string is a value. A secret-valued target variable's
// value is the name of the secret its entry names; the caller pins it.
//
// ties names each variable whose entries tie with different values on the
// target (see ApplicableEntry). Its value is still given, from the first tied
// entry, but it is not to be used: a deploy to the target is refused.
func ResolveTargetVariables(variables []targetvar.TargetVariable, target map[string]string) (values map[string]string, ties []TargetVariableTie) {
	values = make(map[string]string, len(variables))
	for _, variable := range variables {
		i, tied, ok := ApplicableEntry(variable.Entries, target)
		if !ok {
			continue
		}
		entry := variable.Entries[i]
		if entry.IsSecret() {
			values[variable.Name] = entry.Secret
		} else {
			values[variable.Name] = entry.Value
		}
		if tied != nil {
			ties = append(ties, TargetVariableTie{Name: variable.Name, Entries: tied})
		}
	}
	return values, ties
}

// shownTiedCombinations is how many of the valid combinations a tie is on are
// named before the rest are only counted, so a large dimension group does not
// turn one tie into a wall of text.
const shownTiedCombinations = 3

// TargetVariableTieProblems returns what stops an application's target
// variables from being saved because entries tie with different values on one
// of combinations, the valid combinations of the application's dimension
// group. Each set of tied entries is reported once per variable, naming the
// variable, the entries by 1-based position and the combinations it ties on.
// A tie only on a combination the group's rules do not permit is not a
// problem: no deploy can be made there.
func TargetVariableTieProblems(variables []targetvar.TargetVariable, combinations []map[string]string) []string {
	var problems []string
	for _, variable := range variables {
		var order []string
		tiedOn := map[string][]map[string]string{}
		entriesOf := map[string][]int{}
		for _, combination := range combinations {
			_, tied, _ := ApplicableEntry(variable.Entries, combination)
			if tied == nil {
				continue
			}
			key := fmt.Sprint(tied)
			if _, seen := tiedOn[key]; !seen {
				order = append(order, key)
				entriesOf[key] = tied
			}
			tiedOn[key] = append(tiedOn[key], combination)
		}
		for _, key := range order {
			problems = append(problems, fmt.Sprintf(
				"target variable %q: %s tie with different values on %s; give one a higher priority or make one name more dimensions",
				variable.Name, DescribeTiedEntries(entriesOf[key]), describeCombinations(tiedOn[key])))
		}
	}
	return problems
}

// DescribeTiedEntries names entries by their 1-based positions: "entries 1
// and 2", "entries 1, 2 and 4".
func DescribeTiedEntries(positions []int) string {
	numbers := make([]string, len(positions))
	for i, position := range positions {
		numbers[i] = strconv.Itoa(position + 1)
	}
	return "entries " + joinWithAnd(numbers)
}

func joinWithAnd(items []string) string {
	if len(items) <= 1 {
		return strings.Join(items, "")
	}
	return strings.Join(items[:len(items)-1], ", ") + " and " + items[len(items)-1]
}

// describeCombinations names the first few combinations, each in parentheses,
// and counts the rest.
func describeCombinations(combinations []map[string]string) string {
	shown := combinations
	if len(shown) > shownTiedCombinations {
		shown = shown[:shownTiedCombinations]
	}
	parts := make([]string, len(shown))
	for i, combination := range shown {
		parts[i] = "(" + describeDeployTarget(combination) + ")"
	}
	described := strings.Join(parts, ", ")
	if rest := len(combinations) - len(shown); rest > 0 {
		described += fmt.Sprintf(" and %d more", rest)
	}
	if len(combinations) > 1 {
		described = fmt.Sprintf("%d valid combinations: %s", len(combinations), described)
	}
	return described
}

// describeDeployTarget is a deploy target as "env=prod, provider=aws", in
// dimension name order, the way secrets.Describe gives it (which cannot be
// used here: package secrets imports this one).
func describeDeployTarget(target map[string]string) string {
	if len(target) == 0 {
		return "the default target"
	}
	dimensions := make([]string, 0, len(target))
	for dimension := range target {
		dimensions = append(dimensions, dimension)
	}
	sort.Strings(dimensions)
	parts := make([]string, len(dimensions))
	for i, dimension := range dimensions {
		parts[i] = dimension + "=" + target[dimension]
	}
	return strings.Join(parts, ", ")
}

// TargetVariablesWithNoValue returns which of the referenced target variables
// have no value in values (what ResolveTargetVariables gave for a deploy
// target): undefined are names the application does not declare, unmatched are
// declared but have no entry for the target. Both keep referenced's order. A
// variable that is not referenced is never reported, whatever gaps it has.
func TargetVariablesWithNoValue(variables []targetvar.TargetVariable, values map[string]string, referenced []string) (undefined, unmatched []string) {
	declared := make(map[string]bool, len(variables))
	for _, variable := range variables {
		declared[variable.Name] = true
	}
	for _, name := range referenced {
		if _, ok := values[name]; ok {
			continue
		}
		if declared[name] {
			unmatched = append(unmatched, name)
		} else {
			undefined = append(undefined, name)
		}
	}
	return undefined, unmatched
}
