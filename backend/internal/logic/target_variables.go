package logic

import (
	"fmt"
	"launchbay/internal/targetvar"
	"sort"
)

// TargetVariablesProblems returns what stops an application's target variables
// from being saved, one message per problem, each naming the variable, the
// entry (by its 1-based position) where there is one, and what is wrong. None
// means they may be saved. config is the application's dimension group: its
// dimensions, the values each may hold, and which are open. An entry may not
// name an open dimension, since nothing names a specific open value.
//
// Ties between entries are not checked here: that needs the group's valid
// combinations, see TargetVariableTieProblems.
func TargetVariablesProblems(variables []targetvar.TargetVariable, config DimensionConfig) []string {
	var problems []string

	declared := make(map[string]int, len(variables))
	for _, variable := range variables {
		declared[variable.Name]++
	}
	reported := make(map[string]bool, len(variables))

	for _, variable := range variables {
		if len(InvalidVariableNames([]string{variable.Name})) > 0 {
			problems = append(problems, fmt.Sprintf(
				"target variable %q: names may only contain letters, digits and underscores, because each becomes a template variable",
				variable.Name))
		}
		if count := declared[variable.Name]; count > 1 && !reported[variable.Name] {
			reported[variable.Name] = true
			problems = append(problems, fmt.Sprintf(
				"target variable %q: declared %d times; names are unique within an application",
				variable.Name, count))
		}

		if problem := mixedEntriesProblem(variable); problem != "" {
			problems = append(problems, problem)
		}

		for i, entry := range variable.Entries {
			where := fmt.Sprintf("target variable %q, entry %d", variable.Name, i+1)
			if entry.Priority < targetvar.MinPriority || entry.Priority > targetvar.MaxPriority {
				problems = append(problems, fmt.Sprintf("%s: priority %d is outside %d-%d",
					where, entry.Priority, targetvar.MinPriority, targetvar.MaxPriority))
			}
			problems = append(problems, entryDimensionProblems(where, entry.Dimensions, config)...)
		}
	}
	return problems
}

// DimensionMatchProblems says why a match on deploy targets, other than a
// target variable entry's, could not match what it names: an open dimension,
// a dimension or value the group does not declare, or a dimension with no
// values. where is what the match belongs to.
func DimensionMatchProblems(where string, named map[string][]string, config DimensionConfig) []string {
	return entryDimensionProblems(where, named, config)
}

// entryDimensionProblems names each open dimension an entry lists, then each
// dimension it lists that the dimension group does not declare and each value
// it lists that the dimension does not have, in dimension name order, then
// each dimension it lists no values for.
func entryDimensionProblems(where string, named map[string][]string, config DimensionConfig) []string {
	var problems []string
	open := config.NamedOpenDimensions(named)
	for _, dimension := range open {
		problems = append(problems, fmt.Sprintf("%s: %s", where, OpenDimensionNamedReason(dimension)))
	}
	if len(open) > 0 {
		rest := make(map[string][]string, len(named))
		for dimension, values := range named {
			if !config.IsOpen(dimension) {
				rest[dimension] = values
			}
		}
		named = rest
	}
	declared := config.Dimensions
	for _, u := range UndeclaredDimensionValues(named, declared) {
		if u.IsValue {
			problems = append(problems, fmt.Sprintf(
				"%s: dimension %q has no value %q in the application's dimension group", where, u.Dimension, u.Value))
		} else {
			problems = append(problems, fmt.Sprintf(
				"%s: dimension %q is not declared by the application's dimension group", where, u.Dimension))
		}
	}

	names := make([]string, 0, len(named))
	for name := range named {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		if _, ok := declared[name]; ok && len(named[name]) == 0 {
			// A deploy target's value can never be among none, so the whole
			// entry would silently match nothing.
			problems = append(problems, fmt.Sprintf(
				"%s: dimension %q lists no values, so it can never apply; list at least one value or leave the dimension out", where, name))
		}
	}
	return problems
}

// mixedEntriesProblem is what is wrong with a target variable whose entries
// mix literal values and secret names, naming the entries of each kind, or ""
// when they are all one kind. Whether a value is secret must never depend on
// the deploy target. See adr/target-variables/one-variable-model.md.
func mixedEntriesProblem(variable targetvar.TargetVariable) string {
	var literals, secrets []int
	for i, entry := range variable.Entries {
		if entry.IsSecret() {
			secrets = append(secrets, i)
		} else {
			literals = append(literals, i)
		}
	}
	if len(literals) == 0 || len(secrets) == 0 {
		return ""
	}
	return fmt.Sprintf(
		"target variable %q: %s literal values and %s secrets; a target variable's entries are all literal values or all secrets",
		variable.Name, describeEntriesWithVerb(literals, "hold"), describeEntriesWithVerb(secrets, "name"))
}

// describeEntriesWithVerb is "entry 2 names" or "entries 1 and 3 name".
func describeEntriesWithVerb(positions []int, verb string) string {
	if len(positions) == 1 {
		return fmt.Sprintf("entry %d %ss", positions[0]+1, verb)
	}
	return DescribeTiedEntries(positions) + " " + verb
}

// TargetVariableSecretProblems returns each secret entry naming a secret the
// application cannot see, as visible reports it, naming the variable, the
// entry by its 1-based position and the secret.
func TargetVariableSecretProblems(variables []targetvar.TargetVariable, visible func(name string) bool) []string {
	var problems []string
	for _, variable := range variables {
		for i, entry := range variable.Entries {
			if entry.IsSecret() && !visible(entry.Secret) {
				problems = append(problems, fmt.Sprintf(
					"target variable %q, entry %d: no secret named %s is visible to this application at the application, application group or organization scope",
					variable.Name, i+1, entry.Secret))
			}
		}
	}
	return problems
}
