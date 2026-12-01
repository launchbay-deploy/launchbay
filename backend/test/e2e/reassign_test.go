package e2e

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"launchbay/ent"
	"launchbay/ent/deploy"
	"launchbay/ent/secret"
	"launchbay/internal/dto"
	"launchbay/internal/handler"
	"launchbay/internal/repository"
	"launchbay/internal/secrets"
	"launchbay/internal/service"
	"launchbay/internal/targetvar"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humachi"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// reassignFixture is an application on a dimension group with a provider
// dimension, a sibling in the same application group on the same dimension
// group, and a second dimension group without provider to reassign to.
type reassignFixture struct {
	router   http.Handler
	client   *ent.Client
	org      *ent.Organization
	appGroup *ent.ApplicationGroup
	app      *ent.Application
	sibling  *ent.Application
	withProv *ent.DimensionGroup
	envOnly  *ent.DimensionGroup
	version  *ent.Version
	appPath  string
	// secrets stores values in the built-in database backend, and objects
	// records the artifact objects a deleted application's cleanup removes.
	secrets service.SecretService
	objects *recordedObjects
}

// recordedObjects stands in for artifact storage, recording each object
// deleted from it.
type recordedObjects struct {
	mu      sync.Mutex
	deleted []string
}

func (o *recordedObjects) DeleteObject(_ context.Context, path string) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.deleted = append(o.deleted, path)
	return nil
}

func setupReassignFixture(t *testing.T) *reassignFixture {
	t.Helper()
	client, _ := SetupTestDB(t)
	ctx := context.Background()

	org := CreateTestOrganization(t, client)
	CreateTestUser(t, client, org)

	dimGroup := func(name string, dimensions map[string][]string) *ent.DimensionGroup {
		group, err := client.DimensionGroup.Create().
			SetPublicID(uuid.New()).
			SetName(name).
			SetDescription(name).
			SetConfig(map[string]interface{}{"dimensions": dimensions}).
			SetOrganizationID(org.ID).
			Save(ctx)
		require.NoError(t, err)
		return group
	}
	withProv := dimGroup("with-provider", map[string][]string{"env": {"dev", "prod"}, "provider": {"aws", "azure"}})
	envOnly := dimGroup("env-only", map[string][]string{"env": {"dev", "prod"}})

	appGroup, err := client.ApplicationGroup.Create().
		SetPublicID(uuid.New()).SetName("Group").SetOrganizationID(org.ID).Save(ctx)
	require.NoError(t, err)

	newApp := func(name string) *ent.Application {
		app, err := client.Application.Create().
			SetPublicID(uuid.New()).
			SetName(name).
			SetApplicationgroupID(appGroup.ID).
			SetDimensiongroupID(withProv.ID).
			SetStepSequenceDefinition(map[string]interface{}{}).
			SetDeploymentRequirements(map[string]interface{}{"rules": []interface{}{
				map[string]interface{}{"name": "prod-only", "match": map[string]interface{}{"dimensions": map[string]interface{}{"env": []interface{}{"prod"}}}, "requirements": []interface{}{}},
				map[string]interface{}{"name": "azure", "match": map[string]interface{}{"dimensions": map[string]interface{}{"provider": []interface{}{"azure"}}}, "requirements": []interface{}{}},
			}}).
			Save(ctx)
		require.NoError(t, err)
		return app
	}
	app := newApp("App")
	sibling := newApp("Sibling")

	version, err := client.Version.Create().
		SetPublicID(uuid.New()).SetVersion("1.0.0").SetApplicationID(app.ID).
		SetMetadata(map[string]interface{}{}).Save(ctx)
	require.NoError(t, err)

	orgRepo := repository.NewOrganizationRepository(client)
	appGroupRepo := repository.NewApplicationGroupRepository(client)
	appRepo := repository.NewApplicationRepository(client)
	dimGroupRepo := repository.NewDimensionGroupRepository(client)
	deployRepo := repository.NewDeployRepository(client)
	currentVersionRepo := repository.NewApplicationCurrentVersionRepository(client)
	versionRepo := repository.NewVersionRepository(client)

	ring, err := secrets.NewKeyRing("v1:"+base64.StdEncoding.EncodeToString(make([]byte, 32)), "")
	require.NoError(t, err)
	registry, err := secrets.NewRegistry(secrets.BuiltInTypes(secrets.NewDatabaseBackend(repository.NewSecretValueRepository(client), ring)), nil)
	require.NoError(t, err)
	secretService := service.NewSecretService(
		repository.NewSecretRepository(client), orgRepo, repository.NewOrganizationBackendRepository(client),
		appGroupRepo, appRepo, dimGroupRepo, repository.NewSatelliteJobRepository(client),
		service.NewStepTypeRegistryService(repository.NewStepTypeRegistryRepository(client), orgRepo), registry)

	objects := &recordedObjects{}
	applicationService := service.NewApplicationService(appRepo, appGroupRepo, dimGroupRepo, orgRepo, currentVersionRepo, versionRepo, deployRepo,
		service.NewDeletedApplicationCleanup(secretService, objects))
	reassignService := service.NewDimensionGroupReassignService(orgRepo, appGroupRepo, appRepo, dimGroupRepo, deployRepo, currentVersionRepo, applicationService)

	router := chi.NewMux()
	router.Use(MockAuthMiddleware(t, client))
	api := humachi.New(router, huma.DefaultConfig("LaunchBay API", "0.0.1"))
	v1 := huma.NewGroup(api, "/api/v1")
	handler.NewApplicationHandler(applicationService, nil, nil).RegisterRoutes(v1)
	handler.NewDimensionGroupReassignHandler(reassignService).RegisterRoutes(v1)
	handler.NewInvalidDeploysHandler(service.NewInvalidDeploysService(orgRepo, appGroupRepo, appRepo, deployRepo)).RegisterRoutes(v1)
	handler.NewTargetVariablesHandler(service.NewTargetVariablesService(orgRepo, appGroupRepo, appRepo, secretService)).RegisterRoutes(v1)

	return &reassignFixture{
		router: router, client: client, org: org, appGroup: appGroup, app: app, sibling: sibling,
		withProv: withProv, envOnly: envOnly, version: version, secrets: secretService, objects: objects,
		appPath: fmt.Sprintf("/api/v1/organizations/%s/application-groups/%s/applications/%s", org.PublicID, appGroup.PublicID, app.PublicID),
	}
}

func (f *reassignFixture) do(t *testing.T, method, path string, body any) *httptest.ResponseRecorder {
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

func (f *reassignFixture) preview(t *testing.T, group *ent.DimensionGroup) dto.ReassignDimensionGroupPreviewResponseModel {
	t.Helper()
	w := f.do(t, http.MethodGet, f.appPath+"/reassign-preview?dimension_group_id="+group.PublicID.String(), nil)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var preview dto.ReassignDimensionGroupPreviewResponseModel
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &preview))
	return preview
}

func (f *reassignFixture) reassign(t *testing.T, group *ent.DimensionGroup) *httptest.ResponseRecorder {
	t.Helper()
	return f.do(t, http.MethodPost, f.appPath+"/reassign-dimension-group",
		dto.ReassignDimensionGroupRequestModel{DimensionGroupID: group.PublicID})
}

func (f *reassignFixture) deploy(t *testing.T, status deploy.Status, targets map[string]string) *ent.Deploy {
	t.Helper()
	dep, err := f.client.Deploy.Create().
		SetApplicationID(f.app.ID).SetVersionID(f.version.ID).
		SetStatus(status).SetTargets(targets).
		Save(context.Background())
	require.NoError(t, err)
	return dep
}

func (f *reassignFixture) currentDimensionGroup(t *testing.T) int {
	t.Helper()
	app, err := f.client.Application.Get(context.Background(), f.app.ID)
	require.NoError(t, err)
	return app.DimensionGroupID
}

func TestReassign_PreviewReportsWhatTheNewGroupWouldStrand(t *testing.T) {
	f := setupReassignFixture(t)
	ctx := context.Background()

	azure := map[string]string{"env": "prod", "provider": "azure"}
	aws := map[string]string{"env": "dev", "provider": "aws"}
	f.deploy(t, deploy.StatusSuccess, azure)
	live := f.deploy(t, deploy.StatusSuccess, azure)
	f.deploy(t, deploy.StatusFailure, aws)
	// Already invalid under the current group: not the reassign's doing.
	f.deploy(t, deploy.StatusFailure, map[string]string{"env": "staging", "provider": "aws"})

	_, err := f.client.ApplicationCurrentVersion.Create().
		SetApplicationID(f.app.ID).SetDimensionCombination(azure).
		SetCurrentVersionID(f.version.ID).SetCurrentDeployID(live.ID).
		Save(ctx)
	require.NoError(t, err)

	// Secrets do not depend on dimensions, so a reassign strands none of
	// them, at any scope.
	f.client.Secret.Create().
		SetName("APP_TOKEN").SetScope(secret.ScopeApplication).SetBackend("database").SetBackendKey("k1").
		SetOrganizationID(f.org.ID).SetApplicationID(f.app.ID).
		SaveX(ctx)
	f.client.Secret.Create().
		SetName("GROUP_TOKEN").SetScope(secret.ScopeApplicationGroup).SetBackend("database").SetBackendKey("k2").
		SetOrganizationID(f.org.ID).SetApplicationGroupID(f.appGroup.ID).
		SaveX(ctx)
	f.client.Secret.Create().
		SetName("ENV_TOKEN").SetScope(secret.ScopeApplication).SetBackend("database").SetBackendKey("k3").
		SetOrganizationID(f.org.ID).SetApplicationID(f.app.ID).
		SaveX(ctx)

	// Set directly: saving through the API would refuse the entry that
	// already names a dimension the current group does not declare.
	f.client.Application.UpdateOneID(f.app.ID).SetTargetVariables([]targetvar.TargetVariable{
		{Name: "target_server", Entries: []targetvar.Entry{
			{Value: "default", Priority: 50},
			{Dimensions: map[string][]string{"env": {"prod"}}, Value: "prod", Priority: 50},
			{Dimensions: map[string][]string{"provider": {"azure"}}, Value: "azure", Priority: 60},
		}},
		{Name: "region", Entries: []targetvar.Entry{
			// Already stranded under the current group: not the reassign's doing.
			{Dimensions: map[string][]string{"zone": {"a"}}, Value: "a", Priority: 50},
		}},
		{Name: "token", Entries: []targetvar.Entry{
			{Secret: "ENV_TOKEN", Priority: 50},
			{Dimensions: map[string][]string{"provider": {"azure"}}, Secret: "AZURE_TOKEN", Priority: 50},
		}},
	}).ExecX(ctx)

	preview := f.preview(t, f.envOnly)

	assert.False(t, preview.Unchanged)
	assert.Equal(t, 3, preview.InvalidDeployCount)
	assert.ElementsMatch(t, []map[string]string{azure, aws}, preview.InvalidCombinations)
	require.Len(t, preview.InvalidLiveVersions, 1)
	assert.Equal(t, azure, preview.InvalidLiveVersions[0].Dimensions)
	assert.Equal(t, "1.0.0", preview.InvalidLiveVersions[0].Version)

	require.Len(t, preview.DeploymentRules, 1)
	assert.Equal(t, "azure", preview.DeploymentRules[0].Name)
	assert.Equal(t, 1, preview.DeploymentRules[0].Index)

	assert.Equal(t, []dto.ReassignStrandedTargetVariable{
		{Name: "target_server", Entry: 3, Reason: `dimension "provider" is not declared`},
		{Name: "token", Entry: 2, Secret: ptr("AZURE_TOKEN"), Reason: `dimension "provider" is not declared`},
	}, preview.TargetVariables, "a secret entry is listed by the secret it names")

	assert.Empty(t, preview.BlockingDeploys)

	w := f.do(t, http.MethodGet, f.appPath+"/reassign-preview?dimension_group_id="+f.envOnly.PublicID.String(), nil)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var raw map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &raw))
	assert.NotContains(t, raw, "secrets", "the preview no longer lists secrets")
}

func TestReassign_PreviewOfTheCurrentGroupIsUnchanged(t *testing.T) {
	f := setupReassignFixture(t)
	f.deploy(t, deploy.StatusSuccess, map[string]string{"env": "prod", "provider": "azure"})

	preview := f.preview(t, f.withProv)
	assert.True(t, preview.Unchanged)
	assert.Zero(t, preview.InvalidDeployCount)

	w := f.do(t, http.MethodGet, f.appPath+"/reassign-preview?dimension_group_id="+f.envOnly.PublicID.String(), nil)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), `"target_variables":[]`, "an empty list, not null")
}

func TestReassign_ChangesThePointerAndNothingElse(t *testing.T) {
	f := setupReassignFixture(t)
	ctx := context.Background()
	azure := map[string]string{"env": "prod", "provider": "azure"}
	dep := f.deploy(t, deploy.StatusSuccess, azure)
	code, body := f.replaceTargetVariables(t, targetServer(
		map[string]any{"value": "default"},
		map[string]any{"dimensions": map[string]any{"provider": []string{"azure"}}, "value": "azure-server"},
	))
	require.Equal(t, http.StatusOK, code, body)
	variablesBefore := f.getTargetVariables(t)
	before, err := f.client.Application.Get(ctx, f.app.ID)
	require.NoError(t, err)

	w := f.reassign(t, f.envOnly)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var detail dto.ApplicationDetailResponseModel
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &detail))
	assert.Equal(t, f.envOnly.PublicID, detail.DimensionGroupID)

	after, err := f.client.Application.Get(ctx, f.app.ID)
	require.NoError(t, err)
	assert.Equal(t, f.envOnly.ID, after.DimensionGroupID)
	assert.Equal(t, before.DeploymentRequirements, after.DeploymentRequirements)
	assert.Equal(t, before.TargetVariables, after.TargetVariables)
	assert.Equal(t, variablesBefore, f.getTargetVariables(t), "an entry naming provider is left as it is")
	reloaded, err := f.client.Deploy.Get(ctx, dep.ID)
	require.NoError(t, err)
	assert.Equal(t, azure, reloaded.Targets)

	// Reassigning back makes the target valid again: the preview of going
	// forward once more counts it again, which it could not if it had been
	// changed or removed.
	require.Equal(t, http.StatusOK, f.reassign(t, f.withProv).Code)
	assert.Equal(t, f.withProv.ID, f.currentDimensionGroup(t))
	assert.Equal(t, 1, f.preview(t, f.envOnly).InvalidDeployCount)
}

func TestReassign_RefusedWhileADeployHasNotFinished(t *testing.T) {
	for _, status := range []deploy.Status{deploy.StatusPending, deploy.StatusAccepted, deploy.StatusRunning, deploy.StatusCancelling} {
		t.Run(string(status), func(t *testing.T) {
			f := setupReassignFixture(t)
			dep := f.deploy(t, status, map[string]string{"env": "dev", "provider": "aws"})

			preview := f.preview(t, f.envOnly)
			require.Len(t, preview.BlockingDeploys, 1)
			assert.Equal(t, dep.PublicID, preview.BlockingDeploys[0].DeployID)

			w := f.reassign(t, f.envOnly)
			assert.Equal(t, http.StatusConflict, w.Code)
			assert.Contains(t, w.Body.String(), dep.PublicID.String())
			assert.Equal(t, f.withProv.ID, f.currentDimensionGroup(t))
		})
	}
}

func TestReassign_ToAGroupInAnotherOrganizationIsNotFound(t *testing.T) {
	f := setupReassignFixture(t)
	other := f.client.Organization.Create().
		SetPublicID(uuid.New()).SetName("other-org").SetDisplayName("Other").
		SaveX(context.Background())
	foreign, err := f.client.DimensionGroup.Create().
		SetPublicID(uuid.New()).SetName("foreign").SetDescription("foreign").
		SetConfig(map[string]interface{}{"dimensions": map[string][]string{"env": {"dev"}}}).
		SetOrganizationID(other.ID).
		Save(context.Background())
	require.NoError(t, err)

	assert.Equal(t, http.StatusNotFound, f.reassign(t, foreign).Code)
	assert.Equal(t, f.withProv.ID, f.currentDimensionGroup(t))
}

func TestReassign_UpdateNoLongerAcceptsADimensionGroup(t *testing.T) {
	f := setupReassignFixture(t)

	w := f.do(t, http.MethodPut, f.appPath, map[string]any{"dimension_group_id": f.envOnly.PublicID})
	assert.Equal(t, http.StatusUnprocessableEntity, w.Code, w.Body.String())
	assert.Equal(t, f.withProv.ID, f.currentDimensionGroup(t))
}

// A deploy whose targets were validated against the old group must not be
// created once the application has been reassigned, and a reassign must not
// succeed once a deploy is in. Racing the two many times, every outcome is one
// or the other, never both.
func TestReassign_RacesWithDeployCreation(t *testing.T) {
	f := setupReassignFixture(t)
	ctx := context.Background()
	appRepo := repository.NewApplicationRepository(f.client)
	deployRepo := repository.NewDeployRepository(f.client)
	target := map[string]string{"env": "dev", "provider": "aws"}

	// The deterministic case: validated against a group the application no
	// longer uses.
	_, err := deployRepo.Create(ctx, f.envOnly, target, nil, nil, nil, f.version.ID, f.app.ID, repository.DeployCreatedBy{}, nil, nil)
	assert.ErrorIs(t, err, repository.ErrDimensionGroupChanged)

	for i := 0; i < 25; i++ {
		// Start each round on the old group with nothing live.
		f.client.Deploy.Update().Where(deploy.StatusEQ(deploy.StatusPending)).SetStatus(deploy.StatusSuccess).ExecX(ctx)
		f.client.Application.UpdateOneID(f.app.ID).SetDimensiongroupID(f.withProv.ID).ExecX(ctx)
		etag := repository.ApplicationETag(f.client.Application.GetX(ctx, f.app.ID))

		var wg sync.WaitGroup
		var deployErr, reassignErr error
		var blocking []*ent.Deploy
		wg.Add(2)
		go func() {
			defer wg.Done()
			_, deployErr = deployRepo.Create(ctx, f.withProv, target, nil, nil, nil, f.version.ID, f.app.ID, repository.DeployCreatedBy{}, nil, nil)
		}()
		go func() {
			defer wg.Done()
			_, blocking, reassignErr = appRepo.ReassignDimensionGroup(ctx, f.app.PublicID, f.appGroup.ID, f.envOnly.ID, etag, false)
		}()
		wg.Wait()
		require.NoError(t, reassignErr)

		reassigned := len(blocking) == 0
		deployed := deployErr == nil
		if !deployed {
			require.ErrorIs(t, deployErr, repository.ErrDimensionGroupChanged)
		}
		assert.True(t, reassigned != deployed, "round %d: exactly one of the deploy and the reassign may win (deployed=%v reassigned=%v)", i, deployed, reassigned)
	}
}

// A step sequence reading a dimension the new group does not declare is not
// a reason to refuse the reassign, as nothing else it strands is: the preview
// lists each such read, and a deploy is refused until the step sequence is
// changed.
func TestReassign_PreviewListsStepSequenceReadsOfADimensionItWouldRemove(t *testing.T) {
	f := setupReassignFixture(t)
	f.client.Application.UpdateOneID(f.app.ID).SetStepSequenceDefinition(map[string]interface{}{
		"type": "StepSequence/v1",
		"name": "test",
		"spec": map[string]interface{}{"deploy": map[string]interface{}{"hooks": map[string]interface{}{
			"execute": map[string]interface{}{"steps": []interface{}{map[string]interface{}{
				"name": "log", "type": "stdlib.log",
				"spec": map[string]interface{}{"message": `{{ target.env }} {{ target.provider }} {{ target.zone }} {{ target.provider|default:"none" }}`},
			}}},
		}}},
	}).ExecX(context.Background())

	preview := f.preview(t, f.envOnly)
	assert.Equal(t, []dto.ReassignStrandedReference{{
		Reference: "target.provider",
		Location:  `step "log" (at spec.deploy.hooks.execute.steps[0].spec.message)`,
		Reason:    "the application's dimension group has no dimension provider; target holds the deploy target's dimensions: env",
	}}, preview.StepSequenceReferences, "target.zone is already undefined, and a default makes provider optional")

	require.Equal(t, http.StatusOK, f.reassign(t, f.envOnly).Code)
}
