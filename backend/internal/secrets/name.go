package secrets

import (
	"fmt"
	"regexp"
	"sort"
)

// maxNameLength bounds a secret name. Names are referenced from step sequences
// and become environment variable names, so they stay short and shell-safe.
const maxNameLength = 128

// namePattern is the shape of a secret name: an environment variable name.
// Step inputs reach a container as environment variables, so a name that
// cannot be one would only surprise whoever wrote the reference.
var namePattern = regexp.MustCompile(`^[A-Z][A-Z0-9_]*$`)

// ValidateName reports whether name may be used for a secret.
func ValidateName(name string) error {
	if len(name) > maxNameLength {
		return fmt.Errorf("secret name must be at most %d characters, got %d", maxNameLength, len(name))
	}
	if !namePattern.MatchString(name) {
		return fmt.Errorf("secret name %q must be uppercase letters, digits and underscores, starting with a letter", name)
	}
	return nil
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for key := range m {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}
