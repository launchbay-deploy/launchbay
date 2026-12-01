package satelliteexec

import (
	"context"
	"os"
	"testing"

	"launchbay/internal/satellitemsg"
	"launchbay/internal/secretref"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The rest of this package's Vault tests run against an HTTP test server, which
// proves the resolver speaks the protocol it was written against. This one runs
// against a real Vault, which proves the protocol is the one Vault actually
// speaks. It is opt-in because it needs a Vault to exist.
//
// Against the hacking environment:
//
//	./hacking/vault.sh token                    # prints the token file path
//	LAUNCHBAY_VAULT_ADDR=http://launchbay-vault.localhost:8080 \
//	LAUNCHBAY_VAULT_TOKEN_PATH=<that path> \
//	  go test ./internal/satelliteexec -run Live -v
func liveVaultResolver(t *testing.T) *VaultResolver {
	t.Helper()

	address := os.Getenv("LAUNCHBAY_VAULT_ADDR")
	tokenPath := os.Getenv("LAUNCHBAY_VAULT_TOKEN_PATH")
	if address == "" || tokenPath == "" {
		t.Skip("set LAUNCHBAY_VAULT_ADDR and LAUNCHBAY_VAULT_TOKEN_PATH to run against a real Vault")
	}

	role := os.Getenv("LAUNCHBAY_VAULT_ROLE")
	if role == "" {
		role = "launchbay-satellite"
	}
	return NewVaultResolver(nil, map[string]VaultConfig{
		secretref.BackendEnvPrefix(liveBackendName): NewVaultConfig(map[string]string{
			"ADDR": address, "ROLE": role, "TOKEN_PATH": tokenPath,
		}),
	})
}

// The backend the hacking environment declares. See hacking/vault.sh.
const liveBackendName = "team-vault"

func liveToken(key string) map[string]secretref.TokenRef {
	return map[string]secretref.TokenRef{
		"__LB_SECRET_0000000000000001__": {
			Backend: liveBackendName, BackendType: secretref.VaultBackendType, BackendKey: key,
			SecretName: "DB_PASSWORD", Scope: "application",
		},
	}
}

// TestLiveVault_ReadsTheDemoSecret reads what the hacking environment's
// configure job writes, one field of each shape the resolver renders.
func TestLiveVault_ReadsTheDemoSecret(t *testing.T) {
	resolver := liveVaultResolver(t)

	cases := []struct {
		key, want string
	}{
		{key: "secret/launchbay/demo#password", want: "hunter2"},
		{key: "secret/launchbay/demo#port", want: "5432"},
		{key: "secret/launchbay/demo#tls", want: "true"},
	}

	for _, tc := range cases {
		t.Run(tc.key, func(t *testing.T) {
			values, err := resolver.ResolveTokens(context.Background(), &satellitemsg.ExecuteJobMessage{}, liveToken(tc.key))
			require.NoError(t, err)
			assert.Equal(t, tc.want, values["__LB_SECRET_0000000000000001__"])
		})
	}
}

// TestLiveVault_WhatThePolicyForbidsIsUnresolvable: the Vault role's policy is
// the access control, and a path outside it fails the step rather than
// returning an empty value.
func TestLiveVault_WhatThePolicyForbidsIsUnresolvable(t *testing.T) {
	resolver := liveVaultResolver(t)

	for _, key := range []string{
		"secret/launchbay/demo#absent",  // in policy, no such field
		"secret/launchbay/absent#value", // in policy, no such secret
		"secret/elsewhere/demo#value",   // outside the policy entirely
	} {
		t.Run(key, func(t *testing.T) {
			_, err := resolver.ResolveTokens(context.Background(), &satellitemsg.ExecuteJobMessage{}, liveToken(key))
			require.Error(t, err)
			assert.Contains(t, err.Error(), "DB_PASSWORD")
			assert.NotContains(t, err.Error(), "hunter2")
		})
	}
}
