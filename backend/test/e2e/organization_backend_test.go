package e2e

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"launchbay/internal/dto"
	"launchbay/internal/secretref"
	"launchbay/internal/secrets"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// declareBackend is what an organization does in Administration: a name and a
// type, and nothing else, because its own backends are always decentralized.
func declareBackend(t *testing.T, fixture *secretFixture, name, backendType string) *httptest.ResponseRecorder {
	t.Helper()
	return fixture.do(t, http.MethodPost, fixture.backendsPath, dto.CreateOrganizationBackendRequestModel{
		Name: name, Type: backendType, Description: "declared by a test",
	})
}

func decodeBackend(t *testing.T, recorder *httptest.ResponseRecorder) dto.SecretBackendResponseModel {
	t.Helper()
	var out dto.SecretBackendResponseModel
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &out))
	return out
}

func backendByName(t *testing.T, fixture *secretFixture, name string) (dto.SecretBackendResponseModel, bool) {
	t.Helper()
	for _, backend := range listBackends(t, fixture) {
		if backend.Name == name {
			return backend, true
		}
	}
	return dto.SecretBackendResponseModel{}, false
}

func TestOrganizationBackends_DeclaredBackendJoinsTheListing(t *testing.T) {
	fixture, _, cleanup := setupBackendFixture(t)
	defer cleanup()

	recorder := declareBackend(t, fixture, "team-vault", "verifiable-store")
	require.Equal(t, http.StatusCreated, recorder.Code, recorder.Body.String())

	created := decodeBackend(t, recorder)
	assert.Equal(t, "team-vault", created.Name)
	assert.True(t, created.OwnedByOrganization)
	assert.NotEmpty(t, created.ID, "the organization's own backend is addressable, so it can be deleted")

	// Decentralized whatever the type would allow: the type is writable and
	// verifiable, and neither is offered, because Launchbay never opens this.
	assert.False(t, created.Centralized)
	assert.False(t, created.CanCreate)
	assert.False(t, created.CanVerify)

	listed, found := backendByName(t, fixture, "team-vault")
	require.True(t, found, "a declared backend is offered alongside the installation's")
	assert.True(t, listed.OwnedByOrganization)

	installation, found := backendByName(t, fixture, "central")
	require.True(t, found)
	assert.False(t, installation.OwnedByOrganization, "the operator's backend is not the organization's to delete")
	assert.Empty(t, installation.ID)
}

func TestOrganizationBackends_AlwaysCentralizedTypeIsRefused(t *testing.T) {
	fixture, _, cleanup := setupBackendFixture(t)
	defer cleanup()

	recorder := declareBackend(t, fixture, "own-database", "database")
	require.Equal(t, http.StatusBadRequest, recorder.Code, recorder.Body.String())
	assert.Contains(t, recorder.Body.String(), "only Launchbay itself can reach",
		"the refusal says why, rather than just refusing")

	_, found := backendByName(t, fixture, "own-database")
	assert.False(t, found, "a refused declaration is not stored")
}

func TestOrganizationBackends_UnknownTypeIsRefused(t *testing.T) {
	fixture, _, cleanup := setupBackendFixture(t)
	defer cleanup()

	recorder := declareBackend(t, fixture, "guesswork", "not-a-type")
	require.Equal(t, http.StatusBadRequest, recorder.Code, recorder.Body.String())
	assert.Contains(t, recorder.Body.String(), "not-a-type")
}

func TestOrganizationBackends_CollidingNameIsRefused(t *testing.T) {
	fixture, _, cleanup := setupBackendFixture(t)
	defer cleanup()

	t.Run("with an installation backend", func(t *testing.T) {
		recorder := declareBackend(t, fixture, "central", "verifiable-store")
		require.Equal(t, http.StatusBadRequest, recorder.Code, recorder.Body.String())
		assert.Contains(t, recorder.Body.String(), "central")
	})

	t.Run("with one of its own", func(t *testing.T) {
		require.Equal(t, http.StatusCreated, declareBackend(t, fixture, "team-vault", "satellite-only").Code)

		recorder := declareBackend(t, fixture, "team-vault", "satellite-only")
		require.Equal(t, http.StatusBadRequest, recorder.Code, recorder.Body.String())
		// Whose name it already is decides what can be done about it, so the
		// two collisions do not share a sentence.
		assert.Contains(t, recorder.Body.String(), "this organization already has")
	})

	// The prefix is the real constraint: a satellite reads a backend from
	// settings named after it, and these two names would name the same settings.
	t.Run("after the environment-prefix transformation", func(t *testing.T) {
		recorder := declareBackend(t, fixture, "team_vault", "satellite-only")
		require.Equal(t, http.StatusBadRequest, recorder.Code, recorder.Body.String())
		assert.Contains(t, recorder.Body.String(), "TEAM_VAULT")
	})
}

func TestOrganizationBackends_SecretRegistersAgainstItAndDeletionWarns(t *testing.T) {
	fixture, _, cleanup := setupBackendFixture(t)
	defer cleanup()

	created := decodeBackend(t, declareBackend(t, fixture, "team-vault", "satellite-only"))

	recorder := fixture.create(t, dto.CreateSecretRequestModel{
		Name: "DB_PASSWORD", Backend: "team-vault", BackendKey: "secret/data/db#password",
	})
	require.Equal(t, http.StatusCreated, recorder.Code, recorder.Body.String())
	secret := decodeSecret(t, recorder)
	assert.Equal(t, "team-vault", secret.Backend)
	assert.False(t, secret.Managed, "a decentralized backend holds the value, not Launchbay")

	// The warning the delete confirmation shows.
	path := fmt.Sprintf("%s/%s/secrets", fixture.backendsPath, created.ID)
	recorder = fixture.do(t, http.MethodGet, path, nil)
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())

	var pointing []dto.SecretListResponseModel
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &pointing))
	require.Len(t, pointing, 1)
	assert.Equal(t, "DB_PASSWORD", pointing[0].Name)

	recorder = fixture.do(t, http.MethodDelete, fixture.backendsPath+"/"+created.ID, nil)
	require.Equal(t, http.StatusNoContent, recorder.Code, recorder.Body.String())

	_, found := backendByName(t, fixture, "team-vault")
	assert.False(t, found)

	// The secret survives: deleting Launchbay's record of a store is not a
	// reason to delete its record of what lives there.
	recorder = fixture.do(t, http.MethodGet, fixture.collection, nil)
	require.Equal(t, http.StatusOK, recorder.Code)
	assert.Contains(t, recorder.Body.String(), "DB_PASSWORD")
}

func TestOrganizationBackends_OneOrganizationCannotSeeOrDeleteAnothers(t *testing.T) {
	fixture, _, cleanup := setupBackendFixture(t)
	defer cleanup()

	other, err := fixture.client.Organization.Create().
		SetPublicID(uuid.New()).
		SetName("other-org").
		SetDisplayName("Other Organization").
		Save(context.Background())
	require.NoError(t, err)

	otherPath := fmt.Sprintf("/api/v1/organizations/%s/secret-backends", other.PublicID)
	recorder := fixture.do(t, http.MethodPost, otherPath, dto.CreateOrganizationBackendRequestModel{
		Name: "their-vault", Type: "satellite-only",
	})
	require.Equal(t, http.StatusCreated, recorder.Code, recorder.Body.String())
	theirs := decodeBackend(t, recorder)

	_, found := backendByName(t, fixture, "their-vault")
	assert.False(t, found, "another organization's backend is not offered here")

	// Addressed through the wrong organization it does not exist, rather than
	// existing and being forbidden.
	recorder = fixture.do(t, http.MethodDelete, fixture.backendsPath+"/"+theirs.ID, nil)
	assert.Equal(t, http.StatusNotFound, recorder.Code, recorder.Body.String())

	recorder = fixture.do(t, http.MethodGet, otherPath, nil)
	require.Equal(t, http.StatusOK, recorder.Code)
	assert.Contains(t, recorder.Body.String(), "their-vault", "but it is still there for its owner")
}

func TestOrganizationBackends_DeclarableTypesExcludeTheOnesOnlyLaunchbayReaches(t *testing.T) {
	fixture, _, cleanup := setupBackendFixture(t)
	defer cleanup()

	recorder := fixture.do(t, http.MethodGet,
		fmt.Sprintf("/api/v1/organizations/%s/secret-backend-types", fixture.org.PublicID), nil)
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())

	var types []dto.SecretBackendTypeResponseModel
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &types))

	offered := map[string]bool{}
	for _, available := range types {
		offered[available.Type] = true
	}
	assert.True(t, offered["satellite-only"], "a type a satellite resolves is declarable")
	assert.True(t, offered["verifiable-store"], "and so is one that could be centralized, as a decentralized instance")
	assert.False(t, offered["database"], "the built-in is not, so the form cannot offer what creation refuses")
}

// TestOrganizationBackends_TypesCarryTheSatelliteSettingsTheyNeed is what the
// create form prints: declaring a backend does nothing to a satellite, so the
// form has to say what the person declaring it now has to go and set.
func TestOrganizationBackends_TypesCarryTheSatelliteSettingsTheyNeed(t *testing.T) {
	fixture, _, cleanup := setupBackendFixture(t)
	defer cleanup()

	recorder := fixture.do(t, http.MethodGet,
		fmt.Sprintf("/api/v1/organizations/%s/secret-backend-types", fixture.org.PublicID), nil)
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())

	var types []dto.SecretBackendTypeResponseModel
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &types))

	byType := map[string][]dto.SatelliteSettingResponseModel{}
	for _, available := range types {
		byType[available.Type] = available.SatelliteSettings
	}

	vault := byType[secretref.VaultBackendType]
	require.NotEmpty(t, vault, "a Vault backend is unreachable without settings, so the form must say which")

	settings := map[string]dto.SatelliteSettingResponseModel{}
	for _, setting := range vault {
		settings[setting.Name] = setting
	}

	// The prefix is a placeholder: the form shows these before the backend it
	// is describing has a name to build on.
	addr, found := settings["SATELLITE_{prefix}_VAULT_ADDR"]
	require.True(t, found, "got %v", settings)
	assert.True(t, addr.Required)
	assert.Empty(t, addr.DefaultValue, "a required setting has nothing to fall back to")
	assert.NotEmpty(t, addr.Description, "the name alone does not say what to put in it")

	mount, found := settings["SATELLITE_{prefix}_VAULT_AUTH_MOUNT"]
	require.True(t, found)
	assert.False(t, mount.Required)
	assert.Equal(t, "kubernetes", mount.DefaultValue, "an optional setting says what it falls back to")

	assert.Empty(t, byType[secretref.KubernetesBackendType],
		"a satellite reads a Kubernetes Secret from the cluster it already runs in, so there is nothing to set")
}

// TestOrganizationBackends_ListingCarriesResolvedSatelliteSettings is the same
// information once the backend exists, with its own prefix applied. It is
// resolved by the server so a listing carries the variables a satellite actually
// reads rather than a rule for building them.
func TestOrganizationBackends_ListingCarriesResolvedSatelliteSettings(t *testing.T) {
	fixture, _, cleanup := setupBackendFixture(t)
	defer cleanup()

	require.Equal(t, http.StatusCreated,
		declareBackend(t, fixture, "team-vault", secretref.VaultBackendType).Code)

	declared, found := backendByName(t, fixture, "team-vault")
	require.True(t, found)
	named := map[string]bool{}
	for _, setting := range declared.SatelliteSettings {
		named[setting.Name] = true
	}
	assert.True(t, named["SATELLITE_TEAM_VAULT_VAULT_ADDR"],
		"the hyphen became an underscore, as the prefix rule says; got %v", named)
	assert.True(t, named["SATELLITE_TEAM_VAULT_VAULT_ROLE"])
	assert.NotContains(t, named, "SATELLITE_{prefix}_VAULT_ADDR",
		"a backend that exists has a prefix, so nothing is left to substitute")

	database, found := backendByName(t, fixture, "database")
	require.True(t, found)
	assert.Empty(t, database.SatelliteSettings, "no satellite ever reads the built-in backend")
}

// TestOrganizationBackends_ABadRowIsSetAsideNotFatal covers the reason
// organization backends are merged at lookup rather than at startup, and the
// reason a bad row is set aside rather than failing the merge.
//
// The configured registry is built once when the process starts and is fatal
// on error, which is right for an operator's own configuration. An
// organization's rows arrive while the process is already serving. A row that
// has since become invalid — here, because the operator configured an
// installation backend of the same name — must not take down the listing, the
// one place the organization can delete it from.
func TestOrganizationBackends_ABadRowIsSetAsideNotFatal(t *testing.T) {
	fixture, _, cleanup := setupBackendFixture(t)
	defer cleanup()

	require.Equal(t, http.StatusCreated, declareBackend(t, fixture, "team-vault", "satellite-only").Code)
	require.Equal(t, http.StatusCreated, declareBackend(t, fixture, "other-vault", "satellite-only").Code)

	store := newRecordingBackend()
	instances := append(backendInstances(), secrets.InstanceConfig{Name: "team-vault", Type: "satellite-only"})
	restarted, done := setupSecretFixtureOnClient(
		t, fixture.client, fixture.org, fixture.appGroup, fixture.app,
		backendCatalogue(store), instances)
	defer done()

	// The process came up, and so did the listing.
	listed := map[string]dto.SecretBackendResponseModel{}
	for _, backend := range listBackends(t, restarted) {
		listed[backend.Name] = backend
	}

	broken, found := listed["team-vault"]
	require.True(t, found, "the row is still listed, because deleting it is the only fix")
	assert.NotEmpty(t, broken.UnusableReason, "and the listing says why it cannot be used")
	assert.NotEmpty(t, broken.ID, "and it is still addressable for deletion")

	assert.Empty(t, listed["other-vault"].UnusableReason, "one bad row does not take the others with it")
	assert.Empty(t, listed["database"].UnusableReason, "nor the installation's")

	// And the fix works.
	recorder := restarted.do(t, http.MethodDelete, restarted.backendsPath+"/"+broken.ID, nil)
	require.Equal(t, http.StatusNoContent, recorder.Code, recorder.Body.String())
}

// TestOrganizationBackends_SecretInOneResolvesOnTheSatellite is the control-plane
// half of resolution: the token minted for a deploy names this backend, and
// asking Launchbay for its value is refused, because only the satellite can read
// a store Launchbay was never given access to.
func TestOrganizationBackends_SecretInOneResolvesOnTheSatellite(t *testing.T) {
	store := newRecordingBackend()
	fixture, cleanup := setupPullFixture(t, backendCatalogue(store), nil)
	defer cleanup()
	ctx := context.Background()

	// Declared the way Administration declares one.
	recorder := fixture.do(t, http.MethodPost, fixture.backendsPath, dto.CreateOrganizationBackendRequestModel{
		Name: "team-vault", Type: "satellite-only",
	})
	require.Equal(t, http.StatusCreated, recorder.Code, recorder.Body.String())

	token, err := secretref.NewToken()
	require.NoError(t, err)
	tokens := fixture.job.SecretTokens
	tokens[token] = secretref.TokenRef{
		Backend: "team-vault", BackendType: "satellite-only",
		BackendKey: "ns/name/key", SecretName: "CLUSTER_KEY", Scope: "organization",
	}
	_, err = fixture.client.SatelliteJob.UpdateOneID(fixture.job.ID).SetSecretTokens(tokens).Save(ctx)
	require.NoError(t, err)

	recorder = fixture.pull(t, *fixture.job.JobToken, token)
	require.Equal(t, http.StatusForbidden, recorder.Code, recorder.Body.String())
	assert.Contains(t, recorder.Body.String(), "only the satellite can reach",
		"the backend is found — it is reachable only by the satellite, not unknown")
	assert.Contains(t, recorder.Body.String(), "CLUSTER_KEY")
	assert.NotContains(t, recorder.Body.String(), "ns/name/key", "the refusal names the secret, not its key")
}

// TestOrganizationBackends_AStdlibStepCannotReferenceOne is the other side of
// the same boundary: a step that runs inside Launchbay cannot reference a
// secret only a satellite can read, and the save-time rule has to see the
// organization's own backends to say so.
func TestOrganizationBackends_AStdlibStepCannotReferenceOne(t *testing.T) {
	store := newRecordingBackend()
	fixture, cleanup := setupSaveFixture(t, backendCatalogue(store), nil)
	defer cleanup()

	recorder := fixture.do(t, http.MethodPost, fixture.backendsPath, dto.CreateOrganizationBackendRequestModel{
		Name: "team-vault", Type: "satellite-only",
	})
	require.Equal(t, http.StatusCreated, recorder.Code, recorder.Body.String())

	require.Equal(t, http.StatusCreated, fixture.create(t, dto.CreateSecretRequestModel{
		Name: "CLUSTER_KEY", Backend: "team-vault", BackendKey: "ns/name/key",
	}).Code)

	t.Run("in a stdlib step it is refused", func(t *testing.T) {
		recorder := fixture.save(t, logStep("key is {{ secrets.CLUSTER_KEY }}"))
		require.Equal(t, http.StatusBadRequest, recorder.Code, recorder.Body.String())
		assert.Contains(t, recorder.Body.String(), "CLUSTER_KEY")
		assert.Contains(t, recorder.Body.String(), "runs in Launchbay")
	})

	t.Run("in a satellite step it is fine", func(t *testing.T) {
		recorder := fixture.save(t, dockerStep(map[string]interface{}{"url": "{{ secrets.CLUSTER_KEY }}"}))
		assert.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	})
}
