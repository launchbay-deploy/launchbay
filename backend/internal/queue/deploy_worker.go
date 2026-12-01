package queue

import (
	"context"
	"fmt"
	"launchbay/ent"
	"launchbay/internal/logic"
	"launchbay/internal/repository"
	"launchbay/internal/satellitemsg"
	"log/slog"

	"github.com/google/uuid"
	"github.com/riverqueue/river"
)

// DeployWorker processes deploy jobs from the River queue
// NOTE: This worker is currently not used in the deploy flow. The deployment process
// uses InitializeDeployWorker instead, which directly transitions from "pending" to "running".
// This worker is kept for backwards compatibility and testing purposes.
type DeployWorker struct {
	river.WorkerDefaults[DeployJobArgs]
	deployRepo    repository.DeployRepository
	satelliteRepo repository.SatelliteRepository
}

// NewDeployWorker creates a new deploy worker
func NewDeployWorker(deployRepo repository.DeployRepository, satelliteRepo repository.SatelliteRepository) *DeployWorker {
	return &DeployWorker{
		deployRepo:    deployRepo,
		satelliteRepo: satelliteRepo,
	}
}

// Work processes a deploy job
func (w *DeployWorker) Work(ctx context.Context, job *river.Job[DeployJobArgs]) error {
	slog.Info("Processing deploy job",
		"job_id", job.ID,
		"organization_id", job.Args.OrganizationID,
		"deploy_id", job.Args.DeployID,
		"attempt", job.Attempt,
	)

	// Parse the deploy ID
	deployID, err := uuid.Parse(job.Args.DeployID)
	if err != nil {
		return fmt.Errorf("failed to parse deploy ID: %w", err)
	}

	// Look up the deploy from the database
	deploy, err := w.deployRepo.GetByPublicIDOnly(ctx, deployID)
	if err != nil {
		return fmt.Errorf("failed to get deploy from database: %w", err)
	}

	// NOTE: Previously this worker updated deploy status to "processing", but that status
	// has been removed. The deploy flow now goes directly from "pending" to "running"
	// when the first step executes.

	// Log the deploy details
	finishedStatus := "<not finished>"
	if !deploy.Finished.IsZero() {
		finishedStatus = deploy.Finished.String()
	}

	slog.Info("Processing deploy",
		"deploy_id", deploy.PublicID,
		"status", deploy.Status.String(),
		"targets", deploy.Targets,
		"started", deploy.Started,
		"finished", finishedStatus,
	)

	// Query the application to get the organization ID
	app, err := deploy.QueryApplication().Only(ctx)
	if err != nil {
		return fmt.Errorf("failed to get application for deploy: %w", err)
	}

	// Query the application group to get the organization ID
	appGroup, err := app.QueryApplicationgroup().Only(ctx)
	if err != nil {
		return fmt.Errorf("failed to get application group: %w", err)
	}

	orgID := appGroup.OrganizationID

	// Get all satellites for this organization
	allSatellites, err := w.satelliteRepo.GetAllByOrganizationID(ctx, orgID)
	if err != nil {
		return fmt.Errorf("failed to get satellites: %w", err)
	}

	// Filter to active satellites
	var activeSatellites []*ent.Satellite
	for _, satellite := range allSatellites {
		if satellite.IsActive {
			activeSatellites = append(activeSatellites, satellite)
		}
	}

	slog.Info("Found active satellites", "count", len(activeSatellites), "total_satellites", len(allSatellites))

	if len(activeSatellites) == 0 {
		return fmt.Errorf("no active satellites found for organization")
	}

	// Find satellites that match the deploy targets
	matchingSatellite := w.findMatchingSatellite(activeSatellites, deploy.Targets)
	if matchingSatellite == nil {
		return fmt.Errorf("no satellites match the deploy targets: %v", deploy.Targets)
	}

	slog.Info("Found matching satellite for deploy",
		"satellite_id", matchingSatellite.PublicID,
		"satellite_name", matchingSatellite.Name,
		"satellite_targets", matchingSatellite.Targets,
		"deploy_targets", deploy.Targets,
	)

	// Create a SimpleDeployJobMessage for the satellite
	deployJobMsg := &satellitemsg.SimpleDeployJobMessage{
		BaseMessage: satellitemsg.BaseMessage{Type: satellitemsg.TypeSimpleDeployJob},
		DeployID:    deploy.PublicID.String(),
	}

	slog.Info("Broadcasting deploy job to satellite",
		"deploy_id", deployJobMsg.DeployID,
		"satellite_id", matchingSatellite.PublicID.String(),
	)

	// Marshal the message to JSON
	messageJSON, err := satellitemsg.MarshalMessage(deployJobMsg)
	if err != nil {
		return fmt.Errorf("failed to marshal deploy job message: %w", err)
	}

	// Send the JSON string and satellite ID via NATS broadcast
	// Note: This still uses NATS for satellite communication
	if err := PublishBroadcastToSatellite(ctx, matchingSatellite.PublicID.String(), string(messageJSON)); err != nil {
		return fmt.Errorf("failed to broadcast deploy job: %w", err)
	}

	slog.Info("Deploy assignment broadcast sent successfully",
		"job_id", job.ID,
		"deploy_id", deploy.PublicID,
	)

	// Return nil to mark job as completed successfully
	return nil
}

// findMatchingSatellite finds a satellite that can handle the given deploy targets
// Returns nil if no suitable satellite is found
func (w *DeployWorker) findMatchingSatellite(satellites []*ent.Satellite, deployTargets map[string]string) *ent.Satellite {
	for _, satellite := range satellites {
		if logic.SatelliteMatchesDeployTarget(satellite.Targets, deployTargets) {
			return satellite
		}
	}
	return nil
}
