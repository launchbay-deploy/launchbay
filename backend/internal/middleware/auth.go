package middleware

import (
	"context"
	"launchbay/internal/auth"
	apperrors "launchbay/internal/errors"
	"launchbay/internal/service"
	"net/http"
	"strings"

	"github.com/danielgtaylor/huma/v2"
)

// AuthMiddleware creates a chi/http middleware that validates JWT tokens or API keys
// and sets the auth context for authenticated requests
func AuthMiddleware(authService service.AuthService) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := r.Context()

			// Get Authorization header
			authHeader := r.Header.Get("Authorization")

			if authHeader != "" {
				// Check if it's a Bearer token (JWT)
				if strings.HasPrefix(authHeader, "Bearer ") {
					token := strings.TrimPrefix(authHeader, "Bearer ")
					authCtx, err := authService.ValidateToken(ctx, token)
					if err == nil {
						// Set auth context
						ctx = auth.SetAuthContext(ctx, authCtx)
					}
					// If validation fails, continue without auth context
					// Some endpoints may be public or use optional auth
				} else if strings.HasPrefix(authHeader, auth.APIKeyPrefix) {
					// API key in Authorization header
					key := authHeader
					authCtx, err := authService.ValidateAPIKey(ctx, key)
					if err == nil {
						// Set auth context
						ctx = auth.SetAuthContext(ctx, authCtx)
					}
				}
			}

			// Check X-API-Key header as alternative for API keys
			if apiKey := r.Header.Get("X-API-Key"); apiKey != "" {
				authCtx, err := authService.ValidateAPIKey(ctx, apiKey)
				if err == nil {
					// Set auth context
					ctx = auth.SetAuthContext(ctx, authCtx)
				}
			}

			// Continue to next middleware/handler with updated context
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

// RequireAuth is a helper that can be used in handlers to ensure authentication
// This should be called at the beginning of handler functions that require auth
// Returns our typed error which handlers should convert to Huma errors
func RequireAuth(ctx context.Context) (*auth.AuthContext, error) {
	authCtx, err := auth.RequireAuthContext(ctx)
	if err != nil {
		return nil, apperrors.NewUnauthorizedError("authentication required")
	}
	return authCtx, nil
}

// RequireUser ensures the request is authenticated as a user (not API key)
// Returns our typed error which handlers should convert to Huma errors
func RequireUser(ctx context.Context) (*auth.AuthContext, error) {
	authCtx, err := RequireAuth(ctx)
	if err != nil {
		return nil, err
	}

	if authCtx.AuthType != auth.AuthTypeUser {
		return nil, apperrors.NewPermissionDeniedError("user authentication required")
	}

	return authCtx, nil
}

// OptionalAuth retrieves auth context if present, returns nil if not authenticated
// Use this for endpoints that have different behavior for authenticated vs unauthenticated users
func OptionalAuth(ctx context.Context) *auth.AuthContext {
	return auth.GetAuthContext(ctx)
}

// ConvertToHumaError converts our typed errors to Huma error responses
// Handlers should use this to convert errors before returning them
func ConvertToHumaError(err error) error {
	if err == nil {
		return nil
	}

	// Check if it's an AppError with a specific code
	var appErr *apperrors.AppError
	if apperrors.As(err, &appErr) {
		switch appErr.Code {
		case 401:
			return huma.Error401Unauthorized(appErr.Message)
		case 403:
			return huma.Error403Forbidden(appErr.Message)
		case 404:
			return huma.Error404NotFound(appErr.Message)
		case 409:
			return huma.Error409Conflict(appErr.Message)
		default:
			return huma.Error500InternalServerError(appErr.Message)
		}
	}

	// Check if it's an auth error
	if apperrors.IsAuthError(err) {
		return huma.Error401Unauthorized(err.Error())
	}

	// Default to internal server error for unknown errors
	return huma.Error500InternalServerError("an unexpected error occurred")
}
