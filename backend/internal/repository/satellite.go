package repository

import (
	"context"
	"launchbay/ent"
	"launchbay/ent/satellite"
	"time"

	"github.com/google/uuid"
)

// SatelliteRepository defines the interface for satellite data access
type SatelliteRepository interface {
	GetAllByOrganizationID(ctx context.Context, organizationID int) ([]*ent.Satellite, error)
	GetAllByOrganizationIDWithJobs(ctx context.Context, organizationID int, activeOnly bool) ([]*ent.Satellite, error)
	GetAllActiveByOrganizationID(ctx context.Context, organizationID int) ([]*ent.Satellite, error)
	GetByPublicID(ctx context.Context, publicID uuid.UUID, organizationID int) (*ent.Satellite, error)
	GetByNameAndOrganizationID(ctx context.Context, name string, organizationID int) (*ent.Satellite, error)
	Create(ctx context.Context, name string, organizationID int, targets map[string][]string, capabilities []string) (*ent.Satellite, error)
	UpdateActiveStatus(ctx context.Context, publicID uuid.UUID, isActive bool, organizationID int) (*ent.Satellite, error)
	UpdateActiveStatusAndInstance(ctx context.Context, publicID uuid.UUID, isActive bool, instanceID *int, organizationID int) (*ent.Satellite, error)
	UpdateLastSeenAndTargets(ctx context.Context, publicID uuid.UUID, organizationID int, targets map[string][]string) (*ent.Satellite, error)
	UpdateLastSeenTargetsAndCapabilities(ctx context.Context, publicID uuid.UUID, organizationID int, targets map[string][]string, capabilities []string) (*ent.Satellite, error)
	DeactivateStaleSatellites(ctx context.Context, cutoffTime time.Time) (int, error)
	Delete(ctx context.Context, publicID uuid.UUID, organizationID int) error
}

// satelliteRepository implements SatelliteRepository
type satelliteRepository struct {
	client *ent.Client
}

// NewSatelliteRepository creates a new satellite repository
func NewSatelliteRepository(client *ent.Client) SatelliteRepository {
	return &satelliteRepository{
		client: client,
	}
}

// GetAllByOrganizationID retrieves all satellites for a specific organization
func (r *satelliteRepository) GetAllByOrganizationID(ctx context.Context, organizationID int) ([]*ent.Satellite, error) {
	return r.client.Satellite.Query().
		Where(satellite.OrganizationID(organizationID)).
		All(ctx)
}

// GetAllByOrganizationIDWithJobs retrieves all satellites for a specific organization with their jobs eager-loaded
// If activeOnly is true, only returns satellites with is_active = true
func (r *satelliteRepository) GetAllByOrganizationIDWithJobs(ctx context.Context, organizationID int, activeOnly bool) ([]*ent.Satellite, error) {
	query := r.client.Satellite.Query().
		Where(satellite.OrganizationID(organizationID))

	// Add active filter if requested
	if activeOnly {
		query = query.Where(satellite.IsActive(true))
	}

	return query.
		WithJobs(func(q *ent.SatelliteJobQuery) {
			q.WithDeploy().WithDeployStep()
		}).
		All(ctx)
}

// GetAllByOrganizationID retrieves all satellites for a specific organization
func (r *satelliteRepository) GetAllActiveByOrganizationID(ctx context.Context, organizationID int) ([]*ent.Satellite, error) {
	return r.client.Satellite.Query().
		Where(satellite.OrganizationID(organizationID)).
		Where(satellite.IsActive(true)).
		All(ctx)
}

// GetByPublicID retrieves a satellite by its public ID within an organization
func (r *satelliteRepository) GetByPublicID(ctx context.Context, publicID uuid.UUID, organizationID int) (*ent.Satellite, error) {
	return r.client.Satellite.Query().
		Where(
			satellite.PublicID(publicID),
			satellite.OrganizationID(organizationID),
		).
		Only(ctx)
}

// GetByNameAndOrganizationID retrieves a satellite by name within an organization
func (r *satelliteRepository) GetByNameAndOrganizationID(ctx context.Context, name string, organizationID int) (*ent.Satellite, error) {
	return r.client.Satellite.Query().
		Where(
			satellite.Name(name),
			satellite.OrganizationID(organizationID),
		).
		Only(ctx)
}

// Create creates a new satellite
func (r *satelliteRepository) Create(ctx context.Context, name string, organizationID int, targets map[string][]string, capabilities []string) (*ent.Satellite, error) {
	now := time.Now()
	builder := r.client.Satellite.Create().
		SetName(name).
		SetOrganizationID(organizationID).
		SetFirstSeen(now).
		SetLastSeen(now)

	if targets != nil && len(targets) > 0 {
		builder = builder.SetTargets(targets)
	}

	if capabilities != nil && len(capabilities) > 0 {
		builder = builder.SetCapabilities(capabilities)
	}

	return builder.Save(ctx)
}

// UpdateActiveStatus updates a satellite's active status
func (r *satelliteRepository) UpdateActiveStatus(ctx context.Context, publicID uuid.UUID, isActive bool, organizationID int) (*ent.Satellite, error) {
	satellite, err := r.GetByPublicID(ctx, publicID, organizationID)
	if err != nil {
		return nil, err
	}

	return satellite.Update().
		SetIsActive(isActive).
		Save(ctx)
}

// UpdateActiveStatusAndInstance updates a satellite's active status and instance association
func (r *satelliteRepository) UpdateActiveStatusAndInstance(ctx context.Context, publicID uuid.UUID, isActive bool, instanceID *int, organizationID int) (*ent.Satellite, error) {
	satellite, err := r.GetByPublicID(ctx, publicID, organizationID)
	if err != nil {
		return nil, err
	}

	builder := satellite.Update().
		SetIsActive(isActive)

	if instanceID != nil {
		builder = builder.SetInstanceID(*instanceID)
	} else {
		builder = builder.ClearInstance()
	}

	return builder.Save(ctx)
}

// UpdateLastSeenAndTargets updates a satellite's last_seen timestamp and targets
func (r *satelliteRepository) UpdateLastSeenAndTargets(ctx context.Context, publicID uuid.UUID, organizationID int, targets map[string][]string) (*ent.Satellite, error) {
	satellite, err := r.GetByPublicID(ctx, publicID, organizationID)
	if err != nil {
		return nil, err
	}

	builder := satellite.Update().
		SetLastSeen(time.Now())

	if targets != nil && len(targets) > 0 {
		builder = builder.SetTargets(targets)
	}

	return builder.Save(ctx)
}

// UpdateLastSeenTargetsAndCapabilities updates a satellite's last_seen timestamp, targets, and capabilities
func (r *satelliteRepository) UpdateLastSeenTargetsAndCapabilities(ctx context.Context, publicID uuid.UUID, organizationID int, targets map[string][]string, capabilities []string) (*ent.Satellite, error) {
	satellite, err := r.GetByPublicID(ctx, publicID, organizationID)
	if err != nil {
		return nil, err
	}

	builder := satellite.Update().
		SetLastSeen(time.Now())

	if targets != nil && len(targets) > 0 {
		builder = builder.SetTargets(targets)
	}

	if capabilities != nil && len(capabilities) > 0 {
		builder = builder.SetCapabilities(capabilities)
	}

	return builder.Save(ctx)
}

// DeactivateStaleSatellites marks satellites as inactive if they are active but haven't been seen since cutoffTime
// Returns the number of satellites deactivated
func (r *satelliteRepository) DeactivateStaleSatellites(ctx context.Context, cutoffTime time.Time) (int, error) {
	count, err := r.client.Satellite.Update().
		Where(
			satellite.IsActive(true),
			satellite.LastSeenLT(cutoffTime),
		).
		SetIsActive(false).
		ClearInstance().
		Save(ctx)

	if err != nil {
		return 0, err
	}

	return count, nil
}

// Delete deletes a satellite within an organization
func (r *satelliteRepository) Delete(ctx context.Context, publicID uuid.UUID, organizationID int) error {
	satellite, err := r.GetByPublicID(ctx, publicID, organizationID)
	if err != nil {
		return err
	}

	return r.client.Satellite.DeleteOne(satellite).Exec(ctx)
}
