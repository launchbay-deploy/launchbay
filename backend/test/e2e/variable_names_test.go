package e2e

import (
	"bytes"
	"context"
	"encoding/json"
	"launchbay/ent"
	"launchbay/ent/version"
	"launchbay/internal/dto"
	"launchbay/internal/logic"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Dimension names and top-level version metadata keys become template
// variables when a version is deployed, and the template engine refuses a
// variable name that is not letters, digits and underscores. One such name
// fails every step of every deploy it reaches, so it is refused when saved.

type variableNamesFixture struct {
	router  http.Handler
	client  *ent.Client
	org     *ent.Organization
	appPath string
}

func setupVariableNamesFixture(t *testing.T) *variableNamesFixture {
	t.Helper()
	router, client, cleanup := setupVersionRouter(t)
	t.Cleanup(cleanup)
	ctx := context.Background()

	org := CreateTestOrganization(t, client)
	CreateTestUser(t, client, org)
	dimGroup := client.DimensionGroup.Create().
		SetPublicID(uuid.New()).SetName("dims").SetDescription("dims").
		SetConfig(map[string]interface{}{"dimensions": map[string][]string{"environment": {"dev", "prod"}}}).
		SetOrganizationID(org.ID).
		SaveX(ctx)
	appGroup := client.ApplicationGroup.Create().
		SetPublicID(uuid.New()).SetName("group").SetOrganizationID(org.ID).
		SaveX(ctx)
	app := client.Application.Create().
		SetPublicID(uuid.New()).SetName("app").
		SetApplicationgroupID(appGroup.ID).SetDimensiongroupID(dimGroup.ID).
		SetStepSequenceDefinition(map[string]interface{}{}).
		SaveX(ctx)

	return &variableNamesFixture{
		router: router, client: client, org: org,
		appPath: "/api/v1/organizations/" + org.PublicID.String() +
			"/application-groups/" + appGroup.PublicID.String() +
			"/applications/" + app.PublicID.String(),
	}
}

func (f *variableNamesFixture) do(t *testing.T, method, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	encoded, err := json.Marshal(body)
	require.NoError(t, err)
	req := httptest.NewRequest(method, path, bytes.NewBuffer(encoded))
	req.Header.Set("Content-Type", "application/json")
	if ifMatch := currentIfMatch(t, f.router, method, path); ifMatch != "" {
		req.Header.Set("If-Match", ifMatch)
	}
	w := httptest.NewRecorder()
	f.router.ServeHTTP(w, req)
	return w
}

func (f *variableNamesFixture) dimensionGroupsPath() string {
	return "/api/v1/organizations/" + f.org.PublicID.String() + "/dimension-groups"
}

func (f *variableNamesFixture) createDimensionGroup(t *testing.T, name string, dimensions map[string][]string) *httptest.ResponseRecorder {
	t.Helper()
	return f.do(t, http.MethodPost, f.dimensionGroupsPath(), dto.CreateDimensionGroupRequestModel{
		Name:   name,
		Config: &logic.DimensionConfig{Dimensions: dimensions},
	})
}

func TestVariableNames_DimensionGroupRefusesADimensionNameThatIsNotAnIdentifier(t *testing.T) {
	f := setupVariableNamesFixture(t)

	// Refused the way the dimension group endpoint refuses any invalid config.
	w := f.createDimensionGroup(t, "dashed", map[string][]string{"environment": {"dev"}, "cloud-provider": {"aws"}})
	assert.Equal(t, http.StatusBadRequest, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), `cloud-provider`)
	assert.Contains(t, w.Body.String(), "letters, digits and underscores")

	w = f.createDimensionGroup(t, "fine", map[string][]string{"cloud_provider": {"aws"}, "Region2": {"eu-west"}})
	assert.Equal(t, http.StatusCreated, w.Code, w.Body.String())
}

func TestVariableNames_DimensionGroupUpdateRefusesADimensionNameThatIsNotAnIdentifier(t *testing.T) {
	f := setupVariableNamesFixture(t)

	w := f.createDimensionGroup(t, "group", map[string][]string{"environment": {"dev"}})
	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	var created dto.DimensionGroupDetailResponseModel
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &created))

	w = f.do(t, http.MethodPut, f.dimensionGroupsPath()+"/"+created.ID.String(), dto.UpdateDimensionGroupRequestModel{
		Config: &logic.DimensionConfig{Dimensions: map[string][]string{"environment": {"dev"}, "build.number": {"1"}}},
	})
	assert.Equal(t, http.StatusBadRequest, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), `build.number`)
}

func TestVariableNames_VersionRefusesAMetadataKeyThatIsNotAnIdentifier(t *testing.T) {
	f := setupVariableNamesFixture(t)
	draft := true

	for _, isDraft := range []*bool{nil, &draft} {
		w := f.do(t, http.MethodPost, f.appPath+"/versions", dto.CreateVersionRequestModel{
			Version:  "1.0.0",
			Draft:    isDraft,
			Metadata: map[string]interface{}{"commit": "abc", "build.number": "42"},
		})
		assert.Equal(t, http.StatusUnprocessableEntity, w.Code, w.Body.String())
		assert.Contains(t, w.Body.String(), `build.number`)
		assert.Contains(t, w.Body.String(), "letters, digits and underscores")
	}

	// Only top-level keys become variables; keys nested in a value do not.
	w := f.do(t, http.MethodPost, f.appPath+"/versions", dto.CreateVersionRequestModel{
		Version:  "1.0.0",
		Metadata: map[string]interface{}{"build_number": "42", "labels": map[string]interface{}{"app.kubernetes.io/name": "x"}},
	})
	assert.Equal(t, http.StatusCreated, w.Code, w.Body.String())
}

func TestVariableNames_VersionUpdateRefusesAMetadataKeyThatIsNotAnIdentifier(t *testing.T) {
	f := setupVariableNamesFixture(t)

	w := f.do(t, http.MethodPost, f.appPath+"/versions", dto.CreateVersionRequestModel{
		Version:  "1.0.0",
		Metadata: map[string]interface{}{"commit": "abc"},
	})
	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	var created dto.VersionDetailResponseModel
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &created))

	w = f.do(t, http.MethodPut, f.appPath+"/versions/"+created.ID.String(), dto.UpdateVersionRequestModel{
		Metadata: map[string]interface{}{"git-sha": "abc"},
	})
	assert.Equal(t, http.StatusUnprocessableEntity, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), `git-sha`)

	stored, err := f.client.Version.Query().Where(version.PublicID(created.ID)).Only(context.Background())
	require.NoError(t, err)
	assert.Equal(t, map[string]interface{}{"commit": "abc"}, stored.Metadata)
}

// A draft saved before the rule was enforced is refused when published.
func TestVariableNames_PublishRefusesALegacyDraftWithAMetadataKeyThatIsNotAnIdentifier(t *testing.T) {
	f := setupVariableNamesFixture(t)
	ctx := context.Background()

	app := f.client.Application.Query().OnlyX(ctx)
	draft := f.client.Version.Create().
		SetPublicID(uuid.New()).SetVersion("1.0.0").SetDraft(true).SetApplicationID(app.ID).
		SetMetadata(map[string]interface{}{"build.number": "42"}).
		SaveX(ctx)

	w := f.do(t, http.MethodPost, f.appPath+"/versions/"+draft.PublicID.String()+"/publish", nil)
	assert.Equal(t, http.StatusUnprocessableEntity, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), `build.number`)
	assert.True(t, f.client.Version.GetX(ctx, draft.ID).Draft)
}
