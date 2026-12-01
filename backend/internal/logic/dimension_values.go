package logic

import (
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
)

// DimensionValueFormat says what a fixed or rotating dimension's value must
// look like: the same as an open value, so every value a deploy target can
// have is in one form.
const DimensionValueFormat = "a dimension value must be " + dnsLabelFormat

// ValidateDimensionValues refuses a dimension value that is not a DNS label,
// and a dimension that lists the same value more than once. A deploy target
// names one value per dimension, so a repeat adds nothing but a second copy
// of every combination it is in. An open dimension lists no values.
func (c *DimensionConfig) ValidateDimensionValues() error {
	if c == nil {
		return nil
	}
	names := make([]string, 0, len(c.Dimensions))
	for name := range c.Dimensions {
		names = append(names, name)
	}
	sort.Strings(names)

	var problems []error
	for _, dimension := range names {
		seen := map[string]bool{}
		var invalid, repeated []string
		for _, value := range c.Dimensions[dimension] {
			switch {
			case !isDNSLabel(value):
				invalid = append(invalid, value)
			case seen[value] && !slices.Contains(repeated, value):
				repeated = append(repeated, value)
			}
			seen[value] = true
		}
		if len(invalid) > 0 {
			problems = append(problems, fmt.Errorf("dimension %q lists %s: %s", dimension, quotedList(invalid), DimensionValueFormat))
		}
		if len(repeated) > 0 {
			problems = append(problems, fmt.Errorf("dimension %q lists %s more than once", dimension, quotedList(repeated)))
		}
	}
	return errors.Join(problems...)
}

// quotedList is the values sorted, quoted and comma-separated.
func quotedList(values []string) string {
	sorted := slices.Clone(values)
	sort.Strings(sorted)
	quoted := make([]string, len(sorted))
	for i, value := range sorted {
		quoted[i] = fmt.Sprintf("%q", value)
	}
	return strings.Join(quoted, ", ")
}
