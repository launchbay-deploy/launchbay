package e2e

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"launchbay/ent"
	"launchbay/ent/application"
	"launchbay/internal/dto"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Applications, deployment rules included, under
// adr/optimistic-concurrency/if-match.md: reads return an ETag, updates and
// deletes must send it back as If-Match, and every write can be dry-run.

type applicationFixture struct {
	router http.Handler
	client *ent.Client
	tenant *tenant
	app    *ent.Application
}

func setupApplicationFixture(t *testing.T) *applicationFixture {
	t.Helper()
	router, client, cleanup := setupApplicationRouter(t)
	t.Cleanup(cleanup)
	tn := createTenant(t, client, "acme")
	app, err := client.Application.Query().Where(application.Name("app-acme")).Only(context.Background())
	require.NoError(t, err)
	return &applicationFixture{router: router, client: client, tenant: tn, app: app}
}

func (f *applicationFixture) collection() string {
	return fmt.Sprintf("/api/v1/organizations/%s/application-groups/%s/applications", f.tenant.org.PublicID, f.tenant.appGroup.PublicID)
}

func (f *applicationFixture) path() string {
	return f.collection() + "/" + f.app.PublicID.String()
}

func (f *applicationFixture) send(t *testing.T, method, path, ifMatch string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var encoded []byte
	if body != nil {
		var err error
		encoded, err = json.Marshal(body)
		require.NoError(t, err)
	}
	req := httptest.NewRequest(method, path, bytes.NewReader(encoded))
	req.Header.Set("Content-Type", "application/json")
	if ifMatch != "" {
		req.Header.Set("If-Match", ifMatch)
	}
	recorder := httptest.NewRecorder()
	f.router.ServeHTTP(recorder, req)
	return recorder
}

func (f *applicationFixture) etag(t *testing.T) string {
	t.Helper()
	read := f.send(t, http.MethodGet, f.path(), "", nil)
	require.Equal(t, http.StatusOK, read.Code, read.Body.String())
	return read.Header().Get("ETag")
}

func (f *applicationFixture) rename(t *testing.T, ifMatch, query, name string) *httptest.ResponseRecorder {
	t.Helper()
	return f.send(t, http.MethodPut, f.path()+query, ifMatch, dto.UpdateApplicationRequestModel{Name: &name})
}

// storedName is the application's name as stored, or "" when it is gone.
func (f *applicationFixture) storedName(t *testing.T) string {
	t.Helper()
	app, err := f.client.Application.Query().Where(application.ID(f.app.ID)).Only(context.Background())
	if ent.IsNotFound(err) {
		return ""
	}
	require.NoError(t, err)
	return app.Name
}

func TestApplicationIfMatch_ReadsCarryTheETagWritesNeed(t *testing.T) {
	f := setupApplicationFixture(t)
	etag := f.etag(t)
	require.NotEmpty(t, etag)

	saved := f.rename(t, etag, "", "renamed")
	require.Equal(t, http.StatusOK, saved.Code, saved.Body.String())
	assert.NotEqual(t, etag, saved.Header().Get("ETag"))
	assert.Equal(t, saved.Header().Get("ETag"), f.etag(t), "the ETag an update returns is the one a read returns")

	t.Run("each listed application carries its ETag", func(t *testing.T) {
		listed := f.send(t, http.MethodGet, f.collection(), "", nil)
		require.Equal(t, http.StatusOK, listed.Code)
		var out []dto.ApplicationListResponseModel
		require.NoError(t, json.Unmarshal(listed.Body.Bytes(), &out))
		require.Len(t, out, 1)
		assert.Equal(t, f.etag(t), `"`+out[0].ETag+`"`)
	})

	t.Run("creating answers with the ETag a read gives", func(t *testing.T) {
		created := f.send(t, http.MethodPost, f.collection(), "",
			dto.CreateApplicationRequestModel{Name: "second", DimensionGroupID: f.dimensionGroup(t)})
		require.Equal(t, http.StatusCreated, created.Code, created.Body.String())
		var out dto.ApplicationDetailResponseModel
		require.NoError(t, json.Unmarshal(created.Body.Bytes(), &out))
		read := f.send(t, http.MethodGet, f.collection()+"/"+out.ID.String(), "", nil)
		assert.Equal(t, read.Header().Get("ETag"), created.Header().Get("ETag"))
	})
}

func (f *applicationFixture) dimensionGroup(t *testing.T) uuid.UUID {
	t.Helper()
	dg, err := f.app.QueryDimensiongroup().Only(context.Background())
	require.NoError(t, err)
	return dg.PublicID
}

func TestApplicationIfMatch_TheStepSequenceHasItsOwnETag(t *testing.T) {
	f := setupApplicationFixture(t)
	etag := f.etag(t)

	sequencePath := f.path() + "/step-sequence-definition"
	read := f.send(t, http.MethodGet, sequencePath, "", nil)
	saved := f.send(t, http.MethodPut, sequencePath, read.Header().Get("ETag"), sequenceWith("changed"))
	require.Equal(t, http.StatusOK, saved.Code, saved.Body.String())

	assert.Equal(t, etag, f.etag(t), "saving the step sequence does not change the application's settings")
}

func TestApplicationIfMatch_UpdateAndDeleteNeedIfMatch(t *testing.T) {
	f := setupApplicationFixture(t)

	assert.Equal(t, http.StatusPreconditionRequired, f.rename(t, "", "", "renamed").Code)
	assert.Equal(t, http.StatusPreconditionRequired, f.send(t, http.MethodDelete, f.path(), "", nil).Code)
	assert.Equal(t, "app-acme", f.storedName(t))
}

func TestApplicationIfMatch_WritesOverAChangedApplicationAreRefused(t *testing.T) {
	f := setupApplicationFixture(t)
	stale := f.etag(t)
	require.Equal(t, http.StatusOK, f.rename(t, stale, "", "someone-elses").Code)

	update := f.rename(t, stale, "", "mine")
	assert.Equal(t, http.StatusPreconditionFailed, update.Code, update.Body.String())
	remove := f.send(t, http.MethodDelete, f.path(), stale, nil)
	assert.Equal(t, http.StatusPreconditionFailed, remove.Code, remove.Body.String())
	assert.Equal(t, "someone-elses", f.storedName(t))
}

func TestApplicationIfMatch_DeleteWithTheCurrentETag(t *testing.T) {
	f := setupApplicationFixture(t)

	removed := f.send(t, http.MethodDelete, f.path(), f.etag(t), nil)
	assert.Equal(t, http.StatusNoContent, removed.Code, removed.Body.String())
	assert.Empty(t, f.storedName(t))
}

func TestApplicationDryRun_AnswersAsTheWriteWouldAndKeepsNothing(t *testing.T) {
	f := setupApplicationFixture(t)

	t.Run("create", func(t *testing.T) {
		body := dto.CreateApplicationRequestModel{Name: "tried", DimensionGroupID: f.dimensionGroup(t)}
		dry := f.send(t, http.MethodPost, f.collection()+"?dry_run=true", "", body)
		require.Equal(t, http.StatusCreated, dry.Code, dry.Body.String())
		count, err := f.client.Application.Query().Count(context.Background())
		require.NoError(t, err)
		assert.Equal(t, 1, count, "a dry run creates nothing")

		real := f.send(t, http.MethodPost, f.collection(), "", body)
		require.Equal(t, http.StatusCreated, real.Code, real.Body.String())
		assert.Equal(t, real.Header().Get("ETag"), dry.Header().Get("ETag"))
		assert.Equal(t, withoutIdentity(t, real.Body.Bytes()), withoutIdentity(t, dry.Body.Bytes()))
	})

	etag := f.etag(t)

	t.Run("update", func(t *testing.T) {
		dry := f.rename(t, etag, "?dry_run=true", "renamed-dry")
		require.Equal(t, http.StatusOK, dry.Code, dry.Body.String())
		assert.Equal(t, "app-acme", f.storedName(t), "a dry run keeps nothing")
		assert.Equal(t, etag, f.etag(t))
		var out dto.ApplicationDetailResponseModel
		require.NoError(t, json.Unmarshal(dry.Body.Bytes(), &out))
		assert.Equal(t, "renamed-dry", out.Name)
	})

	t.Run("delete", func(t *testing.T) {
		dry := f.send(t, http.MethodDelete, f.path()+"?dry_run=true", etag, nil)
		assert.Equal(t, http.StatusNoContent, dry.Code, dry.Body.String())
		assert.Equal(t, "app-acme", f.storedName(t), "a dry run deletes nothing")
	})
}

func TestApplicationDryRun_RefusesWhatTheWriteWouldRefuse(t *testing.T) {
	f := setupApplicationFixture(t)
	etag := f.etag(t)
	empty := ""

	cases := []struct {
		name    string
		ifMatch string
		body    any
	}{
		{"an empty name", etag, dto.UpdateApplicationRequestModel{Name: &empty}},
		{"an invalid deployment rule", etag, map[string]any{"deployment_requirements": map[string]any{
			"rules": []any{map[string]any{
				"name":         "releases",
				"match":        map[string]any{"dimensions": map[string]any{"environment": []string{"dev"}}},
				"requirements": []any{map[string]any{"type": "version_pattern", "config": map[string]any{"pattern": "("}}},
			}},
		}}},
		{"a stale ETag", `"not-the-stored-one"`, dto.UpdateApplicationRequestModel{}},
		{"any version", `*`, dto.UpdateApplicationRequestModel{}},
		{"no If-Match", "", dto.UpdateApplicationRequestModel{}},
	}
	for _, c := range cases {
		t.Run("updating with "+c.name, func(t *testing.T) {
			dry := f.send(t, http.MethodPut, f.path()+"?dry_run=true", c.ifMatch, c.body)
			real := f.send(t, http.MethodPut, f.path(), c.ifMatch, c.body)
			assert.GreaterOrEqual(t, real.Code, 400, real.Body.String())
			assert.Equal(t, real.Code, dry.Code)
			assert.JSONEq(t, real.Body.String(), dry.Body.String())
			assert.Equal(t, "app-acme", f.storedName(t))
		})
	}

	t.Run("creating with a name that is taken", func(t *testing.T) {
		body := dto.CreateApplicationRequestModel{Name: "APP-ACME", DimensionGroupID: f.dimensionGroup(t)}
		dry := f.send(t, http.MethodPost, f.collection()+"?dry_run=true", "", body)
		real := f.send(t, http.MethodPost, f.collection(), "", body)
		assert.Equal(t, http.StatusConflict, real.Code, real.Body.String())
		assert.Equal(t, real.Code, dry.Code)
		assert.JSONEq(t, real.Body.String(), dry.Body.String())
	})
}

func TestApplicationIfMatch_OfConcurrentUpdatesOverTheSameVersionOneWins(t *testing.T) {
	f := setupApplicationFixture(t)
	etag := f.etag(t)

	const editors = 8
	codes := make(chan int, editors)
	var wg sync.WaitGroup
	for i := range editors {
		wg.Add(1)
		go func(name string) {
			defer wg.Done()
			codes <- f.rename(t, etag, "", name).Code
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
	assert.Equal(t, 1, won, "exactly one update over the same version is kept")
}
