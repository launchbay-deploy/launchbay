package dto

import (
	"github.com/google/uuid"
)

// ApplicationGroupListResponseModel represents the public-facing application group data in list views
type ApplicationGroupListResponseModel struct {
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name"`
}

// ApplicationGroupDetailResponseModel represents the public-facing application group data in detail views
type ApplicationGroupDetailResponseModel struct {
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name"`
}

// CreateApplicationGroupRequestModel represents the request to create a new application group
type CreateApplicationGroupRequestModel struct {
	Name string `json:"name" minLength:"1" doc:"Application group name" example:"Production Apps"`
}

// UpdateApplicationGroupRequestModel represents the request to update an application group
type UpdateApplicationGroupRequestModel struct {
	Name string `json:"name,omitempty"`
}
