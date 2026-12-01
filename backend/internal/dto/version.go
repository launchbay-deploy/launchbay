package dto

import (
	"time"

	"github.com/google/uuid"
)

// VersionListResponseModel represents the public-facing version data in list views
type VersionListResponseModel struct {
	ID        uuid.UUID `json:"id"`
	Version   string    `json:"version"`
	Draft     bool      `json:"draft" doc:"If true, version is in draft mode"`
	CreatedAt time.Time `json:"created_at"`
}

// VersionDetailResponseModel represents the public-facing version data in detail views
type VersionDetailResponseModel struct {
	ID        uuid.UUID              `json:"id"`
	Version   string                 `json:"version"`
	Draft     bool                   `json:"draft" doc:"If true, version is in draft mode"`
	CreatedAt time.Time              `json:"created_at"`
	Metadata  map[string]interface{} `json:"metadata"`
}

// CreateVersionRequestModel represents the request to create a new version
type CreateVersionRequestModel struct {
	Version  string                 `json:"version" minLength:"1" doc:"Version identifier" example:"v1.0.0"`
	Draft    *bool                  `json:"draft,omitempty" doc:"If true, create as draft (bypasses validation)" example:"false" default:"false"`
	Metadata map[string]interface{} `json:"metadata,omitempty" doc:"Additional metadata for the version"`
}

// UpdateVersionRequestModel represents the request to update a version
type UpdateVersionRequestModel struct {
	Version  string                 `json:"version,omitempty"`
	Metadata map[string]interface{} `json:"metadata,omitempty"`
}

// VersionLookupResponseModel represents version data with parent IDs for lookup
type VersionLookupResponseModel struct {
	ID             uuid.UUID `json:"id"`
	Version        string    `json:"version"`
	Draft          bool      `json:"draft"`
	OrganizationID uuid.UUID `json:"organization_id"`
	AppGroupID     uuid.UUID `json:"app_group_id"`
	ApplicationID  uuid.UUID `json:"application_id"`
}
