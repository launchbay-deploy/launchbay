package logic

import (
	"fmt"
	"sort"
	"strings"
)

// A value color is the swatch a dimension value is drawn in wherever the UI
// shows a deploy target, such as "prod" in amber.
//
// Colors are named rather than given as hex, for two reasons. The admin UI
// renders in both a light and a dark theme, and a hex value that reads well in
// one usually does not in the other; a name lets each theme define its own
// rendering. And a fixed set keeps one organization's dimension values
// distinguishable from each other, which a free color picker does not.
//
// The set is deliberately small. It exists to tell values apart at a glance in
// a dense table, not to express a brand.

const (
	ColorAmber  = "amber"
	ColorBlue   = "blue"
	ColorPurple = "purple"
	ColorGreen  = "green"
	ColorRed    = "red"
	ColorTeal   = "teal"
	ColorPink   = "pink"
	ColorGray   = "gray"
)

// ValueColorPalette is every color a dimension value may be given, in the
// order unassigned values are handed them.
var ValueColorPalette = []string{
	ColorBlue,
	ColorPurple,
	ColorAmber,
	ColorTeal,
	ColorGreen,
	ColorPink,
	ColorRed,
	ColorGray,
}

// IsValidValueColor reports whether name is one of the palette's colors.
func IsValidValueColor(name string) bool {
	for _, c := range ValueColorPalette {
		if c == name {
			return true
		}
	}
	return false
}

// ValueColorNames is the palette as a comma-separated list, for error messages.
func ValueColorNames() string {
	return strings.Join(ValueColorPalette, ", ")
}

// keywordColors maps a substring of a value's name to the color it suggests.
//
// Order matters and is why this is a slice: "prod" is checked before "dev" so
// that a value containing both lands on the one that matters more. The rules
// only ever propose - anything already assigned is left alone, and a user can
// override any of them.
var keywordColors = []struct {
	substring string
	color     string
}{
	{"prod", ColorAmber},
	{"stag", ColorPurple},
	{"canary", ColorPink},
	{"dev", ColorBlue},
	{"test", ColorBlue},
	{"qa", ColorBlue},
}

// SuggestValueColor returns the color a single value should be given when it
// has none, ignoring what the rest of the dimension already uses. Returns an
// empty string when no keyword matches.
func SuggestValueColor(value string) string {
	lower := strings.ToLower(value)
	for _, rule := range keywordColors {
		if strings.Contains(lower, rule.substring) {
			return rule.color
		}
	}
	return ""
}

// FillValueColors returns colors for every value in a dimension, keeping the
// ones already assigned.
//
// A value with no color gets its keyword suggestion if it has one, and
// otherwise the first palette color nothing else in the dimension is using.
// Existing assignments are never moved, which is what makes renaming or
// reordering a dimension's values safe: whatever survives keeps its color, and
// only the new value is given one.
//
// With more values than the palette has colors, colors repeat. Eight
// distinguishable values in one dimension is already a lot to read.
func FillValueColors(values []string, existing map[string]string) map[string]string {
	out := make(map[string]string, len(values))
	used := make(map[string]bool, len(values))

	// Round one: keep what is already assigned, and honour keyword matches
	// whose color is still free.
	for _, value := range values {
		if color, ok := existing[value]; ok && IsValidValueColor(color) {
			out[value] = color
			used[color] = true
		}
	}
	for _, value := range values {
		if _, done := out[value]; done {
			continue
		}
		if color := SuggestValueColor(value); color != "" && !used[color] {
			out[value] = color
			used[color] = true
		}
	}

	// Round two: everything left takes the next color nothing else is using,
	// falling back to cycling the palette once it is exhausted.
	next := 0
	for i, value := range values {
		if _, done := out[value]; done {
			continue
		}
		color := ""
		for offset := 0; offset < len(ValueColorPalette); offset++ {
			candidate := ValueColorPalette[(next+offset)%len(ValueColorPalette)]
			if !used[candidate] {
				color = candidate
				next = (next + offset + 1) % len(ValueColorPalette)
				break
			}
		}
		if color == "" {
			color = ValueColorPalette[i%len(ValueColorPalette)]
		}
		out[value] = color
		used[color] = true
	}

	return out
}

// WithValueColors returns a copy of the config in which every value of every
// dimension has a color, and no color is recorded for a value that no longer
// exists.
//
// Called on the way out of the API so a response always carries colors, and on
// the way in so what is stored matches what was returned. An older group that
// predates colors is therefore indistinguishable from one that was given them
// deliberately, which is the point: nothing has to be migrated.
func (c *DimensionConfig) WithValueColors() *DimensionConfig {
	if c == nil {
		return nil
	}

	filled := make(map[string]map[string]string, len(c.Dimensions))
	for dimension, values := range c.Dimensions {
		// An open dimension's values come from deploys, and have no color.
		if c.IsOpen(dimension) {
			continue
		}
		filled[dimension] = FillValueColors(values, c.ValueColors[dimension])
	}

	out := *c
	out.ValueColors = filled
	return &out
}

// ValidateValueColors rejects a color that is not in the palette, or one given
// for a dimension the config does not have.
//
// A color for a value that does not exist is not an error: it is what a
// renamed value leaves behind, and WithValueColors drops it. Naming a dimension
// that does not exist is a different thing - it means the caller and the server
// disagree about the shape of the config.
func (c *DimensionConfig) ValidateValueColors() error {
	if c == nil || len(c.ValueColors) == 0 {
		return nil
	}

	dimensions := make([]string, 0, len(c.ValueColors))
	for dimension := range c.ValueColors {
		dimensions = append(dimensions, dimension)
	}
	sort.Strings(dimensions)

	for _, dimension := range dimensions {
		if _, ok := c.Dimensions[dimension]; !ok {
			return fmt.Errorf("value_colors names dimension %q, which this group does not have", dimension)
		}
		values := make([]string, 0, len(c.ValueColors[dimension]))
		for value := range c.ValueColors[dimension] {
			values = append(values, value)
		}
		sort.Strings(values)
		for _, value := range values {
			color := c.ValueColors[dimension][value]
			if !IsValidValueColor(color) {
				return fmt.Errorf("%q is not a valid color for %s/%s; use one of: %s",
					color, dimension, value, ValueColorNames())
			}
		}
	}
	return nil
}
