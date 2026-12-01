package secrets

import "strings"

// Describe renders a deploy target as a stable, readable string for error
// messages.
func Describe(target map[string]string) string {
	if len(target) == 0 {
		return "the default target"
	}
	parts := make([]string, 0, len(target))
	for _, dimension := range sortedKeys(target) {
		parts = append(parts, dimension+"="+target[dimension])
	}
	return strings.Join(parts, ", ")
}
