package secrets

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func configuredRegistry(t *testing.T) *Registry {
	t.Helper()
	types := map[string]TypeDefinition{
		TypeDatabase: {
			Capabilities:      Capabilities{Writable: true, Verifiable: true},
			AlwaysCentralized: true,
			Open:              func(map[string]string) (Backend, error) { return nil, nil },
		},
		"vault":      {Capabilities: Capabilities{Writable: true, Verifiable: true}, AlwaysDecentralized: true},
		"kubernetes": {AlwaysDecentralized: true},
		"both-ways":  {Capabilities: Capabilities{Writable: true}},
	}
	registry, err := NewRegistry(types, []InstanceConfig{
		{Name: "shared-vault", Type: "vault"},
		{Name: "acme-only", Type: "vault", Organizations: []string{"acme"}},
	})
	require.NoError(t, err)
	return registry
}

func TestForOrganization_MergesTheOrganizationsOwnBackends(t *testing.T) {
	view := configuredRegistry(t).ForOrganization("beta", []OrganizationInstance{
		{Name: "beta-vault", Type: "vault"},
	})

	names := map[string]bool{}
	for _, instance := range view.Available() {
		names[instance.Name] = true
	}
	assert.True(t, names["database"], "the built-in is always there")
	assert.True(t, names["shared-vault"], "so is an installation backend offered to everyone")
	assert.True(t, names["beta-vault"], "and the organization's own")
	assert.False(t, names["acme-only"], "but not one allowlisted elsewhere")
}

func TestForOrganization_OwnBackendsAreDecentralizedAndMarked(t *testing.T) {
	view := configuredRegistry(t).ForOrganization("beta", []OrganizationInstance{
		{Name: "beta-vault", Type: "vault"},
	})

	own, err := view.Lookup("beta-vault")
	require.NoError(t, err)
	assert.False(t, own.Centralized, "an organization's own backend is never reachable from here")
	assert.True(t, own.OwnedByOrganization, "and the listing has to say whose it is")
	assert.False(t, own.CanCreate(), "so Launchbay cannot write to it")

	shared, err := view.Lookup("shared-vault")
	require.NoError(t, err)
	assert.False(t, shared.OwnedByOrganization, "an installation backend is not the organization's to delete")
}

// The refusals below are one check used twice: Accepts is what a new
// declaration passes through, and what ForOrganization applies to every stored
// row to decide whether it is still usable.
func TestAccepts_RefusesANameAlreadyInUse(t *testing.T) {
	view := configuredRegistry(t).ForOrganization("beta", []OrganizationInstance{
		{Name: "beta-vault", Type: "vault"},
	})

	installation := view.Accepts(OrganizationInstance{Name: "shared-vault", Type: "vault"})
	require.Error(t, installation)
	assert.Contains(t, installation.Error(), "this installation already offers")
	assert.Contains(t, installation.Error(), "shared-vault")

	// Whose name it is changes what the organization can do about it, so the
	// two cases do not share a sentence.
	own := view.Accepts(OrganizationInstance{Name: "beta-vault", Type: "vault"})
	require.Error(t, own)
	assert.Contains(t, own.Error(), "this organization already has")
}

func TestAccepts_RefusesANameSharingAnEnvironmentPrefix(t *testing.T) {
	err := configuredRegistry(t).ForOrganization("beta", nil).
		Accepts(OrganizationInstance{Name: "shared_vault", Type: "vault"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "SHARED_VAULT")
}

func TestAccepts_RefusesAnUnknownType(t *testing.T) {
	err := configuredRegistry(t).ForOrganization("beta", nil).
		Accepts(OrganizationInstance{Name: "beta-thing", Type: "not-a-type"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "not-a-type")
}

func TestAccepts_RefusesAnAlwaysCentralizedType(t *testing.T) {
	err := configuredRegistry(t).ForOrganization("beta", nil).
		Accepts(OrganizationInstance{Name: "beta-db", Type: TypeDatabase})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "only Launchbay itself can reach")
}

// An organization must not be able to break its own lookups by storing
// something the registry cannot make sense of. The row is set aside with the
// reason, and everything else still works: the listing that offers to delete
// it is the same listing that would otherwise be the casualty.
func TestForOrganization_SetsABadRowAsideRatherThanFailing(t *testing.T) {
	view := configuredRegistry(t).ForOrganization("beta", []OrganizationInstance{
		{Name: "beta-vault", Type: "vault"},
		{Name: "shared-vault", Type: "vault"},
		{Name: "beta-thing", Type: "not-a-type"},
	})

	require.Len(t, view.Unusable(), 2)
	byName := map[string]UnusableInstance{}
	for _, row := range view.Unusable() {
		byName[row.Name] = row
	}
	assert.Contains(t, byName["shared-vault"].Reason, "already offers")
	assert.Contains(t, byName["beta-thing"].Reason, "not-a-type")

	_, err := view.Lookup("beta-vault")
	assert.NoError(t, err, "the organization's usable backend is unaffected")
	assert.Equal(t, TypeDatabase, view.Default().Name)

	// The installation's own is what it always was, not the row that tried to
	// take its name.
	shared, err := view.Lookup("shared-vault")
	require.NoError(t, err)
	assert.False(t, shared.OwnedByOrganization)
}

// A type that could go either way is taken as decentralized, because that is
// the only kind an organization may declare for now.
func TestForOrganization_ATypeThatCouldGoEitherWayIsDecentralized(t *testing.T) {
	view := configuredRegistry(t).ForOrganization("beta", []OrganizationInstance{
		{Name: "beta-thing", Type: "both-ways"},
	})

	instance, err := view.Lookup("beta-thing")
	require.NoError(t, err)
	assert.False(t, instance.Centralized)
	assert.True(t, instance.Capabilities.Writable, "the type's capabilities are still the type's")
	assert.False(t, instance.CanCreate(), "but a decentralized instance cannot be written to from here")
}

func TestForOrganization_WithNoOwnBackendsIsJustTheConfiguredOnes(t *testing.T) {
	view := configuredRegistry(t).ForOrganization("acme", nil)

	_, err := view.Lookup("acme-only")
	assert.NoError(t, err, "an allowlisted installation backend is still visible")

	assert.Equal(t, TypeDatabase, view.Default().Name)
}

func TestDeclarableTypes_OffersOnlyWhatAnOrganizationMayDeclare(t *testing.T) {
	types := configuredRegistry(t).DeclarableTypes()

	assert.Equal(t, []string{"both-ways", "kubernetes", "vault"}, types,
		"alphabetical, and without the type only Launchbay itself can reach")
}
