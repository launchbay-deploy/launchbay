package e2e

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"launchbay/ent"
	"launchbay/ent/deploy"
	"launchbay/ent/deploystep"
	"launchbay/internal/dto"
	"launchbay/internal/queue"
	"launchbay/internal/repository"
	"launchbay/internal/secrets"

	"github.com/google/uuid"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The deploy fixture's application is on a group declaring environment (dev,
// staging, prod) and region (eu, us).

func (f *deployFixture) replaceTargetVariables(t *testing.T, body any) {
	t.Helper()
	recorder := f.do(t, http.MethodPut, strings.TrimSuffix(f.deploysPath, "/deploys")+"/target-variables", body)
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
}

func (f *deployFixture) getDeploy(t *testing.T, id uuid.UUID) dto.DeployDetailResponseModel {
	t.Helper()
	recorder := f.do(t, http.MethodGet, f.deploysPath+"/"+id.String(), nil)
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	var out dto.DeployDetailResponseModel
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &out))
	return out
}

// runLogStep runs the log step setStepSequence gave the application, with the
// given message, for a deploy the way the step worker does, and returns what
// it logged. The deploy's steps are written here rather than by the
// initialize worker, which needs River.
func (f *deployFixture) runLogStep(t *testing.T, deployID uuid.UUID, message string) string {
	t.Helper()
	registry, err := secrets.NewRegistry(secrets.BuiltInTypes(nil), nil)
	require.NoError(t, err)
	return f.runLogStepWithBackends(t, deployID, message, registry)
}

// runLogStepWithBackends is runLogStep with the secret backends the worker can
// read, so a step can resolve the secrets it references.
func (f *deployFixture) runLogStepWithBackends(t *testing.T, deployID uuid.UUID, message string, registry *secrets.Registry) string {
	t.Helper()
	ran := f.runStep(t, deployID, "stdlib.log", map[string]interface{}{"message": message}, registry)
	require.Equal(t, deploystep.StatusSuccess, ran.Status, ran.ErrorMessage)
	return ran.Output
}

// runStep runs one step of the given type and config for a deploy the way the
// step worker does, and returns the step as the worker left it. A step whose
// type is in the step type registry is handed to a satellite, so it is left
// running with a satellite job, or failed if no satellite can take it.
func (f *deployFixture) runStep(t *testing.T, deployID uuid.UUID, stepType string, config map[string]interface{}, registry *secrets.Registry) *ent.DeployStep {
	t.Helper()
	ctx := context.Background()

	dep, err := f.client.Deploy.Query().Where(deploy.PublicID(deployID)).Only(ctx)
	require.NoError(t, err)
	dep, err = dep.Update().SetStatus(deploy.StatusRunning).SetCurrentHook("execute").Save(ctx)
	require.NoError(t, err)

	step, err := f.client.DeployStep.Create().
		SetPublicID(uuid.New()).
		SetDeployID(dep.ID).
		SetHookName("execute").
		SetStepIndex(0).
		SetStepType(stepType).
		SetStepConfig(config).
		SetStatus(deploystep.StatusPending).
		Save(ctx)
	require.NoError(t, err)

	deployRepo := repository.NewDeployRepository(f.client)
	worker := queue.NewExecuteStepWorker(
		deployRepo,
		repository.NewDeployStepRepository(f.client),
		repository.NewStepTypeRegistryRepository(f.client),
		repository.NewSatelliteRepository(f.client),
		repository.NewSatelliteJobRepository(f.client),
		repository.NewConnectionRepository(f.client),
		repository.NewDeployLogRepository(f.client),
		repository.NewLogLineRepository(f.client),
		repository.NewSecretRepository(f.client),
		registry,
		repository.NewOrganizationBackendRepository(f.client),
		queue.NewMockDeployCompletion(deployRepo, repository.NewApplicationCurrentVersionRepository(f.client)),
		"", "",
	)
	// Moving on to the next step needs River, and handing a step to a satellite
	// needs NATS, neither of which e2e tests run; the step itself has been
	// executed, or its satellite job created, by then.
	_ = worker.Work(ctx, &river.Job[queue.ExecuteStepJobArgs]{
		JobRow: &rivertype.JobRow{ID: 1, Attempt: 1, Kind: "execute_step", CreatedAt: time.Now()},
		Args: queue.ExecuteStepJobArgs{
			DeployID: deployID.String(), StepID: step.PublicID.String(), HookName: "execute", StepIndex: 0,
		},
	})

	ran, err := f.client.DeployStep.Get(ctx, step.ID)
	require.NoError(t, err)
	return ran
}

// literals is how a deploy shows target variables with literal values.
func literals(values map[string]string) map[string]dto.TargetVariableValueResponseModel {
	out := make(map[string]dto.TargetVariableValueResponseModel, len(values))
	for name, value := range values {
		out[name] = dto.TargetVariableValueResponseModel{Value: ptr(value)}
	}
	return out
}

func targetServerByEnvironment() map[string]any {
	return map[string]any{"variables": []any{
		map[string]any{"name": "target_server", "entries": []any{
			map[string]any{"value": "non-prod-server"},
			map[string]any{"dimensions": map[string]any{"environment": []string{"prod"}}, "value": "prod-server"},
		}},
		map[string]any{"name": "eu_only", "entries": []any{
			map[string]any{"dimensions": map[string]any{"region": []string{"eu"}}, "value": "in-eu"},
		}},
	}}
}

func TestDeployTargetVariables_AStepReadsTheResolvedValue(t *testing.T) {
	fixture, cleanup := setupSecretDeployFixture(t)
	defer cleanup()
	fixture.replaceTargetVariables(t, targetServerByEnvironment())
	message := "deploying to {{ vars.target_server }} in {{ target.environment }}"
	fixture.setStepSequence(t, message)

	recorder, created := fixture.deploy(t, map[string]string{"environment": "prod", "region": "us"})
	require.Equal(t, http.StatusCreated, recorder.Code, recorder.Body.String())
	assert.Equal(t, literals(map[string]string{"target_server": "prod-server"}), created.TargetVariables,
		"eu_only has no entry for us, so it has no value here")

	output := fixture.runLogStep(t, created.ID, message)
	assert.Contains(t, output, "deploying to prod-server in prod")
}

func TestDeployTargetVariables_AnEditAfterwardsDoesNotChangeTheDeploy(t *testing.T) {
	fixture, cleanup := setupSecretDeployFixture(t)
	defer cleanup()
	fixture.replaceTargetVariables(t, targetServerByEnvironment())
	message := "deploying to {{ vars.target_server }}"
	fixture.setStepSequence(t, message)

	recorder, created := fixture.deploy(t, map[string]string{"environment": "dev", "region": "eu"})
	require.Equal(t, http.StatusCreated, recorder.Code, recorder.Body.String())
	want := literals(map[string]string{"target_server": "non-prod-server", "eu_only": "in-eu"})
	assert.Equal(t, want, created.TargetVariables)

	fixture.replaceTargetVariables(t, map[string]any{"variables": []any{
		map[string]any{"name": "target_server", "entries": []any{map[string]any{"value": "changed"}}},
	}})

	assert.Equal(t, want, fixture.getDeploy(t, created.ID).TargetVariables)
	output := fixture.runLogStep(t, created.ID, message)
	assert.Contains(t, output, "deploying to non-prod-server")
}

func TestDeployTargetVariables_AnApplicationWithNoneHasNone(t *testing.T) {
	fixture, cleanup := setupSecretDeployFixture(t)
	defer cleanup()
	fixture.setStepSequence(t, "hello")

	recorder, created := fixture.deploy(t, prodTarget())
	require.Equal(t, http.StatusCreated, recorder.Code, recorder.Body.String())
	assert.Contains(t, recorder.Body.String(), `"target_variables":{}`, "an empty object, not null")
	assert.Empty(t, created.TargetVariables)
}

// assertRefused checks a deploy was refused before anything was queued.
func (f *deployFixture) assertRefused(t *testing.T, recorder *httptest.ResponseRecorder) string {
	t.Helper()
	require.Equal(t, http.StatusBadRequest, recorder.Code, recorder.Body.String())
	count, err := f.client.Deploy.Query().Count(context.Background())
	require.NoError(t, err)
	assert.Zero(t, count, "nothing is queued for a deploy that reads a target variable with no value")
	return recorder.Body.String()
}

func TestDeployTargetVariables_ReadingOneThatDoesNotExistRefusesTheDeploy(t *testing.T) {
	fixture, cleanup := setupSecretDeployFixture(t)
	defer cleanup()
	fixture.replaceTargetVariables(t, targetServerByEnvironment())
	fixture.setStepSequence(t, "deploying to {{ vars.db_host }}")

	recorder, _ := fixture.deploy(t, prodTarget())
	body := fixture.assertRefused(t, recorder)
	assert.Contains(t, body, "db_host", "the message names the variable")
	assert.Contains(t, body, "does not declare", "and says it does not exist")
}

func TestDeployTargetVariables_ReadingOneWithNoEntryForTheTargetRefusesTheDeploy(t *testing.T) {
	fixture, cleanup := setupSecretDeployFixture(t)
	defer cleanup()
	fixture.replaceTargetVariables(t, targetServerByEnvironment())
	fixture.setStepSequence(t, "deploying {{ vars.eu_only|upper }}")

	recorder, _ := fixture.deploy(t, map[string]string{"environment": "prod", "region": "us"})
	body := fixture.assertRefused(t, recorder)
	assert.Contains(t, body, "eu_only", "the message names the variable")
	assert.Contains(t, body, "environment=prod, region=us", "and the deploy target")

	accepted, created := fixture.deploy(t, map[string]string{"environment": "prod", "region": "eu"})
	require.Equal(t, http.StatusCreated, accepted.Code, accepted.Body.String())
	assert.Equal(t, ptr("in-eu"), created.TargetVariables["eu_only"].Value, "a target it has an entry for deploys")
}

func TestDeployTargetVariables_EveryVariableWithNoValueIsNamedAtOnce(t *testing.T) {
	fixture, cleanup := setupSecretDeployFixture(t)
	defer cleanup()
	fixture.replaceTargetVariables(t, targetServerByEnvironment())
	fixture.setStepSequence(t, "{{ vars.db_host }} {{ vars.zone }} {{ vars.target_server }} {% if vars.eu_only %}eu{% endif %}")

	recorder, _ := fixture.deploy(t, map[string]string{"environment": "prod", "region": "us"})
	body := fixture.assertRefused(t, recorder)
	for _, name := range []string{"db_host", "zone"} {
		assert.Contains(t, body, name)
	}
	assert.NotContains(t, body, "target_server", "a variable with a value is not named")
	// Absence is meaningful in a tag, as for any template variable.
	assert.NotContains(t, body, "eu_only", "a variable only tested in a tag is optional")
}

func TestDeployTargetVariables_AnEmptyStringIsAValue(t *testing.T) {
	fixture, cleanup := setupSecretDeployFixture(t)
	defer cleanup()
	fixture.replaceTargetVariables(t, map[string]any{"variables": []any{
		map[string]any{"name": "suffix", "entries": []any{map[string]any{"value": ""}}},
	}})
	message := "deploying[{{ vars.suffix }}]"
	fixture.setStepSequence(t, message)

	recorder, created := fixture.deploy(t, prodTarget())
	require.Equal(t, http.StatusCreated, recorder.Code, recorder.Body.String())
	assert.Equal(t, literals(map[string]string{"suffix": ""}), created.TargetVariables)
	assert.Contains(t, fixture.runLogStep(t, created.ID, message), "deploying[]")
}

// A tie is refused when saved, but a later change to the dimension group can
// make a combination valid that entries tie on. A deploy there is refused,
// whether or not a step reads the variable, rather than either value being
// picked silently.
func TestDeployTargetVariables_ATieCreatedByAGroupChangeRefusesTheDeploy(t *testing.T) {
	fixture, cleanup := setupSecretDeployFixture(t)
	defer cleanup()
	ctx := context.Background()
	dimensions := map[string][]string{"environment": {"dev", "staging", "prod"}, "region": {"eu", "us"}}
	setRules := func(rules []map[string]interface{}) {
		fixture.client.DimensionGroup.UpdateOneID(fixture.app.DimensionGroupID).
			SetConfig(map[string]interface{}{"dimensions": dimensions, "rules": rules}).
			ExecX(ctx)
	}

	// prod in eu is forbidden, so the entries below tie only where no deploy
	// can go, and saving them is accepted.
	setRules([]map[string]interface{}{{
		"when":      map[string][]string{"environment": {"prod"}},
		"then":      map[string][]string{"region": {"eu"}},
		"rule_type": "forbid",
	}})
	fixture.replaceTargetVariables(t, map[string]any{"variables": []any{
		map[string]any{"name": "target_server", "entries": []any{
			map[string]any{"dimensions": map[string]any{"environment": []string{"prod"}}, "value": "prod-server"},
			map[string]any{"dimensions": map[string]any{"region": []string{"eu"}}, "value": "eu-server"},
		}},
	}})
	fixture.setStepSequence(t, "hello")

	// Lifting the rule makes prod in eu a valid combination, where they tie.
	setRules([]map[string]interface{}{})

	recorder, _ := fixture.deploy(t, map[string]string{"environment": "prod", "region": "eu"})
	body := fixture.assertRefused(t, recorder)
	assert.Contains(t, body, "target_server", "the message names the variable")
	assert.Contains(t, body, "entries 1 and 2", "the entries that tie")
	assert.Contains(t, body, "environment=prod, region=eu", "and the deploy target")

	accepted, created := fixture.deploy(t, map[string]string{"environment": "prod", "region": "us"})
	require.Equal(t, http.StatusCreated, accepted.Code, accepted.Body.String())
	assert.Equal(t, ptr("prod-server"), created.TargetVariables["target_server"].Value, "a target without a tie deploys")
}

func TestDeployTargetVariables_GapsNoStepReadsRefuseNothing(t *testing.T) {
	fixture, cleanup := setupSecretDeployFixture(t)
	defer cleanup()
	fixture.replaceTargetVariables(t, targetServerByEnvironment())
	fixture.setStepSequence(t, "deploying to {{ vars.target_server }}; eu_only is not read, and neither is vars.eu_only outside a tag")

	recorder, created := fixture.deploy(t, map[string]string{"environment": "dev", "region": "us"})
	require.Equal(t, http.StatusCreated, recorder.Code, recorder.Body.String())
	assert.Equal(t, literals(map[string]string{"target_server": "non-prod-server"}), created.TargetVariables)
}
