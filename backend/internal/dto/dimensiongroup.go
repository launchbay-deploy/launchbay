package dto

import (
	"github.com/google/uuid"
	"launchbay/internal/logic"
)

// DimensionGroupListResponseModel represents the public-facing dimension group data in list views
type DimensionGroupListResponseModel struct {
	ETag        string    `json:"etag" doc:"The dimension group's ETag, as GET on it returns in its ETag header without the quotes; send it as If-Match to edit or delete it"`
	ID          uuid.UUID `json:"id"`
	Name        string    `json:"name"`
	Description string    `json:"description,omitempty"`
}

// DimensionGroupDetailResponseModel represents the public-facing dimension group data in detail views
type DimensionGroupDetailResponseModel struct {
	ID          uuid.UUID              `json:"id"`
	Name        string                 `json:"name"`
	Description string                 `json:"description,omitempty"`
	Config      *logic.DimensionConfig `json:"config"`
}

// CreateDimensionGroupRequestModel represents the request to create a new dimension group
type CreateDimensionGroupRequestModel struct {
	Name        string                 `json:"name" minLength:"1" doc:"Dimension group name" example:"Production Deployment"`
	Description string                 `json:"description" doc:"Description of the dimension group" example:"Production deployment configuration"`
	Config      *logic.DimensionConfig `json:"config" doc:"Dimension configuration with dimensions and rules"`
}

// UpdateDimensionGroupRequestModel represents the request to update a dimension group
type UpdateDimensionGroupRequestModel struct {
	Name        string                 `json:"name,omitempty"`
	Description string                 `json:"description,omitempty"`
	Config      *logic.DimensionConfig `json:"config,omitempty"`
}

// DimensionGroupValidCombinationsResponseModel represents all valid combinations for a dimension group
type DimensionGroupValidCombinationsResponseModel struct {
	Dimensions   []string            `json:"dimensions"`
	Combinations []map[string]string `json:"combinations" doc:"Each valid combination's values on the fixed dimensions that apply to it. Open dimensions have no values to list; see open_dimensions."`
	// OpenDimensions lines up with Combinations.
	OpenDimensions [][]string `json:"open_dimensions" doc:"For each combination, at the same position, the open dimensions that apply to it, sorted: a deploy to it also names a value for each of them, any value in DNS label form."`
	Total          int        `json:"total"`
}

// FilterValidCombinationsRequestModel represents the request to filter valid combinations
type FilterValidCombinationsRequestModel struct {
	Filters map[string]string `json:"filters" doc:"Dimension filters to narrow down combinations" example:"{\"environment\":\"production\"}"`
}

// FilterValidCombinationsResponseModel represents filtered valid combinations
type FilterValidCombinationsResponseModel struct {
	Dimensions     []string            `json:"dimensions"`
	PossibleValues map[string][]string `json:"possible_values"`
	AppliedFilters map[string]string   `json:"applied_filters"`
}
