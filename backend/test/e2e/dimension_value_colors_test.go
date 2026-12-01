package e2e

import (
	"bytes"
	"encoding/json"
	"launchbay/ent"
	"launchbay/internal/dto"
	"launchbay/internal/logic"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A dimension value's color belongs to the organization's dimension group, so
// that everyone looking at a deploy target sees the same thing. These tests
// cover the round trip: what a response carries when nothing was chosen, what
// happens to a choice that was, and what is refused.

func TestDimensionGroupFillsValueColorsWhenNoneAreGiven(t *testing.T) {
	router, client, cleanup := setupDimensionGroupRouter(t)
	defer cleanup()

	org := CreateTestOrganization(t, client)
	CreateTestUser(t, client, org)

	created := createDimensionGroup(t, router, org, dto.CreateDimensionGroupRequestModel{
		Name:        "colors-unset",
		Description: "No colors supplied",
		Config: &logic.DimensionConfig{
			Dimensions: map[string][]string{
				"environment": {"dev", "staging", "prod"},
				"region":      {"us-east", "eu-west"},
			},
		},
	})

	require.NotNil(t, created.Config)
	colors := created.Config.ValueColors
	require.Len(t, colors, 2, "every dimension gets colors")

	// The keyword rule, which is what makes the default useful rather than
	// merely present.
	assert.Equal(t, logic.ColorBlue, colors["environment"]["dev"])
	assert.Equal(t, logic.ColorPurple, colors["environment"]["staging"])
	assert.Equal(t, logic.ColorAmber, colors["environment"]["prod"])

	// Regions match no keyword, so they take palette colors, distinct within
	// the dimension.
	assert.NotEqual(t, colors["region"]["us-east"], colors["region"]["eu-west"])
	for _, value := range []string{"us-east", "eu-west"} {
		assert.True(t, logic.IsValidValueColor(colors["region"][value]), "region/%s", value)
	}
}

func TestDimensionGroupKeepsChosenValueColors(t *testing.T) {
	router, client, cleanup := setupDimensionGroupRouter(t)
	defer cleanup()

	org := CreateTestOrganization(t, client)
	CreateTestUser(t, client, org)

	created := createDimensionGroup(t, router, org, dto.CreateDimensionGroupRequestModel{
		Name:        "colors-chosen",
		Description: "Colors chosen by hand",
		Config: &logic.DimensionConfig{
			Dimensions: map[string][]string{"environment": {"dev", "prod"}},
			ValueColors: map[string]map[string]string{
				// Deliberately not what the keyword rule would suggest.
				"environment": {"prod": logic.ColorRed, "dev": logic.ColorGray},
			},
		},
	})

	assert.Equal(t, logic.ColorRed, created.Config.ValueColors["environment"]["prod"])
	assert.Equal(t, logic.ColorGray, created.Config.ValueColors["environment"]["dev"])

	// And they survive a read, which is what proves they were stored rather
	// than echoed back from the request.
	fetched := getDimensionGroup(t, router, org, created.ID.String())
	assert.Equal(t, logic.ColorRed, fetched.Config.ValueColors["environment"]["prod"])
	assert.Equal(t, logic.ColorGray, fetched.Config.ValueColors["environment"]["dev"])
}

// Adding a value to a dimension must not reshuffle the colors of the values
// already there.
func TestDimensionGroupUpdateKeepsExistingColorsAndFillsTheNewValue(t *testing.T) {
	router, client, cleanup := setupDimensionGroupRouter(t)
	defer cleanup()

	org := CreateTestOrganization(t, client)
	CreateTestUser(t, client, org)

	created := createDimensionGroup(t, router, org, dto.CreateDimensionGroupRequestModel{
		Name:        "colors-growing",
		Description: "A dimension that gains a value",
		Config: &logic.DimensionConfig{
			Dimensions: map[string][]string{"region": {"us-east", "eu-west"}},
		},
	})
	before := created.Config.ValueColors["region"]

	body, err := json.Marshal(dto.UpdateDimensionGroupRequestModel{
		Config: &logic.DimensionConfig{
			Dimensions:  map[string][]string{"region": {"us-east", "eu-west", "ap-south"}},
			ValueColors: created.Config.ValueColors,
		},
	})
	require.NoError(t, err)

	url := "/api/v1/organizations/" + org.PublicID.String() + "/dimension-groups/" + created.ID.String()
	req := httptest.NewRequest(http.MethodPut, url, bytes.NewBuffer(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("If-Match", currentIfMatch(t, router, http.MethodPut, url))
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	require.Equal(t, http.StatusOK, w.Code, "body: %s", w.Body.String())

	var updated dto.DimensionGroupDetailResponseModel
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &updated))

	after := updated.Config.ValueColors["region"]
	assert.Equal(t, before["us-east"], after["us-east"], "an existing value keeps its color")
	assert.Equal(t, before["eu-west"], after["eu-west"])
	require.True(t, logic.IsValidValueColor(after["ap-south"]), "the new value is given one")
	assert.NotEqual(t, before["us-east"], after["ap-south"])
	assert.NotEqual(t, before["eu-west"], after["ap-south"])
}

func TestDimensionGroupRejectsAColorOutsideThePalette(t *testing.T) {
	router, client, cleanup := setupDimensionGroupRouter(t)
	defer cleanup()

	org := CreateTestOrganization(t, client)
	CreateTestUser(t, client, org)

	body, err := json.Marshal(dto.CreateDimensionGroupRequestModel{
		Name:        "colors-invalid",
		Description: "Not a color we can render",
		Config: &logic.DimensionConfig{
			Dimensions:  map[string][]string{"environment": {"prod"}},
			ValueColors: map[string]map[string]string{"environment": {"prod": "chartreuse"}},
		},
	})
	require.NoError(t, err)

	url := "/api/v1/organizations/" + org.PublicID.String() + "/dimension-groups"
	req := httptest.NewRequest(http.MethodPost, url, bytes.NewBuffer(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	require.Equal(t, http.StatusBadRequest, w.Code, "body: %s", w.Body.String())
	assert.Contains(t, w.Body.String(), "chartreuse")
}

// A group written before colors existed has none stored. Reading it must still
// answer with one per value, so that nothing needs migrating.
func TestDimensionGroupWithoutStoredColorsStillReturnsThem(t *testing.T) {
	router, client, cleanup := setupDimensionGroupRouter(t)
	defer cleanup()

	org := CreateTestOrganization(t, client)
	CreateTestUser(t, client, org)

	// Written straight through Ent, with a config shaped the way it was before
	// value_colors was a field.
	group, err := client.DimensionGroup.Create().
		SetName("legacy-group").
		SetOrganizationID(org.ID).
		SetConfig(map[string]interface{}{
			"dimensions": map[string]interface{}{
				"environment": []interface{}{"dev", "prod"},
			},
			"rules": []interface{}{},
		}).
		Save(t.Context())
	require.NoError(t, err)

	fetched := getDimensionGroup(t, router, org, group.PublicID.String())

	assert.Equal(t, logic.ColorBlue, fetched.Config.ValueColors["environment"]["dev"])
	assert.Equal(t, logic.ColorAmber, fetched.Config.ValueColors["environment"]["prod"])
}

func createDimensionGroup(t *testing.T, router http.Handler, org *ent.Organization, req dto.CreateDimensionGroupRequestModel) dto.DimensionGroupDetailResponseModel {
	t.Helper()

	body, err := json.Marshal(req)
	require.NoError(t, err)

	url := "/api/v1/organizations/" + org.PublicID.String() + "/dimension-groups"
	httpReq := httptest.NewRequest(http.MethodPost, url, bytes.NewBuffer(body))
	httpReq.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, httpReq)
	require.Equal(t, http.StatusCreated, w.Code, "body: %s", w.Body.String())

	var created dto.DimensionGroupDetailResponseModel
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &created))
	return created
}

func getDimensionGroup(t *testing.T, router http.Handler, org *ent.Organization, id string) dto.DimensionGroupDetailResponseModel {
	t.Helper()

	url := "/api/v1/organizations/" + org.PublicID.String() + "/dimension-groups/" + id
	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, url, nil))
	require.Equal(t, http.StatusOK, w.Code, "body: %s", w.Body.String())

	var fetched dto.DimensionGroupDetailResponseModel
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &fetched))
	return fetched
}
