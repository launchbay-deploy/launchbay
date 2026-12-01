package dto

import (
	"time"

	"github.com/google/uuid"
)

// CurrentSatelliteJob represents a currently executing job on a satellite
type CurrentSatelliteJob struct {
	JobID     uuid.UUID `json:"job_id" doc:"Satellite job ID"`
	DeployID  uuid.UUID `json:"deploy_id" doc:"Deploy ID this job belongs to"`
	StepID    uuid.UUID `json:"step_id" doc:"Deploy step ID this job is executing"`
	JobType   string    `json:"job_type" doc:"Type of job (docker, kubernetespod, argoworkflow)"`
	Status    string    `json:"status" doc:"Job status (pending, running, completed, failed)"`
	StartedAt time.Time `json:"started_at" doc:"When the job started"`
}

// SatelliteListResponseModel represents the public-facing satellite data in list views
type SatelliteListResponseModel struct {
	ID           uuid.UUID            `json:"id"`
	Name         string               `json:"name" doc:"Satellite name"`
	IsActive     bool                 `json:"is_active" doc:"Whether the satellite is currently connected"`
	Capabilities []string             `json:"capabilities" doc:"Satellite capabilities (e.g., docker, kubernetespod, argoworkflow)"`
	Targets      map[string][]string  `json:"targets,omitempty" doc:"Target labels for this satellite (e.g., {'env': ['prod'], 'region': ['us-east']})"`
	FirstSeen    *time.Time           `json:"first_seen,omitempty" doc:"When the satellite first connected"`
	LastSeen     *time.Time           `json:"last_seen,omitempty" doc:"When the satellite was last seen (last heartbeat)"`
	CurrentJob   *CurrentSatelliteJob `json:"current_job,omitempty" doc:"Currently executing job, if any"`
}

// SatelliteJobListResponseModel represents a single satellite job in list views
type SatelliteJobListResponseModel struct {
	ID          uuid.UUID              `json:"id" doc:"Satellite job ID"`
	DeployID    uuid.UUID              `json:"deploy_id" doc:"Deploy ID this job belongs to"`
	StepID      uuid.UUID              `json:"step_id" doc:"Deploy step ID this job is executing"`
	JobType     string                 `json:"job_type" doc:"Type of job (docker, kubernetespod, argoworkflow)"`
	Status      string                 `json:"status" doc:"Job status (pending, running, completed, failed)"`
	AssignedAt  time.Time              `json:"assigned_at" doc:"When the job was assigned to the satellite"`
	StartedAt   *time.Time             `json:"started_at,omitempty" doc:"When the job started executing"`
	CompletedAt *time.Time             `json:"completed_at,omitempty" doc:"When the job completed"`
	JobConfig   map[string]interface{} `json:"job_config,omitempty" doc:"Job configuration (docker image, command, etc.)"`
}

// SatelliteTokenResponseModel represents a short-lived token for WebSocket authentication
type SatelliteTokenResponseModel struct {
	Token     uuid.UUID `json:"token" doc:"The token to use for WebSocket authentication"`
	ExpiresAt time.Time `json:"expires_at" doc:"When the token expires (typically 5 seconds after creation)"`
}
