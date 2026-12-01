package secrets

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// stubBackend stands in for a real backend in registry tests.
type stubBackend struct{}

func (stubBackend) Write(context.Context, int, string, string) error  { return nil }
func (stubBackend) Read(context.Context, int, string) (string, error) { return "", nil }
func (stubBackend) Exists(context.Context, int, string) (bool, error) { return true, nil }
func (stubBackend) Delete(context.Context, int, string) error         { return nil }

// testTypes is a catalogue covering the four interesting shapes: the built-in
// one, a writable and verifiable type an operator may run centrally or not,
// and a type that can only ever be reached by a satellite.
func testTypes() map[string]TypeDefinition {
	return map[string]TypeDefinition{
		TypeDatabase: {
			Capabilities:      Capabilities{Writable: true, Verifiable: true},
			AlwaysCentralized: true,
			Open:              func(map[string]string) (Backend, error) { return stubBackend{}, nil },
		},
		"vault": {
			Capabilities: Capabilities{Writable: true, Verifiable: true},
			Open:         func(map[string]string) (Backend, error) { return stubBackend{}, nil },
		},
		"kubernetes": {
			Capabilities:        Capabilities{Writable: false, Verifiable: false},
			AlwaysDecentralized: true,
		},
	}
}

func newTestRegistry(t *testing.T, configs ...InstanceConfig) *Registry {
	t.Helper()
	registry, err := NewRegistry(testTypes(), configs)
	require.NoError(t, err)
	return registry
}

func TestRegistry_DatabaseBackendIsAlwaysPresent(t *testing.T) {
	registry := newTestRegistry(t)

	instances := registry.AvailableTo("acme")
	require.Len(t, instances, 1)

	database := instances[0]
	assert.Equal(t, TypeDatabase, database.Name)
	assert.Equal(t, TypeDatabase, database.Type)
	assert.True(t, database.Centralized)
	assert.True(t, database.CanCreate(), "the built-in backend accepts a value")
	assert.True(t, database.CanVerify())
	assert.Same(t, database, registry.Default())
}

func TestRegistry_AllowlistDecidesWhoSeesABackend(t *testing.T) {
	registry := newTestRegistry(t,
		InstanceConfig{Name: "shared", Type: "vault", Centralized: true},
		InstanceConfig{Name: "acme-only", Type: "vault", Centralized: true, Organizations: []string{"acme"}},
	)

	names := func(instances []*Instance) []string {
		out := make([]string, len(instances))
		for i, instance := range instances {
			out[i] = instance.Name
		}
		return out
	}

	assert.Equal(t, []string{TypeDatabase, "shared", "acme-only"}, names(registry.AvailableTo("acme")))
	assert.Equal(t, []string{TypeDatabase, "shared"}, names(registry.AvailableTo("beta")),
		"a backend with an allowlist is invisible to everyone else")
}

func TestRegistry_LookupRespectsTheAllowlist(t *testing.T) {
	registry := newTestRegistry(t,
		InstanceConfig{Name: "acme-only", Type: "vault", Centralized: true, Organizations: []string{"acme"}},
	)

	instance, err := registry.ForOrganization("acme", nil).Lookup("acme-only")
	require.NoError(t, err)
	assert.Equal(t, "acme-only", instance.Name)

	_, err = registry.ForOrganization("beta", nil).Lookup("acme-only")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "acme-only")

	_, err = registry.ForOrganization("acme", nil).Lookup("nope")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "nope")
}

func TestInstance_CapabilitiesDecideWhatMayBeDone(t *testing.T) {
	registry := newTestRegistry(t,
		InstanceConfig{Name: "central-vault", Type: "vault", Centralized: true},
		InstanceConfig{Name: "tenant-vault", Type: "vault"},
		InstanceConfig{Name: "k8s", Type: "kubernetes"},
	)

	cases := []struct {
		name                  string
		instance              string
		create, verify        bool
		centralized, writable bool
	}{
		{name: "built-in", instance: TypeDatabase, create: true, verify: true, centralized: true, writable: true},
		{name: "centralized vault", instance: "central-vault", create: true, verify: true, centralized: true, writable: true},
		{
			name: "the same type reached only by satellites", instance: "tenant-vault",
			create: false, verify: false, centralized: false, writable: true,
		},
		{name: "kubernetes secret", instance: "k8s", create: false, verify: false, centralized: false, writable: false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			instance, err := registry.ForOrganization("acme", nil).Lookup(tc.instance)
			require.NoError(t, err)

			assert.Equal(t, tc.centralized, instance.Centralized)
			assert.Equal(t, tc.writable, instance.Capabilities.Writable,
				"writability is a property of the type, not of where it runs")
			assert.Equal(t, tc.create, instance.CanCreate(),
				"a value may only be written to a writable type on a centralized instance")
			assert.Equal(t, tc.verify, instance.CanVerify())
		})
	}
}

func TestInstance_BackendIsOnlyReachableWhenCentralized(t *testing.T) {
	registry := newTestRegistry(t,
		InstanceConfig{Name: "tenant-vault", Type: "vault"},
	)

	database, err := registry.ForOrganization("acme", nil).Lookup(TypeDatabase)
	require.NoError(t, err)
	backend, err := database.Backend()
	require.NoError(t, err)
	assert.NotNil(t, backend)

	decentralized, err := registry.ForOrganization("acme", nil).Lookup("tenant-vault")
	require.NoError(t, err)
	_, err = decentralized.Backend()
	require.Error(t, err)
	assert.Contains(t, err.Error(), "tenant-vault")
}

func TestNewRegistry_RejectsBadConfiguration(t *testing.T) {
	cases := []struct {
		name   string
		config InstanceConfig
		wants  string
	}{
		{name: "unknown type", config: InstanceConfig{Name: "x", Type: "nope"}, wants: "nope"},
		{name: "no name", config: InstanceConfig{Type: "vault"}, wants: "name"},
		{name: "no type", config: InstanceConfig{Name: "x"}, wants: "type"},
		{
			name:   "duplicate of the built-in",
			config: InstanceConfig{Name: TypeDatabase, Type: "vault", Centralized: true},
			wants:  TypeDatabase,
		},
		{
			name:   "decentralized-only type declared centralized",
			config: InstanceConfig{Name: "k8s", Type: "kubernetes", Centralized: true},
			wants:  "kubernetes",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := NewRegistry(testTypes(), []InstanceConfig{tc.config})
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.wants)
		})
	}

	t.Run("two instances sharing a name", func(t *testing.T) {
		_, err := NewRegistry(testTypes(), []InstanceConfig{
			{Name: "same", Type: "vault", Centralized: true},
			{Name: "same", Type: "vault", Centralized: true},
		})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "same")
	})
}

func TestParseInstanceConfigs(t *testing.T) {
	t.Run("empty means only the built-in backend", func(t *testing.T) {
		configs, err := ParseInstanceConfigs("")
		require.NoError(t, err)
		assert.Empty(t, configs)
	})

	t.Run("one backend", func(t *testing.T) {
		configs, err := ParseInstanceConfigs("name=team-vault,type=vault,centralized=true,setting.addr=https://vault:8200")
		require.NoError(t, err)
		require.Len(t, configs, 1)

		assert.Equal(t, "team-vault", configs[0].Name)
		assert.Equal(t, "vault", configs[0].Type)
		assert.True(t, configs[0].Centralized)
		assert.Empty(t, configs[0].Organizations)
		assert.Equal(t, map[string]string{"addr": "https://vault:8200"}, configs[0].Settings,
			"a prefixed key is passed to the type with the prefix stripped")
	})

	t.Run("several backends with allowlists", func(t *testing.T) {
		configs, err := ParseInstanceConfigs(
			"name=a,type=vault,orgs=acme|beta; name=b,type=kubernetes")
		require.NoError(t, err)
		require.Len(t, configs, 2)

		assert.Equal(t, []string{"acme", "beta"}, configs[0].Organizations)
		assert.False(t, configs[0].Centralized, "centralized defaults to false")
		assert.Equal(t, "b", configs[1].Name)
		assert.Empty(t, configs[1].Organizations)
	})

	t.Run("rejects what it cannot read", func(t *testing.T) {
		for _, spec := range []string{
			"type=vault",
			"name=a",
			"name=a,type=vault,centralized=perhaps",
			"name=a,type=vault,nonsense",
		} {
			_, err := ParseInstanceConfigs(spec)
			assert.Error(t, err, "spec %q should be rejected", spec)
		}
	})

	// A misspelled or empty allowlist used to read as "every organization",
	// which is the wrong way for an allowlist to fail.
	t.Run("rejects an allowlist that would silently let everyone in", func(t *testing.T) {
		for _, spec := range []string{
			"name=a,type=vault,org=acme",
			"name=a,type=vault,orgs=",
			"name=a,type=vault,orgs=|",
			"name=a,type=vault,centralised=true",
			"name=a,type=vault,addr=https://vault:8200",
		} {
			_, err := ParseInstanceConfigs(spec)
			assert.Error(t, err, "spec %q should be rejected rather than quietly ignored", spec)
		}
	})
}

// TestNewRegistry_ADecentralizedBackendTakesNoSettings: connection details on
// a backend only the satellite can reach would never be read, and an operator who
// wrote them would reasonably believe they had configured something.
func TestNewRegistry_ADecentralizedBackendTakesNoSettings(t *testing.T) {
	types := map[string]TypeDefinition{
		TypeDatabase: {Capabilities: Capabilities{Writable: true, Verifiable: true}, AlwaysCentralized: true,
			Open: func(map[string]string) (Backend, error) { return nil, nil }},
		"vault": {AlwaysDecentralized: true},
	}

	_, err := NewRegistry(types, []InstanceConfig{
		{Name: "team-vault", Type: "vault", Settings: map[string]string{"addr": "https://vault:8200"}},
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "configure the satellite instead")

	_, err = NewRegistry(types, []InstanceConfig{{Name: "team-vault", Type: "vault"}})
	assert.NoError(t, err, "the same backend without settings is fine")
}

// A satellite reads a backend's configuration from variables built on its name,
// and that transformation is not injective. Two backends whose names differ
// only by hyphen against underscore would read the same configuration, so one
// of them would silently resolve from the other's store.
func TestNewRegistry_RefusesNamesThatShareAnEnvironmentPrefix(t *testing.T) {
	types := map[string]TypeDefinition{
		TypeDatabase: {Capabilities: Capabilities{Writable: true, Verifiable: true}, AlwaysCentralized: true,
			Open: func(map[string]string) (Backend, error) { return nil, nil }},
		"vault": {AlwaysDecentralized: true},
	}

	_, err := NewRegistry(types, []InstanceConfig{
		{Name: "team-vault", Type: "vault"},
		{Name: "team_vault", Type: "vault"},
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "TEAM_VAULT", "the message names the prefix they share")
	assert.Contains(t, err.Error(), "team-vault")

	_, err = NewRegistry(types, []InstanceConfig{
		{Name: "team-vault", Type: "vault"},
		{Name: "finance-vault", Type: "vault"},
	})
	assert.NoError(t, err, "two backends of the same type are fine when their prefixes differ")
}

func TestNewRegistry_RefusesANameThatCannotBecomeAPrefix(t *testing.T) {
	types := map[string]TypeDefinition{
		TypeDatabase: {Capabilities: Capabilities{Writable: true, Verifiable: true}, AlwaysCentralized: true,
			Open: func(map[string]string) (Backend, error) { return nil, nil }},
		"vault": {AlwaysDecentralized: true},
	}

	_, err := NewRegistry(types, []InstanceConfig{{Name: "team vault", Type: "vault"}})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "letters, digits")
}
