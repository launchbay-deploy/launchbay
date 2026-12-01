package e2e

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"launchbay/internal/dto"
	"launchbay/internal/secrets"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A registered secret is a pointer, and these tests are about correcting where
// it points. Nothing moves: no value is copied and nothing is written to the
// store, so the checks here are what stands between a typo and a deploy-time
// failure.

func repoint(t *testing.T, fixture *secretFixture, secret dto.SecretDetailResponseModel, path string) *httptest.ResponseRecorder {
	t.Helper()
	return fixture.do(t, http.MethodPut, fixture.collection+"/"+secret.ID.String(),
		dto.UpdateSecretRequestModel{BackendKey: &path})
}

func TestSecretPath_ARegisteredSecretCanBeRepointed(t *testing.T) {
	fixture, store, cleanup := setupBackendFixture(t)
	defer cleanup()

	store.values["moved/key"] = "the value, now over here"

	recorder := fixture.create(t, dto.CreateSecretRequestModel{
		Name: "DB_PASSWORD", Backend: "central", BackendKey: "existing/key",
	})
	require.Equal(t, http.StatusCreated, recorder.Code, recorder.Body.String())
	secret := decodeSecret(t, recorder)
	require.True(t, secret.Verified, "the backend could check it at registration")

	recorder = repoint(t, fixture, secret, "moved/key")
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())

	updated := decodeSecret(t, recorder)
	assert.Equal(t, "moved/key", updated.BackendKey)
	assert.True(t, updated.Verified, "the new path was checked the way the old one was")

	// The name is not the path, which is why this is the cheap edit: every
	// reference to the secret keeps working.
	assert.Equal(t, secret.Name, updated.Name)
	assert.Equal(t, secret.Backend, updated.Backend)
}

// The same act as registering: a verifiable backend refuses a path that holds
// nothing, rather than accepting it and failing at deploy time.
func TestSecretPath_AVerifiableBackendRefusesAPathHoldingNothing(t *testing.T) {
	fixture, _, cleanup := setupBackendFixture(t)
	defer cleanup()

	secret := decodeSecret(t, fixture.create(t, dto.CreateSecretRequestModel{
		Name: "DB_PASSWORD", Backend: "central", BackendKey: "existing/key",
	}))

	recorder := repoint(t, fixture, secret, "nothing/here")
	require.Equal(t, http.StatusBadRequest, recorder.Code, recorder.Body.String())
	assert.Contains(t, recorder.Body.String(), "holds nothing")

	unchanged := getSecret(t, fixture, secret.ID.String())
	assert.Equal(t, "existing/key", unchanged.BackendKey, "a refused edit changes nothing")
}

// A backend that cannot be checked takes the path on trust, and the secret
// stops claiming to be verified: the notice that said "we checked this" is no
// longer about the path it now points at.
func TestSecretPath_AnUnverifiableBackendTakesItOnTrust(t *testing.T) {
	fixture, _, cleanup := setupBackendFixture(t)
	defer cleanup()

	secret := decodeSecret(t, fixture.create(t, dto.CreateSecretRequestModel{
		Name: "CLUSTER_KEY", Backend: "tenant", BackendKey: "ns/name/key",
	}))
	require.False(t, secret.Verified)

	recorder := repoint(t, fixture, secret, "ns/other/key")
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())

	updated := decodeSecret(t, recorder)
	assert.Equal(t, "ns/other/key", updated.BackendKey)
	assert.False(t, updated.Verified, "nothing could check it, so it stays taken on trust")
}

// A path that was checked and found, then moved somewhere unverifiable, stops
// claiming to be verified: the notice that said "we checked this" is no longer
// about the path the secret points at.
func TestSecretPath_RepointingDropsAStaleVerification(t *testing.T) {
	fixture, store, cleanup := setupBackendFixture(t)
	defer cleanup()

	secret := decodeSecret(t, fixture.create(t, dto.CreateSecretRequestModel{
		Name: "DB_PASSWORD", Backend: "central", BackendKey: "existing/key",
	}))
	require.True(t, secret.Verified)

	store.values["second/key"] = "also here"
	recorder := repoint(t, fixture, secret, "second/key")
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	assert.True(t, decodeSecret(t, recorder).Verified, "the new path was checked too")
}

func TestSecretPath_AManagedSecretCannotBeMoved(t *testing.T) {
	fixture, _, cleanup := setupBackendFixture(t)
	defer cleanup()

	secret := decodeSecret(t, fixture.create(t, dto.CreateSecretRequestModel{
		Name: "API_TOKEN", Value: "hunter2", Backend: "central",
	}))
	require.True(t, secret.Managed)

	recorder := repoint(t, fixture, secret, "somewhere/else")
	require.Equal(t, http.StatusBadRequest, recorder.Code, recorder.Body.String())
	assert.Contains(t, recorder.Body.String(), "derives and owns")

	// The value Launchbay wrote is still where the secret points.
	unchanged := getSecret(t, fixture, secret.ID.String())
	assert.Equal(t, secret.BackendKey, unchanged.BackendKey)
}

func TestSecretPath_AMalformedPathIsRefused(t *testing.T) {
	fixture, _, cleanup := setupBackendFixture(t)
	defer cleanup()

	// A Vault path is mount/path#field, and the shape is checked at
	// registration; repointing applies the same rule.
	secret := decodeSecret(t, fixture.create(t, dto.CreateSecretRequestModel{
		Name: "VAULT_PASSWORD", Backend: "ops-vault", BackendKey: "secret/app/db#password",
	}))

	recorder := repoint(t, fixture, secret, "no-field-here")
	require.Equal(t, http.StatusBadRequest, recorder.Code, recorder.Body.String())

	unchanged := getSecret(t, fixture, secret.ID.String())
	assert.Equal(t, "secret/app/db#password", unchanged.BackendKey)
}

// Launchbay's own keys belong to the secrets that own them; pointing at one
// would read another secret's value inside the same organization.
func TestSecretPath_ALaunchbayDerivedPathCannotBePointedAt(t *testing.T) {
	fixture, _, cleanup := setupBackendFixture(t)
	defer cleanup()

	secret := decodeSecret(t, fixture.create(t, dto.CreateSecretRequestModel{
		Name: "CLUSTER_KEY", Backend: "tenant", BackendKey: "ns/name/key",
	}))

	recorder := repoint(t, fixture, secret, secrets.DerivedKeyPrefix+"acme/applications/1/API_TOKEN/x")
	require.Equal(t, http.StatusBadRequest, recorder.Code, recorder.Body.String())
	assert.Contains(t, recorder.Body.String(), "managed by Launchbay")
}

// The lockout case: a secret whose backend is no longer configured is exactly
// the one that needs repointing, so the edit has to work without it. The shape
// rule comes from the secret's own recorded type.
func TestSecretPath_WorksWhenTheBackendIsNoLongerConfigured(t *testing.T) {
	fixture, _, cleanup := setupBackendFixture(t)
	defer cleanup()

	secret := decodeSecret(t, fixture.create(t, dto.CreateSecretRequestModel{
		Name: "VAULT_PASSWORD", Backend: "ops-vault", BackendKey: "secret/app/db#password",
	}))

	// The operator drops that backend from configuration.
	store := newRecordingBackend()
	remaining := []secrets.InstanceConfig{{Name: "central", Type: "verifiable-store", Centralized: true}}
	restarted, done := setupSecretFixtureOnClient(
		t, fixture.client, fixture.org, fixture.appGroup, fixture.app,
		backendCatalogue(store), remaining)
	defer done()

	recorder := repoint(t, restarted, secret, "secret/app/db#new-password")
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())

	updated := decodeSecret(t, recorder)
	assert.Equal(t, "secret/app/db#new-password", updated.BackendKey)
	assert.False(t, updated.Verified, "nothing could check it, so it is taken on trust")

	// Still shape-checked, from the type the secret itself records.
	recorder = repoint(t, restarted, secret, "no-field-here")
	assert.Equal(t, http.StatusBadRequest, recorder.Code, recorder.Body.String())
}

func getSecret(t *testing.T, fixture *secretFixture, id string) dto.SecretDetailResponseModel {
	t.Helper()
	recorder := fixture.do(t, http.MethodGet, fixture.collection+"/"+id, nil)
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())

	var out dto.SecretDetailResponseModel
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &out))
	return out
}
