package dto

// UserSettingsResponseModel represents user settings in API responses
type UserSettingsResponseModel struct {
	DateFormat          string                       `json:"date_format" doc:"Date display format" enum:"browser,iso8601,us,eu,dot,friendly" example:"browser"`
	ClockFormat         string                       `json:"clock_format" doc:"Clock display format" enum:"browser,24h,12h" example:"browser"`
	Timezone            string                       `json:"timezone" doc:"Timezone preference" enum:"browser,utc,offset" example:"browser"`
	TimezoneOffsetHours int                          `json:"timezone_offset_hours" doc:"UTC offset in hours (only used when timezone is 'offset')" example:"0"`
	Theme               string                       `json:"theme" doc:"Color theme. 'system' follows the operating system." enum:"system,light,dark" example:"system"`
	DefaultLocation     *string                      `json:"default_location" doc:"Default navigation location. Format: 'app-group:<id>' or 'app:<id>'" example:"app-group:550e8400-e29b-41d4-a716-446655440000"`
	DefaultLocationMeta *DefaultLocationMetaResponse `json:"default_location_meta,omitempty" doc:"Resolved metadata for the default location"`
}

// DefaultLocationMetaResponse contains resolved metadata for a default location
type DefaultLocationMetaResponse struct {
	ApplicationGroupID string `json:"application_group_id" doc:"The application group ID (resolved from app location)" example:"550e8400-e29b-41d4-a716-446655440000"`
}

// UpdateUserSettingsRequestModel represents the request to update user settings
type UpdateUserSettingsRequestModel struct {
	DateFormat          *string `json:"date_format,omitempty" doc:"Date display format" enum:"browser,iso8601,us,eu,dot,friendly" example:"browser"`
	ClockFormat         *string `json:"clock_format,omitempty" doc:"Clock display format" enum:"browser,24h,12h" example:"browser"`
	Timezone            *string `json:"timezone,omitempty" doc:"Timezone preference" enum:"browser,utc,offset" example:"browser"`
	TimezoneOffsetHours *int    `json:"timezone_offset_hours,omitempty" doc:"UTC offset in hours (only used when timezone is 'offset')" example:"0"`
	Theme               *string `json:"theme,omitempty" doc:"Color theme. 'system' follows the operating system." enum:"system,light,dark" example:"system"`
	DefaultLocation     *string `json:"default_location,omitempty" doc:"Default navigation location. Format: 'app-group:<id>' or 'app:<id>'. Set to empty string to clear." example:"app-group:550e8400-e29b-41d4-a716-446655440000"`
}
