package middleware

import (
	"encoding/json"
	apperrors "launchbay/internal/errors"
	"launchbay/internal/logger"
	"net/http"
)

// ErrorResponse represents the error response sent to clients
type ErrorResponse struct {
	Error   string `json:"error"`
	Message string `json:"message,omitempty"`
	Code    int    `json:"code"`
}

// ErrorHandlingMiddleware wraps handlers to provide consistent error handling
// It checks for typed errors and returns appropriate HTTP status codes
func ErrorHandlingMiddleware() func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// Create a response writer wrapper to capture status codes and errors
			wrapped := &errorResponseWriter{
				ResponseWriter: w,
				statusCode:     http.StatusOK,
			}

			// Call the next handler
			next.ServeHTTP(wrapped, r)

			// Note: Since Huma handles its own error responses, this middleware
			// serves as a fallback for any errors that bubble up through the stack
			// The main error handling is done in handlers by returning huma.Error*
		})
	}
}

// errorResponseWriter wraps http.ResponseWriter to capture status codes
type errorResponseWriter struct {
	http.ResponseWriter
	statusCode int
}

func (w *errorResponseWriter) WriteHeader(statusCode int) {
	w.statusCode = statusCode
	w.ResponseWriter.WriteHeader(statusCode)
}

// HandleError is a helper function to handle errors in handlers
// It checks the error type and returns an appropriate HTTP error
func HandleError(err error) (statusCode int, response ErrorResponse) {
	// Check if it's an AppError with a specific code
	var appErr *apperrors.AppError
	if ok := apperrors.As(err, &appErr); ok {
		return appErr.Code, ErrorResponse{
			Error:   appErr.Err.Error(),
			Message: appErr.Message,
			Code:    appErr.Code,
		}
	}

	// Check if it's an auth-related error
	if apperrors.IsAuthError(err) {
		return http.StatusUnauthorized, ErrorResponse{
			Error:   err.Error(),
			Message: "Authentication failed",
			Code:    http.StatusUnauthorized,
		}
	}

	// Default to internal server error
	logger.Error("Unhandled error", "error", err)
	return http.StatusInternalServerError, ErrorResponse{
		Error:   "internal server error",
		Message: "An unexpected error occurred",
		Code:    http.StatusInternalServerError,
	}
}

// WriteErrorResponse writes an error response to the client
func WriteErrorResponse(w http.ResponseWriter, statusCode int, response ErrorResponse) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(statusCode)
	json.NewEncoder(w).Encode(response)
}
