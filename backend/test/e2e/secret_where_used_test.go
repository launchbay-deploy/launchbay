package e2e

import (
	"context"
	"fmt"
	"net/http"
	"testing"

	"launchbay/ent"
	"launchbay/internal/dto"
	"launchbay/internal/targetvar"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// setTargetVariables replaces an application's saved target variables.
func setTargetVariables(t *testing.T, fixture *secretFixture, application *ent.Application, variables []targetvar.TargetVariable) {
	t.Helper()
	_, err := fixture.client.Application.UpdateOneID(application.ID).
		SetTargetVariables(variables).Save(context.Background())
	require.NoError(t, err)
}

// dbCredsVariable is a secret-valued target variable: the default entry names
// defaultSecret and the prod entry names prodSecret.
func dbCredsVariable(defaultSecret, prodSecret string) []targetvar.TargetVariable {
	return []targetvar.TargetVariable{{
		Name: "db_creds",
		Entries: []targetvar.Entry{
			{Secret: defaultSecret, Priority: targetvar.DefaultPriority},
			{Secret: prodSecret, Priority: targetvar.DefaultPriority, Dimensions: map[string][]string{"environment": {"prod"}}},
		},
	}}
}

func shadowedScopes(row dto.EffectiveSecretResponseModel) []string {
	scopes := make([]string, len(row.Shadows))
	for i, shadowed := range row.Shadows {
		scopes[i] = shadowed.Scope
	}
	return scopes
}

func usedByName(rows []dto.SecretReferencedByResponseModel) map[string]dto.SecretReferencedByResponseModel {
	byName := map[string]dto.SecretReferencedByResponseModel{}
	for _, row := range rows {
		byName[row.ApplicationName] = row
	}
	return byName
}

// TestEffectiveSecrets_ListTheWiderScopesTheWinnerShadows: for one
// application each name comes with the scope that wins and, narrowest first,
// the wider scopes holding the same name that it hides.
func TestEffectiveSecrets_ListTheWiderScopesTheWinnerShadows(t *testing.T) {
	fixture, cleanup := setupSecretFixture(t, envDimensions())
	defer cleanup()

	orgID := createdSecretID(t, fixture, fixture.orgCollection(), dto.CreateSecretRequestModel{Name: "DB_PASSWORD", Value: "org"})
	groupID := createdSecretID(t, fixture, fixture.groupCollection(), dto.CreateSecretRequestModel{Name: "DB_PASSWORD", Value: "group"})
	createdSecretID(t, fixture, fixture.collection, dto.CreateSecretRequestModel{Name: "DB_PASSWORD", Value: "app"})
	createdSecretID(t, fixture, fixture.orgCollection(), dto.CreateSecretRequestModel{Name: "API_TOKEN", Value: "org"})

	byName := effectiveByName(fixture.effective(t))

	assert.Equal(t, "application", byName["DB_PASSWORD"].Scope)
	assert.Equal(t, []string{"application_group", "organization"}, shadowedScopes(byName["DB_PASSWORD"]),
		"the application's own secret hides the group's and then the organization's")
	assert.Equal(t, groupID, byName["DB_PASSWORD"].Shadows[0].ID)
	assert.Equal(t, orgID, byName["DB_PASSWORD"].Shadows[1].ID)
	assert.Equal(t, "database", byName["DB_PASSWORD"].Shadows[0].Backend)

	assert.Equal(t, "organization", byName["API_TOKEN"].Scope)
	assert.NotNil(t, byName["API_TOKEN"].Shadows, "an empty list, not null")
	assert.Empty(t, byName["API_TOKEN"].Shadows, "a name only one scope holds shadows nothing")
}

// TestEffectiveSecrets_SayWhereTheApplicationUsesEachName: the per-application
// list also says, for each name, which of the application's target variable
// entries name it and where its step sequence references it directly.
func TestEffectiveSecrets_SayWhereTheApplicationUsesEachName(t *testing.T) {
	fixture, cleanup := setupSecretFixture(t, envDimensions())
	defer cleanup()

	createdSecretID(t, fixture, fixture.orgCollection(), dto.CreateSecretRequestModel{Name: "DB_CREDS_1", Value: "a"})
	createdSecretID(t, fixture, fixture.orgCollection(), dto.CreateSecretRequestModel{Name: "DB_CREDS_2", Value: "b"})
	createdSecretID(t, fixture, fixture.orgCollection(), dto.CreateSecretRequestModel{Name: "UNUSED", Value: "c"})
	setSequence(t, fixture, sequenceReferencing("DB_CREDS_1"))
	setTargetVariables(t, fixture, fixture.app, dbCredsVariable("DB_CREDS_1", "DB_CREDS_2"))

	byName := effectiveByName(fixture.effective(t))

	assert.Equal(t, []string{"spec.deploy.hooks.execute.steps[0].spec.message"}, byName["DB_CREDS_1"].Paths)
	assert.Equal(t, []dto.SecretEntryUseResponseModel{
		{TargetVariable: "db_creds", Entry: 0, Dimensions: map[string][]string{}},
	}, byName["DB_CREDS_1"].TargetVariableEntries)

	assert.Empty(t, byName["DB_CREDS_2"].Paths)
	assert.Equal(t, []dto.SecretEntryUseResponseModel{
		{TargetVariable: "db_creds", Entry: 1, Dimensions: map[string][]string{"environment": {"prod"}}},
	}, byName["DB_CREDS_2"].TargetVariableEntries)

	assert.Empty(t, byName["UNUSED"].Paths)
	assert.Empty(t, byName["UNUSED"].TargetVariableEntries)
}

// TestSecretWhereUsed_ListsTargetVariableEntriesAndDirectReferences: an
// application that only names the secret in a target variable entry is as
// much a user of it as one whose steps reference it, and the two are kept
// apart.
func TestSecretWhereUsed_ListsTargetVariableEntriesAndDirectReferences(t *testing.T) {
	fixture, cleanup := setupSecretFixture(t, envDimensions())
	defer cleanup()

	setSequence(t, fixture, sequenceReferencing("DB_CREDS_2"))
	setTargetVariables(t, fixture, fixture.app, dbCredsVariable("DB_CREDS_1", "DB_CREDS_2"))
	viaVariable := addApplication(t, fixture, fixture.appGroup, "Via Variable", sequenceReferencing("OTHER_NAME"))
	setTargetVariables(t, fixture, viaVariable, dbCredsVariable("DB_CREDS_1", "DB_CREDS_2"))
	addApplication(t, fixture, fixture.appGroup, "Uninterested", sequenceReferencing("OTHER_NAME"))

	id := createdSecretID(t, fixture, fixture.groupCollection(), dto.CreateSecretRequestModel{Name: "DB_CREDS_2", Value: "b"})
	byName := usedByName(references(t, fixture, fmt.Sprintf("%s/%s", fixture.groupCollection(), id)))

	require.Len(t, byName, 2, "an application using neither way is not listed")
	prodEntry := []dto.SecretEntryUseResponseModel{
		{TargetVariable: "db_creds", Entry: 1, Dimensions: map[string][]string{"environment": {"prod"}}},
	}

	assert.Equal(t, []string{"spec.deploy.hooks.execute.steps[0].spec.message"}, byName["App"].Paths)
	assert.Equal(t, prodEntry, byName["App"].TargetVariableEntries)

	assert.Empty(t, byName["Via Variable"].Paths, "no direct reference, but still a use")
	assert.Equal(t, prodEntry, byName["Via Variable"].TargetVariableEntries)
}

// TestSecretWhereUsed_SkipsApplicationsWhereANarrowerSecretShadowsIt: an
// organization secret is used only where it is the one that resolves. An
// application with a secret of the same name of its own, or in its group,
// uses that one instead.
func TestSecretWhereUsed_SkipsApplicationsWhereANarrowerSecretShadowsIt(t *testing.T) {
	fixture, cleanup := setupSecretFixture(t, envDimensions())
	defer cleanup()

	setSequence(t, fixture, sequenceReferencing("DB_PASSWORD"))
	shadowedByApp := addApplication(t, fixture, fixture.appGroup, "Own Secret", sequenceReferencing("DB_PASSWORD"))
	otherGroup := addGroup(t, fixture, "Other Group")
	shadowedByGroup := addApplication(t, fixture, otherGroup, "Group Secret", map[string]interface{}{})
	setTargetVariables(t, fixture, shadowedByGroup, dbCredsVariable("DB_PASSWORD", "DB_PASSWORD"))
	addApplication(t, fixture, otherGroup, "Group Sibling", sequenceReferencing("DB_PASSWORD"))
	addApplication(t, fixture, addGroup(t, fixture, "Third Group"), "Inherits", sequenceReferencing("DB_PASSWORD"))

	orgID := createdSecretID(t, fixture, fixture.orgCollection(), dto.CreateSecretRequestModel{Name: "DB_PASSWORD", Value: "org"})
	createdSecretID(t, fixture, fmt.Sprintf("/api/v1/organizations/%s/application-groups/%s/applications/%s/secrets",
		fixture.org.PublicID, fixture.appGroup.PublicID, shadowedByApp.PublicID),
		dto.CreateSecretRequestModel{Name: "DB_PASSWORD", Value: "own"})
	groupID := createdSecretID(t, fixture, fmt.Sprintf("/api/v1/organizations/%s/application-groups/%s/secrets",
		fixture.org.PublicID, otherGroup.PublicID),
		dto.CreateSecretRequestModel{Name: "DB_PASSWORD", Value: "group"})

	orgUsers := references(t, fixture, fmt.Sprintf("%s/%s", fixture.orgCollection(), orgID))
	assert.ElementsMatch(t, []string{"App", "Inherits"}, referencedNames(orgUsers),
		"applications that see a narrower DB_PASSWORD use that one, not the organization's")

	groupUsers := references(t, fixture, fmt.Sprintf("/api/v1/organizations/%s/application-groups/%s/secrets/%s",
		fixture.org.PublicID, otherGroup.PublicID, groupID))
	assert.ElementsMatch(t, []string{"Group Secret", "Group Sibling"}, referencedNames(groupUsers))
	assert.Len(t, usedByName(groupUsers)["Group Secret"].TargetVariableEntries, 2)
}

// TestSecretWhereUsed_DeletingAUsedSecretStillSucceeds: where-used is a
// warning. A narrower secret may be deleted on purpose so a wider one takes
// over, and after that the wider one is what the application uses.
func TestSecretWhereUsed_DeletingAUsedSecretStillSucceeds(t *testing.T) {
	fixture, cleanup := setupSecretFixture(t, envDimensions())
	defer cleanup()

	setTargetVariables(t, fixture, fixture.app, dbCredsVariable("DB_CREDS", "DB_CREDS"))
	orgID := createdSecretID(t, fixture, fixture.orgCollection(), dto.CreateSecretRequestModel{Name: "DB_CREDS", Value: "org"})
	appID := createdSecretID(t, fixture, fixture.collection, dto.CreateSecretRequestModel{Name: "DB_CREDS", Value: "app"})
	orgItem := fmt.Sprintf("%s/%s", fixture.orgCollection(), orgID)
	appItem := fmt.Sprintf("%s/%s", fixture.collection, appID)

	require.Len(t, references(t, fixture, appItem), 1)
	assert.Empty(t, references(t, fixture, orgItem), "shadowed while the application has its own")

	assert.Equal(t, http.StatusNoContent, fixture.do(t, http.MethodDelete, appItem, nil).Code)
	assert.Equal(t, []string{"App"}, referencedNames(references(t, fixture, orgItem)),
		"with the narrower one gone the organization's takes over")
}

// TestSecretWhereUsed_AGroupSecretSkipsAnApplicationWithItsOwn: the same rule
// one level down. An application in the group that holds its own secret of
// the name uses that one, not the group's.
func TestSecretWhereUsed_AGroupSecretSkipsAnApplicationWithItsOwn(t *testing.T) {
	fixture, cleanup := setupSecretFixture(t, envDimensions())
	defer cleanup()

	setTargetVariables(t, fixture, fixture.app, dbCredsVariable("DB_CREDS", "DB_CREDS"))
	addApplication(t, fixture, fixture.appGroup, "Inherits", sequenceReferencing("DB_CREDS"))

	groupID := createdSecretID(t, fixture, fixture.groupCollection(), dto.CreateSecretRequestModel{Name: "DB_CREDS", Value: "group"})
	createdSecretID(t, fixture, fixture.collection, dto.CreateSecretRequestModel{Name: "DB_CREDS", Value: "app"})

	assert.Equal(t, []string{"Inherits"},
		referencedNames(references(t, fixture, fmt.Sprintf("%s/%s", fixture.groupCollection(), groupID))),
		"App holds its own DB_CREDS, so its target variable entries use that one")
}
