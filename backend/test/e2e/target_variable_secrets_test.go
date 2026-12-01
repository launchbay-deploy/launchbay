package e2e

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	entsecret "launchbay/ent/secret"
	"launchbay/internal/dto"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Secret-valued target variables: entries that name a secret instead of
// holding a literal. See adr/target-variables/one-variable-model.md.

func (f *deployFixture) targetVariablesPath() string {
	return strings.TrimSuffix(f.deploysPath, "/deploys") + "/target-variables"
}

// dbCredsByEnvironment is the ticket's example: DB_CREDS_1 everywhere,
// DB_CREDS_2 in prod.
func dbCredsByEnvironment() map[string]any {
	return map[string]any{"variables": []any{
		map[string]any{"name": "db_creds", "entries": []any{
			map[string]any{"secret": "DB_CREDS_1"},
			map[string]any{"secret": "DB_CREDS_2", "dimensions": map[string]any{"environment": []string{"prod"}}},
		}},
	}}
}

// createDBCreds creates DB_CREDS_1 at the organization and DB_CREDS_2 at the
// application.
func (f *deployFixture) createDBCreds(t *testing.T) {
	t.Helper()
	require.Equal(t, http.StatusCreated, f.do(t, http.MethodPost, f.orgCollection(),
		dto.CreateSecretRequestModel{Name: "DB_CREDS_1", Value: "creds-one"}).Code)
	require.Equal(t, http.StatusCreated, f.create(t,
		dto.CreateSecretRequestModel{Name: "DB_CREDS_2", Value: "creds-two"}).Code)
}

func TestTargetVariableSecrets_AVariableWithSecretEntriesSavesAndReadsBack(t *testing.T) {
	fixture, cleanup := setupSecretDeployFixture(t)
	defer cleanup()
	fixture.createDBCreds(t)

	recorder := fixture.do(t, http.MethodPut, fixture.targetVariablesPath(), dbCredsByEnvironment())
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())

	want := dto.TargetVariablesResponseModel{Variables: []dto.TargetVariableResponseModel{
		{Name: "db_creds", Entries: []dto.TargetVariableEntryResponseModel{
			{Dimensions: map[string][]string{}, Secret: ptr("DB_CREDS_1"), Priority: 50},
			{Dimensions: map[string][]string{"environment": {"prod"}}, Secret: ptr("DB_CREDS_2"), Priority: 50},
		}},
	}}
	var saved dto.TargetVariablesResponseModel
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &saved))
	assert.Equal(t, want, saved)
	assert.NotContains(t, recorder.Body.String(), `"value"`, "a secret entry has no value")

	read := fixture.do(t, http.MethodGet, fixture.targetVariablesPath(), nil)
	require.Equal(t, http.StatusOK, read.Code, read.Body.String())
	var got dto.TargetVariablesResponseModel
	require.NoError(t, json.Unmarshal(read.Body.Bytes(), &got))
	assert.Equal(t, want, got)
}

// refusedSave checks a target variables save was refused and nothing saved,
// and returns the refusal.
func (f *deployFixture) refusedSave(t *testing.T, body any) string {
	t.Helper()
	recorder := f.do(t, http.MethodPut, f.targetVariablesPath(), body)
	require.Equal(t, http.StatusUnprocessableEntity, recorder.Code, recorder.Body.String())
	read := f.do(t, http.MethodGet, f.targetVariablesPath(), nil)
	assert.Contains(t, read.Body.String(), `"variables":[]`, "nothing is saved")
	return recorder.Body.String()
}

func TestTargetVariableSecrets_MixingLiteralAndSecretEntriesIsRefused(t *testing.T) {
	fixture, cleanup := setupSecretDeployFixture(t)
	defer cleanup()
	fixture.createDBCreds(t)

	body := fixture.refusedSave(t, map[string]any{"variables": []any{
		map[string]any{"name": "db_creds", "entries": []any{
			map[string]any{"value": "plain"},
			map[string]any{"secret": "DB_CREDS_2", "dimensions": map[string]any{"environment": []string{"prod"}}},
		}},
	}})
	assert.Contains(t, body, `target variable \"db_creds\": entry 1 holds literal values and entry 2 names secrets`)
	assert.Contains(t, body, "all literal values or all secrets")
}

func TestTargetVariableSecrets_ASecretNoVisibleScopeHoldsIsRefused(t *testing.T) {
	fixture, cleanup := setupSecretDeployFixture(t)
	defer cleanup()
	fixture.createDBCreds(t)

	// A secret held by another application in the group is not visible.
	other := addApplication(t, fixture.secretFixture, fixture.appGroup, "Other", map[string]interface{}{})
	otherSecrets := "/api/v1/organizations/" + fixture.org.PublicID.String() + "/application-groups/" +
		fixture.appGroup.PublicID.String() + "/applications/" + other.PublicID.String() + "/secrets"
	require.Equal(t, http.StatusCreated, fixture.do(t, http.MethodPost, otherSecrets,
		dto.CreateSecretRequestModel{Name: "OTHER_APPS", Value: "x"}).Code)

	body := fixture.refusedSave(t, map[string]any{"variables": []any{
		map[string]any{"name": "db_creds", "entries": []any{
			map[string]any{"secret": "DB_CREDS_1"},
			map[string]any{"secret": "DB_CERDS_2", "dimensions": map[string]any{"environment": []string{"prod"}}},
			map[string]any{"secret": "OTHER_APPS", "dimensions": map[string]any{"environment": []string{"dev"}}},
		}},
	}})
	assert.Contains(t, body, `target variable \"db_creds\", entry 2: no secret named DB_CERDS_2 is visible`)
	assert.Contains(t, body, `target variable \"db_creds\", entry 3: no secret named OTHER_APPS is visible`)
	assert.NotContains(t, body, "entry 1:", "a secret the organization holds is visible")
}

func TestTargetVariableSecrets_AnEntryGivesExactlyOneOfValueAndSecret(t *testing.T) {
	fixture, cleanup := setupSecretDeployFixture(t)
	defer cleanup()
	fixture.createDBCreds(t)

	body := fixture.refusedSave(t, map[string]any{"variables": []any{
		map[string]any{"name": "both", "entries": []any{map[string]any{"value": "x", "secret": "DB_CREDS_1"}}},
		map[string]any{"name": "neither", "entries": []any{map[string]any{"priority": 10}}},
		map[string]any{"name": "unnamed", "entries": []any{map[string]any{"secret": ""}}},
	}})
	assert.Contains(t, body, `target variable \"both\", entry 1: gives both a value and a secret`)
	assert.Contains(t, body, `target variable \"neither\", entry 1: gives neither a value nor a secret`)
	assert.Contains(t, body, `target variable \"unnamed\", entry 1: the secret's name is empty`)
}

func TestTargetVariableSecrets_EntriesNamingTheSameSecretDoNotTie(t *testing.T) {
	fixture, cleanup := setupSecretDeployFixture(t)
	defer cleanup()
	fixture.createDBCreds(t)

	tied := func(second string) map[string]any {
		return map[string]any{"variables": []any{
			map[string]any{"name": "db_creds", "entries": []any{
				map[string]any{"secret": "DB_CREDS_1", "dimensions": map[string]any{"environment": []string{"prod"}}},
				map[string]any{"secret": second, "dimensions": map[string]any{"region": []string{"eu"}}},
			}},
		}}
	}
	body := fixture.refusedSave(t, tied("DB_CREDS_2"))
	assert.Contains(t, body, `target variable \"db_creds\": entries 1 and 2 tie`)

	recorder := fixture.do(t, http.MethodPut, fixture.targetVariablesPath(), tied("DB_CREDS_1"))
	assert.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
}

// dbCredsDeployFixture is the deploy fixture with DB_CREDS_1 at the
// organization, DB_CREDS_2 at the application, db_creds choosing between them
// by environment, and a log step reading it.
func dbCredsDeployFixture(t *testing.T, message string) (*deployFixture, func()) {
	t.Helper()
	fixture, cleanup := setupSecretDeployFixture(t)
	fixture.createDBCreds(t)
	fixture.replaceTargetVariables(t, dbCredsByEnvironment())
	fixture.setStepSequence(t, message)
	return fixture, cleanup
}

func TestTargetVariableSecrets_ADeployPinsTheSecretItsEntryNames(t *testing.T) {
	fixture, cleanup := dbCredsDeployFixture(t, "connecting with {{ vars.db_creds }}")
	defer cleanup()

	recorder, prod := fixture.deploy(t, prodTarget())
	require.Equal(t, http.StatusCreated, recorder.Code, recorder.Body.String())
	assert.Equal(t, map[string]dto.TargetVariableValueResponseModel{
		"db_creds": {Secret: &dto.TargetVariableSecretResponseModel{Name: "DB_CREDS_2", Scope: "application", Backend: "database"}},
	}, prod.TargetVariables, "prod gets the prod entry's secret, found at the application")
	assert.Equal(t, []dto.DeploySecretReferenceResponseModel{
		{Name: "DB_CREDS_2", Scope: "application", Backend: "database", TargetVariable: "db_creds"},
	}, prod.SecretReferences, "the pinned secret is among the deploy's references, marked with the variable")
	assert.NotContains(t, recorder.Body.String(), "__LB_SECRET_", "the deploy shows the secret, never the placeholder")
	assert.NotContains(t, recorder.Body.String(), "creds-two")
	assert.Equal(t, prod.TargetVariables, fixture.getDeploy(t, prod.ID).TargetVariables, "reading the deploy back shows the same")

	recorder, dev := fixture.deploy(t, map[string]string{"environment": "dev", "region": "eu"})
	require.Equal(t, http.StatusCreated, recorder.Code, recorder.Body.String())
	assert.Equal(t, map[string]dto.TargetVariableValueResponseModel{
		"db_creds": {Secret: &dto.TargetVariableSecretResponseModel{Name: "DB_CREDS_1", Scope: "organization", Backend: "database"}},
	}, dev.TargetVariables, "dev gets the default entry's secret, found at the organization")
	assert.Equal(t, []dto.DeploySecretReferenceResponseModel{
		{Name: "DB_CREDS_1", Scope: "organization", Backend: "database", TargetVariable: "db_creds"},
	}, dev.SecretReferences)
}

func TestTargetVariableSecrets_TheStepGetsAPlaceholderTheWorkerResolvesAndMasks(t *testing.T) {
	message := "connecting with {{ vars.db_creds }} in {{ target.environment }}"
	fixture, cleanup := dbCredsDeployFixture(t, message)
	defer cleanup()

	recorder, created := fixture.deploy(t, prodTarget())
	require.Equal(t, http.StatusCreated, recorder.Code, recorder.Body.String())

	// The recorded value is the placeholder, never the secret's value.
	dep := fixture.client.Deploy.Query().OnlyX(context.Background())
	require.Len(t, dep.SecretReferences, 1)
	token := dep.SecretReferences[0].Token
	assert.Equal(t, map[string]any{"db_creds": token}, dep.Variables["vars"])

	output := fixture.runLogStepWithBackends(t, created.ID, message, fixture.backends)
	assert.Contains(t, output, "connecting with *** in prod", "the worker resolved the placeholder, and the output is masked")
	assert.NotContains(t, output, "creds-two")
	assert.NotContains(t, output, token)
}

func TestTargetVariableSecrets_ADeployWhoseSecretCannotBePinnedIsRefused(t *testing.T) {
	fixture, cleanup := setupSecretDeployFixture(t)
	defer cleanup()
	fixture.createDBCreds(t)
	fixture.replaceTargetVariables(t, dbCredsByEnvironment())
	fixture.setStepSequence(t, "connecting with {{ vars.db_creds }}")

	// Deleted after the target variables were saved.
	secret := fixture.client.Secret.Query().Where(entsecret.Name("DB_CREDS_2")).OnlyX(context.Background())
	require.Equal(t, http.StatusNoContent, fixture.do(t, http.MethodDelete, fixture.collection+"/"+secret.PublicID.String(), nil).Code)

	recorder, _ := fixture.deploy(t, prodTarget())
	body := fixture.assertRefused(t, recorder)
	assert.Contains(t, body, "target variable db_creds: its entry for this target names secret DB_CREDS_2, which cannot be pinned")
	assert.Contains(t, body, "environment=prod, region=eu")
}

// previewTargetVariables previews a target variables document for the
// application, returning the preview and the raw body.
func (f *deployFixture) previewTargetVariables(t *testing.T, body any) (dto.TargetVariablesPreviewResponseModel, string) {
	t.Helper()
	recorder := f.do(t, http.MethodPost, f.targetVariablesPath()+"/preview", body)
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	var preview dto.TargetVariablesPreviewResponseModel
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &preview))
	return preview, recorder.Body.String()
}

// previewCellFor is the preview's one cell for the combination.
func previewCellFor(t *testing.T, preview dto.TargetVariablesPreviewResponseModel, environment, region string) dto.TargetVariablesPreviewCell {
	t.Helper()
	for _, row := range preview.Rows {
		if row.Dimensions[0] == environment && row.Dimensions[1] == region {
			require.Len(t, row.Cells, 1)
			return row.Cells[0]
		}
	}
	t.Fatalf("no row for environment=%s, region=%s", environment, region)
	return dto.TargetVariablesPreviewCell{}
}

// secretCell is a preview cell giving the named secret, found at scope in
// the database backend, from the 1-based entry.
func secretCell(name, scope string, entry int) dto.TargetVariablesPreviewCell {
	return dto.TargetVariablesPreviewCell{
		Secret: &dto.TargetVariableSecretResponseModel{Name: name, Scope: scope, Backend: "database"},
		Entry:  &entry,
	}
}

func TestTargetVariableSecrets_ThePreviewShowsEachCombinationsSecretAndItsScope(t *testing.T) {
	fixture, cleanup := setupSecretDeployFixture(t)
	defer cleanup()
	fixture.createDBCreds(t)

	preview, body := fixture.previewTargetVariables(t, dbCredsByEnvironment())

	assert.Empty(t, preview.Problems)
	assert.Equal(t, []string{"environment", "region"}, preview.Dimensions)
	require.Len(t, preview.Rows, 6)
	assert.Equal(t, secretCell("DB_CREDS_1", "organization", 1), previewCellFor(t, preview, "dev", "eu"))
	assert.Equal(t, secretCell("DB_CREDS_1", "organization", 1), previewCellFor(t, preview, "staging", "us"))
	assert.Equal(t, secretCell("DB_CREDS_2", "application", 2), previewCellFor(t, preview, "prod", "eu"))
	assert.Equal(t, secretCell("DB_CREDS_2", "application", 2), previewCellFor(t, preview, "prod", "us"))
	assert.NotContains(t, body, `"value"`, "a secret cell has no value")
	assert.NotContains(t, body, "creds-", "never the secret's value")
	assert.NotContains(t, body, "__LB_SECRET_", "never a placeholder")
}

// The secret a cell shows is the one the scope walk picks, the same on every
// combination: an application's secret shadows the organization's everywhere.
func TestTargetVariableSecrets_ThePreviewPinsByTheScopeWalk(t *testing.T) {
	fixture, cleanup := setupSecretDeployFixture(t)
	defer cleanup()
	fixture.createDBCreds(t)
	require.Equal(t, http.StatusCreated, fixture.create(t, dto.CreateSecretRequestModel{
		Name: "DB_CREDS_1", Value: "creds-one-app"}).Code)

	preview, body := fixture.previewTargetVariables(t, map[string]any{"variables": []any{
		map[string]any{"name": "key", "entries": []any{map[string]any{"secret": "DB_CREDS_1"}}},
	}})

	assert.Empty(t, preview.Problems)
	require.Len(t, preview.Rows, 6)
	for _, row := range preview.Rows {
		assert.Equal(t, secretCell("DB_CREDS_1", "application", 1), row.Cells[0], row.Dimensions)
	}
	assert.NotContains(t, body, "creds-one")
}

// A secret no visible scope holds is a problem, as saving says, but the
// table is still given, with the entry's cells marked as not pinnable.
func TestTargetVariableSecrets_ThePreviewShowsASecretNoVisibleScopeHoldsAsUnpinnable(t *testing.T) {
	fixture, cleanup := setupSecretDeployFixture(t)
	defer cleanup()
	fixture.createDBCreds(t)

	preview, _ := fixture.previewTargetVariables(t, map[string]any{"variables": []any{
		map[string]any{"name": "db_creds", "entries": []any{
			map[string]any{"secret": "DB_CREDS_1"},
			map[string]any{"secret": "DB_CERDS_2", "dimensions": map[string]any{"environment": []string{"prod"}}},
		}},
	}})

	require.Len(t, preview.Problems, 1)
	assert.Contains(t, preview.Problems[0], `target variable "db_creds", entry 2: no secret named DB_CERDS_2 is visible`)
	require.Len(t, preview.Rows, 6)
	entry := 2
	assert.Equal(t, dto.TargetVariablesPreviewCell{UnpinnableSecret: ptr("DB_CERDS_2"), Entry: &entry},
		previewCellFor(t, preview, "prod", "eu"))
	assert.Equal(t, secretCell("DB_CREDS_1", "organization", 1), previewCellFor(t, preview, "dev", "eu"))
}
