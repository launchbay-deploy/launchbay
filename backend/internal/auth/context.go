package auth

import (
	"context"
	"fmt"

	"github.com/google/uuid"
)

// contextKey is a private type for context keys to avoid collisions
type contextKey string

const (
	authContextKey contextKey = "auth_context"
)

// AuthType represents the type of authentication used
type AuthType string

const (
	AuthTypeUser   AuthType = "user"
	AuthTypeAPIKey AuthType = "api_key"
)

// AuthContext holds authentication information for a request
type AuthContext struct {
	// Type of authentication (user or api_key)
	AuthType AuthType

	// User information (for user auth)
	UserID           uuid.UUID
	Username         string
	Name             string // User's full name
	OrganizationID   uuid.UUID
	OrganizationName string // Organization's display name

	// API Key information (for API key auth)
	APIKeyID     uuid.UUID
	APIKeyPrefix string

	// GrantID is set when a connected app acts as the user through a grant
	// (an MCP tool call). The request is still the user's own.
	GrantID uuid.UUID

	// Common fields
	IsAuthenticated bool
}

// SetAuthContext stores authentication context in the request context
func SetAuthContext(ctx context.Context, authCtx *AuthContext) context.Context {
	return context.WithValue(ctx, authContextKey, authCtx)
}

// GetAuthContext retrieves authentication context from the request context
// Returns nil if no auth context is set
func GetAuthContext(ctx context.Context) *AuthContext {
	authCtx, ok := ctx.Value(authContextKey).(*AuthContext)
	if !ok {
		return nil
	}
	return authCtx
}

// RequireAuthContext retrieves authentication context and returns an error if not authenticated
func RequireAuthContext(ctx context.Context) (*AuthContext, error) {
	authCtx := GetAuthContext(ctx)
	if authCtx == nil || !authCtx.IsAuthenticated {
		return nil, fmt.Errorf("authentication required")
	}
	return authCtx, nil
}

// GetUserID safely retrieves the user ID from auth context
func GetUserID(ctx context.Context) (uuid.UUID, error) {
	authCtx, err := RequireAuthContext(ctx)
	if err != nil {
		return uuid.Nil, err
	}

	if authCtx.AuthType != AuthTypeUser {
		return uuid.Nil, fmt.Errorf("not authenticated as user")
	}

	return authCtx.UserID, nil
}

// GetOrganizationID safely retrieves the organization ID from auth context
func GetOrganizationID(ctx context.Context) (uuid.UUID, error) {
	authCtx, err := RequireAuthContext(ctx)
	if err != nil {
		return uuid.Nil, err
	}

	return authCtx.OrganizationID, nil
}

// IsAPIKey checks if the current authentication is via API key
func IsAPIKey(ctx context.Context) bool {
	authCtx := GetAuthContext(ctx)
	if authCtx == nil {
		return false
	}
	return authCtx.AuthType == AuthTypeAPIKey
}

// IsUser checks if the current authentication is via user login
func IsUser(ctx context.Context) bool {
	authCtx := GetAuthContext(ctx)
	if authCtx == nil {
		return false
	}
	return authCtx.AuthType == AuthTypeUser
}
