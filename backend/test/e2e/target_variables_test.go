package e2e

import (
	"context"
	"encoding/json"
	"fmt"
	"launchbay/ent"
	"launchbay/internal/dto"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The reassign fixture's application is on a group declaring env (dev, prod)
// and provider (aws, azure).

func (f *reassignFixture) targetVariablesPath(app *ent.Application) string {
	return fmt.Sprintf("/api/v1/organizations/%s/application-groups/%s/applications/%s/target-variables",
		f.org.PublicID, f.appGroup.PublicID, app.PublicID)
}

func (f *reassignFixture) getTargetVariables(t *testing.T) dto.TargetVariablesResponseModel {
	t.Helper()
	w := f.do(t, http.MethodGet, f.targetVariablesPath(f.app), nil)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var result dto.TargetVariablesResponseModel
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &result))
	return result
}

// replaceTargetVariables sends body as it is, so a test can leave fields out
// the way a client would.
func (f *reassignFixture) replaceTargetVariables(t *testing.T, body any) (int, string) {
	t.Helper()
	w := f.do(t, http.MethodPut, f.targetVariablesPath(f.app), body)
	return w.Code, w.Body.String()
}

func targetServer(entries ...map[string]any) map[string]any {
	return map[string]any{"variables": []any{map[string]any{"name": "target_server", "entries": entries}}}
}

func TestTargetVariables_AnApplicationWithNoneReadsAsEmpty(t *testing.T) {
	f := setupReassignFixture(t)

	w := f.do(t, http.MethodGet, f.targetVariablesPath(f.app), nil)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), `"variables":[]`, "an empty list, not null")
}

func TestTargetVariables_SavedAndReadBack(t *testing.T) {
	f := setupReassignFixture(t)

	code, body := f.replaceTargetVariables(t, map[string]any{"variables": []any{
		map[string]any{"name": "target_server", "entries": []any{
			map[string]any{"value": "non-prod-server"},
			map[string]any{"dimensions": map[string]any{"env": []string{"prod"}}, "value": "prod-server", "priority": 99},
			map[string]any{"dimensions": map[string]any{"env": []string{"dev"}, "provider": []string{"aws", "azure"}}, "value": "", "priority": 0},
		}},
		map[string]any{"name": "Region2", "entries": []any{}},
	}})
	require.Equal(t, http.StatusOK, code, body)

	want := dto.TargetVariablesResponseModel{Variables: []dto.TargetVariableResponseModel{
		{Name: "target_server", Entries: []dto.TargetVariableEntryResponseModel{
			{Dimensions: map[string][]string{}, Value: ptr("non-prod-server"), Priority: 50},
			{Dimensions: map[string][]string{"env": {"prod"}}, Value: ptr("prod-server"), Priority: 99},
			{Dimensions: map[string][]string{"env": {"dev"}, "provider": {"aws", "azure"}}, Value: ptr(""), Priority: 0},
		}},
		{Name: "Region2", Entries: []dto.TargetVariableEntryResponseModel{}},
	}}
	var saved dto.TargetVariablesResponseModel
	require.NoError(t, json.Unmarshal([]byte(body), &saved))
	assert.Equal(t, want, saved, "the response is what was saved, with the default priority filled in")
	assert.Equal(t, want, f.getTargetVariables(t))

	// Replacing replaces: what is left out is gone.
	code, body = f.replaceTargetVariables(t, targetServer(map[string]any{"value": "only"}))
	require.Equal(t, http.StatusOK, code, body)
	assert.Equal(t, dto.TargetVariablesResponseModel{Variables: []dto.TargetVariableResponseModel{
		{Name: "target_server", Entries: []dto.TargetVariableEntryResponseModel{
			{Dimensions: map[string][]string{}, Value: ptr("only"), Priority: 50},
		}},
	}}, f.getTargetVariables(t))

	code, body = f.replaceTargetVariables(t, map[string]any{"variables": []any{}})
	require.Equal(t, http.StatusOK, code, body)
	assert.Empty(t, f.getTargetVariables(t).Variables)
}

func TestTargetVariables_SiblingsAreSeparate(t *testing.T) {
	f := setupReassignFixture(t)

	code, body := f.replaceTargetVariables(t, targetServer(map[string]any{"value": "x"}))
	require.Equal(t, http.StatusOK, code, body)

	w := f.do(t, http.MethodGet, f.targetVariablesPath(f.sibling), nil)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var sibling dto.TargetVariablesResponseModel
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &sibling))
	assert.Empty(t, sibling.Variables)
}

func TestTargetVariables_RefusalsNameTheVariableTheEntryAndTheProblem(t *testing.T) {
	cases := []struct {
		name string
		body any
		want string
	}{
		{
			name: "name that cannot be a variable name",
			body: map[string]any{"variables": []any{map[string]any{"name": "target-server", "entries": []any{}}}},
			want: `target variable \"target-server\": names may only contain letters, digits and underscores`,
		},
		{
			name: "two variables sharing a name",
			body: map[string]any{"variables": []any{
				map[string]any{"name": "target_server", "entries": []any{}},
				map[string]any{"name": "target_server", "entries": []any{}},
			}},
			want: `target variable \"target_server\": declared 2 times; names are unique within an application`,
		},
		{
			name: "priority above 99",
			body: targetServer(map[string]any{"value": "a"}, map[string]any{"value": "b", "priority": 100}),
			want: `target variable \"target_server\", entry 2: priority 100 is outside 0-99`,
		},
		{
			name: "priority below 0",
			body: targetServer(map[string]any{"value": "a", "priority": -1}),
			want: `target variable \"target_server\", entry 1: priority -1 is outside 0-99`,
		},
		{
			name: "dimension the group does not declare",
			body: targetServer(map[string]any{"dimensions": map[string]any{"region": []string{"eu"}}, "value": "a"}),
			want: `target variable \"target_server\", entry 1: dimension \"region\" is not declared by the application's dimension group`,
		},
		{
			name: "dimension listing no values",
			body: targetServer(map[string]any{"value": "a"}, map[string]any{"dimensions": map[string]any{"env": []string{}}, "value": "b"}),
			want: `target variable \"target_server\", entry 2: dimension \"env\" lists no values, so the entry can never apply; list at least one value or leave the dimension out`,
		},
		{
			name: "value the dimension does not have",
			body: targetServer(map[string]any{"dimensions": map[string]any{"env": []string{"prod", "staging"}}, "value": "a"}),
			want: `target variable \"target_server\", entry 1: dimension \"env\" has no value \"staging\" in the application's dimension group`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := setupReassignFixture(t)
			code, body := f.replaceTargetVariables(t, targetServer(map[string]any{"value": "before"}))
			require.Equal(t, http.StatusOK, code, body)

			code, body = f.replaceTargetVariables(t, tc.body)
			assert.Equal(t, http.StatusUnprocessableEntity, code, body)
			assert.Contains(t, body, tc.want)

			// Refused as a whole: what was there is untouched.
			assert.Equal(t, ptr("before"), f.getTargetVariables(t).Variables[0].Entries[0].Value)
		})
	}
}

func TestTargetVariables_EntriesStrandedByAReassignAreLeftAlone(t *testing.T) {
	f := setupReassignFixture(t)

	code, body := f.replaceTargetVariables(t, targetServer(
		map[string]any{"value": "default"},
		map[string]any{"dimensions": map[string]any{"provider": []string{"azure"}}, "value": "azure-server"},
	))
	require.Equal(t, http.StatusOK, code, body)

	w := f.reassign(t, f.envOnly)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())

	entries := f.getTargetVariables(t).Variables[0].Entries
	require.Len(t, entries, 2)
	assert.Equal(t, map[string][]string{"provider": {"azure"}}, entries[1].Dimensions)

	// Saving them again is checked against the group the application is on now.
	code, body = f.replaceTargetVariables(t, targetServer(
		map[string]any{"dimensions": map[string]any{"provider": []string{"azure"}}, "value": "azure-server"},
	))
	assert.Equal(t, http.StatusUnprocessableEntity, code, body)
	assert.Contains(t, body, `dimension \"provider\" is not declared`)
}

func TestTargetVariables_DeletedWithTheApplication(t *testing.T) {
	f := setupReassignFixture(t)
	path := f.targetVariablesPath(f.sibling)

	w := f.do(t, http.MethodPut, path, targetServer(map[string]any{"value": "x"}))
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())

	w = f.do(t, http.MethodDelete, fmt.Sprintf("/api/v1/organizations/%s/application-groups/%s/applications/%s",
		f.org.PublicID, f.appGroup.PublicID, f.sibling.PublicID), nil)
	require.Less(t, w.Code, 300, w.Body.String())

	_, err := f.client.Application.Get(context.Background(), f.sibling.ID)
	assert.True(t, ent.IsNotFound(err), "the application row, which holds its target variables, is gone")

	w = f.do(t, http.MethodGet, path, nil)
	assert.Equal(t, http.StatusNotFound, w.Code, w.Body.String())
}
