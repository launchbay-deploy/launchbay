package e2e

import (
	"encoding/json"
	"launchbay/ent"
	"launchbay/internal/dto"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The deploy detail response carries the deploy's steps, which is what a
// progress view renders. Two things about them are easy to get wrong and are
// what these tests pin down: the order they come back in, and the fact that a
// step's output and configuration are not part of the response.

// TestDeployDetailReturnsStepsInExecutionOrder checks the ordering, which is
// neither the order the rows were written in nor alphabetical by hook.
func TestDeployDetailReturnsStepsInExecutionOrder(t *testing.T) {
	router, client, cleanup := setupDeployRouter(t)
	defer cleanup()

	org := CreateTestOrganization(t, client)
	CreateTestUser(t, client, org)
	app, appGroup, version := createDeployFixtures(t, client, org)

	deploy, err := client.Deploy.Create().
		SetApplication(app).
		SetVersion(version).
		SetStatus("running").
		SetTargets(map[string]string{"environment": "dev"}).
		Save(t.Context())
	require.NoError(t, err)

	// Written in an order that is neither the execution order nor the order
	// the response should use, so that a response in insertion order fails.
	written := []struct {
		hook  string
		index int
		name  string
	}{
		{"post", 0, "Notify Slack"},
		{"onFailure", 0, "Roll back"},
		{"execute", 1, "Deploy Application"},
		{"pre", 0, "Resolve dimensions"},
		{"execute", 0, "Build image"},
	}
	for _, step := range written {
		_, err := client.DeployStep.Create().
			SetDeployID(deploy.ID).
			SetHookName(step.hook).
			SetStepIndex(step.index).
			SetStepName(step.name).
			SetStepType("ExecuteGithubActionsV1").
			SetStepConfig(map[string]interface{}{"repo": "acme/test-app"}).
			Save(t.Context())
		require.NoError(t, err)
	}

	detail := getDeployDetail(t, router, org, appGroup, app, deploy)

	// Hooks in the order they run, and steps by index within each hook.
	want := []string{
		"Resolve dimensions", // pre
		"Build image",        // execute 0
		"Deploy Application", // execute 1
		"Notify Slack",       // post
		"Roll back",          // onFailure
	}
	got := make([]string, len(detail.Steps))
	for i, step := range detail.Steps {
		got[i] = step.StepName
	}
	assert.Equal(t, want, got)
}

// TestDeployDetailStepFieldsAndOmissions checks what one step carries, and
// that the fields deliberately left out stay out: output can be megabytes and
// belongs to the log stream, and step configuration can hold rendered secret
// placeholders.
func TestDeployDetailStepFieldsAndOmissions(t *testing.T) {
	router, client, cleanup := setupDeployRouter(t)
	defer cleanup()

	org := CreateTestOrganization(t, client)
	CreateTestUser(t, client, org)
	app, appGroup, version := createDeployFixtures(t, client, org)

	deploy, err := client.Deploy.Create().
		SetApplication(app).
		SetVersion(version).
		SetStatus("failure").
		SetTargets(map[string]string{"environment": "dev"}).
		Save(t.Context())
	require.NoError(t, err)

	started := time.Now().Add(-2 * time.Minute).UTC().Truncate(time.Second)
	completed := started.Add(90 * time.Second)

	_, err = client.DeployStep.Create().
		SetDeployID(deploy.ID).
		SetHookName("execute").
		SetStepIndex(0).
		SetStepName("Build image").
		SetStepType("ExecuteGithubActionsV1").
		SetStepConfig(map[string]interface{}{"token": "should-not-be-served"}).
		SetStatus("failure").
		SetOutput("a very long build log that belongs to the log stream").
		SetErrorMessage("exit status 1").
		SetStartedAt(started).
		SetCompletedAt(completed).
		Save(t.Context())
	require.NoError(t, err)

	// A step that has not run yet: no timestamps, no error.
	_, err = client.DeployStep.Create().
		SetDeployID(deploy.ID).
		SetHookName("execute").
		SetStepIndex(1).
		SetStepName("Smoke test").
		SetStepType("ExecuteGithubActionsV1").
		SetStepConfig(map[string]interface{}{}).
		SetStatus("pending").
		Save(t.Context())
	require.NoError(t, err)

	body := getDeployDetailBody(t, router, org, appGroup, app, deploy)

	var detail dto.DeployDetailResponseModel
	require.NoError(t, json.Unmarshal(body, &detail))
	require.Len(t, detail.Steps, 2)

	ran := detail.Steps[0]
	assert.Equal(t, "execute", ran.Hook)
	assert.Equal(t, 0, ran.StepIndex)
	assert.Equal(t, "Build image", ran.StepName)
	assert.Equal(t, "ExecuteGithubActionsV1", ran.StepType)
	assert.Equal(t, "failure", ran.Status)
	assert.Equal(t, "exit status 1", ran.ErrorMessage)
	require.NotNil(t, ran.StartedAt)
	require.NotNil(t, ran.CompletedAt)
	assert.Equal(t, started, ran.StartedAt.UTC().Truncate(time.Second))
	assert.Equal(t, completed, ran.CompletedAt.UTC().Truncate(time.Second))

	pending := detail.Steps[1]
	assert.Equal(t, "pending", pending.Status)
	assert.Nil(t, pending.StartedAt, "a step that has not started has no start time")
	assert.Nil(t, pending.CompletedAt)
	assert.Empty(t, pending.ErrorMessage)

	// Checked against the raw payload rather than the decoded struct: the
	// struct cannot hold these fields, so decoding would hide them being sent.
	assert.NotContains(t, string(body), "should-not-be-served", "step config must not be served")
	assert.NotContains(t, string(body), "belongs to the log stream", "step output must not be served")
}

// TestDeployDetailWithoutStepsOmitsTheField covers a deploy that has not been
// initialised yet, which is every deploy for the moment between being created
// and the queue expanding its step sequence.
func TestDeployDetailWithoutStepsOmitsTheField(t *testing.T) {
	router, client, cleanup := setupDeployRouter(t)
	defer cleanup()

	org := CreateTestOrganization(t, client)
	CreateTestUser(t, client, org)
	app, appGroup, version := createDeployFixtures(t, client, org)

	deploy, err := client.Deploy.Create().
		SetApplication(app).
		SetVersion(version).
		SetStatus("pending").
		SetTargets(map[string]string{"environment": "dev"}).
		Save(t.Context())
	require.NoError(t, err)

	detail := getDeployDetail(t, router, org, appGroup, app, deploy)
	assert.Empty(t, detail.Steps)
}

// createDeployFixtures builds the application a deploy needs, directly through
// Ent. The HTTP path for creating these is covered by the other deploy tests;
// repeating it here would be several hundred lines that test nothing new.
func createDeployFixtures(t *testing.T, client *ent.Client, org *ent.Organization) (*ent.Application, *ent.ApplicationGroup, *ent.Version) {
	t.Helper()

	config := map[string]interface{}{
		"dimensions": map[string]interface{}{
			"environment": []interface{}{"dev", "prod"},
		},
	}

	dimGroup, err := client.DimensionGroup.Create().
		SetPublicID(uuid.New()).
		SetName("steps-test-dimensions").
		SetOrganizationID(org.ID).
		SetConfig(config).
		Save(t.Context())
	require.NoError(t, err)

	appGroup, err := client.ApplicationGroup.Create().
		SetPublicID(uuid.New()).
		SetName("steps-test-group").
		SetOrganizationID(org.ID).
		Save(t.Context())
	require.NoError(t, err)

	app, err := client.Application.Create().
		SetPublicID(uuid.New()).
		SetName("steps-test-app").
		SetApplicationgroupID(appGroup.ID).
		SetDimensiongroupID(dimGroup.ID).
		Save(t.Context())
	require.NoError(t, err)

	version, err := client.Version.Create().
		SetPublicID(uuid.New()).
		SetVersion("1.0.0").
		SetApplicationID(app.ID).
		Save(t.Context())
	require.NoError(t, err)

	return app, appGroup, version
}

func getDeployDetailBody(t *testing.T, router http.Handler, org *ent.Organization, appGroup *ent.ApplicationGroup, app *ent.Application, deploy *ent.Deploy) []byte {
	t.Helper()

	url := "/api/v1/organizations/" + org.PublicID.String() +
		"/application-groups/" + appGroup.PublicID.String() +
		"/applications/" + app.PublicID.String() +
		"/deploys/" + deploy.PublicID.String()

	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, url, nil))
	require.Equal(t, http.StatusOK, w.Code, "body: %s", w.Body.String())
	return w.Body.Bytes()
}

func getDeployDetail(t *testing.T, router http.Handler, org *ent.Organization, appGroup *ent.ApplicationGroup, app *ent.Application, deploy *ent.Deploy) dto.DeployDetailResponseModel {
	t.Helper()

	var detail dto.DeployDetailResponseModel
	require.NoError(t, json.Unmarshal(getDeployDetailBody(t, router, org, appGroup, app, deploy), &detail))
	return detail
}
