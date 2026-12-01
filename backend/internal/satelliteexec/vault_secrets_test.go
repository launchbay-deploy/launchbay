package satelliteexec

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"launchbay/internal/satellitemsg"
	"launchbay/internal/secretref"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeVault stands in for a Vault server: it accepts one Kubernetes login and
// serves KV v2 reads to whoever presents the token it minted.
type fakeVault struct {
	server *httptest.Server

	mu        sync.Mutex
	logins    int
	reads     []string
	jwt       string
	role      string
	authPath  string
	loginCode int // non-zero to refuse the login

	data map[string]map[string]interface{} // "mount/data/path" -> fields
}

func newFakeVault(t *testing.T) *fakeVault {
	t.Helper()
	vault := &fakeVault{data: map[string]map[string]interface{}{}}

	mux := http.NewServeMux()
	mux.HandleFunc("/v1/", func(w http.ResponseWriter, r *http.Request) {
		path := strings.TrimPrefix(r.URL.Path, "/v1/")

		if strings.HasSuffix(path, "/login") {
			vault.mu.Lock()
			defer vault.mu.Unlock()
			vault.logins++
			vault.authPath = strings.TrimSuffix(path, "/login")

			var body struct {
				Role string `json:"role"`
				JWT  string `json:"jwt"`
			}
			require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
			vault.role, vault.jwt = body.Role, body.JWT

			if vault.loginCode != 0 {
				w.WriteHeader(vault.loginCode)
				_, _ = w.Write([]byte(`{"errors":["service account not authorized for role"]}`))
				return
			}
			_, _ = w.Write([]byte(`{"auth":{"client_token":"hvs.minted","lease_duration":3600}}`))
			return
		}

		if r.Header.Get("X-Vault-Token") != "hvs.minted" {
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"errors":["permission denied"]}`))
			return
		}

		vault.mu.Lock()
		vault.reads = append(vault.reads, path)
		fields, ok := vault.data[path]
		vault.mu.Unlock()

		if !ok {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"errors":[]}`))
			return
		}
		require.NoError(t, json.NewEncoder(w).Encode(map[string]interface{}{
			"data": map[string]interface{}{"data": fields, "metadata": map[string]interface{}{"version": 3}},
		}))
	})

	vault.server = httptest.NewServer(mux)
	t.Cleanup(vault.server.Close)
	return vault
}

// vaultResolver returns a resolver pointed at the fake, with a service account
// token on disk as a projected token would be.
func vaultResolver(t *testing.T, vault *fakeVault) *VaultResolver {
	t.Helper()
	tokenPath := filepath.Join(t.TempDir(), "token")
	require.NoError(t, os.WriteFile(tokenPath, []byte("sa-jwt"), 0o600))

	// The existing tests all use a backend called "team-vault".
	return NewVaultResolver(vault.server.Client(), map[string]VaultConfig{
		secretref.BackendEnvPrefix("team-vault"): NewVaultConfig(map[string]string{
			"ADDR": vault.server.URL, "ROLE": "launchbay-satellite", "TOKEN_PATH": tokenPath,
		}),
	})
}

func vaultToken(key string) map[string]secretref.TokenRef {
	return map[string]secretref.TokenRef{
		"__LB_SECRET_0000000000000001__": {
			Backend: "team-vault", BackendType: "vault", BackendKey: key,
			SecretName: "DB_PASSWORD", Scope: "application",
		},
	}
}

func TestVaultResolver_LogsInAndReadsTheNamedField(t *testing.T) {
	vault := newFakeVault(t)
	vault.data["secret/data/app/db"] = map[string]interface{}{"password": "hunter2", "username": "app"}

	values, err := vaultResolver(t, vault).ResolveTokens(context.Background(),
		&satellitemsg.ExecuteJobMessage{}, vaultToken("secret/app/db#password"))
	require.NoError(t, err)

	assert.Equal(t, map[string]string{"__LB_SECRET_0000000000000001__": "hunter2"}, values)
	assert.Equal(t, "auth/kubernetes", vault.authPath, "the Kubernetes auth method is the default mount")
	assert.Equal(t, "launchbay-satellite", vault.role)
	assert.Equal(t, "sa-jwt", vault.jwt, "the service account token is what proves the satellite's identity")
	assert.Equal(t, []string{"secret/data/app/db"}, vault.reads, "a KV v2 read goes through the mount's data path")
}

func TestVaultResolver_ReusesOneLoginForEveryRead(t *testing.T) {
	vault := newFakeVault(t)
	vault.data["secret/data/app/db"] = map[string]interface{}{"password": "hunter2"}
	vault.data["kv/data/registry"] = map[string]interface{}{"token": "tok-abc"}
	resolver := vaultResolver(t, vault)

	for i := 0; i < 2; i++ {
		values, err := resolver.ResolveTokens(context.Background(), &satellitemsg.ExecuteJobMessage{},
			map[string]secretref.TokenRef{
				"__LB_SECRET_0000000000000001__": {Backend: "team-vault", BackendType: "vault", BackendKey: "secret/app/db#password", SecretName: "A"},
				"__LB_SECRET_0000000000000002__": {Backend: "team-vault", BackendType: "vault", BackendKey: "kv/registry#token", SecretName: "B"},
			})
		require.NoError(t, err)
		assert.Equal(t, map[string]string{
			"__LB_SECRET_0000000000000001__": "hunter2",
			"__LB_SECRET_0000000000000002__": "tok-abc",
		}, values)
	}

	assert.Equal(t, 1, vault.logins, "the satellite keeps its Vault token rather than logging in per secret")
}

func TestVaultResolver_ARefusedLoginNamesTheSecretNotThePath(t *testing.T) {
	vault := newFakeVault(t)
	vault.loginCode = http.StatusBadRequest
	vault.data["secret/data/app/db"] = map[string]interface{}{"password": "hunter2"}

	_, err := vaultResolver(t, vault).ResolveTokens(context.Background(),
		&satellitemsg.ExecuteJobMessage{}, vaultToken("secret/app/db#password"))
	require.Error(t, err)

	assert.Contains(t, err.Error(), "DB_PASSWORD")
	assert.Contains(t, err.Error(), "application scope")
	assert.NotContains(t, err.Error(), "app/db", "where the value lives is not for the deploy log")
	assert.NotContains(t, err.Error(), "sa-jwt", "nor is the credential the satellite logged in with")
	assert.NotContains(t, err.Error(), "service account not authorized",
		"what Vault puts in a response body is Vault's choice, so none of it is repeated")
}

func TestVaultResolver_AMissingPathOrFieldIsUnresolvable(t *testing.T) {
	vault := newFakeVault(t)
	vault.data["secret/data/app/db"] = map[string]interface{}{"password": "hunter2"}
	resolver := vaultResolver(t, vault)

	cases := []struct {
		name string
		key  string
	}{
		{name: "no secret at the path", key: "secret/app/absent#password"},
		{name: "no such field", key: "secret/app/db#nope"},
		{name: "no such mount", key: "elsewhere/app/db#password"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := resolver.ResolveTokens(context.Background(), &satellitemsg.ExecuteJobMessage{}, vaultToken(tc.key))
			require.Error(t, err)
			assert.Contains(t, err.Error(), "DB_PASSWORD")
			assert.NotContains(t, err.Error(), "hunter2")
			assert.NotContains(t, err.Error(), "hvs.minted", "the satellite's Vault token stays in memory")
		})
	}
}

func TestVaultResolver_RejectsAMalformedKey(t *testing.T) {
	vault := newFakeVault(t)
	resolver := vaultResolver(t, vault)

	for _, key := range []string{"", "secret/app/db", "secret#password", "#password"} {
		t.Run(key, func(t *testing.T) {
			_, err := resolver.ResolveTokens(context.Background(), &satellitemsg.ExecuteJobMessage{}, vaultToken(key))
			require.Error(t, err)
			assert.Contains(t, err.Error(), "mount/path#field")
			assert.Zero(t, vault.logins, "a key that cannot be read is refused before Vault is contacted")
		})
	}
}

func TestVaultResolver_AnExpiredTokenIsRenewed(t *testing.T) {
	vault := newFakeVault(t)
	vault.data["secret/data/app/db"] = map[string]interface{}{"password": "hunter2"}
	resolver := vaultResolver(t, vault)

	_, err := resolver.ResolveTokens(context.Background(), &satellitemsg.ExecuteJobMessage{}, vaultToken("secret/app/db#password"))
	require.NoError(t, err)

	// Vault revoked the satellite's token between deploys; the next read is
	// refused and the satellite has to log in again.
	resolver.forgetTokensForTest()

	values, err := resolver.ResolveTokens(context.Background(), &satellitemsg.ExecuteJobMessage{}, vaultToken("secret/app/db#password"))
	require.NoError(t, err)
	assert.Equal(t, "hunter2", values["__LB_SECRET_0000000000000001__"])
	assert.Equal(t, 2, vault.logins)
}

func TestVaultResolver_NeedsAnAddressAndRole(t *testing.T) {
	for _, config := range []VaultConfig{
		NewVaultConfig(map[string]string{"ROLE": "launchbay-satellite"}),
		NewVaultConfig(map[string]string{"ADDR": "https://vault.example.com"}),
	} {
		resolver := NewVaultResolver(nil, map[string]VaultConfig{"TEAM_VAULT": config})
		_, err := resolver.ResolveTokens(context.Background(), &satellitemsg.ExecuteJobMessage{},
			vaultToken("secret/app/db#password"))
		require.Error(t, err)
		assert.Contains(t, err.Error(), "configuration is incomplete")
	}
}

func TestVaultResolver_ReportsAnUnreadableServiceAccountToken(t *testing.T) {
	vault := newFakeVault(t)
	resolver := NewVaultResolver(vault.server.Client(), map[string]VaultConfig{
		secretref.BackendEnvPrefix("team-vault"): NewVaultConfig(map[string]string{
			"ADDR": vault.server.URL, "ROLE": "launchbay-satellite",
			"TOKEN_PATH": filepath.Join(t.TempDir(), "absent"),
		}),
	})

	_, err := resolver.ResolveTokens(context.Background(), &satellitemsg.ExecuteJobMessage{},
		vaultToken("secret/app/db#password"))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "service account token")
	assert.Contains(t, err.Error(), "DB_PASSWORD")
}

func TestVaultResolver_RendersANumberOrFlagAsItWasWritten(t *testing.T) {
	vault := newFakeVault(t)
	vault.data["secret/data/app/db"] = map[string]interface{}{
		"port":    5432,
		"tls":     true,
		"options": map[string]interface{}{"sslmode": "require"},
	}
	resolver := vaultResolver(t, vault)

	read := func(t *testing.T, key string) (string, error) {
		t.Helper()
		values, err := resolver.ResolveTokens(context.Background(), &satellitemsg.ExecuteJobMessage{}, vaultToken(key))
		return values["__LB_SECRET_0000000000000001__"], err
	}

	t.Run("a number keeps its digits", func(t *testing.T) {
		value, err := read(t, "secret/app/db#port")
		require.NoError(t, err)
		assert.Equal(t, "5432", value, "not 5.432e+03")
	})

	t.Run("a flag reads as true or false", func(t *testing.T) {
		value, err := read(t, "secret/app/db#tls")
		require.NoError(t, err)
		assert.Equal(t, "true", value)
	})

	t.Run("a structure has no one right spelling, so it is refused", func(t *testing.T) {
		_, err := read(t, "secret/app/db#options")
		require.Error(t, err)
		assert.Contains(t, err.Error(), "DB_PASSWORD")
		assert.Contains(t, err.Error(), "not a single value")
	})
}

// TestExecute_AVaultLoginFailureStopsTheJobBeforeTheRunner is the whole point
// of resolving before running: a secret the satellite cannot fetch fails the step
// rather than starting a container with an empty value in it.
func TestExecute_AVaultLoginFailureStopsTheJobBeforeTheRunner(t *testing.T) {
	vault := newFakeVault(t)
	vault.loginCode = http.StatusForbidden
	runner := &fakeRunner{result: Result{Status: "completed"}}

	resolver := NewCompositeResolver(nil, map[string]TokenResolver{
		secretref.VaultBackendType: vaultResolver(t, vault),
	})
	result := New(resolver, runner).Execute(context.Background(),
		jobWithTokens(vaultToken("secret/app/db#password"), "jt"), nil)

	assert.Equal(t, "failed", result.Status)
	assert.Contains(t, result.Error, "DB_PASSWORD")
	assert.Contains(t, result.Error, "application scope")
	assert.NotContains(t, result.Error, "secret/app/db", "the failure names the secret, not the path")
	assert.Empty(t, runner.dockerRuns, "the runner is never called")
}

// namedToken is a token that says which backend it lives in, which is what the
// resolver now routes on.
func namedToken(backend, key string) map[string]secretref.TokenRef {
	return map[string]secretref.TokenRef{
		"__LB_SECRET_0000000000000001__": {
			Backend: backend, BackendType: secretref.VaultBackendType, BackendKey: key,
			SecretName: "DB_PASSWORD", Scope: "application",
		},
	}
}

// TestVaultResolver_ReadsEachBackendFromItsOwnVault is the whole point: a
// secret stored in one Vault must not be read from another. Before this, the
// satellite routed by type and had one Vault, so two named backends silently
// shared a store.
func TestVaultResolver_ReadsEachBackendFromItsOwnVault(t *testing.T) {
	team := newFakeVault(t)
	team.data["secret/data/app/db"] = map[string]interface{}{"password": "team-secret"}

	finance := newFakeVault(t)
	finance.data["secret/data/app/db"] = map[string]interface{}{"password": "finance-secret"}

	tokenPath := filepath.Join(t.TempDir(), "token")
	require.NoError(t, os.WriteFile(tokenPath, []byte("sa-jwt"), 0o600))

	resolver := NewVaultResolver(nil, map[string]VaultConfig{
		"TEAM_VAULT":    NewVaultConfig(map[string]string{"ADDR": team.server.URL, "ROLE": "launchbay-satellite", "TOKEN_PATH": tokenPath}),
		"FINANCE_VAULT": NewVaultConfig(map[string]string{"ADDR": finance.server.URL, "ROLE": "launchbay-satellite", "TOKEN_PATH": tokenPath}),
	})

	fromTeam, err := resolver.ResolveTokens(context.Background(), &satellitemsg.ExecuteJobMessage{},
		namedToken("team-vault", "secret/app/db#password"))
	require.NoError(t, err)
	assert.Equal(t, "team-secret", fromTeam["__LB_SECRET_0000000000000001__"])

	fromFinance, err := resolver.ResolveTokens(context.Background(), &satellitemsg.ExecuteJobMessage{},
		namedToken("finance-vault", "secret/app/db#password"))
	require.NoError(t, err)
	assert.Equal(t, "finance-secret", fromFinance["__LB_SECRET_0000000000000001__"],
		"the same key in two backends must not come from the same Vault")
}

// A name and its underscore twin are refused by the control plane, but the
// satellite still has to resolve whichever one it is given through one prefix.
func TestVaultResolver_RoutesByThePrefixOfTheBackendName(t *testing.T) {
	vault := newFakeVault(t)
	vault.data["secret/data/app/db"] = map[string]interface{}{"password": "hunter2"}

	tokenPath := filepath.Join(t.TempDir(), "token")
	require.NoError(t, os.WriteFile(tokenPath, []byte("sa-jwt"), 0o600))

	resolver := NewVaultResolver(nil, map[string]VaultConfig{
		"TEAM_VAULT": NewVaultConfig(map[string]string{"ADDR": vault.server.URL, "ROLE": "launchbay-satellite", "TOKEN_PATH": tokenPath}),
	})

	values, err := resolver.ResolveTokens(context.Background(), &satellitemsg.ExecuteJobMessage{},
		namedToken("Team-Vault", "secret/app/db#password"))
	require.NoError(t, err)
	assert.Equal(t, "hunter2", values["__LB_SECRET_0000000000000001__"])
}

// TestVaultResolver_AnUnconfiguredBackendNamesWhatToSet: no fallback, because a
// fallback is how a mistyped prefix quietly reads the wrong Vault.
func TestVaultResolver_AnUnconfiguredBackendNamesWhatToSet(t *testing.T) {
	resolver := NewVaultResolver(nil, map[string]VaultConfig{})

	_, err := resolver.ResolveTokens(context.Background(), &satellitemsg.ExecuteJobMessage{},
		namedToken("team-vault", "secret/app/db#password"))
	require.Error(t, err)

	assert.Contains(t, err.Error(), "DB_PASSWORD", "the secret is named")
	assert.Contains(t, err.Error(), "team-vault", "and so is the backend")
	assert.Contains(t, err.Error(), "SATELLITE_TEAM_VAULT_VAULT_ADDR", "and the variable to set")
	assert.NotContains(t, err.Error(), "app/db", "but not where the value lives")
}

// ConfiguredBackends is what the satellite logs at startup, so an operator can see
// the gap before a deploy finds it.
func TestVaultResolver_ReportsWhichBackendsItIsConfiguredFor(t *testing.T) {
	resolver := NewVaultResolver(nil, map[string]VaultConfig{
		"TEAM_VAULT":    NewVaultConfig(map[string]string{"ADDR": "https://one", "ROLE": "r"}),
		"FINANCE_VAULT": NewVaultConfig(map[string]string{"ADDR": "https://two", "ROLE": "r"}),
	})
	assert.Equal(t, []string{"FINANCE_VAULT", "TEAM_VAULT"}, resolver.ConfiguredPrefixes())
	assert.Empty(t, resolver.IncompletePrefixes())
}

// A backend with a role and no address is not configured, and saying it is
// would hide the gap the startup line exists to show.
func TestVaultResolver_ReportsAHalfConfiguredBackendAsIncomplete(t *testing.T) {
	resolver := NewVaultResolver(nil, map[string]VaultConfig{
		"TEAM_VAULT":    NewVaultConfig(map[string]string{"ADDR": "https://one", "ROLE": "r"}),
		"FINANCE_VAULT": NewVaultConfig(map[string]string{"ROLE": "r"}),
	})
	assert.Equal(t, []string{"TEAM_VAULT"}, resolver.ConfiguredPrefixes())
	assert.Equal(t, []string{"FINANCE_VAULT"}, resolver.IncompletePrefixes())
}
