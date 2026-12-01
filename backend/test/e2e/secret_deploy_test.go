package e2e

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"launchbay/ent"
	"launchbay/internal/dto"
	"launchbay/internal/handler"
	"launchbay/internal/repository"
	"launchbay/internal/service"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humachi"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// deployFixture is a secret fixture whose router also serves deploys, with the
// secret service wired in as the deploy's reference resolver, and the
// application's target variables.
type deployFixture struct {
	*secretFixture
	version     *ent.Version
	deploysPath string
}

func setupSecretDeployFixture(t *testing.T) (*deployFixture, func()) {
	t.Helper()
	return setupSecretDeployFixtureWithDimensions(t, envDimensions())
}

// setupSecretDeployFixtureWithDimensions is setupSecretDeployFixture with the
// application on a group declaring the given dimensions.
func setupSecretDeployFixtureWithDimensions(t *testing.T, dimensions map[string][]string) (*deployFixture, func()) {
	t.Helper()
	return setupDeployFixture(t, dimensions, nil)
}

// setupDeployFixture is setupSecretDeployFixtureWithDimensions with the deploy
// service signing artifact download URLs with signer, or signing none when it
// is nil.
func setupDeployFixture(t *testing.T, dimensions map[string][]string, signer service.ArtifactURLSigner) (*deployFixture, func()) {
	t.Helper()
	fixture, cleanup := setupSecretFixture(t, dimensions)
	client := fixture.client
	ctx := context.Background()

	version, err := client.Version.Create().
		SetPublicID(uuid.New()).
		SetVersion("1.0.0").
		SetApplicationID(fixture.app.ID).
		SetMetadata(map[string]interface{}{}).
		Save(ctx)
	require.NoError(t, err)

	orgRepo := repository.NewOrganizationRepository(client)
	appGroupRepo := repository.NewApplicationGroupRepository(client)
	appRepo := repository.NewApplicationRepository(client)
	stepTypeRegistryRepo := repository.NewStepTypeRegistryRepository(client)
	stepSequenceSchemaService := service.NewStepSequenceSchemaService(service.NewStepTypeRegistryService(stepTypeRegistryRepo, orgRepo))
	userRepo := repository.NewUserRepository(client)
	deployService := service.NewDeployService(
		repository.NewDeployRepository(client),
		repository.NewVersionRepository(client),
		appRepo, appGroupRepo, orgRepo,
		repository.NewDimensionGroupRepository(client),
		repository.NewSatelliteRepository(client),
		repository.NewSatelliteJobRepository(client),
		repository.NewApplicationCurrentVersionRepository(client),
		repository.NewDeployStepRepository(client),
		userRepo,
		stepSequenceSchemaService,
		signer,
		fixture.svc,
	)

	router := chi.NewMux()
	router.Use(MockAuthMiddleware(t, client))
	api := humachi.New(router, huma.DefaultConfig("LaunchBay API", "0.0.1"))
	group := huma.NewGroup(api, "/api/v1")
	handler.NewSecretHandler(fixture.svc).RegisterRoutes(group)
	handler.NewDeployHandler(deployService).RegisterRoutes(group)
	handler.NewTargetVariablesHandler(service.NewTargetVariablesService(orgRepo, appGroupRepo, appRepo, fixture.svc)).RegisterRoutes(group)
	fixture.router = router

	return &deployFixture{
		secretFixture: fixture,
		version:       version,
		deploysPath: fmt.Sprintf("/api/v1/organizations/%s/application-groups/%s/applications/%s/deploys",
			fixture.org.PublicID, fixture.appGroup.PublicID, fixture.app.PublicID),
	}, cleanup
}

// setStepSequence gives the application a step sequence with one log step
// whose message is the given template.
func (f *deployFixture) setStepSequence(t *testing.T, message string) {
	t.Helper()
	_, err := f.client.Application.UpdateOneID(f.app.ID).
		SetStepSequenceDefinition(map[string]interface{}{
			"type": "StepSequence/v1",
			"name": "test",
			"spec": map[string]interface{}{
				"deploy": map[string]interface{}{
					"hooks": map[string]interface{}{
						"execute": map[string]interface{}{
							"steps": []interface{}{
								map[string]interface{}{
									"name": "log it",
									"type": "stdlib.log",
									"spec": map[string]interface{}{"message": message},
								},
							},
						},
					},
				},
			},
		}).
		Save(context.Background())
	require.NoError(t, err)
}

// doAs is do, authenticated as TestAuthHeader names ("api_key" for an API
// key).
func (f *deployFixture) doAs(t *testing.T, as, method, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	encoded, err := json.Marshal(body)
	require.NoError(t, err)
	req := httptest.NewRequest(method, path, bytes.NewReader(encoded))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(TestAuthHeader, as)
	recorder := httptest.NewRecorder()
	f.router.ServeHTTP(recorder, req)
	return recorder
}

// decodeCreatedDeploy reads the deploy a create call answered with.
func decodeCreatedDeploy(t *testing.T, recorder *httptest.ResponseRecorder) dto.DeployDetailResponseModel {
	t.Helper()
	// The create response wraps the deploy: {"deploy": {...}}.
	var envelope struct {
		Deploy dto.DeployDetailResponseModel `json:"deploy"`
	}
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &envelope))
	return envelope.Deploy
}

func (f *deployFixture) deploy(t *testing.T, target map[string]string) (*httptest.ResponseRecorder, dto.DeployDetailResponseModel) {
	t.Helper()
	recorder := f.do(t, http.MethodPost, f.deploysPath, dto.CreateDeployRequestModel{
		VersionID: f.version.PublicID,
		Targets:   target,
	})
	// The create response wraps the deploy: {"deploy": {...}}.
	var envelope struct {
		Deploy dto.DeployDetailResponseModel `json:"deploy"`
	}
	if recorder.Code == http.StatusCreated {
		require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &envelope))
	}
	return recorder, envelope.Deploy
}

func TestDeploySecrets_ResolvedReferencesAreRecorded(t *testing.T) {
	fixture, cleanup := setupSecretDeployFixture(t)
	defer cleanup()

	require.Equal(t, http.StatusCreated, fixture.do(t, http.MethodPost, fixture.orgCollection(),
		dto.CreateSecretRequestModel{Name: "API_TOKEN", Value: "org-token"}).Code)
	require.Equal(t, http.StatusCreated, fixture.create(t,
		dto.CreateSecretRequestModel{Name: "DB_PASSWORD", Value: "hunter2"}).Code)

	fixture.setStepSequence(t, "postgres://app:{{ secrets.DB_PASSWORD }}@db?token={{ secrets.API_TOKEN }} in {{ target.environment }}")

	recorder, deploy := fixture.deploy(t, prodTarget())
	require.Equal(t, http.StatusCreated, recorder.Code, recorder.Body.String())

	byName := map[string]dto.DeploySecretReferenceResponseModel{}
	for _, ref := range deploy.SecretReferences {
		byName[ref.Name] = ref
	}
	assert.Equal(t, dto.DeploySecretReferenceResponseModel{Name: "DB_PASSWORD", Scope: "application", Backend: "database"}, byName["DB_PASSWORD"])
	assert.Equal(t, dto.DeploySecretReferenceResponseModel{Name: "API_TOKEN", Scope: "organization", Backend: "database"}, byName["API_TOKEN"])
	assert.Len(t, deploy.SecretReferences, 2, "each distinct name once, however often it is written")

	body := recorder.Body.String()
	assert.NotContains(t, body, "hunter2")
	assert.NotContains(t, body, "org-token")
	assert.NotContains(t, body, "launchbay/", "the deploy response names sources, not backend keys")
	assert.NotContains(t, body, "__LB_SECRET_", "nor the placeholder tokens")
}

func TestDeploySecrets_AnUnresolvableReferenceRejectsTheDeploy(t *testing.T) {
	fixture, cleanup := setupSecretDeployFixture(t)
	defer cleanup()

	fixture.setStepSequence(t, "hello {{ secrets.MISSING }}")

	recorder, _ := fixture.deploy(t, prodTarget())
	require.Equal(t, http.StatusBadRequest, recorder.Code, recorder.Body.String())
	assert.Contains(t, recorder.Body.String(), "MISSING", "the message names the reference")

	count, err := fixture.client.Deploy.Query().Count(context.Background())
	require.NoError(t, err)
	assert.Zero(t, count, "nothing is queued for a deploy that cannot resolve its secrets")
}

func TestDeploySecrets_ResolutionFollowsTheWalk(t *testing.T) {
	fixture, cleanup := setupSecretDeployFixture(t)
	defer cleanup()

	require.Equal(t, http.StatusCreated, fixture.do(t, http.MethodPost, fixture.orgCollection(),
		dto.CreateSecretRequestModel{Name: "DB_PASSWORD", Value: "org"}).Code)
	fixture.setStepSequence(t, "{{ secrets.DB_PASSWORD }}")

	_, before := fixture.deploy(t, prodTarget())
	require.Len(t, before.SecretReferences, 1)
	assert.Equal(t, "organization", before.SecretReferences[0].Scope, "with nothing at the application, the organization's applies")

	require.Equal(t, http.StatusCreated, fixture.create(t,
		dto.CreateSecretRequestModel{Name: "DB_PASSWORD", Value: "app"}).Code)

	// Other targets than the first deploy, which has not finished.
	for _, target := range []map[string]string{stageTarget(), {"environment": "dev", "region": "us"}} {
		recorder, deploy := fixture.deploy(t, target)
		require.Equal(t, http.StatusCreated, recorder.Code, recorder.Body.String())
		require.Len(t, deploy.SecretReferences, 1)
		assert.Equal(t, "application", deploy.SecretReferences[0].Scope,
			"the application's secret shadows the organization's on every target")
	}
}

func TestDeploySecrets_ADeployWithoutReferencesRecordsNone(t *testing.T) {
	fixture, cleanup := setupSecretDeployFixture(t)
	defer cleanup()

	fixture.setStepSequence(t, "hello {{ target.environment }}")

	recorder, deploy := fixture.deploy(t, prodTarget())
	require.Equal(t, http.StatusCreated, recorder.Code, recorder.Body.String())
	assert.Empty(t, deploy.SecretReferences)
}

// TestDeploySecrets_AMalformedMentionIsRejected closes the gap the canonical
// pattern leaves: the renderer would turn any of these into an empty string
// without a word, so deploy creation refuses them instead.
func TestDeploySecrets_AMalformedMentionIsRejected(t *testing.T) {
	fixture, cleanup := setupSecretDeployFixture(t)
	defer cleanup()

	require.Equal(t, http.StatusCreated, fixture.create(t,
		dto.CreateSecretRequestModel{Name: "DB_PASSWORD", Value: "hunter2"}).Code)

	for _, message := range []string{
		`{{ secrets["DB_PASSWORD"] }}`,
		"{{ secrets.DB_PASSWORD|upper }}",
		"{% if secrets.DB_PASSWORD %}on{% endif %}",
		"{{ secrets.db_password }}",
	} {
		t.Run(message, func(t *testing.T) {
			fixture.setStepSequence(t, message)
			recorder, _ := fixture.deploy(t, prodTarget())
			require.Equal(t, http.StatusBadRequest, recorder.Code, recorder.Body.String())
			assert.Contains(t, recorder.Body.String(), "{{ secrets.NAME }}", "the message says what to write instead")
		})
	}
}
