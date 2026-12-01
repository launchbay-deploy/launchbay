package logic

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strings"
)

// DimensionType is how a dimension's values come to be. See "Dimension Type"
// in the backend glossary and adr/dimension-types/dimension-types.md.
type DimensionType string

const (
	// DimensionTypeFixed is a dimension whose values the group declares. A
	// dimension with no type recorded is fixed, which is what every dimension
	// was before types existed.
	DimensionTypeFixed DimensionType = "fixed"
	// DimensionTypeOpen is a dimension that declares no values: a deploy
	// names any value in DNS label form, and the value becomes an open value
	// of that application.
	DimensionTypeOpen DimensionType = "open"
	// DimensionTypeRotating is a dimension whose values the group declares,
	// like a fixed one's, but whose value Launchbay picks when a deploy
	// leaves it out. A group has at most one. See rotation.go.
	DimensionTypeRotating DimensionType = "rotating"
)

// RotationMode is how a rotating dimension picks the next value. See
// "Rotation Mode" in the backend glossary.
type RotationMode string

const (
	// RotationModeCycle takes the value after the one whose last deploy
	// succeeded most recently, whatever the version. The default.
	RotationModeCycle RotationMode = "cycle"
	// RotationModeFill takes the first value, in declared order, not already
	// running the version being deployed, and refuses when every value runs
	// it: values brought up to the same level rather than used as canaries.
	RotationModeFill RotationMode = "fill"
)

// rotationModes are every rotation mode.
var rotationModes = []RotationMode{RotationModeCycle, RotationModeFill}

// RotatingDimension returns the group's rotating dimension, if it has one.
func (c *DimensionConfig) RotatingDimension() (string, bool) {
	if c == nil {
		return "", false
	}
	for _, dimension := range c.DimensionNames() {
		if c.TypeOf(dimension) == DimensionTypeRotating {
			return dimension, true
		}
	}
	return "", false
}

// RotationModeOf returns a rotating dimension's rotation mode, cycle where
// none is recorded.
func (c *DimensionConfig) RotationModeOf(dimension string) RotationMode {
	if c != nil {
		if mode, ok := c.RotationModes[dimension]; ok && mode != "" {
			return mode
		}
	}
	return RotationModeCycle
}

// TypeOf returns a dimension's type. One with none recorded is fixed.
func (c *DimensionConfig) TypeOf(dimension string) DimensionType {
	if c == nil {
		return DimensionTypeFixed
	}
	if t, ok := c.DimensionTypes[dimension]; ok && t != "" {
		return t
	}
	return DimensionTypeFixed
}

// IsOpen reports whether dimension is an open dimension.
func (c *DimensionConfig) IsOpen(dimension string) bool {
	return c.TypeOf(dimension) == DimensionTypeOpen
}

// OpenDimensions returns the configuration's open dimensions, sorted.
func (c *DimensionConfig) OpenDimensions() []string {
	if c == nil {
		return nil
	}
	var open []string
	for dimension := range c.Dimensions {
		if c.IsOpen(dimension) {
			open = append(open, dimension)
		}
	}
	sort.Strings(open)
	return open
}

// DimensionNames returns every declared dimension, of any type, sorted.
func (c *DimensionConfig) DimensionNames() []string {
	if c == nil {
		return []string{}
	}
	names := make([]string, 0, len(c.Dimensions))
	for dimension := range c.Dimensions {
		names = append(names, dimension)
	}
	sort.Strings(names)
	return names
}

// fixedDimensions returns the declared dimensions that are not open, with
// their values.
func (c *DimensionConfig) fixedDimensions() map[string][]string {
	fixed := make(map[string][]string, len(c.Dimensions))
	for dimension, values := range c.Dimensions {
		if !c.IsOpen(dimension) {
			fixed[dimension] = values
		}
	}
	return fixed
}

// NamedOpenDimensions returns, sorted, the open dimensions among the keys of
// named: a match on deploy targets by dimension, such as a target variable
// entry's or a deployment requirement rule's. Neither may name a specific
// open value: the reference would outlive the value and go stale silently.
// Satellite targets may; see SatelliteMatchesDeployTarget.
func (c *DimensionConfig) NamedOpenDimensions(named map[string][]string) []string {
	var open []string
	for dimension := range named {
		if _, declared := c.Dimensions[dimension]; declared && c.IsOpen(dimension) {
			open = append(open, dimension)
		}
	}
	sort.Strings(open)
	return open
}

// OpenDimensionNamedReason says why naming an open dimension's value is
// refused.
func OpenDimensionNamedReason(dimension string) string {
	return fmt.Sprintf("dimension %q is open, so nothing can name one of its values; leave it out to match every value", dimension)
}

// WithDimensionTypes returns a copy of the config in which every dimension
// has its type recorded, fixed where none was. Called on the way in and on
// the way out of the API, like WithValueColors, so a group saved before types
// existed reads as all-fixed without being rewritten.
func (c *DimensionConfig) WithDimensionTypes() *DimensionConfig {
	if c == nil {
		return nil
	}
	types := make(map[string]DimensionType, len(c.Dimensions))
	var modes map[string]RotationMode
	for dimension := range c.Dimensions {
		types[dimension] = c.TypeOf(dimension)
		if types[dimension] == DimensionTypeRotating {
			modes = map[string]RotationMode{dimension: c.RotationModeOf(dimension)}
		}
	}
	out := *c
	out.DimensionTypes = types
	out.RotationModes = modes
	return &out
}

// ValidateDimensionTypes refuses a type that is not one, a type for a
// dimension the config does not have, and an open dimension given values or
// value colors.
func (c *DimensionConfig) ValidateDimensionTypes() error {
	if c == nil {
		return nil
	}
	named := make([]string, 0, len(c.DimensionTypes))
	for dimension := range c.DimensionTypes {
		named = append(named, dimension)
	}
	sort.Strings(named)

	var problems []error
	for _, dimension := range named {
		if _, ok := c.Dimensions[dimension]; !ok {
			problems = append(problems, fmt.Errorf("dimension_types names dimension %q, which this group does not have", dimension))
			continue
		}
		switch t := c.DimensionTypes[dimension]; t {
		case "", DimensionTypeFixed, DimensionTypeRotating:
		case DimensionTypeOpen:
			if len(c.Dimensions[dimension]) > 0 {
				problems = append(problems, fmt.Errorf("dimension %q is open and declares no values; its values come from deploys", dimension))
			}
			if len(c.ValueColors[dimension]) > 0 {
				problems = append(problems, fmt.Errorf("dimension %q is open and has no value colors", dimension))
			}
		default:
			problems = append(problems, fmt.Errorf("%q is not a dimension type for dimension %q; use fixed, rotating or open", t, dimension))
		}
	}

	var rotating []string
	for _, dimension := range c.DimensionNames() {
		if c.TypeOf(dimension) == DimensionTypeRotating {
			rotating = append(rotating, fmt.Sprintf("%q", dimension))
		}
	}
	if len(rotating) > 1 {
		problems = append(problems, fmt.Errorf("a group has at most one rotating dimension, not %s", strings.Join(rotating, ", ")))
	}

	modes := make([]string, 0, len(c.RotationModes))
	for dimension := range c.RotationModes {
		modes = append(modes, dimension)
	}
	sort.Strings(modes)
	for _, dimension := range modes {
		switch mode := c.RotationModes[dimension]; {
		case c.TypeOf(dimension) != DimensionTypeRotating:
			problems = append(problems, fmt.Errorf("rotation_modes names dimension %q, which is not rotating", dimension))
		case mode != "" && !slices.Contains(rotationModes, mode):
			problems = append(problems, fmt.Errorf("%q is not a rotation mode for dimension %q; use cycle or fill", mode, dimension))
		}
	}
	return errors.Join(problems...)
}

// ChangedTypes returns the dimensions previous already has that this config
// makes open (opened), and that it makes fixed or rotating from open (fixed),
// each sorted. A new dimension may have any
// type and is no change. Whether a change may go ahead depends on what names
// the dimension's values, and on its open values (see "Changing a dimension's
// type" in the ADR), which is the caller's to check.
func (c *DimensionConfig) ChangedTypes(previous *DimensionConfig) (opened, fixed []string) {
	if c == nil || previous == nil {
		return nil, nil
	}
	for dimension := range c.Dimensions {
		if _, existed := previous.Dimensions[dimension]; !existed {
			continue
		}
		// Fixed and rotating both declare their values, so moving between
		// them is free; only moving to or from open is a change to check.
		switch wasOpen, isOpen := previous.IsOpen(dimension), c.IsOpen(dimension); {
		case !wasOpen && isOpen:
			opened = append(opened, dimension)
		case wasOpen && !isOpen:
			fixed = append(fixed, dimension)
		}
	}
	sort.Strings(opened)
	sort.Strings(fixed)
	return opened, fixed
}

// RulesNamingValuesOf returns the positions of the rules whose conditions or
// outcomes name values of dimension. An applies rule about the dimension
// names none of its values.
func RulesNamingValuesOf(rules []DimensionRule, dimension string) []int {
	var naming []int
	for i, rule := range rules {
		_, inWhen := rule.When[dimension]
		_, inThen := rule.Then[dimension]
		if inWhen || inThen {
			naming = append(naming, i)
		}
	}
	return naming
}

// openValuePattern is a DNS label as RFC 1035 has it, which is also what
// Kubernetes calls a DNS-1035 label: lowercase letters, digits and hyphens,
// starting with a letter and ending with a letter or digit.
var openValuePattern = regexp.MustCompile(`^[a-z]([-a-z0-9]*[a-z0-9])?$`)

// maxOpenValueLength is the longest a DNS label may be.
const maxOpenValueLength = 63

// dnsLabelFormat is what a DNS label is, in words.
const dnsLabelFormat = "a DNS label: lowercase letters, digits and '-', starting with a letter, ending with a letter or digit, at most 63 characters"

// OpenValueFormat says what an open value must look like.
const OpenValueFormat = "an open value must be " + dnsLabelFormat

// isDNSLabel reports whether value is a DNS label, the form every dimension
// value takes.
func isDNSLabel(value string) bool {
	return len(value) <= maxOpenValueLength && openValuePattern.MatchString(value)
}

// ValidateOpenValue refuses a value an open dimension cannot hold. A value is
// refused, never rewritten, so the value a deploy names is the value it gets.
func ValidateOpenValue(value string) error {
	if !isDNSLabel(value) {
		return errors.New(OpenValueFormat)
	}
	return nil
}
