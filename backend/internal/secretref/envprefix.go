package secretref

import (
	"fmt"
	"regexp"
	"strings"
)

// backendName is what a backend may be called. The constraint comes from what
// the name has to become: a fragment of an environment variable. Anything that
// is not a letter, a digit, a hyphen or an underscore cannot survive the
// transformation, and a leading digit or separator would produce a variable no
// shell is happy with.
var backendName = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_-]*$`)

// ValidateBackendName reports whether a name can be used for a secret backend.
func ValidateBackendName(name string) error {
	if !backendName.MatchString(name) {
		return fmt.Errorf(
			"%q is not a usable backend name; it becomes part of an environment variable, so it must start with a letter and hold only letters, digits, hyphens and underscores",
			name)
	}
	return nil
}

// BackendEnvPrefix is the environment variable fragment a backend's name maps
// to: uppercased, with hyphens as underscores. A satellite reads a backend's
// configuration from variables built on it, such as
// SATELLITE_TEAM_VAULT_VAULT_ADDR for a backend named "team-vault".
//
// It is deliberately not injective: "team-vault" and "team_vault" both become
// TEAM_VAULT. That is why two backends are compared by prefix rather than by
// name, since otherwise two differently named backends would quietly read the
// same configuration.
func BackendEnvPrefix(name string) string {
	return strings.ToUpper(strings.ReplaceAll(name, "-", "_"))
}
