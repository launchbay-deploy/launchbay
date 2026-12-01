package e2e

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"launchbay/ent"
	"launchbay/internal/dto"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// sequenceReferencing is a step sequence whose only interesting property is
// which secret names it mentions.
func sequenceReferencing(names ...string) map[string]interface{} {
	steps := make([]interface{}, len(names))
	for i, name := range names {
		steps[i] = map[string]interface{}{
			"name": "log", "type": "stdlib.log",
			"spec": map[string]interface{}{"message": fmt.Sprintf("value is {{ secrets.%s }}", name)},
		}
	}
	return map[string]interface{}{
		"type": "StepSequence/v1",
		"name": "test",
		"spec": map[string]interface{}{
			"deploy": map[string]interface{}{
				"hooks": map[string]interface{}{"execute": map[string]interface{}{"steps": steps}},
			},
		},
	}
}

// addApplication puts another application in a group, with the given step
// sequence.
func addApplication(t *testing.T, fixture *secretFixture, group *ent.ApplicationGroup, name string, sequence map[string]interface{}) *ent.Application {
	t.Helper()
	application, err := fixture.client.Application.Create().
		SetPublicID(uuid.New()).
		SetName(name).
		SetApplicationgroupID(group.ID).
		SetDimensiongroupID(fixture.app.DimensionGroupID).
		SetStepSequenceDefinition(sequence).
		Save(context.Background())
	require.NoError(t, err)
	return application
}

func addGroup(t *testing.T, fixture *secretFixture, name string) *ent.ApplicationGroup {
	t.Helper()
	group, err := fixture.client.ApplicationGroup.Create().
		SetPublicID(uuid.New()).
		SetName(name).
		SetOrganizationID(fixture.org.ID).
		Save(context.Background())
	require.NoError(t, err)
	return group
}

// setSequence replaces the fixture application's step sequence.
func setSequence(t *testing.T, fixture *secretFixture, sequence map[string]interface{}) {
	t.Helper()
	_, err := fixture.client.Application.UpdateOneID(fixture.app.ID).
		SetStepSequenceDefinition(sequence).Save(context.Background())
	require.NoError(t, err)
}

// createdSecretID creates a secret at the given collection and returns its id.
func createdSecretID(t *testing.T, fixture *secretFixture, collection string, body dto.CreateSecretRequestModel) uuid.UUID {
	t.Helper()
	recorder := fixture.do(t, http.MethodPost, collection, body)
	require.Equal(t, http.StatusCreated, recorder.Code, recorder.Body.String())
	return decodeSecret(t, recorder).ID
}

func references(t *testing.T, fixture *secretFixture, itemPath string) []dto.SecretReferencedByResponseModel {
	t.Helper()
	recorder := fixture.do(t, http.MethodGet, itemPath+"/references", nil)
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())

	var out []dto.SecretReferencedByResponseModel
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &out))
	return out
}

func referencedNames(rows []dto.SecretReferencedByResponseModel) []string {
	names := make([]string, len(rows))
	for i, row := range rows {
		names[i] = row.ApplicationName
	}
	return names
}

// TestSecretReferences_ApplicationScopeSeesOnlyItsOwnApplication: a secret
// that belongs to one application can only be referenced by that application.
func TestSecretReferences_ApplicationScopeSeesOnlyItsOwnApplication(t *testing.T) {
	fixture, cleanup := setupSecretFixture(t, envDimensions())
	defer cleanup()

	setSequence(t, fixture, sequenceReferencing("DB_PASSWORD"))
	addApplication(t, fixture, fixture.appGroup, "Sibling", sequenceReferencing("DB_PASSWORD"))

	id := createdSecretID(t, fixture, fixture.collection, dto.CreateSecretRequestModel{Name: "DB_PASSWORD", Value: "hunter2"})
	rows := references(t, fixture, fmt.Sprintf("%s/%s", fixture.collection, id))

	require.Len(t, rows, 1)
	assert.Equal(t, "App", rows[0].ApplicationName)
	assert.Equal(t, fixture.app.PublicID, rows[0].ApplicationID)
	assert.Equal(t, fixture.appGroup.PublicID, rows[0].ApplicationGroupID)
	assert.Equal(t, "Group", rows[0].ApplicationGroupName)
	assert.Equal(t, []string{"spec.deploy.hooks.execute.steps[0].spec.message"}, rows[0].Paths,
		"the warning says where in the sequence the name is used")
}

// TestSecretReferences_GroupScopeStopsAtTheGroup is the boundary that matters
// most: an application elsewhere referencing the same name is not this
// secret's problem.
func TestSecretReferences_GroupScopeStopsAtTheGroup(t *testing.T) {
	fixture, cleanup := setupSecretFixture(t, envDimensions())
	defer cleanup()

	setSequence(t, fixture, sequenceReferencing("DB_PASSWORD"))
	addApplication(t, fixture, fixture.appGroup, "Sibling", sequenceReferencing("DB_PASSWORD"))
	addApplication(t, fixture, fixture.appGroup, "Uninterested", sequenceReferencing("OTHER_NAME"))
	addApplication(t, fixture, addGroup(t, fixture, "Other Group"), "Elsewhere", sequenceReferencing("DB_PASSWORD"))

	id := createdSecretID(t, fixture, fixture.groupCollection(), dto.CreateSecretRequestModel{Name: "DB_PASSWORD", Value: "hunter2"})
	rows := references(t, fixture, fmt.Sprintf("%s/%s", fixture.groupCollection(), id))

	assert.ElementsMatch(t, []string{"App", "Sibling"}, referencedNames(rows),
		"an application outside the group is not listed even though it references the same name")
}

// TestSecretReferences_OrganizationScopeSpansGroups: an organization secret
// reaches every application, so the warning does too, and each row says which
// group its application is in.
func TestSecretReferences_OrganizationScopeSpansGroups(t *testing.T) {
	fixture, cleanup := setupSecretFixture(t, envDimensions())
	defer cleanup()

	setSequence(t, fixture, sequenceReferencing("DB_PASSWORD"))
	addApplication(t, fixture, fixture.appGroup, "Uninterested", sequenceReferencing("OTHER_NAME"))
	otherGroup := addGroup(t, fixture, "Other Group")
	addApplication(t, fixture, otherGroup, "Elsewhere", sequenceReferencing("DB_PASSWORD"))

	id := createdSecretID(t, fixture, fixture.orgCollection(), dto.CreateSecretRequestModel{Name: "DB_PASSWORD", Value: "hunter2"})
	rows := references(t, fixture, fmt.Sprintf("%s/%s", fixture.orgCollection(), id))

	assert.ElementsMatch(t, []string{"App", "Elsewhere"}, referencedNames(rows))
	byName := map[string]dto.SecretReferencedByResponseModel{}
	for _, row := range rows {
		byName[row.ApplicationName] = row
	}
	assert.Equal(t, "Group", byName["App"].ApplicationGroupName)
	assert.Equal(t, "Other Group", byName["Elsewhere"].ApplicationGroupName,
		"each application is named with the group it is in, which differs at organization scope")
}

// TestSecretReferences_NothingReferencesIt is the neutral answer the dialog
// shows when a deletion is uneventful.
func TestSecretReferences_NothingReferencesIt(t *testing.T) {
	fixture, cleanup := setupSecretFixture(t, envDimensions())
	defer cleanup()

	setSequence(t, fixture, sequenceReferencing("OTHER_NAME"))

	id := createdSecretID(t, fixture, fixture.collection, dto.CreateSecretRequestModel{Name: "DB_PASSWORD", Value: "hunter2"})
	recorder := fixture.do(t, http.MethodGet, fmt.Sprintf("%s/%s/references", fixture.collection, id), nil)

	require.Equal(t, http.StatusOK, recorder.Code)
	assert.Equal(t, "[]", strings.TrimSpace(recorder.Body.String()),
		"an empty list, not null, so the dialog has something to say nothing about")
}

// TestSecretReferences_DeletingAReferencedSecretStillSucceeds: the warning is
// informational. Refusing the deletion would leave a user unable to remove a
// secret they no longer want.
func TestSecretReferences_DeletingAReferencedSecretStillSucceeds(t *testing.T) {
	fixture, cleanup := setupSecretFixture(t, envDimensions())
	defer cleanup()

	setSequence(t, fixture, sequenceReferencing("DB_PASSWORD"))
	id := createdSecretID(t, fixture, fixture.collection, dto.CreateSecretRequestModel{Name: "DB_PASSWORD", Value: "hunter2"})
	item := fmt.Sprintf("%s/%s", fixture.collection, id)

	require.Len(t, references(t, fixture, item), 1)
	assert.Equal(t, http.StatusNoContent, fixture.do(t, http.MethodDelete, item, nil).Code)
	assert.Equal(t, http.StatusNotFound, fixture.do(t, http.MethodGet, item, nil).Code)
}

// TestSecretReferences_AnUnknownSecretIs404 keeps the endpoint honest about
// scope: asking at the wrong one finds nothing.
func TestSecretReferences_AnUnknownSecretIs404(t *testing.T) {
	fixture, cleanup := setupSecretFixture(t, envDimensions())
	defer cleanup()

	id := createdSecretID(t, fixture, fixture.collection, dto.CreateSecretRequestModel{Name: "DB_PASSWORD", Value: "hunter2"})

	recorder := fixture.do(t, http.MethodGet, fmt.Sprintf("%s/%s/references", fixture.orgCollection(), id), nil)
	assert.Equal(t, http.StatusNotFound, recorder.Code,
		"an application secret is not an organization secret")
}
