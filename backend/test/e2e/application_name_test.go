package e2e

import (
	"context"
	"encoding/json"
	"fmt"
	"launchbay/internal/dto"
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The reassign fixture has two applications, App and Sibling, in one
// application group, which is what naming rules are about.

func (f *reassignFixture) rename(t *testing.T, name string) (int, dto.ApplicationDetailResponseModel) {
	t.Helper()
	w := f.do(t, http.MethodPut, f.appPath, map[string]any{"name": name})
	var detail dto.ApplicationDetailResponseModel
	if w.Code == http.StatusOK {
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &detail))
	}
	return w.Code, detail
}

func (f *reassignFixture) storedName(t *testing.T) string {
	t.Helper()
	return f.client.Application.GetX(context.Background(), f.app.ID).Name
}

func TestApplicationName_RenameTrimsWhitespace(t *testing.T) {
	f := setupReassignFixture(t)

	code, detail := f.rename(t, "  Billing  ")
	require.Equal(t, http.StatusOK, code)
	assert.Equal(t, "Billing", detail.Name)
	assert.Equal(t, "Billing", f.storedName(t))
}

func TestApplicationName_EmptyNameIsRejected(t *testing.T) {
	f := setupReassignFixture(t)

	for _, name := range []string{"", "   "} {
		code, _ := f.rename(t, name)
		assert.Equal(t, http.StatusUnprocessableEntity, code, "name %q", name)
	}
	assert.Equal(t, "App", f.storedName(t))
}

func TestApplicationName_TakenIgnoringCaseIsAConflict(t *testing.T) {
	f := setupReassignFixture(t)

	for _, name := range []string{"Sibling", "sibling", " SIBLING "} {
		code, _ := f.rename(t, name)
		assert.Equal(t, http.StatusConflict, code, "name %q", name)
	}
	assert.Equal(t, "App", f.storedName(t))

	w := f.do(t, http.MethodPost,
		fmt.Sprintf("/api/v1/organizations/%s/application-groups/%s/applications", f.org.PublicID, f.appGroup.PublicID),
		dto.CreateApplicationRequestModel{Name: "sIBLING", DimensionGroupID: f.withProv.PublicID})
	assert.Equal(t, http.StatusConflict, w.Code, w.Body.String())
}

func TestApplicationName_ChangingOnlyTheCaseOfItsOwnNameIsAllowed(t *testing.T) {
	f := setupReassignFixture(t)

	code, detail := f.rename(t, "APP")
	require.Equal(t, http.StatusOK, code)
	assert.Equal(t, "APP", detail.Name)
}

func TestApplicationName_TheSameNameIsAllowedInAnotherGroup(t *testing.T) {
	f := setupReassignFixture(t)
	other := f.client.ApplicationGroup.Create().
		SetPublicID(uuid.New()).SetName("Other").SetOrganizationID(f.org.ID).
		SaveX(context.Background())

	w := f.do(t, http.MethodPost,
		fmt.Sprintf("/api/v1/organizations/%s/application-groups/%s/applications", f.org.PublicID, other.PublicID),
		dto.CreateApplicationRequestModel{Name: "sibling", DimensionGroupID: f.withProv.PublicID})
	assert.Equal(t, http.StatusCreated, w.Code, w.Body.String())
}

func TestApplicationName_OmittingTheNameKeepsIt(t *testing.T) {
	f := setupReassignFixture(t)

	w := f.do(t, http.MethodPut, f.appPath, map[string]any{"version_requirements": map[string]any{}})
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, "App", f.storedName(t))
}

func TestApplicationName_UpdatingAnApplicationThatDoesNotExistIsNotFound(t *testing.T) {
	f := setupReassignFixture(t)

	w := f.do(t, http.MethodPut,
		fmt.Sprintf("/api/v1/organizations/%s/application-groups/%s/applications/%s", f.org.PublicID, f.appGroup.PublicID, uuid.New()),
		map[string]any{"name": "Anything"})
	assert.Equal(t, http.StatusNotFound, w.Code, w.Body.String())
}
