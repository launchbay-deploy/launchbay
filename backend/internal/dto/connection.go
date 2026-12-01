package dto

import "github.com/google/uuid"

// ConnectionListResponseModel represents the public-facing connection data in list views
type ConnectionListResponseModel struct {
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name"`
	Type string    `json:"type"`
}

// ConnectionDetailResponseModel represents the public-facing connection data in detail views
type ConnectionDetailResponseModel struct {
	ID     uuid.UUID              `json:"id"`
	Name   string                 `json:"name"`
	Type   string                 `json:"type"`
	Config map[string]interface{} `json:"config"`
}

// CreateConnectionRequestModel represents the request to create a new connection
type CreateConnectionRequestModel struct {
	Name       string                 `json:"name" minLength:"1" doc:"Connection name" example:"My Github Connection"`
	Type       string                 `json:"type" enum:"Github" doc:"Connection type" example:"Github"`
	ProviderID string                 `json:"provider_id" minLength:"1" doc:"Provider-specific ID (e.g., GitHub installation ID)" example:"12345678"`
	Config     map[string]interface{} `json:"config,omitempty" doc:"Connection configuration (JSONB)"`
}

// UpdateConnectionRequestModel represents the request to update a connection
type UpdateConnectionRequestModel struct {
	Name   string                 `json:"name,omitempty"`
	Type   string                 `json:"type,omitempty" enum:"Github"`
	Config map[string]interface{} `json:"config,omitempty"`
}

// GitHubInstallationURLResponseModel represents the response for GitHub installation URL
type GitHubInstallationURLResponseModel struct {
	URL string `json:"url" doc:"GitHub App installation URL"`
}

// GitHubCallbackInput represents the callback data from GitHub
type GitHubCallbackInput struct {
	InstallationID int64    `json:"installation_id" doc:"GitHub App installation ID"`
	SetupAction    string   `json:"setup_action" doc:"The action performed (install, update, etc.)"`
	Repositories   []string `json:"repositories" doc:"List of repository names"`
}
