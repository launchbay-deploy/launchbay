package satelliteexec

import (
	"testing"

	"launchbay/internal/secretref"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestVaultConfigsFromEnvironment(t *testing.T) {
	environment := []string{
		"SATELLITE_TEAM_VAULT_VAULT_ADDR=https://team.example.com",
		"SATELLITE_TEAM_VAULT_VAULT_ROLE=launchbay-satellite",
		"SATELLITE_FINANCE_VAULT_VAULT_ADDR=https://finance.example.com",
		"SATELLITE_FINANCE_VAULT_VAULT_ROLE=finance-satellite",
		"SATELLITE_FINANCE_VAULT_VAULT_AUTH_MOUNT=k8s",
		"SATELLITE_FINANCE_VAULT_VAULT_TOKEN_PATH=/var/run/other/token",
		"SATELLITE_ORG_ID=irrelevant",
		"PATH=/usr/bin",
	}

	configs := VaultConfigsFromEnvironment(environment)

	assert.Equal(t, NewVaultConfig(map[string]string{"ADDR": "https://team.example.com", "ROLE": "launchbay-satellite"}), configs["TEAM_VAULT"])
	assert.Equal(t, NewVaultConfig(map[string]string{"ADDR": "https://finance.example.com", "ROLE": "finance-satellite", "AUTH_MOUNT": "k8s", "TOKEN_PATH": "/var/run/other/token"}), configs["FINANCE_VAULT"])
	assert.Len(t, configs, 2, "nothing else in the environment is a backend")
}

// The address is what declares a backend. A stray role on its own is a
// half-configured backend, and saying so beats resolving against nothing.
func TestVaultConfigsFromEnvironment_ARoleWithoutAnAddressStillCounts(t *testing.T) {
	configs := VaultConfigsFromEnvironment([]string{"SATELLITE_TEAM_VAULT_VAULT_ROLE=r"})
	assert.Equal(t, NewVaultConfig(map[string]string{"ROLE": "r"}), configs["TEAM_VAULT"])
}

func TestVaultConfigsFromEnvironment_IgnoresTheUnprefixedSettings(t *testing.T) {
	// SATELLITE_VAULT_ADDR was the single-Vault setting and no longer exists.
	// Reading it as a backend named "" would resurrect the fallback.
	configs := VaultConfigsFromEnvironment([]string{"SATELLITE_VAULT_ADDR=https://vault.example.com"})
	assert.Empty(t, configs)
}

// TestVaultConfigsFromEnvironment_ReadsEverySettingTheCatalogueDeclares is the
// check that keeps the two sides of this honest. secretref declares which
// variables exist and the control plane prints them; this parser has to read
// every one of them, or a user would be told to set a variable the satellite
// ignores.
//
// It builds the environment from the catalogue rather than from a list here,
// so a setting added to a backend type is covered without touching this test.
func TestVaultConfigsFromEnvironment_ReadsEverySettingTheCatalogueDeclares(t *testing.T) {
	declared := secretref.SatelliteSettingsFor(secretref.VaultBackendType)
	require.NotEmpty(t, declared)

	var environment []string
	for _, setting := range declared {
		environment = append(environment,
			secretref.SatelliteEnvName("TEAM_VAULT", secretref.VaultBackendType, setting.Suffix)+"=value-"+setting.Suffix)
	}

	configs := VaultConfigsFromEnvironment(environment)
	require.Contains(t, configs, "TEAM_VAULT")

	for _, setting := range declared {
		assert.Equal(t, "value-"+setting.Suffix, configs["TEAM_VAULT"].settings[setting.Suffix],
			"the catalogue offers %s but the parser did not read it", setting.Suffix)
	}
}

// A required setting is what the satellite insists on, not a separate list: the
// UI's "required" and the satellite's "configured" are the same catalogue entry.
func TestVaultConfig_CompleteFollowsTheCatalogue(t *testing.T) {
	values := map[string]string{}
	for _, setting := range secretref.SatelliteSettingsFor(secretref.VaultBackendType) {
		if setting.Required {
			values[setting.Suffix] = "given"
		}
	}
	assert.True(t, NewVaultConfig(values).Complete(), "every required setting was given")

	for suffix := range values {
		missing := map[string]string{}
		for k, v := range values {
			if k != suffix {
				missing[k] = v
			}
		}
		assert.False(t, NewVaultConfig(missing).Complete(), "without %s it is not configured", suffix)
	}
}

// An optional setting falls back to the value the catalogue promises, so what
// the UI prints as the default is what the satellite actually uses.
func TestVaultConfig_DefaultsComeFromTheCatalogue(t *testing.T) {
	config := NewVaultConfig(map[string]string{"ADDR": "https://vault", "ROLE": "satellite"})

	assert.Equal(t, secretref.DefaultVaultAuthMount, config.AuthMount())
	assert.Equal(t, secretref.DefaultServiceAccountTokenPath, config.TokenPath())
}
