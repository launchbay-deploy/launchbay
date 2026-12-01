package e2e

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"launchbay/ent"
	"launchbay/internal/dto"
	"launchbay/internal/handler"
	"launchbay/internal/repository"
	"launchbay/internal/service"
	"launchbay/internal/signin"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humachi"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func setupUserSettingsRouter(t *testing.T) (http.Handler, *ent.Client, func()) {
	client, cleanup := SetupTestDB(t)

	orgRepo := repository.NewOrganizationRepository(client)
	userRepo := repository.NewUserRepository(client)
	userIdentityRepo := repository.NewUserIdentityRepository(client)
	apiKeyRepo := repository.NewAPIKeyRepository(client)
	userSettingsRepo := repository.NewUserSettingsRepository(client)
	applicationRepo := repository.NewApplicationRepository(client)

	authService := service.NewAuthService(
		userIdentityRepo, apiKeyRepo, userRepo, orgRepo, userSettingsRepo, applicationRepo,
		"test-secret", 15*time.Minute,
		signin.Settings{Method: signin.MethodPassword, RefreshTokenLifetime: 24 * time.Hour}, nil,
	)
	authHandler := handler.NewAuthHandler(authService)

	router := chi.NewMux()
	router.Use(MockAuthMiddleware(t, client))

	config := huma.DefaultConfig("LaunchBay API", "0.0.1")
	api := humachi.New(router, config)
	apiV1Group := huma.NewGroup(api, "/api/v1")
	authHandler.RegisterRoutes(apiV1Group)

	return router, client, cleanup
}

func updateSettings(t *testing.T, router http.Handler, body interface{}) *httptest.ResponseRecorder {
	t.Helper()
	b, err := json.Marshal(body)
	require.NoError(t, err)
	req := httptest.NewRequest(http.MethodPut, "/api/v1/auth/me/settings", bytes.NewBuffer(b))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	return w
}

func getMe(t *testing.T, router http.Handler) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/auth/me", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	return w
}

func createAppGroupAndApp(t *testing.T, client *ent.Client, org *ent.Organization) (*ent.ApplicationGroup, *ent.Application) {
	t.Helper()
	ctx := context.Background()

	dimGroup, err := client.DimensionGroup.Create().
		SetPublicID(uuid.New()).
		SetName("test-dim-group").
		SetOrganizationID(org.ID).
		SetConfig(map[string]interface{}{}).
		Save(ctx)
	require.NoError(t, err)

	appGroup, err := client.ApplicationGroup.Create().
		SetPublicID(uuid.New()).
		SetName("test-app-group").
		SetOrganizationID(org.ID).
		Save(ctx)
	require.NoError(t, err)

	app, err := client.Application.Create().
		SetPublicID(uuid.New()).
		SetName("test-app").
		SetApplicationgroupID(appGroup.ID).
		SetDimensiongroupID(dimGroup.ID).
		Save(ctx)
	require.NoError(t, err)

	return appGroup, app
}

func TestUserSettingsDefaultLocation(t *testing.T) {
	router, client, cleanup := setupUserSettingsRouter(t)
	defer cleanup()

	org := CreateTestOrganization(t, client)
	CreateTestUser(t, client, org)
	appGroup, app := createAppGroupAndApp(t, client, org)

	t.Run("set default location to app-group", func(t *testing.T) {
		loc := fmt.Sprintf("app-group:%s", appGroup.PublicID)
		w := updateSettings(t, router, dto.UpdateUserSettingsRequestModel{
			DefaultLocation: &loc,
		})
		assert.Equal(t, http.StatusOK, w.Code)

		var resp dto.UserSettingsResponseModel
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
		require.NotNil(t, resp.DefaultLocation)
		assert.Equal(t, loc, *resp.DefaultLocation)
		assert.Nil(t, resp.DefaultLocationMeta, "no meta needed for app-group location")
	})

	t.Run("set default location to app with meta resolved", func(t *testing.T) {
		loc := fmt.Sprintf("app:%s", app.PublicID)
		w := updateSettings(t, router, dto.UpdateUserSettingsRequestModel{
			DefaultLocation: &loc,
		})
		assert.Equal(t, http.StatusOK, w.Code)

		// Verify via GetMe that meta is resolved
		w = getMe(t, router)
		assert.Equal(t, http.StatusOK, w.Code)

		var meResp dto.AuthMeResponseModel
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &meResp))
		require.NotNil(t, meResp.Settings.DefaultLocation)
		assert.Equal(t, loc, *meResp.Settings.DefaultLocation)
		require.NotNil(t, meResp.Settings.DefaultLocationMeta, "meta should be resolved for app location")
		assert.Equal(t, appGroup.PublicID.String(), meResp.Settings.DefaultLocationMeta.ApplicationGroupID)
	})

	t.Run("reject invalid prefix", func(t *testing.T) {
		loc := fmt.Sprintf("dashboard:%s", uuid.New())
		w := updateSettings(t, router, dto.UpdateUserSettingsRequestModel{
			DefaultLocation: &loc,
		})
		assert.Equal(t, http.StatusBadRequest, w.Code)
	})

	t.Run("reject invalid uuid", func(t *testing.T) {
		loc := "app:not-a-uuid"
		w := updateSettings(t, router, dto.UpdateUserSettingsRequestModel{
			DefaultLocation: &loc,
		})
		assert.Equal(t, http.StatusBadRequest, w.Code)
	})

	t.Run("reject app-group with invalid uuid", func(t *testing.T) {
		loc := "app-group:invalid"
		w := updateSettings(t, router, dto.UpdateUserSettingsRequestModel{
			DefaultLocation: &loc,
		})
		assert.Equal(t, http.StatusBadRequest, w.Code)
	})

	t.Run("clear default location with empty string", func(t *testing.T) {
		// First set it
		loc := fmt.Sprintf("app-group:%s", appGroup.PublicID)
		w := updateSettings(t, router, dto.UpdateUserSettingsRequestModel{
			DefaultLocation: &loc,
		})
		assert.Equal(t, http.StatusOK, w.Code)

		// Now clear it
		empty := ""
		w = updateSettings(t, router, dto.UpdateUserSettingsRequestModel{
			DefaultLocation: &empty,
		})
		assert.Equal(t, http.StatusOK, w.Code)

		var resp dto.UserSettingsResponseModel
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
		assert.Nil(t, resp.DefaultLocation)
	})

	t.Run("get me returns nil meta when no default location set", func(t *testing.T) {
		// Clear first
		empty := ""
		updateSettings(t, router, dto.UpdateUserSettingsRequestModel{
			DefaultLocation: &empty,
		})

		w := getMe(t, router)
		assert.Equal(t, http.StatusOK, w.Code)

		var meResp dto.AuthMeResponseModel
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &meResp))
		assert.Nil(t, meResp.Settings.DefaultLocation)
		assert.Nil(t, meResp.Settings.DefaultLocationMeta)
	})

	t.Run("get me returns nil meta for app-group location", func(t *testing.T) {
		loc := fmt.Sprintf("app-group:%s", appGroup.PublicID)
		updateSettings(t, router, dto.UpdateUserSettingsRequestModel{
			DefaultLocation: &loc,
		})

		w := getMe(t, router)
		assert.Equal(t, http.StatusOK, w.Code)

		var meResp dto.AuthMeResponseModel
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &meResp))
		require.NotNil(t, meResp.Settings.DefaultLocation)
		assert.Equal(t, loc, *meResp.Settings.DefaultLocation)
		assert.Nil(t, meResp.Settings.DefaultLocationMeta, "no meta needed for app-group location")
	})

	t.Run("get me handles deleted app gracefully", func(t *testing.T) {
		// Create a temporary app, set it as default, then delete it
		ctx := context.Background()
		dimGroup, err := client.DimensionGroup.Query().First(ctx)
		require.NoError(t, err)

		tempApp, err := client.Application.Create().
			SetPublicID(uuid.New()).
			SetName("temp-app").
			SetApplicationgroupID(appGroup.ID).
			SetDimensiongroupID(dimGroup.ID).
			Save(ctx)
		require.NoError(t, err)

		loc := fmt.Sprintf("app:%s", tempApp.PublicID)
		w := updateSettings(t, router, dto.UpdateUserSettingsRequestModel{
			DefaultLocation: &loc,
		})
		assert.Equal(t, http.StatusOK, w.Code)

		// Delete the app
		err = client.Application.DeleteOne(tempApp).Exec(ctx)
		require.NoError(t, err)

		// GetMe should still work, just with nil meta
		w = getMe(t, router)
		assert.Equal(t, http.StatusOK, w.Code)

		var meResp dto.AuthMeResponseModel
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &meResp))
		require.NotNil(t, meResp.Settings.DefaultLocation)
		assert.Equal(t, loc, *meResp.Settings.DefaultLocation)
		assert.Nil(t, meResp.Settings.DefaultLocationMeta, "meta should be nil for deleted app")
	})
}
