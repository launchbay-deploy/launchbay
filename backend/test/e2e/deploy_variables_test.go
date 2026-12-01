package e2e

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"launchbay/ent/artifact"
	"launchbay/internal/dto"
	"launchbay/internal/repository"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A step reads every template variable under a namespace that says where it
// came from: target.<dimension>, version.name, version.metadata.<key>,
// version.artifacts.<name>.url, deploy.previous_version, deploy.deployed_by
// and vars.<name>. Nothing user-defined is a top-level name, so no name can
// collide with another source.

// fakeSigner signs an artifact's storage path into a recognisable URL.
type fakeSigner struct{}

func (fakeSigner) GenerateDownloadURL(_ context.Context, objectPath string) (string, error) {
	return "https://signed.example/" + objectPath, nil
}

// withArtifact gives the fixture's version a ready artifact, stored at
// store/<name>.
func (f *deployFixture) withArtifact(t *testing.T, name string) {
	t.Helper()
	f.client.Artifact.Create().
		SetPublicID(uuid.New()).SetName(name).SetSize(1).SetChecksum("sum").
		SetStatus(artifact.StatusReady).SetStoragePath("store/" + name).
		SetVersionID(f.version.ID).
		SaveX(context.Background())
}

// setStepSequenceAskingForArtifacts is setStepSequence with the step sequence
// asking for the named artifacts, which is what gets them a download URL.
func (f *deployFixture) setStepSequenceAskingForArtifacts(t *testing.T, message string, artifacts ...string) {
	t.Helper()
	f.setStepSequence(t, message)
	app := f.client.Application.GetX(context.Background(), f.app.ID)
	definition := app.StepSequenceDefinition
	var refs []interface{}
	for _, name := range artifacts {
		refs = append(refs, map[string]interface{}{"name": name})
	}
	definition["spec"].(map[string]interface{})["deploy"].(map[string]interface{})["artifacts"] = refs
	f.client.Application.UpdateOneID(f.app.ID).SetStepSequenceDefinition(definition).SaveX(context.Background())
}

func (f *deployFixture) setMetadata(t *testing.T, metadata map[string]interface{}) {
	t.Helper()
	f.version = f.client.Version.UpdateOne(f.version).SetMetadata(metadata).SaveX(context.Background())
}

// deployWithAPIKey creates a deploy the way an API-key caller would.
func (f *deployFixture) deployWithAPIKey(t *testing.T, target map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	return f.doAs(t, "api_key", http.MethodPost, f.deploysPath, dto.CreateDeployRequestModel{
		VersionID: f.version.PublicID,
		Targets:   target,
	})
}

func TestDeployVariables_AStepReadsEachSourceThroughItsNamespace(t *testing.T) {
	fixture, cleanup := setupDeployFixture(t, envDimensions(), fakeSigner{})
	defer cleanup()
	ctx := context.Background()
	fixture.setMetadata(t, map[string]interface{}{
		"git_sha": "abc123",
		"build":   map[string]interface{}{"number": "42"},
	})
	fixture.withArtifact(t, "app")
	fixture.replaceTargetVariables(t, targetServerByEnvironment())
	message := "env={{ target.environment }} region={{ target.region }} version={{ version.name }} " +
		"sha={{ version.metadata.git_sha }} build={{ version.metadata.build.number }} " +
		"url={{ version.artifacts.app.url }} server={{ vars.target_server }} " +
		"by={{ deploy.deployed_by }} previous={{ deploy.previous_version }}"
	fixture.setStepSequenceAskingForArtifacts(t, message, "app")

	// What the target ran before this deploy.
	earlier := fixture.client.Version.Create().
		SetPublicID(uuid.New()).SetVersion("0.9.0").SetApplicationID(fixture.app.ID).
		SaveX(ctx)
	earlierDeploy := fixture.client.Deploy.Create().
		SetPublicID(uuid.New()).SetStatus("success").SetTargets(prodTarget()).
		SetVersionID(earlier.ID).SetApplicationID(fixture.app.ID).
		SaveX(ctx)
	_, err := repository.NewApplicationCurrentVersionRepository(fixture.client).
		UpsertCurrentVersion(ctx, fixture.app.ID, prodTarget(), earlier.ID, earlierDeploy.ID)
	require.NoError(t, err)

	recorder, created := fixture.deploy(t, prodTarget())
	require.Equal(t, http.StatusCreated, recorder.Code, recorder.Body.String())

	user := fixture.client.User.Query().FirstX(ctx)
	output := fixture.runLogStep(t, created.ID, message)
	assert.Contains(t, output, "env=prod region=eu version=1.0.0 sha=abc123 build=42 "+
		"url=https://signed.example/store/app server=prod-server "+
		"by="+user.Username+" previous=0.9.0")
}

func TestDeployVariables_WhoAndWhatBeforeAreEmptyNotMissing(t *testing.T) {
	fixture, cleanup := setupSecretDeployFixture(t)
	defer cleanup()
	message := "by=[{{ deploy.deployed_by }}] previous=[{{ deploy.previous_version }}]"
	fixture.setStepSequence(t, message)

	// Started with an API key, and the first deploy to its target.
	recorder := fixture.deployWithAPIKey(t, prodTarget())
	require.Equal(t, http.StatusCreated, recorder.Code, recorder.Body.String())
	created := decodeCreatedDeploy(t, recorder)

	deployNamespace := created.Variables["deploy"].(map[string]any)
	assert.Equal(t, map[string]any{"deployed_by": "", "previous_version": ""}, deployNamespace)
	assert.Contains(t, fixture.runLogStep(t, created.ID, message), "by=[] previous=[]")
}

// The deploy records its variables in namespaces too, and nothing
// user-defined sits at the top level.
func TestDeployVariables_TheDeployRecordsNamespacesOnly(t *testing.T) {
	fixture, cleanup := setupSecretDeployFixture(t)
	defer cleanup()
	fixture.setMetadata(t, map[string]interface{}{"git_sha": "abc123"})
	fixture.setStepSequence(t, "hello")

	recorder, created := fixture.deploy(t, prodTarget())
	require.Equal(t, http.StatusCreated, recorder.Code, recorder.Body.String())

	keys := make([]string, 0, len(created.Variables))
	for key := range created.Variables {
		keys = append(keys, key)
	}
	assert.ElementsMatch(t, []string{"target", "version", "deploy", "vars"}, keys)
	assert.Equal(t, map[string]any{"environment": "prod", "region": "eu"}, created.Variables["target"])
	assert.Equal(t, map[string]any{
		"name":      "1.0.0",
		"metadata":  map[string]any{"git_sha": "abc123"},
		"artifacts": map[string]any{},
	}, created.Variables["version"])
}

// A dimension, a metadata key and an artifact may be called anything that is
// otherwise a valid name, including a namespace's name. A metadata key named
// artifacts used to crash deploy creation.
func TestDeployVariables_NamesThatUsedToCollideDoNot(t *testing.T) {
	fixture, cleanup := setupDeployFixture(t, map[string][]string{
		"version":   {"v1"},
		"vars":      {"v2"},
		"artifacts": {"v3"},
		"secrets":   {"v4"},
	}, fakeSigner{})
	defer cleanup()
	fixture.setMetadata(t, map[string]interface{}{
		"artifacts": "not-an-object",
		"vars":      "m2",
		"version":   "m3",
		"target":    "m4",
	})
	fixture.withArtifact(t, "vars")
	fixture.replaceTargetVariables(t, map[string]any{"variables": []any{
		map[string]any{"name": "version", "entries": []any{map[string]any{"value": "tv"}}},
	}})
	message := "{{ target.version }} {{ target.vars }} {{ target.artifacts }} {{ target.secrets }} " +
		"{{ version.metadata.artifacts }} {{ version.metadata.vars }} {{ version.metadata.version }} {{ version.metadata.target }} " +
		"{{ version.name }} {{ vars.version }} {{ version.artifacts.vars.url }}"
	fixture.setStepSequenceAskingForArtifacts(t, message, "vars")

	target := map[string]string{"version": "v1", "vars": "v2", "artifacts": "v3", "secrets": "v4"}
	recorder, created := fixture.deploy(t, target)
	require.Equal(t, http.StatusCreated, recorder.Code, recorder.Body.String())

	assert.Contains(t, fixture.runLogStep(t, created.ID, message),
		"v1 v2 v3 v4 not-an-object m2 m3 m4 1.0.0 tv https://signed.example/store/vars")
}

// A deploy created before the upgrade keeps the flat variables and the step
// configs it was created with, and they still render together.
func TestDeployVariables_ADeployFromBeforeTheUpgradeStillRendersWithItsOwnValues(t *testing.T) {
	fixture, cleanup := setupSecretDeployFixture(t)
	defer cleanup()
	fixture.setStepSequence(t, "{{ target.environment }}")
	old := fixture.client.Deploy.Create().
		SetPublicID(uuid.New()).SetStatus("running").SetTargets(prodTarget()).
		SetVariables(map[string]any{
			"environment": "prod", "region": "eu", "version": "0.1.0", "git_sha": "old",
			"vars": map[string]any{"target_server": "old-server"},
		}).
		SetVersionID(fixture.version.ID).SetApplicationID(fixture.app.ID).
		SaveX(context.Background())

	message := "{{ environment }} {{ version }} {{ git_sha }} {{ vars.target_server }}"
	assert.Contains(t, fixture.runLogStep(t, old.PublicID, message), "prod 0.1.0 old old-server")
}
