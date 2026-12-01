package logic

import (
	"fmt"
	"launchbay/internal/targetvar"
	"slices"
	"sort"
	"strings"
)

// UndeclaredDimensionValue is something a match on deploy targets (a
// deployment requirement rule's, or a target variable entry's) names that a
// dimension group does not declare: a dimension, or a value of one.
type UndeclaredDimensionValue struct {
	Dimension string
	// Value is the value the dimension does not have, when IsValue is set.
	// Otherwise the dimension itself is not declared.
	Value   string
	IsValue bool
}

func (u UndeclaredDimensionValue) String() string {
	if u.IsValue {
		return fmt.Sprintf("%q is not a value of dimension %q", u.Value, u.Dimension)
	}
	return fmt.Sprintf("dimension %q is not declared", u.Dimension)
}

// UndeclaredDimensionValues returns each dimension named lists that declared
// does not declare, and each value it lists that the dimension does not have,
// in dimension name order.
func UndeclaredDimensionValues(named, declared map[string][]string) []UndeclaredDimensionValue {
	names := make([]string, 0, len(named))
	for name := range named {
		names = append(names, name)
	}
	sort.Strings(names)

	var undeclared []UndeclaredDimensionValue
	for _, name := range names {
		values, ok := declared[name]
		if !ok {
			undeclared = append(undeclared, UndeclaredDimensionValue{Dimension: name})
			continue
		}
		for _, value := range named[name] {
			if !slices.Contains(values, value) {
				undeclared = append(undeclared, UndeclaredDimensionValue{Dimension: name, Value: value, IsValue: true})
			}
		}
	}
	return undeclared
}

// NewlyUndeclared returns what named names that the target dimensions do not
// declare and the current ones do: what moving from current to target would
// strand. What current already does not declare is left out, since that is
// stranded either way.
func NewlyUndeclared(named, current, target map[string][]string) []UndeclaredDimensionValue {
	already := map[UndeclaredDimensionValue]bool{}
	for _, u := range UndeclaredDimensionValues(named, current) {
		already[u] = true
	}

	var newly []UndeclaredDimensionValue
	for _, u := range UndeclaredDimensionValues(named, target) {
		if !already[u] {
			newly = append(newly, u)
		}
	}
	return newly
}

// UndeclaredReason says in one line what is undeclared, or nothing when
// nothing is.
func UndeclaredReason(undeclared []UndeclaredDimensionValue) string {
	reasons := make([]string, len(undeclared))
	for i, u := range undeclared {
		reasons[i] = u.String()
	}
	return strings.Join(reasons, "; ")
}

// StrandedTargetVariableEntry is a target variable entry that would name
// something a new dimension group does not declare.
type StrandedTargetVariableEntry struct {
	Name string
	// Entry is the entry's 1-based position in the variable.
	Entry int
	// Secret is the name a secret entry gives; empty for a literal entry.
	Secret string
	Reason string
}

// StrandedTargetVariableEntries returns the target variable entries that
// would name a dimension, or a value of one, that the target dimensions do
// not declare and the current ones do. Such an entry is left as it is: it
// simply applies to no deploy target.
func StrandedTargetVariableEntries(variables []targetvar.TargetVariable, current, target map[string][]string) []StrandedTargetVariableEntry {
	var stranded []StrandedTargetVariableEntry
	for _, variable := range variables {
		for i, entry := range variable.Entries {
			newly := NewlyUndeclared(entry.Dimensions, current, target)
			if len(newly) == 0 {
				continue
			}
			stranded = append(stranded, StrandedTargetVariableEntry{
				Name:   variable.Name,
				Entry:  i + 1,
				Secret: entry.Secret,
				Reason: UndeclaredReason(newly),
			})
		}
	}
	return stranded
}
