package e2e

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"launchbay/ent"
	deployent "launchbay/ent/deploy"
	"launchbay/internal/auth"
	"launchbay/internal/deploy_logger"
	"launchbay/internal/dto"
	"launchbay/internal/handler"
	appmiddleware "launchbay/internal/middleware"
	"launchbay/internal/repository"
	"launchbay/internal/service"
	"launchbay/internal/signin"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humachi"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A deploy's log is read over REST the way the UI, the CLI and scripts read
// it: authenticated with a user session or an API key, through the real auth
// and organization-scope middleware. The log itself is written the way the
// worker and the satellite handler write it, through the deploy logger, which
// buffers lines and compacts them into chunks.

const deployLogsJWTSecret = "deploy-logs-test-secret"

type deployLogsEnv struct {
	router http.Handler
	client *ent.Client
}

func setupDeployLogsRouter(t *testing.T) *deployLogsEnv {
	t.Helper()

	client, cleanup := SetupTestDB(t)
	t.Cleanup(cleanup)

	orgRepo := repository.NewOrganizationRepository(client)
	userRepo := repository.NewUserRepository(client)
	apiKeyRepo := repository.NewAPIKeyRepository(client)
	appGroupRepo := repository.NewApplicationGroupRepository(client)
	appRepo := repository.NewApplicationRepository(client)
	deployRepo := repository.NewDeployRepository(client)
	deployLogRepo := repository.NewDeployLogRepository(client)

	authService := service.NewAuthService(
		repository.NewUserIdentityRepository(client), apiKeyRepo, userRepo, orgRepo,
		repository.NewUserSettingsRepository(client), appRepo,
		deployLogsJWTSecret, 15*time.Minute,
		signin.Settings{Method: signin.MethodPassword, RefreshTokenLifetime: 24 * time.Hour}, nil,
	)

	router := chi.NewMux()
	router.Use(appmiddleware.AuthMiddleware(authService))

	api := humachi.New(router, huma.DefaultConfig("LaunchBay API", "0.0.1"))
	v1 := huma.NewGroup(api, "/api/v1")
	v1.UseMiddleware(appmiddleware.OrgScopeMiddleware(api))

	handler.NewAPIKeyHandler(service.NewAPIKeyService(apiKeyRepo, orgRepo)).RegisterRoutes(v1)
	handler.NewDeployLogHandler(service.NewDeployLogService(orgRepo, appGroupRepo, appRepo, deployRepo, deployLogRepo)).RegisterRoutes(v1)

	return &deployLogsEnv{router: router, client: client}
}

// logTenant is an organization with one application and one deploy of it.
type logTenant struct {
	*tenant
	app    *ent.Application
	deploy *ent.Deploy
	steps  []*ent.DeployStep
}

func createLogTenant(t *testing.T, client *ent.Client, slug, status string, stepNames ...string) *logTenant {
	t.Helper()
	ctx := context.Background()

	base := createTenant(t, client, slug)
	app, err := client.Version.QueryApplication(base.version).Only(ctx)
	require.NoError(t, err)

	deploy, err := client.Deploy.Create().
		SetApplication(app).
		SetVersion(base.version).
		SetStatus(deployent.Status(status)).
		SetTargets(map[string]string{"environment": "dev"}).
		Save(ctx)
	require.NoError(t, err)

	lt := &logTenant{tenant: base, app: app, deploy: deploy}
	for i, name := range stepNames {
		step, err := client.DeployStep.Create().
			SetDeployID(deploy.ID).
			SetHookName("execute").
			SetStepIndex(i).
			SetStepName(name).
			SetStepType("stdlib.log").
			SetStepConfig(map[string]interface{}{}).
			Save(ctx)
		require.NoError(t, err)
		lt.steps = append(lt.steps, step)
	}
	return lt
}

func (lt *logTenant) logsPath() string {
	return fmt.Sprintf("/api/v1/organizations/%s/application-groups/%s/applications/%s/deploys/%s/logs",
		lt.org.PublicID, lt.appGroup.PublicID, lt.app.PublicID, lt.deploy.PublicID)
}

// newLogger returns a deploy logger for the tenant's deploy, as the worker
// and the satellite handler create one.
func (env *deployLogsEnv) newLogger(lt *logTenant) *deploy_logger.DeployLogger {
	return deploy_logger.NewDeployLogger(
		lt.deploy.ID, lt.deploy.PublicID,
		repository.NewDeployRepository(env.client),
		repository.NewDeployLogRepository(env.client),
		repository.NewLogLineRepository(env.client),
		nil,
	)
}

// write writes lines as the deploy itself (step nil) or as one of its steps.
func (env *deployLogsEnv) write(t *testing.T, lt *logTenant, step *ent.DeployStep, lines ...string) {
	t.Helper()
	logger := env.newLogger(lt)
	if step != nil {
		logger.SetStep(step.ID)
	}
	require.NoError(t, logger.WriteLines(context.Background(), lines))
}

func (env *deployLogsEnv) flush(t *testing.T, lt *logTenant) {
	t.Helper()
	require.NoError(t, env.newLogger(lt).Flush(context.Background()))
}

func sessionFor(t *testing.T, lt *logTenant) string {
	t.Helper()
	token, err := auth.GenerateToken(auth.JWTConfig{Secret: []byte(deployLogsJWTSecret)},
		lt.user.PublicID, lt.org.PublicID, lt.user.Username, auth.AccessToken, 15*time.Minute)
	require.NoError(t, err)
	return "Bearer " + token
}

func (env *deployLogsEnv) get(t *testing.T, authorization, path string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	if authorization != "" {
		req.Header.Set("Authorization", authorization)
	}
	rec := httptest.NewRecorder()
	env.router.ServeHTTP(rec, req)
	return rec
}

func (env *deployLogsEnv) getLogs(t *testing.T, authorization, path string) dto.DeployLogDetailResponseModel {
	t.Helper()
	rec := env.get(t, authorization, path)
	require.Equal(t, http.StatusOK, rec.Code, "body: %s", rec.Body.String())
	var logs dto.DeployLogDetailResponseModel
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &logs))
	return logs
}

// attributed is a line reduced to what the tests compare: its text and the
// step that wrote it ("" for the deploy itself).
type attributed struct {
	Step string
	Line string
}

func attribution(logs dto.DeployLogDetailResponseModel) []attributed {
	out := make([]attributed, len(logs.Lines))
	for i, l := range logs.Lines {
		step := ""
		if l.StepID != nil {
			step = l.StepID.String()
		}
		out[i] = attributed{Step: step, Line: l.Line}
	}
	return out
}

func TestDeployLogsOfFinishedDeploy(t *testing.T) {
	env := setupDeployLogsRouter(t)
	lt := createLogTenant(t, env.client, "finished", "success", "Build", "Release")
	build, release := lt.steps[0], lt.steps[1]

	before := time.Now().Add(-time.Second)
	env.write(t, lt, nil, "=== Deploy Initialization Started ===", "Total steps created: 2")
	env.write(t, lt, build, "compiling", "multi\nline output")
	env.flush(t, lt)
	env.write(t, lt, release, "released 1.0.0")
	env.write(t, lt, nil, "Deploy finished")
	env.flush(t, lt)

	logs := env.getLogs(t, sessionFor(t, lt), lt.logsPath())

	assert.Equal(t, []attributed{
		{"", "=== Deploy Initialization Started ==="},
		{"", "Total steps created: 2"},
		{build.PublicID.String(), "compiling"},
		{build.PublicID.String(), "multi"},
		{build.PublicID.String(), "line output"},
		{release.PublicID.String(), "released 1.0.0"},
		{"", "Deploy finished"},
	}, attribution(logs))
	assert.False(t, logs.Truncated)

	for i, line := range logs.Lines {
		assert.False(t, line.Timestamp.Before(before.Truncate(time.Second)), "line %d has a timestamp from before it was written", i)
		if i > 0 {
			assert.False(t, line.Timestamp.Before(logs.Lines[i-1].Timestamp), "line %d is out of order", i)
		}
	}
}

func TestDeployLogsOfRunningDeploy(t *testing.T) {
	env := setupDeployLogsRouter(t)
	lt := createLogTenant(t, env.client, "running", "running", "Build", "Release")
	build, release := lt.steps[0], lt.steps[1]

	// Two compacted chunks, then lines that are still buffered.
	env.write(t, lt, nil, "starting")
	env.flush(t, lt)
	env.write(t, lt, build, "build 1", "build 2")
	env.flush(t, lt)
	env.write(t, lt, build, "build 3")
	env.write(t, lt, release, "release 1")

	want := []attributed{
		{"", "starting"},
		{build.PublicID.String(), "build 1"},
		{build.PublicID.String(), "build 2"},
		{build.PublicID.String(), "build 3"},
		{release.PublicID.String(), "release 1"},
	}

	running := env.getLogs(t, sessionFor(t, lt), lt.logsPath())
	assert.Equal(t, want, attribution(running), "chunks then buffered lines, nothing twice and nothing missing")

	// Compacting the buffer changes where the lines are stored, not what a
	// reader gets back.
	env.flush(t, lt)
	compacted := env.getLogs(t, sessionFor(t, lt), lt.logsPath())
	assert.Equal(t, running, compacted)
}

func TestDeployLogsFilteredToOneStep(t *testing.T) {
	env := setupDeployLogsRouter(t)
	lt := createLogTenant(t, env.client, "stepfilter", "failure", "Build", "Release")
	build, release := lt.steps[0], lt.steps[1]

	env.write(t, lt, nil, "deploy line")
	env.write(t, lt, build, "build ok")
	env.write(t, lt, release, "release step starting")
	env.flush(t, lt)
	env.write(t, lt, release, "ERROR: exit status 1")
	env.write(t, lt, nil, "deploy failed")

	logs := env.getLogs(t, sessionFor(t, lt), lt.logsPath()+"?step_id="+release.PublicID.String())
	assert.Equal(t, []attributed{
		{release.PublicID.String(), "release step starting"},
		{release.PublicID.String(), "ERROR: exit status 1"},
	}, attribution(logs))

	t.Run("a step of another deploy is not found", func(t *testing.T) {
		other := createLogTenant(t, env.client, "stepfilter-other", "success", "Elsewhere")
		rec := env.get(t, sessionFor(t, lt), lt.logsPath()+"?step_id="+other.steps[0].PublicID.String())
		assert.Equal(t, http.StatusNotFound, rec.Code, "body: %s", rec.Body.String())
	})

	t.Run("a step id that is not a uuid is rejected", func(t *testing.T) {
		rec := env.get(t, sessionFor(t, lt), lt.logsPath()+"?step_id=not-a-uuid")
		assert.Equal(t, http.StatusUnprocessableEntity, rec.Code, "body: %s", rec.Body.String())
	})
}

func TestDeployLogsTail(t *testing.T) {
	env := setupDeployLogsRouter(t)
	lt := createLogTenant(t, env.client, "tail", "running", "Build")
	build := lt.steps[0]

	for i := 1; i <= 5; i++ {
		env.write(t, lt, build, fmt.Sprintf("line %d", i))
		if i == 3 {
			env.flush(t, lt)
		}
	}
	env.write(t, lt, nil, "deploy line")

	logs := env.getLogs(t, sessionFor(t, lt), lt.logsPath()+"?tail=3")
	assert.Equal(t, []attributed{
		{build.PublicID.String(), "line 4"},
		{build.PublicID.String(), "line 5"},
		{"", "deploy line"},
	}, attribution(logs))
	assert.True(t, logs.Truncated)

	t.Run("combined with a step filter, the tail is of that step's lines", func(t *testing.T) {
		logs := env.getLogs(t, sessionFor(t, lt), lt.logsPath()+"?tail=2&step_id="+build.PublicID.String())
		assert.Equal(t, []attributed{
			{build.PublicID.String(), "line 4"},
			{build.PublicID.String(), "line 5"},
		}, attribution(logs))
		assert.True(t, logs.Truncated)
	})

	t.Run("a tail longer than the log returns all of it", func(t *testing.T) {
		logs := env.getLogs(t, sessionFor(t, lt), lt.logsPath()+"?tail=100")
		assert.Len(t, logs.Lines, 6)
		assert.False(t, logs.Truncated)
	})

	t.Run("without a tail, the default applies", func(t *testing.T) {
		big := createLogTenant(t, env.client, "tail-default", "success")
		lines := make([]string, service.DefaultDeployLogTail+5)
		for i := range lines {
			lines[i] = fmt.Sprintf("line %d", i)
		}
		env.write(t, big, nil, lines...)

		logs := env.getLogs(t, sessionFor(t, big), big.logsPath())
		require.Len(t, logs.Lines, service.DefaultDeployLogTail)
		assert.Equal(t, "line 5", logs.Lines[0].Line)
		assert.True(t, logs.Truncated)
	})

	t.Run("a tail above the maximum is rejected", func(t *testing.T) {
		rec := env.get(t, sessionFor(t, lt), fmt.Sprintf("%s?tail=%d", lt.logsPath(), service.MaxDeployLogTail+1))
		assert.Equal(t, http.StatusUnprocessableEntity, rec.Code, "body: %s", rec.Body.String())
	})
}

func TestDeployLogsOrgIsolation(t *testing.T) {
	env := setupDeployLogsRouter(t)
	mine := createLogTenant(t, env.client, "logs-mine", "success", "Build")
	theirs := createLogTenant(t, env.client, "logs-theirs", "success", "Build")
	env.write(t, theirs, theirs.steps[0], "their secret output")
	env.flush(t, theirs)

	t.Run("their deploy under my organization is not found", func(t *testing.T) {
		path := fmt.Sprintf("/api/v1/organizations/%s/application-groups/%s/applications/%s/deploys/%s/logs",
			mine.org.PublicID, mine.appGroup.PublicID, mine.app.PublicID, theirs.deploy.PublicID)
		rec := env.get(t, sessionFor(t, mine), path)
		assert.Equal(t, http.StatusNotFound, rec.Code, "body: %s", rec.Body.String())
		assert.NotContains(t, rec.Body.String(), "their secret output")
	})

	t.Run("their organization's path is refused", func(t *testing.T) {
		rec := env.get(t, sessionFor(t, mine), theirs.logsPath())
		assert.Equal(t, http.StatusForbidden, rec.Code, "body: %s", rec.Body.String())
		assert.NotContains(t, rec.Body.String(), "their secret output")
	})

	t.Run("an unauthenticated caller is refused", func(t *testing.T) {
		rec := env.get(t, "", theirs.logsPath())
		assert.Equal(t, http.StatusUnauthorized, rec.Code, "body: %s", rec.Body.String())
	})
}

func TestDeployLogsWithAPIKey(t *testing.T) {
	env := setupDeployLogsRouter(t)
	lt := createLogTenant(t, env.client, "logs-apikey", "success", "Build")
	other := createLogTenant(t, env.client, "logs-apikey-other", "success")
	env.write(t, lt, lt.steps[0], "built")
	env.flush(t, lt)

	// The key is issued the way a person issues one, through the API.
	body, err := json.Marshal(dto.CreateAPIKeyRequestModel{Name: "ci"})
	require.NoError(t, err)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/organizations/"+lt.org.PublicID.String()+"/api-keys", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", sessionFor(t, lt))
	rec := httptest.NewRecorder()
	env.router.ServeHTTP(rec, req)
	require.Equal(t, http.StatusCreated, rec.Code, "body: %s", rec.Body.String())
	var created dto.CreateAPIKeyResponseModel
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &created))

	logs := env.getLogs(t, created.Key, lt.logsPath())
	assert.Equal(t, []attributed{{lt.steps[0].PublicID.String(), "built"}}, attribution(logs))

	rec = env.get(t, created.Key, other.logsPath())
	assert.Equal(t, http.StatusForbidden, rec.Code, "an API key is for its own organization only")

	path := fmt.Sprintf("/api/v1/organizations/%s/application-groups/%s/applications/%s/deploys/%s/logs",
		lt.org.PublicID, lt.appGroup.PublicID, lt.app.PublicID, uuid.New())
	rec = env.get(t, created.Key, path)
	assert.Equal(t, http.StatusNotFound, rec.Code)
}
