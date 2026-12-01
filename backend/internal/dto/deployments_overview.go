package dto

import (
	"time"

	"github.com/google/uuid"
)

// DeploymentItemResponseModel represents a single deployment
type DeploymentItemResponseModel struct {
	Version    string            `json:"version"`
	Status     string            `json:"status"`
	CreatedAt  time.Time         `json:"createdAt"`
	DeployedBy *string           `json:"deployedBy"`
	Dimensions map[string]string `json:"dimensions"`
}

// CurrentVersionInfo represents the current version for a specific dimension combination
type CurrentVersionInfo struct {
	VersionID    uuid.UUID         `json:"versionId"`
	VersionName  string            `json:"version"`
	DeployID     uuid.UUID         `json:"deployId"`
	DeployStatus string            `json:"deployStatus"`
	UpdatedAt    time.Time         `json:"updatedAt"`
	Dimensions   map[string]string `json:"dimensions"`
}

// DeploymentOverviewItemResponseModel represents an application's deployment status
type DeploymentOverviewItemResponseModel struct {
	ID                      uuid.UUID                     `json:"id"`
	Application             string                        `json:"application"`
	ApplicationGroupId      uuid.UUID                     `json:"applicationGroupId"`
	ApplicationGroup        string                        `json:"applicationGroup"`
	HighestAvailableVersion string                        `json:"highestAvailableVersion"`
	CurrentVersions         []CurrentVersionInfo          `json:"currentVersions,omitempty"`
	Deploys                 []DeploymentItemResponseModel `json:"deploys"`
	// InvalidCombinations names the deploy targets this application's deploys
	// were made against that the dimension group no longer permits. A deploy
	// keeps the dimensions it ran with, so a group that has changed since
	// leaves deploys nothing can deploy to or supersede. They stay in Deploys
	// because they are real history; a reader deciding whether the application
	// is healthy should skip them.
	InvalidCombinations []map[string]string `json:"invalidCombinations,omitempty" doc:"Deploy targets these deploys used that the dimension group no longer permits"`
}

// DeploymentsOverviewResponseModel represents the response for the deployments overview endpoint
type DeploymentsOverviewResponseModel struct {
	Deployments []DeploymentOverviewItemResponseModel `json:"deployments"`
}
