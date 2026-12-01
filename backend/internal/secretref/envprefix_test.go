package secretref

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestBackendEnvPrefix(t *testing.T) {
	cases := map[string]string{
		"team-vault":    "TEAM_VAULT",
		"team_vault":    "TEAM_VAULT",
		"vault":         "VAULT",
		"Finance-Vault": "FINANCE_VAULT",
		"v2":            "V2",
	}
	for name, want := range cases {
		t.Run(name, func(t *testing.T) {
			assert.Equal(t, want, BackendEnvPrefix(name))
		})
	}
}

// The transformation is not injective, which is why a name is checked against
// the prefix of every other backend rather than against their names.
func TestBackendEnvPrefix_HyphenAndUnderscoreCollide(t *testing.T) {
	assert.Equal(t, BackendEnvPrefix("team-vault"), BackendEnvPrefix("team_vault"),
		"these two names are different but would read the same configuration")
}

func TestValidateBackendName(t *testing.T) {
	for _, name := range []string{"team-vault", "team_vault", "vault", "a1", "A-B_c2"} {
		t.Run(name, func(t *testing.T) {
			require.NoError(t, ValidateBackendName(name))
		})
	}
}

func TestValidateBackendName_RejectsWhatCannotBecomeAPrefix(t *testing.T) {
	cases := map[string]string{
		"":           "empty",
		"team vault": "space",
		"team.vault": "dot",
		"team/vault": "slash",
		"2fast":      "leading digit",
		"-leading":   "leading hyphen",
		"_leading":   "leading underscore",
		"team$vault": "dollar",
	}
	for name, why := range cases {
		t.Run(why, func(t *testing.T) {
			err := ValidateBackendName(name)
			require.Error(t, err)
			assert.Contains(t, err.Error(), "letters, digits")
		})
	}
}
