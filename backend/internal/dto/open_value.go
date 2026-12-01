package dto

import (
	"time"

	"github.com/google/uuid"
)

// OpenValueStatus is whether an open value is active or retired.
type OpenValueStatus string

const (
	OpenValueStatusActive  OpenValueStatus = "active"
	OpenValueStatusRetired OpenValueStatus = "retired"
)

// OpenValueDeployResponseModel is the most recent deploy to an open value.
type OpenValueDeployResponseModel struct {
	ID        uuid.UUID         `json:"id"`
	VersionID uuid.UUID         `json:"version_id"`
	Version   string            `json:"version"`
	Status    DeployStatus      `json:"status" enum:"pending,accepted,running,success,failure,cancelling,cancelled"`
	Targets   map[string]string `json:"targets" doc:"The deploy target it went to"`
	Started   time.Time         `json:"started"`
	Finished  *time.Time        `json:"finished,omitempty"`
}

// OpenValueCurrentVersionResponseModel is the version live on one deploy
// target carrying an open value.
type OpenValueCurrentVersionResponseModel struct {
	Targets   map[string]string `json:"targets" doc:"The deploy target the version is live on"`
	VersionID uuid.UUID         `json:"version_id"`
	Version   string            `json:"version"`
	DeployID  uuid.UUID         `json:"deploy_id" doc:"The deploy that put it there"`
	Since     time.Time         `json:"since"`
}

// OpenValueListResponseModel is one value of an open dimension that has been
// deployed to for the application.
type OpenValueListResponseModel struct {
	ID        uuid.UUID       `json:"id"`
	Dimension string          `json:"dimension" doc:"The open dimension this is a value of"`
	Value     string          `json:"value"`
	Status    OpenValueStatus `json:"status" enum:"active,retired" doc:"Active until retired; deploying to a retired value makes it active again"`
	CreatedAt time.Time       `json:"created_at" doc:"When the first deploy to the value was created"`
	UpdatedAt time.Time       `json:"updated_at" doc:"When the value was last retired or made active again"`
	// CurrentVersions has one entry per deploy target carrying the value
	// that has a version live, which is none for a retired value.
	CurrentVersions []OpenValueCurrentVersionResponseModel `json:"current_versions" doc:"The version live on each deploy target carrying the value. Empty for a retired value, and for one nothing has yet been deployed to successfully."`
	LastDeploy      *OpenValueDeployResponseModel          `json:"last_deploy,omitempty" doc:"The most recent deploy to the value, whatever its outcome"`
}

// OpenValueDetailResponseModel is one open value, as retiring it returns it.
// It has the list model's fields, so either converts to the other.
type OpenValueDetailResponseModel struct {
	ID              uuid.UUID                              `json:"id"`
	Dimension       string                                 `json:"dimension" doc:"The open dimension this is a value of"`
	Value           string                                 `json:"value"`
	Status          OpenValueStatus                        `json:"status" enum:"active,retired" doc:"Active until retired; deploying to a retired value makes it active again"`
	CreatedAt       time.Time                              `json:"created_at" doc:"When the first deploy to the value was created"`
	UpdatedAt       time.Time                              `json:"updated_at" doc:"When the value was last retired or made active again"`
	CurrentVersions []OpenValueCurrentVersionResponseModel `json:"current_versions" doc:"The version live on each deploy target carrying the value. Empty for a retired value, and for one nothing has yet been deployed to successfully."`
	LastDeploy      *OpenValueDeployResponseModel          `json:"last_deploy,omitempty" doc:"The most recent deploy to the value, whatever its outcome"`
}
