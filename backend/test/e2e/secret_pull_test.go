package e2e

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"launchbay/ent"
	"launchbay/internal/dto"
	"launchbay/internal/logger"
	"launchbay/internal/repository"
	"launchbay/internal/secretref"
	"launchbay/internal/secrets"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// pullFixture is a secret fixture with a satellite and a dispatched job whose
// config carries placeholder tokens, as the worker would have produced.
type pullFixture struct {
	*secretFixture
	satellite *ent.Satellite
	job       *ent.SatelliteJob
	token     string // the placeholder in the job config
	value     string // what it stands for
	pullPath  string
}

func setupPullFixture(t *testing.T, extraTypes map[string]secrets.TypeDefinition, extraBackends []secrets.InstanceConfig) (*pullFixture, func()) {
	t.Helper()
	fixture, cleanup := setupSecretFixtureWithBackends(t, envDimensions(), extraTypes, extraBackends)
	ctx := context.Background()

	created := fixture.create(t, dto.CreateSecretRequestModel{Name: "DB_PASSWORD", Value: "hunter2"})
	require.Equal(t, http.StatusCreated, created.Code, created.Body.String())
	secret := decodeSecret(t, created)

	satellite, err := fixture.client.Satellite.Create().
		SetPublicID(uuid.New()).
		SetName("satellite").
		SetIsActive(true).
		SetTargets(map[string][]string{}).
		SetLastSeen(time.Now()).
		SetOrganizationID(fixture.org.ID).
		Save(ctx)
	require.NoError(t, err)

	version, err := fixture.client.Version.Create().
		SetPublicID(uuid.New()).SetVersion("1.0.0").SetApplicationID(fixture.app.ID).
		SetMetadata(map[string]interface{}{}).Save(ctx)
	require.NoError(t, err)
	deploy, err := repository.NewDeployRepository(fixture.client).Create(ctx, fixture.app.QueryDimensiongroup().OnlyX(ctx), prodTarget(), nil, nil, nil, version.ID, fixture.app.ID, repository.DeployCreatedBy{}, nil, nil)
	require.NoError(t, err)
	step, err := repository.NewDeployStepRepository(fixture.client).Create(ctx, deploy.ID, "execute", 0, "run", "registry.docker",
		map[string]interface{}{"database_url": "{{ secrets.DB_PASSWORD }}"})
	require.NoError(t, err)

	token, err := secretref.NewToken()
	require.NoError(t, err)
	job, err := repository.NewSatelliteJobRepository(fixture.client).CreateForExternalStep(ctx,
		satellite.ID, deploy.ID, step.ID, fixture.org.ID, "docker",
		map[string]interface{}{"image": "alpine", "environment": map[string]string{"DATABASE_URL": "postgres://app:" + token + "@db"}},
		map[string]secretref.TokenRef{
			token: {Backend: secret.Backend, BackendType: "database", BackendKey: secret.BackendKey, SecretName: "DB_PASSWORD", Scope: "application"},
		})
	require.NoError(t, err)
	require.NotNil(t, job.JobToken, "a job with secret tokens is issued a job token")

	return &pullFixture{
		secretFixture: fixture,
		satellite:     satellite,
		job:           job,
		token:         token,
		value:         "hunter2",
		pullPath:      fmt.Sprintf("/api/v1/organizations/%s/satellites/jobs/%s/secrets", fixture.org.PublicID, job.PublicID),
	}, cleanup
}

// pull requests values the way a satellite does: authenticated by API key, with
// the job token in the body.
func (f *pullFixture) pull(t *testing.T, jobToken uuid.UUID, tokens ...string) *httptest.ResponseRecorder {
	t.Helper()
	return f.pullAs(t, "api_key", f.pullPath, jobToken, tokens...)
}

func (f *pullFixture) pullAs(t *testing.T, authType, path string, jobToken uuid.UUID, tokens ...string) *httptest.ResponseRecorder {
	t.Helper()
	encoded, err := json.Marshal(dto.PullJobSecretsRequestModel{JobToken: jobToken, Tokens: tokens})
	require.NoError(t, err)
	req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(encoded))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(TestAuthHeader, authType)
	recorder := httptest.NewRecorder()
	f.router.ServeHTTP(recorder, req)
	return recorder
}

func TestPullJobSecrets_ServesARunningJobItsOwnTokens(t *testing.T) {
	fixture, cleanup := setupPullFixture(t, nil, nil)
	defer cleanup()

	// The worker logs nothing of the value, and neither may this endpoint.
	var logs bytes.Buffer
	captured := slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	priorDefault, priorLogger := slog.Default(), logger.Logger
	slog.SetDefault(captured)
	logger.Logger = captured
	defer func() { slog.SetDefault(priorDefault); logger.Logger = priorLogger }()

	for _, status := range []string{"pending", "running"} {
		t.Run(status, func(t *testing.T) {
			_, err := fixture.client.SatelliteJob.UpdateOneID(fixture.job.ID).SetStatus(status).Save(context.Background())
			require.NoError(t, err)

			recorder := fixture.pull(t, *fixture.job.JobToken, fixture.token)
			require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())

			var out dto.PullJobSecretsResponseModel
			require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &out))
			assert.Equal(t, map[string]string{fixture.token: fixture.value}, out.Values)
		})
	}

	assert.NotContains(t, logs.String(), fixture.value, "the value went to the satellite and nowhere else")

	// Nor did serving it write it anywhere. The job row is the only thing the
	// endpoint touches, and the stored value stays ciphertext.
	job, err := fixture.client.SatelliteJob.Get(context.Background(), fixture.job.ID)
	require.NoError(t, err)
	rowJSON, err := json.Marshal(job)
	require.NoError(t, err)
	assert.NotContains(t, string(rowJSON), fixture.value)
	assert.NotContains(t, job.ResultOutput, fixture.value)

	stored, err := fixture.client.SecretValue.Query().Only(context.Background())
	require.NoError(t, err)
	assert.NotContains(t, string(stored.Ciphertext), fixture.value)
}

func TestPullJobSecrets_RefusesATokenThatIsNotTheJobs(t *testing.T) {
	fixture, cleanup := setupPullFixture(t, nil, nil)
	defer cleanup()

	other, err := secretref.NewToken()
	require.NoError(t, err)
	recorder := fixture.pull(t, *fixture.job.JobToken, fixture.token, other)

	require.Equal(t, http.StatusForbidden, recorder.Code, recorder.Body.String())
	assert.Contains(t, recorder.Body.String(), "does not belong to this job")
	assert.NotContains(t, recorder.Body.String(), fixture.value, "a refusal carries no values, not even for the tokens that were fine")
}

func TestPullJobSecrets_RefusesAFinishedJob(t *testing.T) {
	for _, status := range []string{"completed", "failed", "timeout"} {
		t.Run(status, func(t *testing.T) {
			fixture, cleanup := setupPullFixture(t, nil, nil)
			defer cleanup()

			_, err := fixture.client.SatelliteJob.UpdateOneID(fixture.job.ID).SetStatus(status).Save(context.Background())
			require.NoError(t, err)

			recorder := fixture.pull(t, *fixture.job.JobToken, fixture.token)
			require.Equal(t, http.StatusForbidden, recorder.Code, recorder.Body.String())
			assert.Contains(t, recorder.Body.String(), "no longer running")
			assert.NotContains(t, recorder.Body.String(), fixture.value)
		})
	}
}

func TestPullJobSecrets_RefusesAWrongOrExpiredJobToken(t *testing.T) {
	fixture, cleanup := setupPullFixture(t, nil, nil)
	defer cleanup()
	ctx := context.Background()

	t.Run("wrong token", func(t *testing.T) {
		recorder := fixture.pull(t, uuid.New(), fixture.token)
		require.Equal(t, http.StatusForbidden, recorder.Code, recorder.Body.String())
		assert.Contains(t, recorder.Body.String(), "does not match")
	})

	t.Run("expired token", func(t *testing.T) {
		_, err := fixture.client.SatelliteJob.UpdateOneID(fixture.job.ID).
			SetJobTokenExpiresAt(time.Now().Add(-time.Minute)).Save(ctx)
		require.NoError(t, err)

		recorder := fixture.pull(t, *fixture.job.JobToken, fixture.token)
		require.Equal(t, http.StatusForbidden, recorder.Code, recorder.Body.String())
		assert.Contains(t, recorder.Body.String(), "expired")
	})

	t.Run("unknown job", func(t *testing.T) {
		path := fmt.Sprintf("/api/v1/organizations/%s/satellites/jobs/%s/secrets", fixture.org.PublicID, uuid.New())
		recorder := fixture.pullAs(t, "api_key", path, *fixture.job.JobToken, fixture.token)
		assert.Equal(t, http.StatusNotFound, recorder.Code, recorder.Body.String())
	})
}

// TestPullJobSecrets_RefusesAUserBearerToken: satellites hold API keys. A user's
// session presenting a job token can only mean the token leaked, so it is
// refused rather than spent.
func TestPullJobSecrets_RefusesAUserBearerToken(t *testing.T) {
	fixture, cleanup := setupPullFixture(t, nil, nil)
	defer cleanup()

	recorder := fixture.pullAs(t, "user", fixture.pullPath, *fixture.job.JobToken, fixture.token)
	require.Equal(t, http.StatusForbidden, recorder.Code, recorder.Body.String())
	assert.Contains(t, recorder.Body.String(), "satellites only")
	assert.NotContains(t, recorder.Body.String(), fixture.value)
}

// TestPullJobSecrets_RefusesADecentralizedBackend is the boundary the ADR
// draws: a value the control plane cannot reach is not one it can be tricked
// into fetching. The satellite resolves those itself.
func TestPullJobSecrets_RefusesADecentralizedBackend(t *testing.T) {
	store := newRecordingBackend()
	fixture, cleanup := setupPullFixture(t, backendCatalogue(store), []secrets.InstanceConfig{
		{Name: "tenant", Type: "satellite-only"},
	})
	defer cleanup()
	ctx := context.Background()

	tenantToken, err := secretref.NewToken()
	require.NoError(t, err)
	tokens := fixture.job.SecretTokens
	tokens[tenantToken] = secretref.TokenRef{Backend: "tenant", BackendType: "satellite-only", BackendKey: "ns/name/key", SecretName: "CLUSTER_KEY", Scope: "organization"}
	_, err = fixture.client.SatelliteJob.UpdateOneID(fixture.job.ID).SetSecretTokens(tokens).Save(ctx)
	require.NoError(t, err)

	recorder := fixture.pull(t, *fixture.job.JobToken, tenantToken)
	require.Equal(t, http.StatusForbidden, recorder.Code, recorder.Body.String())
	assert.Contains(t, recorder.Body.String(), "only the satellite can reach")
	assert.Contains(t, recorder.Body.String(), "CLUSTER_KEY")
	assert.NotContains(t, recorder.Body.String(), "ns/name/key", "the refusal names the secret, not its key")
}

func TestPullJobSecrets_AJobWithoutSecretsHasNoToken(t *testing.T) {
	fixture, cleanup := setupSecretFixture(t, envDimensions())
	defer cleanup()
	ctx := context.Background()

	satellite, err := fixture.client.Satellite.Create().
		SetPublicID(uuid.New()).SetName("satellite").SetIsActive(true).
		SetTargets(map[string][]string{}).SetLastSeen(time.Now()).
		SetOrganizationID(fixture.org.ID).Save(ctx)
	require.NoError(t, err)
	version, err := fixture.client.Version.Create().
		SetPublicID(uuid.New()).SetVersion("1.0.0").SetApplicationID(fixture.app.ID).
		SetMetadata(map[string]interface{}{}).Save(ctx)
	require.NoError(t, err)
	deploy, err := repository.NewDeployRepository(fixture.client).Create(ctx, fixture.app.QueryDimensiongroup().OnlyX(ctx), prodTarget(), nil, nil, nil, version.ID, fixture.app.ID, repository.DeployCreatedBy{}, nil, nil)
	require.NoError(t, err)
	step, err := repository.NewDeployStepRepository(fixture.client).Create(ctx, deploy.ID, "execute", 0, "run", "registry.docker", map[string]interface{}{})
	require.NoError(t, err)

	job, err := repository.NewSatelliteJobRepository(fixture.client).CreateForExternalStep(ctx,
		satellite.ID, deploy.ID, step.ID, fixture.org.ID, "docker", map[string]interface{}{"image": "alpine"}, nil)
	require.NoError(t, err)

	assert.Nil(t, job.JobToken, "a credential exists only when there is something to fetch with it")
	assert.Nil(t, job.JobTokenExpiresAt)
}

// TestPullJobSecrets_RefusesAVaultBackend is the same boundary for the Vault
// type specifically: a satellite that reads from Vault does so with its own Vault
// token, and cannot fall back to asking Launchbay.
func TestPullJobSecrets_RefusesAVaultBackend(t *testing.T) {
	fixture, cleanup := setupPullFixture(t, nil, []secrets.InstanceConfig{{Name: "team-vault", Type: "vault"}})
	defer cleanup()
	ctx := context.Background()

	vaultToken, err := secretref.NewToken()
	require.NoError(t, err)
	tokens := fixture.job.SecretTokens
	tokens[vaultToken] = secretref.TokenRef{
		Backend: "team-vault", BackendType: secretref.VaultBackendType,
		BackendKey: "secret/app/db#password", SecretName: "VAULT_PASSWORD", Scope: "organization",
	}
	_, err = fixture.client.SatelliteJob.UpdateOneID(fixture.job.ID).SetSecretTokens(tokens).Save(ctx)
	require.NoError(t, err)

	recorder := fixture.pull(t, *fixture.job.JobToken, vaultToken)
	require.Equal(t, http.StatusForbidden, recorder.Code, recorder.Body.String())
	assert.Contains(t, recorder.Body.String(), "only the satellite can reach")
	assert.Contains(t, recorder.Body.String(), "VAULT_PASSWORD")
	assert.NotContains(t, recorder.Body.String(), "secret/app/db", "the refusal names the secret, not its path")
}
