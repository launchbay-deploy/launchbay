package e2e

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"launchbay/internal/dto"
	"launchbay/internal/secretref"
	"launchbay/internal/secrets"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// recordingBackend is a backend an operator might configure: it holds whatever
// was registered into it, so a test can register a key that exists and one
// that does not.
type recordingBackend struct {
	values map[string]string
}

func newRecordingBackend() *recordingBackend {
	return &recordingBackend{values: map[string]string{"existing/key": "already there"}}
}

func (b *recordingBackend) Write(_ context.Context, _ int, key, value string) error {
	b.values[key] = value
	return nil
}

func (b *recordingBackend) Read(_ context.Context, _ int, key string) (string, error) {
	value, ok := b.values[key]
	if !ok {
		return "", secrets.ErrValueNotFound
	}
	return value, nil
}

func (b *recordingBackend) Exists(_ context.Context, _ int, key string) (bool, error) {
	_, ok := b.values[key]
	return ok, nil
}

func (b *recordingBackend) Delete(_ context.Context, _ int, key string) error {
	delete(b.values, key)
	return nil
}

// backendCatalogue is the set of types these tests configure alongside the
// built-in one, covering every combination that changes what a user may do.
func backendCatalogue(store *recordingBackend) map[string]secrets.TypeDefinition {
	return map[string]secrets.TypeDefinition{
		"verifiable-store": {
			Capabilities: secrets.Capabilities{Writable: true, Verifiable: true},
			Open:         func(map[string]string) (secrets.Backend, error) { return store, nil },
		},
		"blind-store": {
			Capabilities: secrets.Capabilities{Writable: true, Verifiable: false},
			Open:         func(map[string]string) (secrets.Backend, error) { return store, nil },
		},
		"read-only-store": {
			Capabilities: secrets.Capabilities{Writable: false, Verifiable: true},
			Open:         func(map[string]string) (secrets.Backend, error) { return store, nil },
		},
		"satellite-only": {
			Capabilities:        secrets.Capabilities{Writable: false, Verifiable: false},
			AlwaysDecentralized: true,
		},
	}
}

func backendInstances() []secrets.InstanceConfig {
	return []secrets.InstanceConfig{
		{Name: "central", Type: "verifiable-store", Centralized: true},
		{Name: "blind", Type: "blind-store", Centralized: true},
		{Name: "read-only", Type: "read-only-store", Centralized: true},
		{Name: "tenant", Type: "satellite-only"},
		// The same writable type as "central", but reachable only by a satellite:
		// this is what isolates the centralized half of the create rule.
		{Name: "tenant-writable", Type: "verifiable-store"},
		{Name: "acme-only", Type: "verifiable-store", Centralized: true, Organizations: []string{"acme"}},
		// A real type, for the tests that care about a path's shape rather
		// than about capabilities. Not called "team-vault": that is the name
		// the organization-backend tests declare for themselves, and an
		// installation backend of the same name would collide with it.
		{Name: "ops-vault", Type: secretref.VaultBackendType},
	}
}

func setupBackendFixture(t *testing.T) (*secretFixture, *recordingBackend, func()) {
	t.Helper()
	store := newRecordingBackend()
	fixture, cleanup := setupSecretFixtureWithBackends(t, envDimensions(), backendCatalogue(store), backendInstances())
	return fixture, store, cleanup
}

func listBackends(t *testing.T, fixture *secretFixture) []dto.SecretBackendResponseModel {
	t.Helper()
	recorder := fixture.do(t, http.MethodGet, fixture.backendsPath, nil)
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())

	var out []dto.SecretBackendResponseModel
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &out))
	return out
}

func TestSecretBackends_BuiltInIsAlwaysAvailable(t *testing.T) {
	fixture, cleanup := setupSecretFixture(t, envDimensions())
	defer cleanup()

	backends := listBackends(t, fixture)
	require.Len(t, backends, 1, "an installation with no backend configuration still has one")

	database := backends[0]
	assert.Equal(t, "database", database.Name)
	assert.True(t, database.Centralized)
	assert.True(t, database.Writable)
	assert.True(t, database.Verifiable)
	assert.True(t, database.CanCreate)
	assert.True(t, database.CanVerify)
}

func TestSecretBackends_ListingReportsCapabilities(t *testing.T) {
	fixture, _, cleanup := setupBackendFixture(t)
	defer cleanup()

	byName := map[string]dto.SecretBackendResponseModel{}
	for _, backend := range listBackends(t, fixture) {
		byName[backend.Name] = backend
	}

	cases := []struct {
		name                              string
		centralized, writable, verifiable bool
		canCreate, canVerify              bool
	}{
		{name: "database", centralized: true, writable: true, verifiable: true, canCreate: true, canVerify: true},
		{name: "central", centralized: true, writable: true, verifiable: true, canCreate: true, canVerify: true},
		{name: "blind", centralized: true, writable: true, verifiable: false, canCreate: true, canVerify: false},
		{name: "read-only", centralized: true, writable: false, verifiable: true, canCreate: false, canVerify: true},
		{name: "tenant", centralized: false, writable: false, verifiable: false, canCreate: false, canVerify: false},
		{name: "tenant-writable", centralized: false, writable: true, verifiable: true, canCreate: false, canVerify: false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			backend, ok := byName[tc.name]
			require.True(t, ok, "backend %q should be listed", tc.name)

			assert.Equal(t, tc.centralized, backend.Centralized)
			assert.Equal(t, tc.writable, backend.Writable)
			assert.Equal(t, tc.verifiable, backend.Verifiable)
			assert.Equal(t, tc.canCreate, backend.CanCreate)
			assert.Equal(t, tc.canVerify, backend.CanVerify)
		})
	}
}

// TestSecretBackends_AllowlistHidesABackend covers the flag a hosted operator
// needs to withhold a shared store from some tenants. The fixture's
// organization is not "acme".
func TestSecretBackends_AllowlistHidesABackend(t *testing.T) {
	fixture, _, cleanup := setupBackendFixture(t)
	defer cleanup()

	for _, backend := range listBackends(t, fixture) {
		assert.NotEqual(t, "acme-only", backend.Name, "a backend allowlisted elsewhere must not be offered here")
	}

	recorder := fixture.create(t, dto.CreateSecretRequestModel{
		Name: "DB_PASSWORD", Value: "v", Backend: "acme-only",
	})
	require.Equal(t, http.StatusBadRequest, recorder.Code, recorder.Body.String())
	assert.Contains(t, recorder.Body.String(), "acme-only")
}

func TestSecretBackends_CreateWithAValueNeedsAWritableCentralizedBackend(t *testing.T) {
	fixture, store, cleanup := setupBackendFixture(t)
	defer cleanup()

	t.Run("writable and centralized accepts a value", func(t *testing.T) {
		recorder := fixture.create(t, dto.CreateSecretRequestModel{
			Name: "API_TOKEN", Value: "hunter2", Backend: "central",
		})
		require.Equal(t, http.StatusCreated, recorder.Code, recorder.Body.String())

		secret := decodeSecret(t, recorder)
		assert.Equal(t, "central", secret.Backend)
		assert.True(t, secret.Managed)
		assert.True(t, secret.Verified)
		assert.Equal(t, "hunter2", store.values[secret.BackendKey], "the value reached the backend")
		assert.NotContains(t, recorder.Body.String(), "hunter2")
	})

	t.Run("a type that does not accept writes is refused", func(t *testing.T) {
		recorder := fixture.create(t, dto.CreateSecretRequestModel{
			Name: "A", Value: "hunter2", Backend: "read-only",
		})
		require.Equal(t, http.StatusBadRequest, recorder.Code)
		assert.Contains(t, recorder.Body.String(), "does not accept values",
			"the message says which half failed")
		assert.Contains(t, recorder.Body.String(), "register an existing path")
	})

	t.Run("a writable backend only the satellite can reach is refused", func(t *testing.T) {
		recorder := fixture.create(t, dto.CreateSecretRequestModel{
			Name: "B", Value: "hunter2", Backend: "tenant-writable",
		})
		require.Equal(t, http.StatusBadRequest, recorder.Code)
		assert.Contains(t, recorder.Body.String(), "only reachable by the satellite",
			"the message says which half failed")
	})
}

func TestSecretBackends_RegisterAnExistingKey(t *testing.T) {
	fixture, _, cleanup := setupBackendFixture(t)
	defer cleanup()

	recorder := fixture.create(t, dto.CreateSecretRequestModel{
		Name: "DB_PASSWORD", Backend: "central", BackendKey: "existing/key",
	})
	require.Equal(t, http.StatusCreated, recorder.Code, recorder.Body.String())

	secret := decodeSecret(t, recorder)
	assert.Equal(t, "central", secret.Backend)
	assert.Equal(t, "existing/key", secret.BackendKey, "the key is kept as given, not derived")
	assert.False(t, secret.Managed, "Launchbay did not write this value")
	assert.True(t, secret.Verified, "a verifiable backend confirmed the key holds something")
	assert.NotContains(t, recorder.Body.String(), "already there")
}

func TestSecretBackends_RegisteringAMissingKeyIsRejected(t *testing.T) {
	fixture, _, cleanup := setupBackendFixture(t)
	defer cleanup()

	recorder := fixture.create(t, dto.CreateSecretRequestModel{
		Name: "DB_PASSWORD", Backend: "central", BackendKey: "absent/key",
	})
	require.Equal(t, http.StatusBadRequest, recorder.Code, recorder.Body.String())
	assert.Contains(t, recorder.Body.String(), "absent/key")
}

// TestSecretBackends_RegisteringOnABlindBackendIsTakenOnTrust is the case a
// user needs to be told about: nothing checked the key, so a typo will only
// surface when a deploy tries to resolve it.
func TestSecretBackends_RegisteringOnABlindBackendIsTakenOnTrust(t *testing.T) {
	fixture, _, cleanup := setupBackendFixture(t)
	defer cleanup()

	recorder := fixture.create(t, dto.CreateSecretRequestModel{
		Name: "DB_PASSWORD", Backend: "blind", BackendKey: "who/knows",
	})
	require.Equal(t, http.StatusCreated, recorder.Code, recorder.Body.String())

	secret := decodeSecret(t, recorder)
	assert.False(t, secret.Managed)
	assert.False(t, secret.Verified, "the registration was taken on trust")
}

func TestSecretBackends_RegisteringOnAnSatelliteOnlyBackendIsTakenOnTrust(t *testing.T) {
	fixture, _, cleanup := setupBackendFixture(t)
	defer cleanup()

	recorder := fixture.create(t, dto.CreateSecretRequestModel{
		Name: "DB_PASSWORD", Backend: "tenant", BackendKey: "namespace/name/key",
	})
	require.Equal(t, http.StatusCreated, recorder.Code, recorder.Body.String())

	secret := decodeSecret(t, recorder)
	assert.Equal(t, "tenant", secret.Backend)
	assert.False(t, secret.Managed)
	assert.False(t, secret.Verified)
}

func TestSecretBackends_CreateNeedsExactlyOneOfValueAndKey(t *testing.T) {
	fixture, _, cleanup := setupBackendFixture(t)
	defer cleanup()

	t.Run("neither", func(t *testing.T) {
		recorder := fixture.create(t, dto.CreateSecretRequestModel{Name: "A", Backend: "central"})
		require.Equal(t, http.StatusBadRequest, recorder.Code, recorder.Body.String())
		assert.Contains(t, recorder.Body.String(), "either a value")
	})

	t.Run("both", func(t *testing.T) {
		recorder := fixture.create(t, dto.CreateSecretRequestModel{
			Name: "B", Backend: "central", Value: "v", BackendKey: "existing/key",
		})
		require.Equal(t, http.StatusBadRequest, recorder.Code, recorder.Body.String())
		assert.Contains(t, recorder.Body.String(), "not both")
	})
}

func TestSecretBackends_UnknownBackendIsRejected(t *testing.T) {
	fixture, _, cleanup := setupBackendFixture(t)
	defer cleanup()

	recorder := fixture.create(t, dto.CreateSecretRequestModel{
		Name: "A", Value: "v", Backend: "nowhere",
	})
	require.Equal(t, http.StatusBadRequest, recorder.Code)
	assert.Contains(t, recorder.Body.String(), "nowhere")
}

// TestSecretBackends_ARegisteredValueIsNotLaunchbaysToChange covers both ends
// of ownership: a key someone else manages is neither overwritten on update
// nor removed on delete.
func TestSecretBackends_ARegisteredValueIsNotLaunchbaysToChange(t *testing.T) {
	fixture, store, cleanup := setupBackendFixture(t)
	defer cleanup()

	created := fixture.create(t, dto.CreateSecretRequestModel{
		Name: "DB_PASSWORD", Backend: "central", BackendKey: "existing/key",
	})
	require.Equal(t, http.StatusCreated, created.Code, created.Body.String())
	secret := decodeSecret(t, created)

	replacement := "mine now"
	updated := fixture.do(t, http.MethodPut, fixture.collection+"/"+secret.ID.String(),
		dto.UpdateSecretRequestModel{Value: &replacement})
	require.Equal(t, http.StatusBadRequest, updated.Code, updated.Body.String())
	assert.Contains(t, updated.Body.String(), "does not own")
	assert.Equal(t, "already there", store.values["existing/key"], "the value is untouched")

	deleted := fixture.do(t, http.MethodDelete, fixture.collection+"/"+secret.ID.String(), nil)
	require.Equal(t, http.StatusNoContent, deleted.Code)
	assert.Equal(t, "already there", store.values["existing/key"],
		"deleting the secret must not delete a value Launchbay never wrote")
}

// TestSecretBackends_ACreatedValueIsRemovedWithItsSecret is the other half:
// what Launchbay wrote, Launchbay cleans up.
func TestSecretBackends_ACreatedValueIsRemovedWithItsSecret(t *testing.T) {
	fixture, store, cleanup := setupBackendFixture(t)
	defer cleanup()

	created := fixture.create(t, dto.CreateSecretRequestModel{
		Name: "DB_PASSWORD", Backend: "central", Value: "hunter2",
	})
	require.Equal(t, http.StatusCreated, created.Code, created.Body.String())
	secret := decodeSecret(t, created)
	require.Equal(t, "hunter2", store.values[secret.BackendKey])

	deleted := fixture.do(t, http.MethodDelete, fixture.collection+"/"+secret.ID.String(), nil)
	require.Equal(t, http.StatusNoContent, deleted.Code)

	_, present := store.values[secret.BackendKey]
	assert.False(t, present, "a value Launchbay wrote goes with the secret")
}

func TestSecretBackends_DefaultsToTheBuiltInBackend(t *testing.T) {
	fixture, _, cleanup := setupBackendFixture(t)
	defer cleanup()

	recorder := fixture.create(t, dto.CreateSecretRequestModel{Name: "DB_PASSWORD", Value: "hunter2"})
	require.Equal(t, http.StatusCreated, recorder.Code, recorder.Body.String())
	assert.Equal(t, "database", decodeSecret(t, recorder).Backend)
}

// TestSecretBackends_RegisteringAgainstTheBuiltInBackend covers the register
// path on the real database backend, not only a test type: the criterion names
// it, and it is the one backend every installation has.
func TestSecretBackends_RegisteringAgainstTheBuiltInBackend(t *testing.T) {
	fixture, cleanup := setupSecretFixture(t, envDimensions())
	defer cleanup()

	created := fixture.create(t, dto.CreateSecretRequestModel{Name: "OWNED", Value: "hunter2"})
	require.Equal(t, http.StatusCreated, created.Code, created.Body.String())

	t.Run("a key Launchbay derived cannot be registered", func(t *testing.T) {
		owner := decodeSecret(t, created)
		recorder := fixture.create(t, dto.CreateSecretRequestModel{
			Name: "STOLEN", BackendKey: owner.BackendKey,
		})
		require.Equal(t, http.StatusBadRequest, recorder.Code, recorder.Body.String())
		assert.Contains(t, recorder.Body.String(), "managed by Launchbay",
			"one secret must not be pointed at another's value")
	})

	t.Run("a key that holds nothing is rejected", func(t *testing.T) {
		recorder := fixture.create(t, dto.CreateSecretRequestModel{
			Name: "ABSENT", BackendKey: "operator/placed/nothing-here",
		})
		require.Equal(t, http.StatusBadRequest, recorder.Code, recorder.Body.String())
		assert.Contains(t, recorder.Body.String(), "operator/placed/nothing-here")
	})
}

// TestSecretBackends_ASecretSurvivesItsBackendBeingRemoved is the recovery
// path: an operator who drops a backend from configuration must not leave
// users with rows they can see but never delete.
func TestSecretBackends_ASecretSurvivesItsBackendBeingRemoved(t *testing.T) {
	store := newRecordingBackend()
	fixture, cleanup := setupSecretFixtureWithBackends(t, envDimensions(),
		backendCatalogue(store), []secrets.InstanceConfig{{Name: "central", Type: "verifiable-store", Centralized: true}})
	defer cleanup()

	created := fixture.create(t, dto.CreateSecretRequestModel{
		Name: "DB_PASSWORD", Value: "hunter2", Backend: "central",
	})
	require.Equal(t, http.StatusCreated, created.Code, created.Body.String())
	secret := decodeSecret(t, created)

	// The operator removes the backend: a new fixture over the same database,
	// configured with only the built-in one.
	reconfigured, cleanupAgain := setupSecretFixtureOnClient(t, fixture.client, fixture.org, fixture.appGroup, fixture.app, nil, nil)
	defer cleanupAgain()

	list := reconfigured.do(t, http.MethodGet, reconfigured.collection, nil)
	require.Equal(t, http.StatusOK, list.Code)
	assert.Contains(t, list.Body.String(), "DB_PASSWORD", "the secret is still visible")

	deleted := reconfigured.do(t, http.MethodDelete, reconfigured.collection+"/"+secret.ID.String(), nil)
	assert.Equal(t, http.StatusNoContent, deleted.Code,
		"and can still be removed, even though its backend is gone")
}

// TestSecretBackends_KubernetesIsRegisterOnlyAndKeyChecked covers the built-in
// decentralized type end to end: it cannot be created in, its key shape is
// checked at registration even though the value cannot be, and the control
// plane refuses to read it.
func TestSecretBackends_KubernetesIsRegisterOnlyAndKeyChecked(t *testing.T) {
	fixture, cleanup := setupSecretFixtureWithBackends(t, envDimensions(), nil,
		[]secrets.InstanceConfig{{Name: "cluster", Type: "kubernetes"}})
	defer cleanup()

	t.Run("it is offered as decentralized and read-only", func(t *testing.T) {
		var cluster dto.SecretBackendResponseModel
		for _, backend := range listBackends(t, fixture) {
			if backend.Name == "cluster" {
				cluster = backend
			}
		}
		require.Equal(t, "cluster", cluster.Name)
		assert.Equal(t, "kubernetes", cluster.Type)
		assert.False(t, cluster.Centralized)
		assert.False(t, cluster.Writable)
		assert.False(t, cluster.Verifiable)
		assert.False(t, cluster.CanCreate)
		assert.False(t, cluster.CanVerify)
	})

	t.Run("a value cannot be written to it", func(t *testing.T) {
		recorder := fixture.create(t, dto.CreateSecretRequestModel{
			Name: "CLUSTER_KEY", Backend: "cluster", Value: "hunter2",
		})
		require.Equal(t, http.StatusBadRequest, recorder.Code, recorder.Body.String())
		assert.Contains(t, recorder.Body.String(), "does not accept values")
	})

	t.Run("a malformed key is refused at registration", func(t *testing.T) {
		for _, key := range []string{"name", "ns/name", "ns/name/key/extra"} {
			recorder := fixture.create(t, dto.CreateSecretRequestModel{
				Name: "CLUSTER_KEY", Backend: "cluster", BackendKey: key,
			})
			require.Equal(t, http.StatusBadRequest, recorder.Code, recorder.Body.String())
			assert.Contains(t, recorder.Body.String(), "namespace/name/key")
		}
	})

	t.Run("a well-formed key registers, on trust", func(t *testing.T) {
		recorder := fixture.create(t, dto.CreateSecretRequestModel{
			Name: "CLUSTER_KEY", Backend: "cluster", BackendKey: "deploys/app-credentials/password",
		})
		require.Equal(t, http.StatusCreated, recorder.Code, recorder.Body.String())

		secret := decodeSecret(t, recorder)
		assert.False(t, secret.Managed)
		assert.False(t, secret.Verified, "Launchbay cannot look in the cluster to check")
		assert.Equal(t, "deploys/app-credentials/password", secret.BackendKey)
	})
}

// TestSecretBackends_VaultIsRegisterOnlyThoughTheTypeIsWritable covers the
// Vault type end to end. Vault can be written to and read back, so the type
// reports both capabilities; what refuses create and skips verification is
// that every instance is decentralized in this version, and only the satellite
// holds a Vault token.
func TestSecretBackends_VaultIsRegisterOnlyThoughTheTypeIsWritable(t *testing.T) {
	fixture, cleanup := setupSecretFixtureWithBackends(t, envDimensions(), nil,
		[]secrets.InstanceConfig{{Name: "team-vault", Type: "vault"}})
	defer cleanup()

	t.Run("the type is writable and verifiable, the instance is neither", func(t *testing.T) {
		var vault dto.SecretBackendResponseModel
		for _, backend := range listBackends(t, fixture) {
			if backend.Name == "team-vault" {
				vault = backend
			}
		}
		require.Equal(t, "team-vault", vault.Name)
		assert.Equal(t, "vault", vault.Type)
		assert.False(t, vault.Centralized)
		assert.True(t, vault.Writable, "Vault accepts writes in principle")
		assert.True(t, vault.Verifiable, "and a read would confirm a key exists")
		assert.False(t, vault.CanCreate, "but this instance is the satellite's to reach, not Launchbay's")
		assert.False(t, vault.CanVerify)
	})

	t.Run("a value cannot be written to it", func(t *testing.T) {
		recorder := fixture.create(t, dto.CreateSecretRequestModel{
			Name: "VAULT_PASSWORD", Backend: "team-vault", Value: "hunter2",
		})
		require.Equal(t, http.StatusBadRequest, recorder.Code, recorder.Body.String())
		assert.Contains(t, recorder.Body.String(), "only reachable by the satellite")
		assert.NotContains(t, recorder.Body.String(), "hunter2")
	})

	t.Run("a malformed key is refused at registration", func(t *testing.T) {
		for _, key := range []string{"secret/app/db", "secret#password", "#password", "secret/app#a/b"} {
			recorder := fixture.create(t, dto.CreateSecretRequestModel{
				Name: "VAULT_PASSWORD", Backend: "team-vault", BackendKey: key,
			})
			require.Equal(t, http.StatusBadRequest, recorder.Code, recorder.Body.String())
			assert.Contains(t, recorder.Body.String(), "mount/path#field")
		}
	})

	t.Run("a well-formed key registers, on trust", func(t *testing.T) {
		recorder := fixture.create(t, dto.CreateSecretRequestModel{
			Name: "VAULT_PASSWORD", Backend: "team-vault", BackendKey: "secret/app/db#password",
		})
		require.Equal(t, http.StatusCreated, recorder.Code, recorder.Body.String())

		secret := decodeSecret(t, recorder)
		assert.False(t, secret.Managed)
		assert.False(t, secret.Verified, "Launchbay holds no Vault token to check with")
		assert.Equal(t, "secret/app/db#password", secret.BackendKey)
	})
}
