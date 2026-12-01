package satelliteexec

import (
	"strings"

	"launchbay/internal/secretref"
)

// The shape of a named backend's Vault settings:
//
//	SATELLITE_<PREFIX>_VAULT_ADDR
//	SATELLITE_<PREFIX>_VAULT_ROLE
//	SATELLITE_<PREFIX>_VAULT_AUTH_MOUNT
//	SATELLITE_<PREFIX>_VAULT_TOKEN_PATH
//
// where <PREFIX> is the backend's name uppercased with hyphens as underscores.
//
// None of that shape is written down here. Which variables exist, which are
// required and what the optional ones default to is declared once in
// secretref, and this parser reads it from there — so adding a setting to a
// backend type is one entry in the catalogue and no change in this file.

// VaultConfigsFromEnvironment reads every named backend's Vault settings out of
// an environment, keyed by prefix.
//
// It takes the environment rather than reading it, so a test can hand it one.
// There is no unprefixed form: a single default Vault is how a mistyped prefix
// would quietly read the wrong store, which is the bug this exists to close.
func VaultConfigsFromEnvironment(environment []string) map[string]VaultConfig {
	settings := map[string]map[string]string{}

	for _, entry := range environment {
		name, value, found := strings.Cut(entry, "=")
		if !found {
			continue
		}

		prefix, suffix, ours := secretref.SatelliteEnvParse(name, secretref.VaultBackendType)
		if !ours {
			continue
		}
		// A suffix no catalogue entry names is not a Vault setting, however
		// much it looks like one. Ignoring it rather than storing it keeps a
		// typo from reading as configuration.
		if _, known := secretref.SatelliteSettingFor(secretref.VaultBackendType, suffix); !known {
			continue
		}

		if settings[prefix] == nil {
			settings[prefix] = map[string]string{}
		}
		settings[prefix][suffix] = value
	}

	configs := make(map[string]VaultConfig, len(settings))
	for prefix, values := range settings {
		configs[prefix] = NewVaultConfig(values)
	}
	return configs
}
