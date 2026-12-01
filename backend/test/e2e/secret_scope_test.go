package e2e

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"testing"

	"launchbay/internal/dto"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// scopePaths are the three collections a secret can live in, plus the
// effective view an application resolves.
func (f *secretFixture) orgCollection() string {
	return fmt.Sprintf("/api/v1/organizations/%s/secrets", f.org.PublicID)
}

func (f *secretFixture) groupCollection() string {
	return fmt.Sprintf("/api/v1/organizations/%s/application-groups/%s/secrets",
		f.org.PublicID, f.appGroup.PublicID)
}

func (f *secretFixture) effectivePath() string {
	return fmt.Sprintf("/api/v1/organizations/%s/application-groups/%s/applications/%s/effective-secrets",
		f.org.PublicID, f.appGroup.PublicID, f.app.PublicID)
}

func (f *secretFixture) effective(t *testing.T) []dto.EffectiveSecretResponseModel {
	t.Helper()
	recorder := f.do(t, http.MethodGet, f.effectivePath(), nil)
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())

	var out []dto.EffectiveSecretResponseModel
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &out))
	return out
}

func effectiveByName(rows []dto.EffectiveSecretResponseModel) map[string]dto.EffectiveSecretResponseModel {
	byName := map[string]dto.EffectiveSecretResponseModel{}
	for _, row := range rows {
		byName[row.Name] = row
	}
	return byName
}

func prodTarget() map[string]string { return map[string]string{"environment": "prod", "region": "eu"} }
func stageTarget() map[string]string {
	return map[string]string{"environment": "staging", "region": "eu"}
}

func TestSecretScopes_CrudAtEveryScope(t *testing.T) {
	fixture, cleanup := setupSecretFixture(t, envDimensions())
	defer cleanup()

	for _, tc := range []struct {
		name       string
		collection func() string
	}{
		{name: "organization", collection: fixture.orgCollection},
		{name: "application group", collection: fixture.groupCollection},
		{name: "application", collection: func() string { return fixture.collection }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			collection := tc.collection()

			created := fixture.do(t, http.MethodPost, collection, dto.CreateSecretRequestModel{
				Name: "SHARED_TOKEN", Value: "hunter2", Description: tc.name,
			})
			require.Equal(t, http.StatusCreated, created.Code, created.Body.String())
			secret := decodeSecret(t, created)
			assert.NotContains(t, created.Body.String(), "hunter2")

			list := fixture.do(t, http.MethodGet, collection, nil)
			require.Equal(t, http.StatusOK, list.Code)
			assert.Contains(t, list.Body.String(), "SHARED_TOKEN")

			description := "changed"
			updated := fixture.do(t, http.MethodPut, collection+"/"+secret.ID.String(),
				dto.UpdateSecretRequestModel{Description: &description})
			require.Equal(t, http.StatusOK, updated.Code, updated.Body.String())
			assert.Equal(t, description, decodeSecret(t, updated).Description)

			deleted := fixture.do(t, http.MethodDelete, collection+"/"+secret.ID.String(), nil)
			require.Equal(t, http.StatusNoContent, deleted.Code)
		})
	}
}

// TestSecretScopes_AScopeListsOnlyItsOwn is what keeps the three collections
// meaningful: an organization secret is not an application's to edit.
func TestSecretScopes_AScopeListsOnlyItsOwn(t *testing.T) {
	fixture, cleanup := setupSecretFixture(t, envDimensions())
	defer cleanup()

	orgSecret := fixture.do(t, http.MethodPost, fixture.orgCollection(),
		dto.CreateSecretRequestModel{Name: "ORG_ONLY", Value: "a"})
	require.Equal(t, http.StatusCreated, orgSecret.Code, orgSecret.Body.String())
	org := decodeSecret(t, orgSecret)

	appList := fixture.do(t, http.MethodGet, fixture.collection, nil)
	require.Equal(t, http.StatusOK, appList.Code)
	assert.NotContains(t, appList.Body.String(), "ORG_ONLY",
		"an inherited secret is not owned by the application")

	reachable := fixture.do(t, http.MethodGet, fixture.collection+"/"+org.ID.String(), nil)
	assert.Equal(t, http.StatusNotFound, reachable.Code)

	removed := fixture.do(t, http.MethodDelete, fixture.collection+"/"+org.ID.String(), nil)
	assert.Equal(t, http.StatusNotFound, removed.Code,
		"nor can it be deleted from there")
}

// TestSecretScopes_SameNameAtDifferentScopes is the whole point of shadowing:
// the name is free again at every scope.
func TestSecretScopes_SameNameAtDifferentScopes(t *testing.T) {
	fixture, cleanup := setupSecretFixture(t, envDimensions())
	defer cleanup()

	for _, collection := range []string{fixture.orgCollection(), fixture.groupCollection(), fixture.collection} {
		recorder := fixture.do(t, http.MethodPost, collection,
			dto.CreateSecretRequestModel{Name: "DB_PASSWORD", Value: "a"})
		require.Equal(t, http.StatusCreated, recorder.Code, recorder.Body.String())
	}
}

func TestSecretScopes_EffectiveSecretsShadowing(t *testing.T) {
	fixture, cleanup := setupSecretFixture(t, envDimensions())
	defer cleanup()

	require.Equal(t, http.StatusCreated, fixture.do(t, http.MethodPost, fixture.orgCollection(),
		dto.CreateSecretRequestModel{Name: "DB_PASSWORD", Value: "org"}).Code)
	require.Equal(t, http.StatusCreated, fixture.do(t, http.MethodPost, fixture.groupCollection(),
		dto.CreateSecretRequestModel{Name: "DB_PASSWORD", Value: "group"}).Code)
	require.Equal(t, http.StatusCreated, fixture.do(t, http.MethodPost, fixture.orgCollection(),
		dto.CreateSecretRequestModel{Name: "API_TOKEN", Value: "org"}).Code)

	t.Run("the group shadows the organization", func(t *testing.T) {
		byName := effectiveByName(fixture.effective(t))
		assert.Equal(t, "application_group", byName["DB_PASSWORD"].Scope)
		assert.Equal(t, "organization", byName["API_TOKEN"].Scope,
			"a name only the organization defines still resolves")
	})

	t.Run("the application shadows both", func(t *testing.T) {
		require.Equal(t, http.StatusCreated, fixture.do(t, http.MethodPost, fixture.collection,
			dto.CreateSecretRequestModel{Name: "DB_PASSWORD", Value: "app"}).Code)

		byName := effectiveByName(fixture.effective(t))
		assert.Equal(t, "application", byName["DB_PASSWORD"].Scope)
	})
}

func TestSecretScopes_EffectiveSecretsCarryNoValueOrKey(t *testing.T) {
	fixture, cleanup := setupSecretFixture(t, envDimensions())
	defer cleanup()

	created := fixture.do(t, http.MethodPost, fixture.orgCollection(),
		dto.CreateSecretRequestModel{Name: "DB_PASSWORD", Value: "hunter2"})
	require.Equal(t, http.StatusCreated, created.Code)
	secret := decodeSecret(t, created)

	recorder := fixture.do(t, http.MethodGet, fixture.effectivePath(), nil)
	require.Equal(t, http.StatusOK, recorder.Code)

	body := recorder.Body.String()
	assert.Contains(t, body, "DB_PASSWORD")
	assert.NotContains(t, body, "hunter2")
	assert.NotContains(t, body, secret.BackendKey, "the view names sources, not addresses")
}

// TestSecretScopes_ANameIsUniqueWithinAScope: within one scope a name is one
// secret, whatever the dimension groups of the applications below it.
func TestSecretScopes_ANameIsUniqueWithinAScope(t *testing.T) {
	fixture, cleanup := setupSecretFixture(t, envDimensions())
	defer cleanup()

	for _, tc := range []struct {
		name, collection, scope string
	}{
		{name: "organization", collection: fixture.orgCollection(), scope: "organization"},
		{name: "application group", collection: fixture.groupCollection(), scope: "application group"},
		{name: "application", collection: fixture.collection, scope: "application"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			first := fixture.do(t, http.MethodPost, tc.collection, dto.CreateSecretRequestModel{Name: "ONCE", Value: "a"})
			require.Equal(t, http.StatusCreated, first.Code, first.Body.String())

			second := fixture.do(t, http.MethodPost, tc.collection, dto.CreateSecretRequestModel{Name: "ONCE", Value: "b"})
			require.Equal(t, http.StatusBadRequest, second.Code, second.Body.String())
			assert.Contains(t, second.Body.String(), "this "+tc.scope+" already has a secret called ONCE")
		})
	}
}

func TestSecretScopes_OrganizationSecretsReachEveryApplication(t *testing.T) {
	fixture, cleanup := setupSecretFixture(t, envDimensions())
	defer cleanup()
	ctx := context.Background()

	require.Equal(t, http.StatusCreated, fixture.do(t, http.MethodPost, fixture.orgCollection(),
		dto.CreateSecretRequestModel{Name: "ORG_WIDE", Value: "a"}).Code)

	otherGroup, err := fixture.client.ApplicationGroup.Create().
		SetPublicID(uuid.New()).
		SetName("Other Group").
		SetOrganizationID(fixture.org.ID).
		Save(ctx)
	require.NoError(t, err)

	other, err := fixture.client.Application.Create().
		SetPublicID(uuid.New()).
		SetName("Elsewhere").
		SetApplicationgroupID(otherGroup.ID).
		SetDimensiongroupID(fixture.app.DimensionGroupID).
		SetStepSequenceDefinition(map[string]interface{}{}).
		Save(ctx)
	require.NoError(t, err)

	path := fmt.Sprintf("/api/v1/organizations/%s/application-groups/%s/applications/%s/effective-secrets?target=%s",
		fixture.org.PublicID, otherGroup.PublicID, other.PublicID,
		url.QueryEscape("environment=prod,region=eu"))

	recorder := fixture.do(t, http.MethodGet, path, nil)
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	assert.Contains(t, recorder.Body.String(), "ORG_WIDE",
		"an application in another group still inherits from the organization")
}

// TestSecretScopes_AGroupSecretStopsAtItsGroup is the boundary of inheritance.
func TestSecretScopes_AGroupSecretStopsAtItsGroup(t *testing.T) {
	fixture, cleanup := setupSecretFixture(t, envDimensions())
	defer cleanup()
	ctx := context.Background()

	require.Equal(t, http.StatusCreated, fixture.do(t, http.MethodPost, fixture.groupCollection(),
		dto.CreateSecretRequestModel{Name: "GROUP_ONLY", Value: "a"}).Code)

	otherGroup, err := fixture.client.ApplicationGroup.Create().
		SetPublicID(uuid.New()).
		SetName("Other Group").
		SetOrganizationID(fixture.org.ID).
		Save(ctx)
	require.NoError(t, err)

	other, err := fixture.client.Application.Create().
		SetPublicID(uuid.New()).
		SetName("Elsewhere").
		SetApplicationgroupID(otherGroup.ID).
		SetDimensiongroupID(fixture.app.DimensionGroupID).
		SetStepSequenceDefinition(map[string]interface{}{}).
		Save(ctx)
	require.NoError(t, err)

	path := fmt.Sprintf("/api/v1/organizations/%s/application-groups/%s/applications/%s/effective-secrets?target=%s",
		fixture.org.PublicID, otherGroup.PublicID, other.PublicID,
		url.QueryEscape("environment=prod,region=eu"))

	recorder := fixture.do(t, http.MethodGet, path, nil)
	require.Equal(t, http.StatusOK, recorder.Code)
	assert.NotContains(t, recorder.Body.String(), "GROUP_ONLY",
		"an application in another group inherits nothing from this one")
}
