package dto

import "github.com/google/uuid"

// OrganizationListResponseModel represents the public-facing organization data in list views
type OrganizationListResponseModel struct {
	ID          uuid.UUID `json:"id"`
	Name        string    `json:"name" doc:"URL slug. Unique, immutable, lowercase."`
	DisplayName string    `json:"display_name" doc:"Human-readable label. This is what the UI shows."`
}

// OrganizationDetailResponseModel represents the public-facing organization data in detail views
type OrganizationDetailResponseModel struct {
	ID          uuid.UUID `json:"id"`
	Name        string    `json:"name"`
	DisplayName string    `json:"display_name"`
}

// CreateOrganizationRequestModel represents the request to create a new organization
type CreateOrganizationRequestModel struct {
	Name        string `json:"name" minLength:"2" maxLength:"63" pattern:"^[a-z0-9]+(-[a-z0-9]+)*$" doc:"URL slug. Lowercase letters, digits and single hyphens. Immutable once created." example:"acme"`
	DisplayName string `json:"display_name" minLength:"1" doc:"Organization display name" example:"ACME Corporation"`
}

// UpdateOrganizationRequestModel represents the request to update an organization
type UpdateOrganizationRequestModel struct {
	// Optional, and only accepted when it matches the current name.
	//
	// The field is kept rather than removed so existing callers that send it
	// keep validating - the request schema rejects unknown properties, so
	// deleting it would break them. Relaxing it from required to optional is
	// compatible in both directions.
	Name        *string `json:"name,omitempty" doc:"Ignored unless it differs from the current name, which is an error. The name is immutable."`
	DisplayName string  `json:"display_name"`
}

// MeResponseModel represents the response for the /me endpoint
type MeResponseModel struct {
	Organizations []OrganizationListResponseModel `json:"organizations"`
}
