package errors

import (
	"errors"
	"fmt"
)

// Predefined error types for authentication and authorization
var (
	ErrUnauthorized     = errors.New("unauthorized")
	ErrInvalidToken     = errors.New("invalid token")
	ErrTokenExpired     = errors.New("token expired")
	ErrPermissionDenied = errors.New("permission denied")
	ErrInvalidAPIKey    = errors.New("invalid api key")
	ErrUserNotFound     = errors.New("user not found")
	ErrOrgNotFound      = errors.New("organization not found")
	ErrConflict         = errors.New("conflict")
	ErrNotFound         = errors.New("not found")
)

// AppError wraps an error with additional context
type AppError struct {
	Err     error
	Message string
	Code    int
}

func (e *AppError) Error() string {
	if e.Message != "" {
		return fmt.Sprintf("%s: %v", e.Message, e.Err)
	}
	return e.Err.Error()
}

func (e *AppError) Unwrap() error {
	return e.Err
}

// IsAuthError checks if an error is an authentication/authorization error
func IsAuthError(err error) bool {
	return errors.Is(err, ErrUnauthorized) ||
		errors.Is(err, ErrInvalidToken) ||
		errors.Is(err, ErrTokenExpired) ||
		errors.Is(err, ErrPermissionDenied) ||
		errors.Is(err, ErrInvalidAPIKey)
}

// As is a convenience wrapper around errors.As
func As(err error, target interface{}) bool {
	return errors.As(err, target)
}

// NewUnauthorizedError creates a new unauthorized error with optional message
func NewUnauthorizedError(message string) *AppError {
	if message == "" {
		message = "authentication required"
	}
	return &AppError{
		Err:     ErrUnauthorized,
		Message: message,
		Code:    401,
	}
}

// NewInvalidTokenError creates a new invalid token error
func NewInvalidTokenError(message string) *AppError {
	if message == "" {
		message = "invalid or malformed token"
	}
	return &AppError{
		Err:     ErrInvalidToken,
		Message: message,
		Code:    401,
	}
}

// NewTokenExpiredError creates a new token expired error
func NewTokenExpiredError() *AppError {
	return &AppError{
		Err:     ErrTokenExpired,
		Message: "token has expired",
		Code:    401,
	}
}

// NewPermissionDeniedError creates a new permission denied error
func NewPermissionDeniedError(message string) *AppError {
	if message == "" {
		message = "insufficient permissions"
	}
	return &AppError{
		Err:     ErrPermissionDenied,
		Message: message,
		Code:    403,
	}
}

// NewConflictError creates an error for a request that clashes with existing
// data, such as a value that must be unique
func NewConflictError(message string) *AppError {
	return &AppError{
		Err:     ErrConflict,
		Message: message,
		Code:    409,
	}
}

// NewNotFoundError creates an error for something that does not exist, or
// that the caller's organization cannot see
func NewNotFoundError(message string) *AppError {
	return &AppError{
		Err:     ErrNotFound,
		Message: message,
		Code:    404,
	}
}

// NewInvalidAPIKeyError creates a new invalid API key error
func NewInvalidAPIKeyError() *AppError {
	return &AppError{
		Err:     ErrInvalidAPIKey,
		Message: "invalid or expired api key",
		Code:    401,
	}
}
