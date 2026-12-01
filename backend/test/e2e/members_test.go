package e2e

import (
	"context"
	"encoding/json"
	"launchbay/ent"
	"launchbay/ent/user"
	"launchbay/internal/auth"
	"launchbay/internal/dto"
	"launchbay/internal/repository"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func listMembers(t *testing.T, router http.Handler, org *ent.Organization) map[string]dto.UserListResponseModel {
	t.Helper()
	rec := doRequest(t, router, http.MethodGet, usersPath(org), "")
	require.Equal(t, http.StatusOK, rec.Code, "body: %s", rec.Body.String())
	var users []dto.UserListResponseModel
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &users))
	byUsername := map[string]dto.UserListResponseModel{}
	for _, u := range users {
		byUsername[u.Username] = u
	}
	return byUsername
}

// createAPIKey makes an API key in the organization as if creator had created
// it, and returns the key.
func createAPIKey(t *testing.T, f *signInFixture, creator *ent.User) string {
	t.Helper()
	key, prefix, hash, err := auth.GenerateAPIKey()
	require.NoError(t, err)
	_, err = repository.NewAPIKeyRepository(f.client).Create(
		context.Background(), f.org.ID, creator.Username+"'s key", hash, prefix, nil, &creator.ID)
	require.NoError(t, err)
	return key
}

func TestMembers(t *testing.T) {
	fi := newFakeIssuer(t, false)
	f := setupSignIn(t, oidcSettings(fi))
	admin := f.createUser(t, "admin", ptr("admin@example.com")) // the first user, so the caller of usersRouter
	members := usersRouter(t, f.client)

	var dana dto.UserDetailResponseModel
	var tokens dto.LoginResponseModel

	t.Run("a member added by their email has not signed in yet", func(t *testing.T) {
		rec := doRequest(t, members, http.MethodPost, usersPath(f.org),
			`{"name":"Dana","username":"dana","email":"dana@example.com"}`)
		require.Equal(t, http.StatusCreated, rec.Code, "body: %s", rec.Body.String())
		dana = decodeUser(t, rec)
		assert.Nil(t, dana.LastSignedInAt)

		assert.Nil(t, listMembers(t, members, f.org)["dana"].LastSignedInAt)
	})

	t.Run("once they sign in at the identity provider, the list says when", func(t *testing.T) {
		before := time.Now().Add(-time.Second)
		rec := f.exchange(t, fi.IDToken(t, "idp|dana", map[string]any{
			"email": "dana@example.com", "email_verified": true,
		}))
		require.Equal(t, http.StatusOK, rec.Code, "body: %s", rec.Body.String())
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &tokens))

		signedIn := listMembers(t, members, f.org)["dana"].LastSignedInAt
		require.NotNil(t, signedIn)
		assert.True(t, signedIn.After(before), "last signed in at %s", signedIn)

		rec = doRequest(t, members, http.MethodGet, usersPath(f.org)+"/"+dana.ID.String(), "")
		require.Equal(t, http.StatusOK, rec.Code, "body: %s", rec.Body.String())
		assert.NotNil(t, decodeUser(t, rec).LastSignedInAt)
	})

	t.Run("a member who has signed in can be removed, which ends their session but not the API keys they created", func(t *testing.T) {
		danaUser := f.client.User.Query().Where(user.PublicID(dana.ID)).OnlyX(context.Background())
		danasKey := createAPIKey(t, f, danaUser)
		adminsKey := createAPIKey(t, f, admin)
		_, err := f.authSvc.ValidateAPIKey(context.Background(), danasKey)
		require.NoError(t, err, "the key dana created works while she is a member")

		rec := doRequest(t, members, http.MethodDelete, usersPath(f.org)+"/"+dana.ID.String(), "")
		require.Equal(t, http.StatusNoContent, rec.Code, "body: %s", rec.Body.String())

		_, listed := listMembers(t, members, f.org)["dana"]
		assert.False(t, listed)

		rec = f.post(t, "/auth/refresh", map[string]string{"refresh_token": tokens.RefreshToken})
		assert.Equal(t, http.StatusUnauthorized, rec.Code, "body: %s", rec.Body.String())

		// An API key belongs to the organization; dana only created it.
		_, err = f.authSvc.ValidateAPIKey(context.Background(), danasKey)
		assert.NoError(t, err, "the key dana created keeps working")
		_, err = f.authSvc.ValidateAPIKey(context.Background(), adminsKey)
		assert.NoError(t, err, "other members' keys keep working")
	})
}
