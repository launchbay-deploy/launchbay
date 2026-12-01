package e2e

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"launchbay/ent/artifact"
	"launchbay/internal/dto"
	"launchbay/internal/handler"
	"launchbay/internal/repository"
	"launchbay/internal/service"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humachi"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// An installation without artifact storage (no GCS_BUCKET_NAME) starts, and
// its artifact endpoints say storage is not configured instead of failing:
// the ones that need storage answer 501, and reading artifact records works.
func TestArtifactsWithoutStorage(t *testing.T) {
	client, cleanup := SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()

	org := CreateTestOrganization(t, client)
	CreateTestUser(t, client, org)
	dims := client.DimensionGroup.Create().SetPublicID(uuid.New()).SetName("dims").SetOrganizationID(org.ID).
		SetConfig(map[string]interface{}{"dimensions": map[string]interface{}{"environment": []string{"dev"}}}).SaveX(ctx)
	group := client.ApplicationGroup.Create().SetPublicID(uuid.New()).SetName("group").SetOrganizationID(org.ID).SaveX(ctx)
	app := client.Application.Create().SetPublicID(uuid.New()).SetName("app").SetApplicationgroupID(group.ID).
		SetDimensiongroupID(dims.ID).SetStepSequenceDefinition(testStepSequence()).SaveX(ctx)
	ver := client.Version.Create().SetPublicID(uuid.New()).SetVersion("1.0.0").SetApplicationID(app.ID).SaveX(ctx)
	art := client.Artifact.Create().SetPublicID(uuid.New()).SetName("app.tar.gz").SetSize(1).SetChecksum("sum").
		SetStatus(artifact.StatusPending).SetStoragePath("store/app.tar.gz").SetVersionID(ver.ID).SaveX(ctx)

	artifactService := service.NewArtifactService(repository.NewArtifactRepository(client), repository.NewVersionRepository(client),
		repository.NewApplicationRepository(client), repository.NewApplicationGroupRepository(client),
		repository.NewOrganizationRepository(client), nil)
	router := chi.NewMux()
	router.Use(MockAuthMiddleware(t, client))
	api := humachi.New(router, huma.DefaultConfig("LaunchBay API", "0.0.1"))
	handler.NewArtifactHandler(artifactService).RegisterRoutes(huma.NewGroup(api, "/api/v1"))

	base := fmt.Sprintf("/api/v1/organizations/%s/application-groups/%s/applications/%s/versions/%s/artifacts",
		org.PublicID, group.PublicID, app.PublicID, ver.PublicID)
	do := func(method, path string, body any) *httptest.ResponseRecorder {
		var buf bytes.Buffer
		if body != nil {
			require.NoError(t, json.NewEncoder(&buf).Encode(body))
		}
		req := httptest.NewRequest(method, path, &buf)
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		return w
	}
	notConfigured := func(t *testing.T, w *httptest.ResponseRecorder) {
		t.Helper()
		assert.Equal(t, http.StatusNotImplemented, w.Code, w.Body.String())
		assert.Contains(t, w.Body.String(), "artifact storage is not configured")
	}

	t.Run("requesting an upload is not implemented, and creates nothing", func(t *testing.T) {
		notConfigured(t, do(http.MethodPost, base+"/request-upload", dto.RequestArtifactUploadRequestModel{
			Name: "other.tar.gz", Size: 10, Checksum: strings.Repeat("a", 64),
		}))
		assert.Equal(t, 1, client.Artifact.Query().CountX(ctx))
	})
	t.Run("completing an upload is not implemented", func(t *testing.T) {
		notConfigured(t, do(http.MethodPost, base+"/"+art.PublicID.String()+"/complete-upload",
			dto.CompleteArtifactUploadRequestModel{Success: true}))
	})
	t.Run("deleting an artifact is not implemented, and keeps it", func(t *testing.T) {
		notConfigured(t, do(http.MethodDelete, base+"/"+art.PublicID.String(), nil))
		assert.Equal(t, 1, client.Artifact.Query().CountX(ctx))
	})
	t.Run("artifact records can still be read", func(t *testing.T) {
		w := do(http.MethodGet, base, nil)
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		assert.Contains(t, w.Body.String(), art.PublicID.String())
		w = do(http.MethodGet, base+"/"+art.PublicID.String(), nil)
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	})
}
