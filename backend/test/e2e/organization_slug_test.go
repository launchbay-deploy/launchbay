package e2e

import (
	"bytes"
	"encoding/json"
	"fmt"
	"launchbay/internal/dto"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// An organization's name is its URL slug: globally unique, restricted to
// URL-safe characters, and immutable once set. These are the guarantees the
// frontend keys its routes on, so they are asserted at the API boundary rather
// than only in the schema.

func TestOrganizationNameIsUnique(t *testing.T) {
	client, cleanup := SetupTestDB(t)
	defer cleanup()

	_, err := client.Organization.Create().
		SetName("acme").
		SetDisplayName("ACME Corporation").
		Save(t.Context())
	require.NoError(t, err)

	_, err = client.Organization.Create().
		SetName("acme").
		SetDisplayName("A Different ACME").
		Save(t.Context())

	require.Error(t, err, "a second organization must not be able to take the same name")
}

func TestOrganizationNameFormatIsEnforced(t *testing.T) {
	client, cleanup := SetupTestDB(t)
	defer cleanup()

	rejected := map[string]string{
		"uppercase":           "Acme",
		"spaces":              "acme corp",
		"underscore":          "acme_corp",
		"leading hyphen":      "-acme",
		"trailing hyphen":     "acme-",
		"consecutive hyphens": "acme--corp",
		"too short":           "a",
		"dot":                 "acme.corp",
	}

	for name, value := range rejected {
		t.Run(name, func(t *testing.T) {
			_, err := client.Organization.Create().
				SetName(value).
				SetDisplayName("ACME").
				Save(t.Context())
			assert.Error(t, err, "%q should be rejected as an organization name", value)
		})
	}

	accepted := []string{"ac", "acme", "acme-corp", "acme-corp-2", "a1", "0acme"}
	for _, value := range accepted {
		t.Run("accepts "+value, func(t *testing.T) {
			_, err := client.Organization.Create().
				SetName(value).
				SetDisplayName("ACME").
				Save(t.Context())
			assert.NoError(t, err, "%q should be a valid organization name", value)
		})
	}
}

func TestOrganizationUpdate(t *testing.T) {
	router, client, cleanup := setupRouter(t)
	defer cleanup()

	org := CreateTestOrganization(t, client)
	CreateTestUser(t, client, org)

	update := func(t *testing.T, body any) *httptest.ResponseRecorder {
		t.Helper()
		encoded, err := json.Marshal(body)
		require.NoError(t, err)

		req := httptest.NewRequest(
			http.MethodPut,
			fmt.Sprintf("/api/v1/organizations/%s", org.PublicID),
			bytes.NewReader(encoded),
		)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		return rec
	}

	t.Run("display name can change", func(t *testing.T) {
		rec := update(t, dto.UpdateOrganizationRequestModel{DisplayName: "Renamed Corp"})
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())

		var got dto.OrganizationDetailResponseModel
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &got))
		assert.Equal(t, "Renamed Corp", got.DisplayName)
		assert.Equal(t, org.Name, got.Name, "the slug must be untouched")
	})

	t.Run("omitting name succeeds", func(t *testing.T) {
		// The field is optional, so a caller that has stopped sending it works.
		rec := update(t, map[string]any{"display_name": "Still Fine"})
		assert.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	})

	t.Run("sending the current name succeeds", func(t *testing.T) {
		// Existing callers still send it; the request schema rejects unknown
		// properties, so it has to stay accepted rather than be removed.
		rec := update(t, map[string]any{"name": org.Name, "display_name": "Unchanged Name"})
		assert.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	})

	t.Run("changing the name is rejected", func(t *testing.T) {
		rec := update(t, map[string]any{"name": "something-else", "display_name": "Nope"})

		assert.NotEqual(t, http.StatusOK, rec.Code, "renaming the slug must not silently succeed")
		assert.Contains(t, rec.Body.String(), "cannot be changed",
			"the caller should be told why, not have the value discarded")

		reloaded, err := client.Organization.Get(t.Context(), org.ID)
		require.NoError(t, err)
		assert.Equal(t, org.Name, reloaded.Name, "the slug must be unchanged after a rejected rename")
	})
}
