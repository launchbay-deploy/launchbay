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
	"launchbay/internal/logic"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Dimension groups, and reassigning an application to another one, under
// adr/optimistic-concurrency/if-match.md. Reassigning changes the
// application, so it names the application's ETag.

func (f *applicationFixture) dimensionGroupsPath() string {
	return fmt.Sprintf("/api/v1/organizations/%s/dimension-groups", f.tenant.org.PublicID)
}

func environments(values ...string) *logic.DimensionConfig {
	return &logic.DimensionConfig{Dimensions: map[string][]string{"environment": values}}
}

// createDimensionGroup creates a dimension group and returns its path and
// ETag.
func (f *applicationFixture) createDimensionGroup(t *testing.T, name string, config *logic.DimensionConfig) (string, string) {
	t.Helper()
	created := f.send(t, http.MethodPost, f.dimensionGroupsPath(), "", dto.CreateDimensionGroupRequestModel{Name: name, Config: config})
	require.Equal(t, http.StatusCreated, created.Code, created.Body.String())
	var out dto.DimensionGroupDetailResponseModel
	require.NoError(t, json.Unmarshal(created.Body.Bytes(), &out))
	return f.dimensionGroupsPath() + "/" + out.ID.String(), created.Header().Get("ETag")
}

func (f *applicationFixture) editDimensionGroup(t *testing.T, path, ifMatch, query string, config *logic.DimensionConfig) *httptest.ResponseRecorder {
	t.Helper()
	return f.send(t, http.MethodPut, path+query, ifMatch, dto.UpdateDimensionGroupRequestModel{Config: config})
}

// storedEnvironments is the environments a dimension group declares, or nil
// when it is gone.
func (f *applicationFixture) storedEnvironments(t *testing.T, path string) []string {
	t.Helper()
	read := f.send(t, http.MethodGet, path, "", nil)
	if read.Code == http.StatusNotFound {
		return nil
	}
	require.Equal(t, http.StatusOK, read.Code, read.Body.String())
	var out dto.DimensionGroupDetailResponseModel
	require.NoError(t, json.Unmarshal(read.Body.Bytes(), &out))
	return out.Config.Dimensions["environment"]
}

func TestDimensionGroupIfMatch_ReadsCarryTheETagWritesNeed(t *testing.T) {
	f := setupApplicationFixture(t)
	path, created := f.createDimensionGroup(t, "regions", environments("dev"))
	require.NotEmpty(t, created)
	assert.Equal(t, created, f.send(t, http.MethodGet, path, "", nil).Header().Get("ETag"))

	edited := f.editDimensionGroup(t, path, created, "", environments("dev", "prod"))
	require.Equal(t, http.StatusOK, edited.Code, edited.Body.String())
	assert.NotEqual(t, created, edited.Header().Get("ETag"))
	assert.Equal(t, edited.Header().Get("ETag"), f.send(t, http.MethodGet, path, "", nil).Header().Get("ETag"))

	t.Run("each listed dimension group carries its ETag", func(t *testing.T) {
		listed := f.send(t, http.MethodGet, f.dimensionGroupsPath(), "", nil)
		var out []dto.DimensionGroupListResponseModel
		require.NoError(t, json.Unmarshal(listed.Body.Bytes(), &out))
		found := false
		for _, g := range out {
			if f.dimensionGroupsPath()+"/"+g.ID.String() == path {
				found = true
				assert.Equal(t, edited.Header().Get("ETag"), quoted(g.ETag))
			}
		}
		assert.True(t, found)
	})
}

func TestDimensionGroupIfMatch_EditAndDeleteNeedTheCurrentVersion(t *testing.T) {
	f := setupApplicationFixture(t)
	path, stale := f.createDimensionGroup(t, "regions", environments("dev"))

	assert.Equal(t, http.StatusPreconditionRequired, f.editDimensionGroup(t, path, "", "", environments("x")).Code)
	assert.Equal(t, http.StatusPreconditionRequired, f.send(t, http.MethodDelete, path, "", nil).Code)

	require.Equal(t, http.StatusOK, f.editDimensionGroup(t, path, stale, "", environments("someone-elses")).Code)
	assert.Equal(t, http.StatusPreconditionFailed, f.editDimensionGroup(t, path, stale, "", environments("mine")).Code)
	assert.Equal(t, http.StatusPreconditionFailed, f.send(t, http.MethodDelete, path, stale, nil).Code)
	assert.Equal(t, []string{"someone-elses"}, f.storedEnvironments(t, path))

	current := f.send(t, http.MethodGet, path, "", nil).Header().Get("ETag")
	assert.Equal(t, http.StatusNoContent, f.send(t, http.MethodDelete, path, current, nil).Code)
	assert.Nil(t, f.storedEnvironments(t, path))
}

func TestDimensionGroupIfMatch_DeletingOneInUseIsAConflictNamingItsApplications(t *testing.T) {
	f := setupApplicationFixture(t)
	path := f.dimensionGroupsPath() + "/" + f.dimensionGroup(t).String()
	etag := f.send(t, http.MethodGet, path, "", nil).Header().Get("ETag")

	for _, query := range []string{"?dry_run=true", ""} {
		refused := f.send(t, http.MethodDelete, path+query, etag, nil)
		assert.Equal(t, http.StatusConflict, refused.Code, refused.Body.String())
		assert.Contains(t, refused.Body.String(), "app-acme")
	}
}

func TestDimensionGroupDryRun_AnswersAsTheWriteWouldAndKeepsNothing(t *testing.T) {
	f := setupApplicationFixture(t)

	t.Run("create", func(t *testing.T) {
		body := dto.CreateDimensionGroupRequestModel{Name: "tried", Config: environments("dev")}
		dry := f.send(t, http.MethodPost, f.dimensionGroupsPath()+"?dry_run=true", "", body)
		require.Equal(t, http.StatusCreated, dry.Code, dry.Body.String())
		real := f.send(t, http.MethodPost, f.dimensionGroupsPath(), "", body)
		require.Equal(t, http.StatusCreated, real.Code, real.Body.String())
		assert.Equal(t, real.Header().Get("ETag"), dry.Header().Get("ETag"))
		assert.Equal(t, withoutIdentity(t, real.Body.Bytes()), withoutIdentity(t, dry.Body.Bytes()))

		listed := f.send(t, http.MethodGet, f.dimensionGroupsPath(), "", nil)
		var out []dto.DimensionGroupListResponseModel
		require.NoError(t, json.Unmarshal(listed.Body.Bytes(), &out))
		named := 0
		for _, g := range out {
			if g.Name == "tried" {
				named++
			}
		}
		assert.Equal(t, 1, named, "the dry run created nothing")
	})

	path, etag := f.createDimensionGroup(t, "regions", environments("dev"))

	t.Run("edit", func(t *testing.T) {
		dry := f.editDimensionGroup(t, path, etag, "?dry_run=true", environments("dev", "prod"))
		require.Equal(t, http.StatusOK, dry.Code, dry.Body.String())
		assert.Equal(t, []string{"dev"}, f.storedEnvironments(t, path), "a dry run keeps nothing")
		var out dto.DimensionGroupDetailResponseModel
		require.NoError(t, json.Unmarshal(dry.Body.Bytes(), &out))
		assert.Equal(t, []string{"dev", "prod"}, out.Config.Dimensions["environment"])
	})

	t.Run("delete", func(t *testing.T) {
		assert.Equal(t, http.StatusNoContent, f.send(t, http.MethodDelete, path+"?dry_run=true", etag, nil).Code)
		assert.Equal(t, []string{"dev"}, f.storedEnvironments(t, path), "a dry run deletes nothing")
	})

	t.Run("refusals are the same", func(t *testing.T) {
		for name, c := range map[string]struct {
			ifMatch string
			config  *logic.DimensionConfig
		}{
			"an invalid value": {etag, environments("Not A DNS Label")},
			"a stale ETag":     {`"not-the-stored-one"`, environments("x")},
			"no If-Match":      {"", environments("x")},
		} {
			t.Run(name, func(t *testing.T) {
				dry := f.editDimensionGroup(t, path, c.ifMatch, "?dry_run=true", c.config)
				real := f.editDimensionGroup(t, path, c.ifMatch, "", c.config)
				assert.GreaterOrEqual(t, real.Code, 400, real.Body.String())
				assert.Equal(t, real.Code, dry.Code)
				assert.JSONEq(t, real.Body.String(), dry.Body.String())
				assert.Equal(t, []string{"dev"}, f.storedEnvironments(t, path))
			})
		}
	})
}

func TestDimensionGroupIfMatch_OfConcurrentEditsOverTheSameVersionOneWins(t *testing.T) {
	f := setupApplicationFixture(t)
	path, etag := f.createDimensionGroup(t, "regions", environments("dev"))

	const editors = 8
	codes := make(chan int, editors)
	var wg sync.WaitGroup
	for i := range editors {
		wg.Add(1)
		go func(value string) {
			defer wg.Done()
			codes <- f.editDimensionGroup(t, path, etag, "", environments(value)).Code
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
	assert.Equal(t, 1, won, "exactly one edit over the same version is kept")
}

func (f *reassignFixture) reassignWith(t *testing.T, ifMatch, query string, group uuid.UUID) *httptest.ResponseRecorder {
	t.Helper()
	encoded, err := json.Marshal(dto.ReassignDimensionGroupRequestModel{DimensionGroupID: group})
	require.NoError(t, err)
	req := httptest.NewRequest(http.MethodPost, f.appPath+"/reassign-dimension-group"+query, bytes.NewReader(encoded))
	req.Header.Set("Content-Type", "application/json")
	if ifMatch != "" {
		req.Header.Set("If-Match", ifMatch)
	}
	recorder := httptest.NewRecorder()
	f.router.ServeHTTP(recorder, req)
	return recorder
}

func (f *reassignFixture) applicationETag(t *testing.T) string {
	t.Helper()
	read := f.do(t, http.MethodGet, f.appPath, nil)
	require.Equal(t, http.StatusOK, read.Code, read.Body.String())
	return read.Header().Get("ETag")
}

func TestReassignIfMatch_NamesTheApplicationsVersion(t *testing.T) {
	f := setupReassignFixture(t)
	before := f.currentDimensionGroup(t)
	etag := f.applicationETag(t)

	assert.Equal(t, http.StatusPreconditionRequired, f.reassignWith(t, "", "", f.envOnly.PublicID).Code)
	assert.Equal(t, http.StatusPreconditionFailed, f.reassignWith(t, `"not-the-stored-one"`, "", f.envOnly.PublicID).Code)
	assert.Equal(t, before, f.currentDimensionGroup(t))

	t.Run("a dry run answers as the reassign would and changes nothing", func(t *testing.T) {
		dry := f.reassignWith(t, etag, "?dry_run=true", f.envOnly.PublicID)
		require.Equal(t, http.StatusOK, dry.Code, dry.Body.String())
		var out dto.ApplicationDetailResponseModel
		require.NoError(t, json.Unmarshal(dry.Body.Bytes(), &out))
		assert.Equal(t, f.envOnly.PublicID, out.DimensionGroupID)
		assert.Equal(t, before, f.currentDimensionGroup(t))
		assert.Equal(t, etag, f.applicationETag(t))
	})

	t.Run("reassigning answers with the application's new ETag", func(t *testing.T) {
		done := f.reassignWith(t, etag, "", f.envOnly.PublicID)
		require.Equal(t, http.StatusOK, done.Code, done.Body.String())
		assert.Equal(t, f.envOnly.ID, f.currentDimensionGroup(t))
		assert.NotEqual(t, etag, done.Header().Get("ETag"))
		assert.Equal(t, f.applicationETag(t), done.Header().Get("ETag"))
	})

	t.Run("the ETag it reassigned over no longer works", func(t *testing.T) {
		assert.Equal(t, http.StatusPreconditionFailed, f.reassignWith(t, etag, "", f.withProv.PublicID).Code)
	})
}
