package e2e

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"launchbay/ent"
	entsecret "launchbay/ent/secret"
	entsecretvalue "launchbay/ent/secretvalue"
	"launchbay/internal/dto"
	"launchbay/internal/handler"
	"launchbay/internal/repository"
	"launchbay/internal/secrets"
	"launchbay/internal/service"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humachi"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// secretFixture is an application with a dimension group, ready to hang
// secrets off, plus the router that serves them.
type secretFixture struct {
	router       http.Handler
	client       *ent.Client
	org          *ent.Organization
	app          *ent.Application
	appGroup     *ent.ApplicationGroup
	collection   string
	backendsPath string
	svc          service.SecretService
	backends     *secrets.Registry // what the worker would read secrets from
	keySpec      string            // base64 of the "v1" key, for rotation tests
}

func setupSecretFixture(t *testing.T, dimensions map[string][]string) (*secretFixture, func()) {
	t.Helper()
	return setupSecretFixtureWithBackends(t, dimensions, nil, nil)
}

// setupSecretFixtureWithBackends builds the fixture with extra backend types
// and instances, so a test can exercise capabilities the built-in backend does
// not have: not writable, not verifiable, or reachable only by a satellite.
func setupSecretFixtureWithBackends(
	t *testing.T,
	dimensions map[string][]string,
	extraTypes map[string]secrets.TypeDefinition,
	extraBackends []secrets.InstanceConfig,
) (*secretFixture, func()) {
	t.Helper()

	client, cleanup := SetupTestDB(t)
	ctx := context.Background()

	org := CreateTestOrganization(t, client)
	CreateTestUser(t, client, org)

	dimGroup, err := client.DimensionGroup.Create().
		SetPublicID(uuid.New()).
		SetName("dims").
		SetDescription("test dimensions").
		SetConfig(map[string]interface{}{"dimensions": dimensions}).
		SetOrganizationID(org.ID).
		Save(ctx)
	require.NoError(t, err)

	appGroup, err := client.ApplicationGroup.Create().
		SetPublicID(uuid.New()).
		SetName("Group").
		SetOrganizationID(org.ID).
		Save(ctx)
	require.NoError(t, err)

	app, err := client.Application.Create().
		SetPublicID(uuid.New()).
		SetName("App").
		SetApplicationgroupID(appGroup.ID).
		SetDimensiongroupID(dimGroup.ID).
		SetStepSequenceDefinition(map[string]interface{}{}).
		Save(ctx)
	require.NoError(t, err)

	key := make([]byte, 32)
	_, err = rand.Read(key)
	require.NoError(t, err)
	keySpec := base64.StdEncoding.EncodeToString(key)
	ring, err := secrets.NewKeyRing("v1:"+keySpec, "")
	require.NoError(t, err)

	orgRepo := repository.NewOrganizationRepository(client)
	backend := secrets.NewDatabaseBackend(repository.NewSecretValueRepository(client), ring)

	types := secrets.BuiltInTypes(backend)
	for name, definition := range extraTypes {
		types[name] = definition
	}
	registry, err := secrets.NewRegistry(types, extraBackends)
	require.NoError(t, err)

	secretService := service.NewSecretService(
		repository.NewSecretRepository(client),
		orgRepo,
		repository.NewOrganizationBackendRepository(client),
		repository.NewApplicationGroupRepository(client),
		repository.NewApplicationRepository(client),
		repository.NewDimensionGroupRepository(client),
		repository.NewSatelliteJobRepository(client),
		service.NewStepTypeRegistryService(repository.NewStepTypeRegistryRepository(client), orgRepo),
		registry,
	)

	router := chi.NewMux()
	router.Use(MockAuthMiddleware(t, client))
	api := humachi.New(router, huma.DefaultConfig("LaunchBay API", "0.0.1"))
	handler.NewSecretHandler(secretService).RegisterRoutes(huma.NewGroup(api, "/api/v1"))
	backendsPath := fmt.Sprintf("/api/v1/organizations/%s/secret-backends", org.PublicID)

	return &secretFixture{
		router:       router,
		client:       client,
		org:          org,
		app:          app,
		appGroup:     appGroup,
		svc:          secretService,
		backends:     registry,
		keySpec:      keySpec,
		backendsPath: backendsPath,
		collection: fmt.Sprintf("/api/v1/organizations/%s/application-groups/%s/applications/%s/secrets",
			org.PublicID, appGroup.PublicID, app.PublicID),
	}, cleanup
}

// setupSecretFixtureOnClient builds another router over an existing database
// and its entities, so a test can change the backend configuration and see
// what happens to secrets already stored.
func setupSecretFixtureOnClient(
	t *testing.T,
	client *ent.Client,
	org *ent.Organization,
	appGroup *ent.ApplicationGroup,
	app *ent.Application,
	extraTypes map[string]secrets.TypeDefinition,
	extraBackends []secrets.InstanceConfig,
) (*secretFixture, func()) {
	t.Helper()

	key := make([]byte, 32)
	_, err := rand.Read(key)
	require.NoError(t, err)
	ring, err := secrets.NewKeyRing("v1:"+base64.StdEncoding.EncodeToString(key), "")
	require.NoError(t, err)

	types := secrets.BuiltInTypes(secrets.NewDatabaseBackend(repository.NewSecretValueRepository(client), ring))
	for name, definition := range extraTypes {
		types[name] = definition
	}
	registry, err := secrets.NewRegistry(types, extraBackends)
	require.NoError(t, err)

	secretService := service.NewSecretService(
		repository.NewSecretRepository(client),
		repository.NewOrganizationRepository(client),
		repository.NewOrganizationBackendRepository(client),
		repository.NewApplicationGroupRepository(client),
		repository.NewApplicationRepository(client),
		repository.NewDimensionGroupRepository(client),
		repository.NewSatelliteJobRepository(client),
		service.NewStepTypeRegistryService(repository.NewStepTypeRegistryRepository(client), repository.NewOrganizationRepository(client)),
		registry,
	)

	router := chi.NewMux()
	router.Use(MockAuthMiddleware(t, client))
	api := humachi.New(router, huma.DefaultConfig("LaunchBay API", "0.0.1"))
	handler.NewSecretHandler(secretService).RegisterRoutes(huma.NewGroup(api, "/api/v1"))

	return &secretFixture{
		router:   router,
		client:   client,
		org:      org,
		app:      app,
		appGroup: appGroup,
		svc:      secretService,
		collection: fmt.Sprintf("/api/v1/organizations/%s/application-groups/%s/applications/%s/secrets",
			org.PublicID, appGroup.PublicID, app.PublicID),
		backendsPath: fmt.Sprintf("/api/v1/organizations/%s/secret-backends", org.PublicID),
	}, func() {}
}

func (f *secretFixture) do(t *testing.T, method, path string, body any) *httptest.ResponseRecorder {
	t.Helper()

	var reader *bytes.Reader
	if body != nil {
		encoded, err := json.Marshal(body)
		require.NoError(t, err)
		reader = bytes.NewReader(encoded)
	} else {
		reader = bytes.NewReader(nil)
	}

	req := httptest.NewRequest(method, path, reader)
	req.Header.Set("Content-Type", "application/json")
	if ifMatch := currentIfMatch(t, f.router, method, path); ifMatch != "" {
		req.Header.Set("If-Match", ifMatch)
	}
	recorder := httptest.NewRecorder()
	f.router.ServeHTTP(recorder, req)
	return recorder
}

func (f *secretFixture) create(t *testing.T, body dto.CreateSecretRequestModel) *httptest.ResponseRecorder {
	t.Helper()
	return f.do(t, http.MethodPost, f.collection, body)
}

func decodeSecret(t *testing.T, recorder *httptest.ResponseRecorder) dto.SecretDetailResponseModel {
	t.Helper()
	var out dto.SecretDetailResponseModel
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &out))
	return out
}

func envDimensions() map[string][]string {
	return map[string][]string{
		"environment": {"dev", "staging", "prod"},
		"region":      {"eu", "us"},
	}
}

func TestSecrets_CreateListGetUpdateDelete(t *testing.T) {
	fixture, cleanup := setupSecretFixture(t, envDimensions())
	defer cleanup()

	created := fixture.create(t, dto.CreateSecretRequestModel{
		Name:        "DB_PASSWORD",
		Description: "database password",
		Value:       "hunter2",
	})
	require.Equal(t, http.StatusCreated, created.Code, created.Body.String())

	secret := decodeSecret(t, created)
	assert.Equal(t, "DB_PASSWORD", secret.Name)
	assert.Equal(t, "database password", secret.Description)
	assert.Equal(t, "database", secret.Backend)
	assert.True(t, secret.Managed)
	var raw map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(created.Body.Bytes(), &raw))
	assert.NotContains(t, raw, "binding", "a secret has no dimension binding")
	assert.NotEmpty(t, secret.CreatedBy, "the acting user is recorded")
	assert.Contains(t, secret.BackendKey, "DB_PASSWORD", "the key says where the value lives")

	t.Run("no response ever carries the value", func(t *testing.T) {
		assert.NotContains(t, created.Body.String(), "hunter2")

		list := fixture.do(t, http.MethodGet, fixture.collection, nil)
		require.Equal(t, http.StatusOK, list.Code)
		assert.NotContains(t, list.Body.String(), "hunter2")
		assert.Contains(t, list.Body.String(), "DB_PASSWORD")

		detail := fixture.do(t, http.MethodGet, fixture.collection+"/"+secret.ID.String(), nil)
		require.Equal(t, http.StatusOK, detail.Code)
		assert.NotContains(t, detail.Body.String(), "hunter2")
	})

	t.Run("update changes the description", func(t *testing.T) {
		description := "the production database password"
		updated := fixture.do(t, http.MethodPut, fixture.collection+"/"+secret.ID.String(), dto.UpdateSecretRequestModel{
			Description: &description,
		})
		require.Equal(t, http.StatusOK, updated.Code, updated.Body.String())
		assert.Equal(t, description, decodeSecret(t, updated).Description)
	})

	t.Run("delete removes the secret and its stored value", func(t *testing.T) {
		deleted := fixture.do(t, http.MethodDelete, fixture.collection+"/"+secret.ID.String(), nil)
		require.Equal(t, http.StatusNoContent, deleted.Code)

		missing := fixture.do(t, http.MethodGet, fixture.collection+"/"+secret.ID.String(), nil)
		assert.Equal(t, http.StatusNotFound, missing.Code)

		remaining, err := fixture.client.SecretValue.Query().
			Where(entsecretvalue.BackendKey(secret.BackendKey)).
			Count(context.Background())
		require.NoError(t, err)
		assert.Zero(t, remaining, "the value must not outlive the secret that pointed at it")
	})
}

// TestSecrets_ValueIsEncryptedAtRest reads the row directly: the plaintext must
// not be in the database, and the writing key id must be recorded so a
// rotation can find it. See adr/secrets/satellite-side-resolution.md.
func TestSecrets_ValueIsEncryptedAtRest(t *testing.T) {
	fixture, cleanup := setupSecretFixture(t, envDimensions())
	defer cleanup()

	created := fixture.create(t, dto.CreateSecretRequestModel{Name: "API_TOKEN", Value: "hunter2"})
	require.Equal(t, http.StatusCreated, created.Code, created.Body.String())
	secret := decodeSecret(t, created)

	row, err := fixture.client.SecretValue.Query().
		Where(entsecretvalue.BackendKey(secret.BackendKey)).
		Only(context.Background())
	require.NoError(t, err)

	assert.NotContains(t, string(row.Ciphertext), "hunter2", "the stored bytes must be ciphertext")
	assert.Equal(t, "v1", row.KeyID, "the key that wrote the value is recorded alongside it")
	assert.Equal(t, fixture.org.ID, row.OrganizationID)
}

func TestSecrets_OverwritingTheValueKeepsTheRecord(t *testing.T) {
	fixture, cleanup := setupSecretFixture(t, envDimensions())
	defer cleanup()

	created := fixture.create(t, dto.CreateSecretRequestModel{Name: "API_TOKEN", Value: "first"})
	require.Equal(t, http.StatusCreated, created.Code)
	secret := decodeSecret(t, created)

	replacement := "second"
	updated := fixture.do(t, http.MethodPut, fixture.collection+"/"+secret.ID.String(), dto.UpdateSecretRequestModel{
		Value: &replacement,
	})
	require.Equal(t, http.StatusOK, updated.Code, updated.Body.String())
	assert.NotContains(t, updated.Body.String(), "second")

	out := decodeSecret(t, updated)
	assert.Equal(t, secret.ID, out.ID)
	assert.Equal(t, secret.BackendKey, out.BackendKey, "the value moves, the address does not")
	assert.True(t, out.UpdatedAt.After(secret.UpdatedAt), "a rotation is recorded on the secret")
	assert.NotEmpty(t, out.UpdatedBy, "and so is who rotated it")

	count, err := fixture.client.SecretValue.Query().Count(context.Background())
	require.NoError(t, err)
	assert.Equal(t, 1, count, "overwriting replaces rather than accumulates")
}

func TestSecrets_NameValidation(t *testing.T) {
	fixture, cleanup := setupSecretFixture(t, envDimensions())
	defer cleanup()

	cases := []struct {
		name  string
		input string
	}{
		{name: "lowercase", input: "db_password"},
		{name: "hyphen", input: "DB-PASSWORD"},
		{name: "leading digit", input: "1DB"},
		{name: "space", input: "DB PASSWORD"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			recorder := fixture.create(t, dto.CreateSecretRequestModel{Name: tc.input, Value: "v"})
			require.Equal(t, http.StatusBadRequest, recorder.Code, recorder.Body.String())
			assert.Contains(t, recorder.Body.String(), "uppercase", "the message names the rule")
		})
	}
}

func TestSecrets_OverlongNameIsRejected(t *testing.T) {
	fixture, cleanup := setupSecretFixture(t, envDimensions())
	defer cleanup()

	name := strings.Repeat("A", 129)
	recorder := fixture.create(t, dto.CreateSecretRequestModel{Name: name, Value: "v"})
	assert.Equal(t, http.StatusUnprocessableEntity, recorder.Code, recorder.Body.String())
}

// TestSecrets_RotationRewritesStoredValues exercises rotation against the real
// store rather than a fake: the query that finds values written under a
// retired key is the part a unit test cannot prove.
func TestSecrets_RotationRewritesStoredValues(t *testing.T) {
	fixture, cleanup := setupSecretFixture(t, envDimensions())
	defer cleanup()
	ctx := context.Background()

	created := fixture.create(t, dto.CreateSecretRequestModel{Name: "DB_PASSWORD", Value: "hunter2"})
	require.Equal(t, http.StatusCreated, created.Code, created.Body.String())
	secret := decodeSecret(t, created)

	before, err := fixture.client.SecretValue.Query().
		Where(entsecretvalue.BackendKey(secret.BackendKey)).
		Only(ctx)
	require.NoError(t, err)
	require.Equal(t, "v1", before.KeyID)

	// A second key is added, as an operator would do to rotate.
	newKey := make([]byte, 32)
	_, err = rand.Read(newKey)
	require.NoError(t, err)
	rotatedRing, err := secrets.NewKeyRing(
		"v1:"+fixture.keySpec+",v2:"+base64.StdEncoding.EncodeToString(newKey), "")
	require.NoError(t, err)
	rotatedBackend := secrets.NewDatabaseBackend(repository.NewSecretValueRepository(fixture.client), rotatedRing)

	rewritten, err := rotatedBackend.Rotate(ctx)
	require.NoError(t, err)
	assert.Equal(t, 1, rewritten)

	after, err := fixture.client.SecretValue.Query().
		Where(entsecretvalue.BackendKey(secret.BackendKey)).
		Only(ctx)
	require.NoError(t, err)
	assert.Equal(t, "v2", after.KeyID, "the row is now written under the newest key")
	assert.NotEqual(t, before.Ciphertext, after.Ciphertext)

	value, err := rotatedBackend.Read(ctx, fixture.org.ID, secret.BackendKey)
	require.NoError(t, err)
	assert.Equal(t, "hunter2", value, "and still opens to the same value")

	again, err := rotatedBackend.Rotate(ctx)
	require.NoError(t, err)
	assert.Zero(t, again, "a second rotation has nothing left to do")
}

// TestSecrets_ABindingNarrowerThanAllValuesIsRefused: a client that still
// binds a secret to some deploy targets fails loudly rather than having the
// binding silently widened to every target.
func TestSecrets_ABindingNarrowerThanAllValuesIsRefused(t *testing.T) {
	fixture, cleanup := setupSecretFixture(t, envDimensions())
	defer cleanup()

	assertRefused := func(t *testing.T, recorder *httptest.ResponseRecorder) {
		t.Helper()
		require.Equal(t, http.StatusBadRequest, recorder.Code, recorder.Body.String())
		assert.Contains(t, recorder.Body.String(), "no longer have a dimension binding")
		assert.Contains(t, recorder.Body.String(), "target variable secret entries", "it points at what replaced bindings")
	}

	t.Run("on create", func(t *testing.T) {
		for _, binding := range []map[string][]string{
			{"environment": {"prod"}},
			{"environment": {"pro*"}},
			{"environment": {"*"}, "region": {"eu"}},
		} {
			assertRefused(t, fixture.create(t, dto.CreateSecretRequestModel{Name: "DB_PASSWORD", Value: "a", Binding: binding}))
		}
		list := fixture.do(t, http.MethodGet, fixture.collection, nil)
		assert.NotContains(t, list.Body.String(), "DB_PASSWORD", "nothing was created")
	})

	t.Run("on update", func(t *testing.T) {
		created := fixture.create(t, dto.CreateSecretRequestModel{Name: "API_TOKEN", Value: "a"})
		require.Equal(t, http.StatusCreated, created.Code, created.Body.String())
		description := "changed"
		assertRefused(t, fixture.do(t, http.MethodPut, fixture.collection+"/"+decodeSecret(t, created).ID.String(),
			dto.UpdateSecretRequestModel{Description: &description, Binding: map[string][]string{"environment": {"prod"}}}))

		got := fixture.do(t, http.MethodGet, fixture.collection+"/"+decodeSecret(t, created).ID.String(), nil)
		assert.Empty(t, decodeSecret(t, got).Description, "nothing was changed")
	})
}

// TestSecrets_AnAllValuesBindingIsIgnored keeps a client that still sends
// the old default working: a binding that applied to every target means what
// a secret now means without one.
func TestSecrets_AnAllValuesBindingIsIgnored(t *testing.T) {
	fixture, cleanup := setupSecretFixture(t, envDimensions())
	defer cleanup()

	empty := fixture.create(t, dto.CreateSecretRequestModel{Name: "EMPTY", Value: "a", Binding: map[string][]string{}})
	require.Equal(t, http.StatusCreated, empty.Code, empty.Body.String())

	star := fixture.create(t, dto.CreateSecretRequestModel{Name: "STAR", Value: "a",
		Binding: map[string][]string{"environment": {"*"}, "region": {"*"}}})
	require.Equal(t, http.StatusCreated, star.Code, star.Body.String())
	assert.NotContains(t, star.Body.String(), "binding")

	updated := fixture.do(t, http.MethodPut, fixture.collection+"/"+decodeSecret(t, star).ID.String(),
		dto.UpdateSecretRequestModel{Binding: map[string][]string{"environment": {"*"}}})
	assert.Equal(t, http.StatusOK, updated.Code, updated.Body.String())
}

func TestSecrets_DifferentNamesNeverConflict(t *testing.T) {
	fixture, cleanup := setupSecretFixture(t, envDimensions())
	defer cleanup()

	first := fixture.create(t, dto.CreateSecretRequestModel{Name: "DB_PASSWORD", Value: "a"})
	require.Equal(t, http.StatusCreated, first.Code)

	second := fixture.create(t, dto.CreateSecretRequestModel{Name: "API_TOKEN", Value: "b"})
	require.Equal(t, http.StatusCreated, second.Code, second.Body.String())
}

// TestSecrets_TheDatabaseKeepsANameUniqueWithinAScope holds for every writer,
// not only the API, and at every scope, while the same name at another scope
// or on another owner is still allowed.
func TestSecrets_TheDatabaseKeepsANameUniqueWithinAScope(t *testing.T) {
	fixture, cleanup := setupSecretFixture(t, envDimensions())
	defer cleanup()
	ctx := context.Background()

	other := fixture.client.ApplicationGroup.Create().
		SetPublicID(uuid.New()).SetName("Other").SetOrganizationID(fixture.org.ID).SaveX(ctx)

	create := func(scope entsecret.Scope, group, app *int) error {
		c := fixture.client.Secret.Create().
			SetName("DB_PASSWORD").SetScope(scope).SetBackend("database").SetBackendKey(uuid.NewString()).
			SetOrganizationID(fixture.org.ID)
		if group != nil {
			c.SetApplicationGroupID(*group)
		}
		if app != nil {
			c.SetApplicationID(*app)
		}
		_, err := c.Save(ctx)
		return err
	}
	ptrInt := func(i int) *int { return &i }

	for _, tc := range []struct {
		name       string
		scope      entsecret.Scope
		group, app *int
	}{
		{name: "organization", scope: entsecret.ScopeOrganization},
		{name: "application group", scope: entsecret.ScopeApplicationGroup, group: ptrInt(fixture.appGroup.ID)},
		{name: "application", scope: entsecret.ScopeApplication, app: ptrInt(fixture.app.ID)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			require.NoError(t, create(tc.scope, tc.group, tc.app), "the same name at another scope shadows")
			err := create(tc.scope, tc.group, tc.app)
			assert.True(t, ent.IsConstraintError(err), "a second one in the same scope is refused: %v", err)
		})
	}

	assert.NoError(t, create(entsecret.ScopeApplicationGroup, ptrInt(other.ID), nil), "another group may use the name")
}

func TestSecrets_AreScopedToTheirApplication(t *testing.T) {
	fixture, cleanup := setupSecretFixture(t, envDimensions())
	defer cleanup()
	ctx := context.Background()

	created := fixture.create(t, dto.CreateSecretRequestModel{Name: "DB_PASSWORD", Value: "a"})
	require.Equal(t, http.StatusCreated, created.Code)
	secret := decodeSecret(t, created)

	other, err := fixture.client.Application.Create().
		SetPublicID(uuid.New()).
		SetName("Other App").
		SetApplicationgroupID(fixture.appGroup.ID).
		SetDimensiongroupID(fixture.app.DimensionGroupID).
		SetStepSequenceDefinition(map[string]interface{}{}).
		Save(ctx)
	require.NoError(t, err)

	otherCollection := fmt.Sprintf("/api/v1/organizations/%s/application-groups/%s/applications/%s/secrets",
		fixture.org.PublicID, fixture.appGroup.PublicID, other.PublicID)

	list := fixture.do(t, http.MethodGet, otherCollection, nil)
	require.Equal(t, http.StatusOK, list.Code)
	assert.NotContains(t, list.Body.String(), "DB_PASSWORD", "another application sees none of these secrets")

	reachable := fixture.do(t, http.MethodGet, otherCollection+"/"+secret.ID.String(), nil)
	assert.Equal(t, http.StatusNotFound, reachable.Code)

	// The same name is free for another application.
	free := fixture.do(t, http.MethodPost, otherCollection, dto.CreateSecretRequestModel{Name: "DB_PASSWORD", Value: "b"})
	assert.Equal(t, http.StatusCreated, free.Code, free.Body.String())
}

func TestSecrets_UnknownApplicationIsNotFound(t *testing.T) {
	fixture, cleanup := setupSecretFixture(t, envDimensions())
	defer cleanup()

	path := fmt.Sprintf("/api/v1/organizations/%s/application-groups/%s/applications/%s/secrets",
		fixture.org.PublicID, fixture.appGroup.PublicID, uuid.New())

	recorder := fixture.do(t, http.MethodGet, path, nil)
	assert.Equal(t, http.StatusNotFound, recorder.Code)
}

func TestSecrets_ValueIsRequiredOnCreate(t *testing.T) {
	fixture, cleanup := setupSecretFixture(t, envDimensions())
	defer cleanup()

	recorder := fixture.create(t, dto.CreateSecretRequestModel{Name: "DB_PASSWORD"})
	require.Equal(t, http.StatusBadRequest, recorder.Code, recorder.Body.String())
	assert.Contains(t, recorder.Body.String(), "either a value",
		"a secret needs a value to store or a key to point at")
}
