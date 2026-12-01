package e2e

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"launchbay/internal/dto"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Step types under adr/optimistic-concurrency/if-match.md: reads return an
// ETag, edits and deletes must send it back as If-Match, and every write can
// be dry-run.

type stepTypeFixture struct {
	router http.Handler
	orgID  uuid.UUID
}

func setupStepTypeFixture(t *testing.T) *stepTypeFixture {
	t.Helper()
	router, orgID, cleanup := setupStepTypeRegistryRouter(t)
	t.Cleanup(cleanup)
	return &stepTypeFixture{router: router, orgID: orgID}
}

func (f *stepTypeFixture) path(id uuid.UUID) string {
	base := fmt.Sprintf("/api/v1/organizations/%s/step-type-registry", f.orgID)
	if id == uuid.Nil {
		return base
	}
	return base + "/" + id.String()
}

func (f *stepTypeFixture) send(t *testing.T, method, path, ifMatch string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var reader *bytes.Reader
	if body != nil {
		encoded, err := json.Marshal(body)
		require.NoError(t, err)
		reader = bytes.NewReader(encoded)
	} else {
		reader = bytes.NewReader(nil)
	}
	req := httptest.NewRequest(method, path, reader)
	req.Header.Set("Content-Type", "application/json")
	if ifMatch != "" {
		req.Header.Set("If-Match", ifMatch)
	}
	recorder := httptest.NewRecorder()
	f.router.ServeHTTP(recorder, req)
	return recorder
}

// echoStepType is a step type running one container, told apart by its image.
func echoStepType(name, image string) dto.CreateStepTypeRegistryRequestModel {
	return dto.CreateStepTypeRegistryRequestModel{
		Name:      name,
		Version:   "v1",
		Type:      dto.StepTypeRunDockerContainerV1,
		EntrySpec: echoEntrySpec(image),
	}
}

func echoEntrySpec(image string) dto.StepTypeEntrySpec {
	var spec dto.StepSpec
	_ = json.Unmarshal([]byte(`{"type":"RunDockerContainerV1","dockerImage":"`+image+`"}`), &spec)
	return dto.StepTypeEntrySpec{
		InputDefinition: []dto.StepInputDefinition{{Name: "message", Type: "string", Required: true}},
		Spec:            spec,
	}
}

func (f *stepTypeFixture) create(t *testing.T, query string, body dto.CreateStepTypeRegistryRequestModel) *httptest.ResponseRecorder {
	t.Helper()
	return f.send(t, http.MethodPost, f.path(uuid.Nil)+query, "", body)
}

// register creates a step type and returns its ID and ETag.
func (f *stepTypeFixture) register(t *testing.T, body dto.CreateStepTypeRegistryRequestModel) (uuid.UUID, string) {
	t.Helper()
	created := f.create(t, "", body)
	require.Equal(t, http.StatusCreated, created.Code, created.Body.String())
	var out dto.StepTypeRegistryDetailResponseModel
	require.NoError(t, json.Unmarshal(created.Body.Bytes(), &out))
	return out.ID, created.Header().Get("ETag")
}

func (f *stepTypeFixture) read(t *testing.T, id uuid.UUID) *httptest.ResponseRecorder {
	t.Helper()
	return f.send(t, http.MethodGet, f.path(id), "", nil)
}

func (f *stepTypeFixture) edit(t *testing.T, id uuid.UUID, ifMatch, query, image string) *httptest.ResponseRecorder {
	t.Helper()
	return f.send(t, http.MethodPut, f.path(id)+query, ifMatch,
		dto.UpdateStepTypeRegistryRequestModel{EntrySpec: echoEntrySpec(image)})
}

func (f *stepTypeFixture) remove(t *testing.T, id uuid.UUID, ifMatch, query string) *httptest.ResponseRecorder {
	t.Helper()
	return f.send(t, http.MethodDelete, f.path(id)+query, ifMatch, nil)
}

// storedImage is the image of the step type as it is stored, or "" when it
// is gone.
func (f *stepTypeFixture) storedImage(t *testing.T, id uuid.UUID) string {
	t.Helper()
	recorder := f.read(t, id)
	if recorder.Code == http.StatusNotFound {
		return ""
	}
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	var out map[string]any
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &out))
	return out["entrySpec"].(map[string]any)["spec"].(map[string]any)["dockerImage"].(string)
}

// withoutIdentity is a step type response without what differs between two
// writes of the same step type: its ID and its timestamps.
func withoutIdentity(t *testing.T, body []byte) map[string]any {
	t.Helper()
	var out map[string]any
	require.NoError(t, json.Unmarshal(body, &out))
	delete(out, "id")
	delete(out, "createdAt")
	delete(out, "updatedAt")
	return out
}

func TestStepTypeIfMatch_ReadsCarryTheETagWritesNeed(t *testing.T) {
	f := setupStepTypeFixture(t)
	id, created := f.register(t, echoStepType("custom.echo", "alpine:3"))
	require.NotEmpty(t, created)

	read := f.read(t, id)
	assert.Equal(t, created, read.Header().Get("ETag"), "creating answers with the ETag a read gives")

	edited := f.edit(t, id, created, "", "alpine:3.20")
	require.Equal(t, http.StatusOK, edited.Code, edited.Body.String())
	assert.NotEqual(t, created, edited.Header().Get("ETag"))
	assert.Equal(t, edited.Header().Get("ETag"), f.read(t, id).Header().Get("ETag"))

	t.Run("each listed step type carries its ETag", func(t *testing.T) {
		listed := f.send(t, http.MethodGet, f.path(uuid.Nil), "", nil)
		require.Equal(t, http.StatusOK, listed.Code)
		var out []dto.StepTypeRegistryListResponseModel
		require.NoError(t, json.Unmarshal(listed.Body.Bytes(), &out))
		require.Len(t, out, 1)
		assert.Equal(t, edited.Header().Get("ETag"), `"`+out[0].ETag+`"`)
	})
}

func TestStepTypeIfMatch_EditAndDeleteNeedIfMatch(t *testing.T) {
	f := setupStepTypeFixture(t)
	id, _ := f.register(t, echoStepType("custom.echo", "alpine:3"))

	assert.Equal(t, http.StatusPreconditionRequired, f.edit(t, id, "", "", "alpine:3.20").Code)
	assert.Equal(t, http.StatusPreconditionRequired, f.remove(t, id, "", "").Code)
	assert.Equal(t, "alpine:3", f.storedImage(t, id))
}

func TestStepTypeIfMatch_WritesOverAChangedStepTypeAreRefused(t *testing.T) {
	f := setupStepTypeFixture(t)
	id, stale := f.register(t, echoStepType("custom.echo", "alpine:3"))
	require.Equal(t, http.StatusOK, f.edit(t, id, stale, "", "someone-elses:1").Code)

	edit := f.edit(t, id, stale, "", "mine:1")
	assert.Equal(t, http.StatusPreconditionFailed, edit.Code, edit.Body.String())
	remove := f.remove(t, id, stale, "")
	assert.Equal(t, http.StatusPreconditionFailed, remove.Code, remove.Body.String())
	assert.Equal(t, "someone-elses:1", f.storedImage(t, id))
}

func TestStepTypeIfMatch_DeleteWithTheCurrentETag(t *testing.T) {
	f := setupStepTypeFixture(t)
	id, etag := f.register(t, echoStepType("custom.echo", "alpine:3"))

	removed := f.remove(t, id, etag, "")
	assert.Equal(t, http.StatusNoContent, removed.Code, removed.Body.String())
	assert.Equal(t, http.StatusNotFound, f.read(t, id).Code)
}

func TestStepTypeDryRun_AnswersAsTheWriteWouldAndKeepsNothing(t *testing.T) {
	f := setupStepTypeFixture(t)

	t.Run("create", func(t *testing.T) {
		dry := f.create(t, "?dry_run=true", echoStepType("custom.dry", "alpine:3"))
		require.Equal(t, http.StatusCreated, dry.Code, dry.Body.String())
		listed := f.send(t, http.MethodGet, f.path(uuid.Nil), "", nil)
		assert.JSONEq(t, `[]`, listed.Body.String(), "a dry run creates nothing")

		real := f.create(t, "", echoStepType("custom.dry", "alpine:3"))
		require.Equal(t, http.StatusCreated, real.Code, real.Body.String())
		assert.Equal(t, real.Header().Get("ETag"), dry.Header().Get("ETag"))
		assert.Equal(t, withoutIdentity(t, real.Body.Bytes()), withoutIdentity(t, dry.Body.Bytes()))
	})

	id, etag := f.register(t, echoStepType("custom.echo", "alpine:3"))

	t.Run("edit", func(t *testing.T) {
		dry := f.edit(t, id, etag, "?dry_run=true", "alpine:3.20")
		require.Equal(t, http.StatusOK, dry.Code, dry.Body.String())
		assert.Equal(t, "alpine:3", f.storedImage(t, id), "a dry run keeps nothing")
		assert.Equal(t, etag, f.read(t, id).Header().Get("ETag"))
		assert.Equal(t, "alpine:3.20", withoutIdentity(t, dry.Body.Bytes())["entrySpec"].(map[string]any)["spec"].(map[string]any)["dockerImage"])
	})

	t.Run("delete", func(t *testing.T) {
		dry := f.remove(t, id, etag, "?dry_run=true")
		assert.Equal(t, http.StatusNoContent, dry.Code, dry.Body.String())
		assert.Equal(t, "alpine:3", f.storedImage(t, id), "a dry run deletes nothing")
	})
}

func TestStepTypeDryRun_RefusesWhatTheWriteWouldRefuse(t *testing.T) {
	f := setupStepTypeFixture(t)
	id, etag := f.register(t, echoStepType("custom.echo", "alpine:3"))

	t.Run("a duplicate name and version", func(t *testing.T) {
		dry := f.create(t, "?dry_run=true", echoStepType("custom.echo", "other:1"))
		real := f.create(t, "", echoStepType("custom.echo", "other:1"))
		assert.Equal(t, http.StatusBadRequest, real.Code, real.Body.String())
		assert.Equal(t, real.Code, dry.Code)
		assert.JSONEq(t, real.Body.String(), dry.Body.String())
	})

	invalid := echoEntrySpec("alpine:3")
	invalid.InputDefinition = []dto.StepInputDefinition{{Name: "message", Type: "string", Required: false}}
	cases := []struct {
		name    string
		ifMatch string
		body    any
	}{
		{"an invalid input definition", etag, dto.UpdateStepTypeRegistryRequestModel{EntrySpec: invalid}},
		{"a stale ETag", `"not-the-stored-one"`, dto.UpdateStepTypeRegistryRequestModel{EntrySpec: echoEntrySpec("tried:1")}},
		{"any version", `*`, dto.UpdateStepTypeRegistryRequestModel{EntrySpec: echoEntrySpec("tried:1")}},
		{"no If-Match", "", dto.UpdateStepTypeRegistryRequestModel{EntrySpec: echoEntrySpec("tried:1")}},
	}
	for _, c := range cases {
		t.Run("editing with "+c.name, func(t *testing.T) {
			dry := f.send(t, http.MethodPut, f.path(id)+"?dry_run=true", c.ifMatch, c.body)
			real := f.send(t, http.MethodPut, f.path(id), c.ifMatch, c.body)
			assert.GreaterOrEqual(t, real.Code, 400, real.Body.String())
			assert.Equal(t, real.Code, dry.Code)
			assert.JSONEq(t, real.Body.String(), dry.Body.String())
			assert.Equal(t, "alpine:3", f.storedImage(t, id))
		})
	}

	t.Run("deleting with a stale ETag", func(t *testing.T) {
		dry := f.remove(t, id, `"not-the-stored-one"`, "?dry_run=true")
		real := f.remove(t, id, `"not-the-stored-one"`, "")
		assert.Equal(t, http.StatusPreconditionFailed, real.Code)
		assert.Equal(t, real.Code, dry.Code)
		assert.JSONEq(t, real.Body.String(), dry.Body.String())
	})
}

func TestStepTypeIfMatch_OfConcurrentEditsOverTheSameVersionOneWins(t *testing.T) {
	f := setupStepTypeFixture(t)
	id, etag := f.register(t, echoStepType("custom.echo", "alpine:3"))

	const editors = 8
	codes := make(chan int, editors)
	var wg sync.WaitGroup
	for i := range editors {
		wg.Add(1)
		go func(image string) {
			defer wg.Done()
			codes <- f.edit(t, id, etag, "", image).Code
		}(fmt.Sprintf("editor-%d:1", i))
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
	assert.Equal(t, 1, won, "exactly one edit over the same version is kept")
}
