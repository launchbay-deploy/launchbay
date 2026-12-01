package e2e

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"launchbay/internal/dto"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// sequenceWith builds a step sequence around one log step, so tests can tell
// two sequences apart by the message.
func sequenceWith(message string) dto.UpdateStepSequenceDefinitionRequestModel {
	return dto.UpdateStepSequenceDefinitionRequestModel{
		StepSequenceDefinition: map[string]interface{}{
			"type": "StepSequence/v1",
			"name": "test",
			"spec": map[string]interface{}{
				"deploy": map[string]interface{}{
					"hooks": map[string]interface{}{
						"execute": map[string]interface{}{"steps": []interface{}{logStep(message)}},
					},
				},
			},
		},
	}
}

// read fetches the application's step sequence.
func (f *saveFixture) read(t *testing.T) *httptest.ResponseRecorder {
	t.Helper()
	return f.do(t, http.MethodGet, f.savePath, nil)
}

// put saves body with the given If-Match header (none when empty), at the
// save path plus query.
func (f *saveFixture) put(t *testing.T, ifMatch, query string, body any) *httptest.ResponseRecorder {
	t.Helper()
	encoded, err := json.Marshal(body)
	require.NoError(t, err)
	req := httptest.NewRequest(http.MethodPut, f.savePath+query, bytes.NewReader(encoded))
	req.Header.Set("Content-Type", "application/json")
	if ifMatch != "" {
		req.Header.Set("If-Match", ifMatch)
	}
	recorder := httptest.NewRecorder()
	f.router.ServeHTTP(recorder, req)
	return recorder
}

// storedMessage is the log message of the step sequence as it is now stored.
func (f *saveFixture) storedMessage(t *testing.T) string {
	t.Helper()
	recorder := f.read(t)
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	var out dto.StepSequenceDefinitionDetailResponseModel
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &out))
	steps := out.StepSequenceDefinition["spec"].(map[string]interface{})["deploy"].(map[string]interface{})["hooks"].(map[string]interface{})["execute"].(map[string]interface{})["steps"].([]interface{})
	return steps[0].(map[string]interface{})["spec"].(map[string]interface{})["message"].(string)
}

func TestStepSequenceIfMatch_SaveWithTheETagFromARead(t *testing.T) {
	fixture, cleanup := setupSaveFixture(t, nil, nil)
	defer cleanup()

	read := fixture.read(t)
	require.Equal(t, http.StatusOK, read.Code, read.Body.String())
	etag := read.Header().Get("ETag")
	require.NotEmpty(t, etag)

	saved := fixture.put(t, etag, "", sequenceWith("first"))
	require.Equal(t, http.StatusOK, saved.Code, saved.Body.String())
	newETag := saved.Header().Get("ETag")
	assert.NotEqual(t, etag, newETag, "saving a different step sequence changes its ETag")

	assert.Equal(t, newETag, fixture.read(t).Header().Get("ETag"), "the ETag a save returns is the one a read returns")
	assert.Equal(t, "first", fixture.storedMessage(t))
}

func TestStepSequenceIfMatch_SaveWithoutIfMatchIsRefused(t *testing.T) {
	fixture, cleanup := setupSaveFixture(t, nil, nil)
	defer cleanup()
	require.Equal(t, http.StatusOK, fixture.save(t, logStep("kept")).Code)

	refused := fixture.put(t, "", "", sequenceWith("lost"))
	assert.Equal(t, http.StatusPreconditionRequired, refused.Code, refused.Body.String())
	assert.Equal(t, "kept", fixture.storedMessage(t))
}

func TestStepSequenceIfMatch_SaveOverAChangedStepSequenceIsRefused(t *testing.T) {
	fixture, cleanup := setupSaveFixture(t, nil, nil)
	defer cleanup()
	staleETag := fixture.read(t).Header().Get("ETag")
	require.Equal(t, http.StatusOK, fixture.save(t, logStep("someone else's")).Code)

	refused := fixture.put(t, staleETag, "", sequenceWith("mine"))
	assert.Equal(t, http.StatusPreconditionFailed, refused.Code, refused.Body.String())
	assert.Equal(t, "someone else's", fixture.storedMessage(t))
}

func TestStepSequenceDryRun_AnswersAsTheSaveWouldAndKeepsNothing(t *testing.T) {
	fixture, cleanup := setupSaveFixture(t, nil, nil)
	defer cleanup()
	require.Equal(t, http.StatusOK, fixture.save(t, logStep("kept")).Code)
	etag := fixture.read(t).Header().Get("ETag")

	dry := fixture.put(t, etag, "?dry_run=true", sequenceWith("tried"))
	require.Equal(t, http.StatusOK, dry.Code, dry.Body.String())
	assert.Equal(t, "kept", fixture.storedMessage(t), "a dry run keeps nothing")
	assert.Equal(t, etag, fixture.read(t).Header().Get("ETag"))

	saved := fixture.put(t, etag, "", sequenceWith("tried"))
	require.Equal(t, http.StatusOK, saved.Code, saved.Body.String())
	assert.Equal(t, saved.Header().Get("ETag"), dry.Header().Get("ETag"))
	assert.JSONEq(t, saved.Body.String(), dry.Body.String())
}

func TestStepSequenceDryRun_RefusesWhatTheSaveWouldRefuse(t *testing.T) {
	fixture, cleanup := setupSaveFixture(t, nil, nil)
	defer cleanup()
	require.Equal(t, http.StatusOK, fixture.save(t, logStep("kept")).Code)
	etag := fixture.read(t).Header().Get("ETag")

	invalid := dto.UpdateStepSequenceDefinitionRequestModel{StepSequenceDefinition: map[string]interface{}{"type": "NotAStepSequence"}}
	cases := []struct {
		name    string
		ifMatch string
		body    any
	}{
		{"invalid step sequence", etag, invalid},
		{"stale ETag", `"not-the-stored-one"`, sequenceWith("tried")},
		{"any version", `*`, sequenceWith("tried")},
		{"no If-Match", "", sequenceWith("tried")},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dry := fixture.put(t, c.ifMatch, "?dry_run=true", c.body)
			refused := fixture.put(t, c.ifMatch, "", c.body)
			assert.GreaterOrEqual(t, refused.Code, 400, refused.Body.String())
			assert.Equal(t, refused.Code, dry.Code)
			assert.JSONEq(t, refused.Body.String(), dry.Body.String())
			assert.Equal(t, "kept", fixture.storedMessage(t))
		})
	}
}

func TestStepSequenceIfMatch_OfTwoConcurrentSavesOverTheSameVersionOneWins(t *testing.T) {
	fixture, cleanup := setupSaveFixture(t, nil, nil)
	defer cleanup()
	etag := fixture.read(t).Header().Get("ETag")

	codes := make(chan int, 2)
	var wg sync.WaitGroup
	for _, message := range []string{"left", "right"} {
		wg.Add(1)
		go func(message string) {
			defer wg.Done()
			codes <- fixture.put(t, etag, "", sequenceWith(message)).Code
		}(message)
	}
	wg.Wait()
	close(codes)

	var got []int
	for code := range codes {
		got = append(got, code)
	}
	assert.ElementsMatch(t, []int{http.StatusOK, http.StatusPreconditionFailed}, got)
}
