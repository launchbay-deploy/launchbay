package e2e

import (
	"context"
	"encoding/json"
	"launchbay/internal/dto"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Previewing resolves a target variables document that has not been saved for
// every valid combination of the application's dimension group (env: dev,
// prod; provider: aws, azure), changing nothing.

func (f *reassignFixture) previewTargetVariables(t *testing.T, body any) dto.TargetVariablesPreviewResponseModel {
	t.Helper()
	w := f.do(t, http.MethodPost, f.targetVariablesPath(f.app)+"/preview", body)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var result dto.TargetVariablesPreviewResponseModel
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &result))
	return result
}

func valueCell(value string, entry int) dto.TargetVariablesPreviewCell {
	return dto.TargetVariablesPreviewCell{Value: &value, Entry: &entry}
}

func TestTargetVariablesPreview_ResolvesEveryValidCombination(t *testing.T) {
	f := setupReassignFixture(t)

	preview := f.previewTargetVariables(t, map[string]any{"variables": []any{
		map[string]any{"name": "target_server", "entries": []any{
			map[string]any{"value": "non-prod-server"},
			map[string]any{"dimensions": map[string]any{"env": []string{"prod"}}, "value": "prod-server"},
		}},
		map[string]any{"name": "region", "entries": []any{
			map[string]any{"dimensions": map[string]any{"provider": []string{"azure"}}, "value": ""},
		}},
	}})

	assert.Empty(t, preview.Problems)
	assert.Equal(t, []string{"env", "provider"}, preview.Dimensions)
	assert.Equal(t, []string{"target_server", "region"}, preview.Variables)
	none := dto.TargetVariablesPreviewCell{}
	assert.Equal(t, []dto.TargetVariablesPreviewRow{
		{Dimensions: []string{"dev", "aws"}, Cells: []dto.TargetVariablesPreviewCell{valueCell("non-prod-server", 1), none}},
		{Dimensions: []string{"dev", "azure"}, Cells: []dto.TargetVariablesPreviewCell{valueCell("non-prod-server", 1), valueCell("", 1)}},
		{Dimensions: []string{"prod", "aws"}, Cells: []dto.TargetVariablesPreviewCell{valueCell("prod-server", 2), none}},
		{Dimensions: []string{"prod", "azure"}, Cells: []dto.TargetVariablesPreviewCell{valueCell("prod-server", 2), valueCell("", 1)}},
	}, preview.Rows, "an empty string is a value; no matching entry is no value")

	assert.Empty(t, f.getTargetVariables(t).Variables, "nothing is saved")
}

// A tie would be refused on save, so it is a problem, but the rest of the
// document resolves: the table is still given, with the tied cells marked.
func TestTargetVariablesPreview_ATieIsAProblemAndMarksItsCells(t *testing.T) {
	f := setupReassignFixture(t)

	preview := f.previewTargetVariables(t, targetServer(
		map[string]any{"dimensions": map[string]any{"env": []string{"prod"}}, "value": "prod-server"},
		map[string]any{"dimensions": map[string]any{"provider": []string{"aws"}}, "value": "aws-server"},
	))

	require.Len(t, preview.Problems, 1)
	assert.Contains(t, preview.Problems[0], "entries 1 and 2 tie with different values", "the same message saving gives")
	require.Len(t, preview.Rows, 4)
	assert.Equal(t, []string{"prod", "aws"}, preview.Rows[2].Dimensions)
	assert.Equal(t, []dto.TargetVariablesPreviewCell{{TiedEntries: []int{1, 2}}}, preview.Rows[2].Cells)
	assert.Equal(t, []dto.TargetVariablesPreviewCell{valueCell("aws-server", 2)}, preview.Rows[0].Cells)
}

// Any other problem leaves the table out rather than build it from half the
// document.
func TestTargetVariablesPreview_ADocumentThatDoesNotValidateGivesItsProblemsAndNoRows(t *testing.T) {
	f := setupReassignFixture(t)

	w := f.do(t, http.MethodPost, f.targetVariablesPath(f.app)+"/preview", targetServer(
		map[string]any{"dimensions": map[string]any{"region": []string{"eu"}}, "value": "eu-server"},
	))
	require.Equal(t, http.StatusOK, w.Code, "a preview of a document that would not save is not an error")
	var preview dto.TargetVariablesPreviewResponseModel
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &preview))

	require.Len(t, preview.Problems, 1)
	assert.Contains(t, preview.Problems[0], `dimension "region" is not declared`)
	assert.Empty(t, preview.Rows)
	assert.Contains(t, w.Body.String(), `"rows":[]`, "an empty list, not null")
}

// What is saved is not what is previewed: previewing reads only the body.
func TestTargetVariablesPreview_ChangesNothingSaved(t *testing.T) {
	f := setupReassignFixture(t)
	code, body := f.replaceTargetVariables(t, targetServer(map[string]any{"value": "saved"}))
	require.Equal(t, http.StatusOK, code, body)

	preview := f.previewTargetVariables(t, targetServer(map[string]any{"value": "draft"}))
	assert.Equal(t, valueCell("draft", 1), preview.Rows[0].Cells[0])

	saved := f.getTargetVariables(t)
	require.Len(t, saved.Variables, 1)
	assert.Equal(t, ptr("saved"), saved.Variables[0].Entries[0].Value)
}

// A deploy is refused only when its steps read a variable with no value for
// its deploy target, or read one the application does not declare, so the
// preview says which variables the saved step sequence reads and which names
// it reads that the document does not declare. It is found the way a deploy
// finds it, with targetvar.ReferencedNames.
func TestTargetVariablesPreview_SaysWhichVariablesTheStepSequenceReads(t *testing.T) {
	f := setupReassignFixture(t)
	_, err := f.client.Application.UpdateOneID(f.app.ID).
		SetStepSequenceDefinition(map[string]interface{}{
			"spec": map[string]interface{}{"deploy": map[string]interface{}{"hooks": map[string]interface{}{
				"execute": map[string]interface{}{"steps": []interface{}{
					map[string]interface{}{"name": "log it", "type": "stdlib.log", "spec": map[string]interface{}{
						"message": "{{ vars.target_server }} {{ vars['db_host'] }} {# vars.commented #} vars.plain_text",
					}},
				}},
			}}},
		}).
		Save(context.Background())
	require.NoError(t, err)

	preview := f.previewTargetVariables(t, map[string]any{"variables": []any{
		map[string]any{"name": "unread", "entries": []any{}},
		map[string]any{"name": "target_server", "entries": []any{map[string]any{"value": "server"}}},
	}})

	assert.Equal(t, []string{"unread", "target_server"}, preview.Variables)
	assert.Equal(t, []bool{false, true}, preview.ReadBySteps, "one per variable, in the variables' order")
	assert.Equal(t, []string{"db_host"}, preview.UndeclaredReads,
		"a name the steps read that the document does not declare; comments and plain text read nothing")
}

func TestTargetVariablesPreview_NothingReadIsEmptyListsNotNull(t *testing.T) {
	f := setupReassignFixture(t)

	w := f.do(t, http.MethodPost, f.targetVariablesPath(f.app)+"/preview", targetServer(map[string]any{"value": "server"}))
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), `"read_by_steps":[false]`)
	assert.Contains(t, w.Body.String(), `"undeclared_reads":[]`)
}
