package secrets

import "strings"

// Secrets used to carry a dimension binding: for each dimension it named, the
// glob patterns a deploy target's value had to match. Which deploy target gets
// which secret is now a target variable's job (see
// adr/target-variables/one-variable-model.md), so a secret has no binding.
// What is left here is what the upgrade and old API clients still need to
// recognise one.

// BindingRemovedMessage is what refuses a binding narrower than "all values",
// whether it arrives in an API request or is found in the database on upgrade.
const BindingRemovedMessage = "secrets no longer have a dimension binding: a secret applies to every deploy target " +
	"its scope can see. To choose a secret per deploy target, give a target variable secret entries " +
	"(`secret: NAME`) and reference it as {{ vars.NAME }}; see docs/target-variables.md"

// BindingIsAllValues reports whether a legacy binding applied to every deploy
// target: it names no dimension, or every dimension it names includes the
// pattern "*". Such a binding means what a secret now means without one.
func BindingIsAllValues(binding map[string][]string) bool {
	for _, patterns := range binding {
		all := false
		for _, pattern := range patterns {
			if pattern == "*" {
				all = true
				break
			}
		}
		if !all {
			return false
		}
	}
	return true
}

// DescribeBinding renders a legacy binding for a message, dimensions in name
// order, as dimension=pattern|pattern.
func DescribeBinding(binding map[string][]string) string {
	parts := make([]string, 0, len(binding))
	for _, dimension := range sortedKeys(binding) {
		parts = append(parts, dimension+"="+strings.Join(binding[dimension], "|"))
	}
	return strings.Join(parts, ", ")
}
