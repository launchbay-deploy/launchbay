package e2e

import (
	"launchbay/ent"
	"launchbay/internal/auth"
	"net/http"
	"testing"
)

// MockAuthMiddleware creates a middleware that injects a test auth context
// It uses the first user it finds in the database for authentication
// Returns nil auth context if no user exists (allows tests to create initial data)
func MockAuthMiddleware(t *testing.T, client *ent.Client) func(http.Handler) http.Handler {
	t.Helper()

	var cachedAuthCtx *auth.AuthContext

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := r.Context()

			// If we have a cached auth context, use it
			if cachedAuthCtx != nil {
				ctx = auth.SetAuthContext(ctx, asRequested(r, cachedAuthCtx))
				r = r.WithContext(ctx)
				next.ServeHTTP(w, r)
				return
			}

			// Try to find a user in the database
			user, err := client.User.Query().First(ctx)
			if err != nil {
				// No user exists, skip auth to allow initial setup
				next.ServeHTTP(w, r)
				return
			}

			// Get the user's organization
			org, err := user.QueryOrganization().Only(ctx)
			if err != nil {
				// User has no org, skip auth
				next.ServeHTTP(w, r)
				return
			}

			// Create and cache auth context
			cachedAuthCtx = &auth.AuthContext{
				AuthType:        auth.AuthTypeUser,
				UserID:          user.PublicID,
				Username:        user.Username,
				OrganizationID:  org.PublicID,
				IsAuthenticated: true,
			}

			ctx = auth.SetAuthContext(ctx, asRequested(r, cachedAuthCtx))
			r = r.WithContext(ctx)
			next.ServeHTTP(w, r)
		})
	}
}

// TestAuthHeader lets a test choose how it is authenticated. Requests carry
// the test user's bearer identity unless the header names "api_key", which
// turns the same organization membership into an API-key principal, as an
// satellite would present.
const TestAuthHeader = "X-Test-Auth"

func asRequested(r *http.Request, user *auth.AuthContext) *auth.AuthContext {
	if r.Header.Get(TestAuthHeader) != "api_key" {
		return user
	}
	return &auth.AuthContext{
		AuthType:        auth.AuthTypeAPIKey,
		OrganizationID:  user.OrganizationID,
		APIKeyPrefix:    "test",
		IsAuthenticated: true,
	}
}
