package e2e

import (
	"encoding/json"
	"launchbay/ent"
	"launchbay/internal/dto"
	"launchbay/internal/handler"
	"launchbay/internal/repository"
	"launchbay/internal/service"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humachi"
	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func setupUserRouter(t *testing.T) (http.Handler, *ent.Client, *ent.Organization) {
	t.Helper()

	client, cleanup := SetupTestDB(t)
	t.Cleanup(cleanup)

	org := CreateTestOrganization(t, client)
	CreateTestUser(t, client, org)

	return usersRouter(t, client), client, org
}

// usersRouter serves the users endpoints of client's database, called by its
// first user.
func usersRouter(t *testing.T, client *ent.Client) http.Handler {
	t.Helper()
	router := chi.NewMux()
	router.Use(MockAuthMiddleware(t, client))
	api := humachi.New(router, huma.DefaultConfig("LaunchBay API", "0.0.1"))
	handler.NewUserHandler(service.NewUserService(
		repository.NewUserRepository(client), repository.NewOrganizationRepository(client),
	)).RegisterRoutes(huma.NewGroup(api, "/api/v1"))
	return router
}

func usersPath(org *ent.Organization) string {
	return "/api/v1/organizations/" + org.PublicID.String() + "/users"
}

func decodeUser(t *testing.T, rec *httptest.ResponseRecorder) dto.UserDetailResponseModel {
	t.Helper()
	var user dto.UserDetailResponseModel
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &user), "body: %s", rec.Body.String())
	return user
}

func TestUserEmail(t *testing.T) {
	router, _, org := setupUserRouter(t)

	var alice dto.UserDetailResponseModel

	t.Run("a user is created with an email, stored lowercased", func(t *testing.T) {
		rec := doRequest(t, router, http.MethodPost, usersPath(org),
			`{"name":"Alice","username":"alice","email":"Alice@Example.com"}`)
		require.Equal(t, http.StatusCreated, rec.Code, "body: %s", rec.Body.String())

		alice = decodeUser(t, rec)
		require.NotNil(t, alice.Email)
		assert.Equal(t, "alice@example.com", *alice.Email)
	})

	t.Run("a user can be created without an email", func(t *testing.T) {
		rec := doRequest(t, router, http.MethodPost, usersPath(org),
			`{"name":"Bob","username":"bob"}`)
		require.Equal(t, http.StatusCreated, rec.Code, "body: %s", rec.Body.String())
		assert.Nil(t, decodeUser(t, rec).Email)
	})

	t.Run("several users can be without an email", func(t *testing.T) {
		rec := doRequest(t, router, http.MethodPost, usersPath(org),
			`{"name":"Carol","username":"carol"}`)
		require.Equal(t, http.StatusCreated, rec.Code, "body: %s", rec.Body.String())
	})

	t.Run("creating a user with an email in use, in any case, is a conflict", func(t *testing.T) {
		rec := doRequest(t, router, http.MethodPost, usersPath(org),
			`{"name":"Alice again","username":"alice2","email":"ALICE@example.com"}`)
		assert.Equal(t, http.StatusConflict, rec.Code, "body: %s", rec.Body.String())
	})

	t.Run("creating a user with a username in use is a conflict", func(t *testing.T) {
		rec := doRequest(t, router, http.MethodPost, usersPath(org),
			`{"name":"Alice again","username":"alice"}`)
		assert.Equal(t, http.StatusConflict, rec.Code, "body: %s", rec.Body.String())
	})

	t.Run("an email that is not an email address is rejected", func(t *testing.T) {
		rec := doRequest(t, router, http.MethodPost, usersPath(org),
			`{"name":"Dave","username":"dave","email":"not-an-email"}`)
		assert.Equal(t, http.StatusUnprocessableEntity, rec.Code, "body: %s", rec.Body.String())
	})

	alicePath := func() string { return usersPath(org) + "/" + alice.ID.String() }

	t.Run("updating without an email leaves it unchanged", func(t *testing.T) {
		rec := doRequest(t, router, http.MethodPut, alicePath(),
			`{"name":"Alice Liddell","username":"alice"}`)
		require.Equal(t, http.StatusOK, rec.Code, "body: %s", rec.Body.String())

		updated := decodeUser(t, rec)
		assert.Equal(t, "Alice Liddell", updated.Name)
		require.NotNil(t, updated.Email)
		assert.Equal(t, "alice@example.com", *updated.Email)
	})

	t.Run("updating to an email in use is a conflict", func(t *testing.T) {
		rec := doRequest(t, router, http.MethodPost, usersPath(org),
			`{"name":"Erin","username":"erin","email":"erin@example.com"}`)
		require.Equal(t, http.StatusCreated, rec.Code, "body: %s", rec.Body.String())

		rec = doRequest(t, router, http.MethodPut, alicePath(),
			`{"name":"Alice","username":"alice","email":"Erin@Example.com"}`)
		assert.Equal(t, http.StatusConflict, rec.Code, "body: %s", rec.Body.String())
	})

	t.Run("updating with an email changes it", func(t *testing.T) {
		rec := doRequest(t, router, http.MethodPut, alicePath(),
			`{"name":"Alice","username":"alice","email":"alice@wonderland.example"}`)
		require.Equal(t, http.StatusOK, rec.Code, "body: %s", rec.Body.String())

		updated := decodeUser(t, rec)
		require.NotNil(t, updated.Email)
		assert.Equal(t, "alice@wonderland.example", *updated.Email)
	})

	t.Run("updating with an empty email clears it", func(t *testing.T) {
		rec := doRequest(t, router, http.MethodPut, alicePath(),
			`{"name":"Alice","username":"alice","email":""}`)
		require.Equal(t, http.StatusOK, rec.Code, "body: %s", rec.Body.String())
		assert.Nil(t, decodeUser(t, rec).Email)
	})

	t.Run("the email is returned when listing users", func(t *testing.T) {
		rec := doRequest(t, router, http.MethodGet, usersPath(org), "")
		require.Equal(t, http.StatusOK, rec.Code, "body: %s", rec.Body.String())

		var users []dto.UserListResponseModel
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &users))
		emails := map[string]string{}
		for _, u := range users {
			if u.Email != nil {
				emails[u.Username] = *u.Email
			}
		}
		assert.Equal(t, map[string]string{"erin": "erin@example.com"}, emails)
	})
}
