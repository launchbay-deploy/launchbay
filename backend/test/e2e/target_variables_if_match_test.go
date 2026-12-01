package e2e

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// An application's target variables under
// adr/optimistic-concurrency/if-match.md: they are saved as one document, so
// a replace must name the document it replaces, and can be dry-run.

func (f *reassignFixture) replaceTargetVariablesWith(t *testing.T, ifMatch, query string, body any) *httptest.ResponseRecorder {
	t.Helper()
	encoded, err := json.Marshal(body)
	require.NoError(t, err)
	req := httptest.NewRequest(http.MethodPut, f.targetVariablesPath(f.app)+query, bytes.NewReader(encoded))
	req.Header.Set("Content-Type", "application/json")
	if ifMatch != "" {
		req.Header.Set("If-Match", ifMatch)
	}
	recorder := httptest.NewRecorder()
	f.router.ServeHTTP(recorder, req)
	return recorder
}

func (f *reassignFixture) targetVariablesETag(t *testing.T) string {
	t.Helper()
	read := f.do(t, http.MethodGet, f.targetVariablesPath(f.app), nil)
	require.Equal(t, http.StatusOK, read.Code, read.Body.String())
	return read.Header().Get("ETag")
}

// storedTargetServer is the value of target_server's only entry as stored, or
// "" when there is none.
func (f *reassignFixture) storedTargetServer(t *testing.T) string {
	t.Helper()
	stored := f.getTargetVariables(t)
	if len(stored.Variables) == 0 || len(stored.Variables[0].Entries) == 0 {
		return ""
	}
	return *stored.Variables[0].Entries[0].Value
}

func TestTargetVariablesIfMatch_ReplaceNamesTheDocumentItReplaces(t *testing.T) {
	f := setupReassignFixture(t)
	etag := f.targetVariablesETag(t)
	require.NotEmpty(t, etag)

	assert.Equal(t, http.StatusPreconditionRequired, f.replaceTargetVariablesWith(t, "", "", targetServer(map[string]any{"value": "x"})).Code)

	saved := f.replaceTargetVariablesWith(t, etag, "", targetServer(map[string]any{"value": "first"}))
	require.Equal(t, http.StatusOK, saved.Code, saved.Body.String())
	assert.NotEqual(t, etag, saved.Header().Get("ETag"))
	assert.Equal(t, saved.Header().Get("ETag"), f.targetVariablesETag(t), "the ETag a replace returns is the one a read returns")

	stale := f.replaceTargetVariablesWith(t, etag, "", targetServer(map[string]any{"value": "mine"}))
	assert.Equal(t, http.StatusPreconditionFailed, stale.Code, stale.Body.String())
	assert.Equal(t, "first", f.storedTargetServer(t))
}

func TestTargetVariablesIfMatch_TheApplicationsSettingsAreSeparate(t *testing.T) {
	f := setupReassignFixture(t)
	settings := f.applicationETag(t)
	require.Equal(t, http.StatusOK, f.replaceTargetVariablesWith(t, f.targetVariablesETag(t), "", targetServer(map[string]any{"value": "x"})).Code)
	assert.Equal(t, settings, f.applicationETag(t), "saving target variables does not change the application's settings")
}

func TestTargetVariablesDryRun_AnswersAsTheReplaceWouldAndKeepsNothing(t *testing.T) {
	f := setupReassignFixture(t)
	etag := f.targetVariablesETag(t)
	require.Equal(t, http.StatusOK, f.replaceTargetVariablesWith(t, etag, "", targetServer(map[string]any{"value": "kept"})).Code)
	etag = f.targetVariablesETag(t)

	dry := f.replaceTargetVariablesWith(t, etag, "?dry_run=true", targetServer(map[string]any{"value": "tried"}))
	require.Equal(t, http.StatusOK, dry.Code, dry.Body.String())
	assert.Equal(t, "kept", f.storedTargetServer(t), "a dry run keeps nothing")
	assert.Equal(t, etag, f.targetVariablesETag(t))

	saved := f.replaceTargetVariablesWith(t, etag, "", targetServer(map[string]any{"value": "tried"}))
	require.Equal(t, http.StatusOK, saved.Code, saved.Body.String())
	assert.Equal(t, saved.Header().Get("ETag"), dry.Header().Get("ETag"))
	assert.JSONEq(t, saved.Body.String(), dry.Body.String())

	etag = f.targetVariablesETag(t)
	for name, c := range map[string]struct {
		ifMatch string
		body    any
	}{
		"an undeclared dimension":                  {etag, targetServer(map[string]any{"dimensions": map[string]any{"no_such": []string{"x"}}, "value": "x"})},
		"a stale ETag":                             {`"not-the-stored-one"`, targetServer(map[string]any{"value": "x"})},
		"a stale ETag and an undeclared dimension": {`"not-the-stored-one"`, targetServer(map[string]any{"dimensions": map[string]any{"no_such": []string{"x"}}, "value": "x"})},
		"no If-Match":                              {"", targetServer(map[string]any{"value": "x"})},
	} {
		t.Run("refusing "+name, func(t *testing.T) {
			dry := f.replaceTargetVariablesWith(t, c.ifMatch, "?dry_run=true", c.body)
			refused := f.replaceTargetVariablesWith(t, c.ifMatch, "", c.body)
			assert.GreaterOrEqual(t, refused.Code, 400, refused.Body.String())
			assert.Equal(t, refused.Code, dry.Code)
			assert.JSONEq(t, refused.Body.String(), dry.Body.String())
			assert.Equal(t, "tried", f.storedTargetServer(t))
		})
	}
}

func TestTargetVariablesIfMatch_ThePreviewNeedsNone(t *testing.T) {
	f := setupReassignFixture(t)
	preview := f.do(t, http.MethodPost, f.targetVariablesPath(f.app)+"/preview", targetServer(map[string]any{"value": "x"}))
	assert.Equal(t, http.StatusOK, preview.Code, preview.Body.String())
}

func TestTargetVariablesIfMatch_OfConcurrentReplacesOverTheSameVersionOneWins(t *testing.T) {
	f := setupReassignFixture(t)
	etag := f.targetVariablesETag(t)

	const editors = 8
	codes := make(chan int, editors)
	var wg sync.WaitGroup
	for i := range editors {
		wg.Add(1)
		go func(value string) {
			defer wg.Done()
			codes <- f.replaceTargetVariablesWith(t, etag, "", targetServer(map[string]any{"value": value})).Code
		}(fmt.Sprintf("editor-%d", i))
	}
	wg.Wait()
	close(codes)

	won := 0
	for code := range codes {
		if code == http.StatusOK {
			won++
		} else {
			assert.Equal(t, http.StatusPreconditionFailed, code)
		}
	}
	assert.Equal(t, 1, won, "exactly one replace over the same version is kept")
}
