package logic

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
)

// variableName is the rule the template engine holds every variable name to.
// Dimension names and top-level version metadata keys become variable names,
// so they are held to it too. Values are not: a dash in a value is fine.
var variableName = regexp.MustCompile(`^[a-zA-Z0-9_]+$`)

// InvalidVariableNames returns the names that break the rule, quoted and
// sorted.
func InvalidVariableNames(names []string) []string {
	var invalid []string
	for _, name := range names {
		if !variableName.MatchString(name) {
			invalid = append(invalid, fmt.Sprintf("%q", name))
		}
	}
	sort.Strings(invalid)
	return invalid
}

// ValidateVariableNames refuses names that cannot be variable names, naming
// every offender and the rule. kind says what the names are, for the message:
// "dimension" or "version metadata key".
func ValidateVariableNames(kind string, names []string) error {
	invalid := InvalidVariableNames(names)
	if len(invalid) == 0 {
		return nil
	}
	verb := "do not"
	if len(invalid) == 1 {
		verb = "does not"
	}
	return fmt.Errorf("%s names may only contain letters, digits and underscores, because each becomes a template variable; %s %s",
		kind, strings.Join(invalid, ", "), verb)
}

// ValidateDimensionNames refuses dimension names that cannot be variable
// names. Every deploy's variables include its dimensions, so one such name
// fails every step of every deploy to the group.
func (c *DimensionConfig) ValidateDimensionNames() error {
	if c == nil {
		return nil
	}
	names := make([]string, 0, len(c.Dimensions))
	for name := range c.Dimensions {
		names = append(names, name)
	}
	return ValidateVariableNames("dimension", names)
}
