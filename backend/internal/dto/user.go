package dto

import (
	"time"

	"github.com/google/uuid"
)

// UserListResponseModel represents the public-facing user data in list views
type UserListResponseModel struct {
	ID             uuid.UUID  `json:"id"`
	Name           string     `json:"name"`
	Username       string     `json:"username"`
	Email          *string    `json:"email,omitempty" doc:"Email the user signs in with at the identity provider"`
	LastSignedInAt *time.Time `json:"last_signed_in_at,omitempty" doc:"When the user last signed in. Absent if they have never signed in, such as a member added by their email who has not signed in at the identity provider yet"`
}

// UserDetailResponseModel represents the public-facing user data in detail views
type UserDetailResponseModel struct {
	ID             uuid.UUID  `json:"id"`
	Name           string     `json:"name"`
	Username       string     `json:"username"`
	Email          *string    `json:"email,omitempty" doc:"Email the user signs in with at the identity provider"`
	LastSignedInAt *time.Time `json:"last_signed_in_at,omitempty" doc:"When the user last signed in. Absent if they have never signed in, such as a member added by their email who has not signed in at the identity provider yet"`
}

// CreateUserRequestModel represents the request to create a new user
type CreateUserRequestModel struct {
	Name     string  `json:"name" minLength:"1" doc:"User name" example:"John Doe"`
	Username string  `json:"username" minLength:"1" doc:"Username" example:"jdoe"`
	Email    *string `json:"email,omitempty" format:"email" doc:"Email the user signs in with at the identity provider. Unique across users, ignoring case" example:"jdoe@example.com"`
}

// UpdateUserRequestModel represents the request to update a user
type UpdateUserRequestModel struct {
	Name     string  `json:"name"`
	Username string  `json:"username"`
	Email    *string `json:"email,omitempty" doc:"Email the user signs in with at the identity provider. Omit to leave it unchanged, send an empty string to remove it"`
}
