package repository

import (
	"context"
	"launchbay/ent"
	"launchbay/ent/satellite"
	"launchbay/ent/satellitejob"
	"launchbay/internal/secretref"
	"strings"
	"time"

	"github.com/google/uuid"
)

// SatelliteJobRepository defines the interface for satellite job data access
type SatelliteJobRepository interface {
	Create(ctx context.Context, satelliteID, deployID, organizationID int) (*ent.SatelliteJob, error)
	CreateForExternalStep(ctx context.Context, satelliteID, deployID, deployStepID, organizationID int, jobType string, jobConfig map[string]interface{}, secretTokens map[string]secretref.TokenRef) (*ent.SatelliteJob, error)
	GetByPublicID(ctx context.Context, publicID uuid.UUID, organizationID int) (*ent.SatelliteJob, error)
	GetByDeployID(ctx context.Context, deployID, organizationID int) (*ent.SatelliteJob, error)
	GetByDeployStepID(ctx context.Context, deployStepID int) (*ent.SatelliteJob, error)
	GetAllBySatelliteID(ctx context.Context, satelliteID, organizationID int) ([]*ent.SatelliteJob, error)
	GetAllBySatellitePublicIDWithEdges(ctx context.Context, satellitePublicID uuid.UUID, organizationID int) ([]*ent.SatelliteJob, error)
	GetAllByOrganizationID(ctx context.Context, organizationID int) ([]*ent.SatelliteJob, error)
	GetRunningByDeployID(ctx context.Context, deployID int) ([]*ent.SatelliteJob, error)
	UpdateStatus(ctx context.Context, publicID uuid.UUID, status string, organizationID int) (*ent.SatelliteJob, error)
	UpdateStarted(ctx context.Context, publicID uuid.UUID, organizationID int) (*ent.SatelliteJob, error)
	UpdateCompleted(ctx context.Context, publicID uuid.UUID, organizationID int) (*ent.SatelliteJob, error)
	UpdateResult(ctx context.Context, publicID uuid.UUID, status string, output []string, errorMsg string, organizationID int) (*ent.SatelliteJob, error)
	MarkAsCancelled(ctx context.Context, jobID int) (*ent.SatelliteJob, error)
}

// satelliteJobRepository implements SatelliteJobRepository
type satelliteJobRepository struct {
	client *ent.Client
}

// NewSatelliteJobRepository creates a new satellite job repository
func NewSatelliteJobRepository(client *ent.Client) SatelliteJobRepository {
	return &satelliteJobRepository{
		client: client,
	}
}

// Create creates a new satellite job
func (r *satelliteJobRepository) Create(ctx context.Context, satelliteID, deployID, organizationID int) (*ent.SatelliteJob, error) {
	return r.client.SatelliteJob.Create().
		SetSatelliteID(satelliteID).
		SetDeployID(deployID).
		SetOrganizationID(organizationID).
		SetStatus("pending").
		Save(ctx)
}

// GetByPublicID retrieves a satellite job by its public ID within an organization
func (r *satelliteJobRepository) GetByPublicID(ctx context.Context, publicID uuid.UUID, organizationID int) (*ent.SatelliteJob, error) {
	return r.client.SatelliteJob.Query().
		Where(
			satellitejob.PublicID(publicID),
			satellitejob.OrganizationID(organizationID),
		).
		Only(ctx)
}

// GetByDeployID retrieves a satellite job by deploy ID within an organization
func (r *satelliteJobRepository) GetByDeployID(ctx context.Context, deployID, organizationID int) (*ent.SatelliteJob, error) {
	return r.client.SatelliteJob.Query().
		Where(
			satellitejob.DeployID(deployID),
			satellitejob.OrganizationID(organizationID),
		).
		Only(ctx)
}

// GetByDeployStepID retrieves the most recent satellite job for a deploy step
func (r *satelliteJobRepository) GetByDeployStepID(ctx context.Context, deployStepID int) (*ent.SatelliteJob, error) {
	return r.client.SatelliteJob.Query().
		Where(satellitejob.DeployStepID(deployStepID)).
		WithSatellite(). // Load satellite edge for liveness checking
		Order(ent.Desc(satellitejob.FieldID)).
		First(ctx)
}

// GetAllBySatelliteID retrieves all satellite jobs for a specific satellite
func (r *satelliteJobRepository) GetAllBySatelliteID(ctx context.Context, satelliteID, organizationID int) ([]*ent.SatelliteJob, error) {
	return r.client.SatelliteJob.Query().
		Where(
			satellitejob.SatelliteID(satelliteID),
			satellitejob.OrganizationID(organizationID),
		).
		All(ctx)
}

// GetAllBySatellitePublicIDWithEdges retrieves all satellite jobs for a specific satellite by public ID with deploy and deploy_step edges loaded
func (r *satelliteJobRepository) GetAllBySatellitePublicIDWithEdges(ctx context.Context, satellitePublicID uuid.UUID, organizationID int) ([]*ent.SatelliteJob, error) {
	return r.client.SatelliteJob.Query().
		Where(
			satellitejob.HasSatelliteWith(
				satellite.PublicID(satellitePublicID),
			),
			satellitejob.OrganizationID(organizationID),
		).
		WithDeploy().
		WithDeployStep().
		Order(ent.Desc(satellitejob.FieldAssignedAt)).
		All(ctx)
}

// GetAllByOrganizationID retrieves all satellite jobs for a specific organization
func (r *satelliteJobRepository) GetAllByOrganizationID(ctx context.Context, organizationID int) ([]*ent.SatelliteJob, error) {
	return r.client.SatelliteJob.Query().
		Where(satellitejob.OrganizationID(organizationID)).
		All(ctx)
}

// UpdateStatus updates a satellite job's status
func (r *satelliteJobRepository) UpdateStatus(ctx context.Context, publicID uuid.UUID, status string, organizationID int) (*ent.SatelliteJob, error) {
	job, err := r.GetByPublicID(ctx, publicID, organizationID)
	if err != nil {
		return nil, err
	}

	return job.Update().
		SetStatus(status).
		Save(ctx)
}

// UpdateStarted marks a satellite job as started
func (r *satelliteJobRepository) UpdateStarted(ctx context.Context, publicID uuid.UUID, organizationID int) (*ent.SatelliteJob, error) {
	job, err := r.GetByPublicID(ctx, publicID, organizationID)
	if err != nil {
		return nil, err
	}

	return job.Update().
		SetStatus("running").
		SetStartedAt(time.Now()).
		Save(ctx)
}

// UpdateCompleted marks a satellite job as completed
func (r *satelliteJobRepository) UpdateCompleted(ctx context.Context, publicID uuid.UUID, organizationID int) (*ent.SatelliteJob, error) {
	job, err := r.GetByPublicID(ctx, publicID, organizationID)
	if err != nil {
		return nil, err
	}

	return job.Update().
		SetStatus("completed").
		SetCompletedAt(time.Now()).
		Save(ctx)
}

// JobTokenLifetime bounds how long after dispatch a satellite may still fetch a
// job's secret values. Satellites fetch on receipt, so this only needs to cover a
// slow pickup; the job's own status closes the window earlier when it ends.
const JobTokenLifetime = 15 * time.Minute

// CreateForExternalStep creates a new satellite job for external step execution
func (r *satelliteJobRepository) CreateForExternalStep(ctx context.Context, satelliteID, deployID, deployStepID, organizationID int, jobType string, jobConfig map[string]interface{}, secretTokens map[string]secretref.TokenRef) (*ent.SatelliteJob, error) {
	create := r.client.SatelliteJob.Create().
		SetSatelliteID(satelliteID).
		SetDeployID(deployID).
		SetDeployStepID(deployStepID).
		SetOrganizationID(organizationID).
		SetStatus("pending").
		SetJobType(jobType).
		SetJobConfig(jobConfig).
		SetSecretTokens(secretTokens)

	// A job token exists only for a job that has something to fetch with it.
	if len(secretTokens) > 0 {
		create = create.
			SetJobToken(uuid.New()).
			SetJobTokenExpiresAt(time.Now().Add(JobTokenLifetime))
	}
	return create.Save(ctx)
}

// UpdateResult updates a satellite job with execution results
func (r *satelliteJobRepository) UpdateResult(ctx context.Context, publicID uuid.UUID, status string, output []string, errorMsg string, organizationID int) (*ent.SatelliteJob, error) {
	job, err := r.GetByPublicID(ctx, publicID, organizationID)
	if err != nil {
		return nil, err
	}

	// A finished job needs no credential. Clearing it here is belt and braces
	// over the status check the pull endpoint makes.
	update := job.Update().
		SetStatus(status).
		SetCompletedAt(time.Now()).
		ClearJobToken().
		ClearJobTokenExpiresAt()

	if len(output) > 0 {
		update = update.SetResultOutput(strings.Join(output, "\n"))
	}

	if errorMsg != "" {
		update = update.SetResultError(errorMsg)
	}

	return update.Save(ctx)
}

// GetRunningByDeployID retrieves all running or pending satellite jobs for a specific deploy
func (r *satelliteJobRepository) GetRunningByDeployID(ctx context.Context, deployID int) ([]*ent.SatelliteJob, error) {
	return r.client.SatelliteJob.Query().
		Where(
			satellitejob.DeployID(deployID),
			satellitejob.StatusIn("pending", "running"),
		).
		WithSatellite(). // Load satellite edge for NATS targeting
		All(ctx)
}

// MarkAsCancelled marks a satellite job as cancelled
func (r *satelliteJobRepository) MarkAsCancelled(ctx context.Context, jobID int) (*ent.SatelliteJob, error) {
	return r.client.SatelliteJob.UpdateOneID(jobID).
		SetStatus("cancelled").
		SetCompletedAt(time.Now()).
		Save(ctx)
}
