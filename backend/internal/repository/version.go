package repository

import (
	"context"
	"launchbay/ent"
	"launchbay/ent/application"
	"launchbay/ent/rollout"
	"launchbay/ent/rollouttarget"
	"launchbay/ent/version"

	"github.com/google/uuid"
)

// VersionQueryParams defines filtering and pagination options for version queries
type VersionQueryParams struct {
	IncludeDrafts bool
	VersionFilter string // Filter versions matching this prefix (e.g., "1.1" matches "1.1.0", "1.1.1")
	Limit         int
	Offset        int
}

// VersionRepository defines the interface for version data access
type VersionRepository interface {
	GetAllByApplicationID(ctx context.Context, applicationID int, includeDrafts bool) ([]*ent.Version, error)
	GetAllByApplicationIDPaginated(ctx context.Context, applicationID int, params VersionQueryParams) ([]*ent.Version, int, error)
	GetByPublicID(ctx context.Context, publicID uuid.UUID, applicationID int) (*ent.Version, error)
	GetByVersion(ctx context.Context, versionStr string, applicationID int) (*ent.Version, error)
	GetByPublicIDWithEdges(ctx context.Context, publicID uuid.UUID) (*ent.Version, error)
	Create(ctx context.Context, version string, draft bool, metadata map[string]interface{}, applicationID int) (*ent.Version, error)
	Update(ctx context.Context, publicID uuid.UUID, version *string, metadata map[string]interface{}, applicationID int) (*ent.Version, error)
	Publish(ctx context.Context, publicID uuid.UUID, applicationID int) (*ent.Version, error)
	Delete(ctx context.Context, publicID uuid.UUID, applicationID int) error
}

// versionRepository implements VersionRepository
type versionRepository struct {
	client *ent.Client
}

// NewVersionRepository creates a new version repository
func NewVersionRepository(client *ent.Client) VersionRepository {
	return &versionRepository{
		client: client,
	}
}

// GetAllByApplicationID retrieves all versions for a specific application
func (r *versionRepository) GetAllByApplicationID(ctx context.Context, applicationID int, includeDrafts bool) ([]*ent.Version, error) {
	query := r.client.Version.Query().
		Where(version.HasApplicationWith(application.ID(applicationID)))

	if !includeDrafts {
		query = query.Where(version.Draft(false))
	}

	return query.Order(ent.Desc(version.FieldCreatedAt)).All(ctx)
}

// GetAllByApplicationIDPaginated retrieves versions for an application with pagination and filtering
// Returns the versions, total count, and any error
func (r *versionRepository) GetAllByApplicationIDPaginated(ctx context.Context, applicationID int, params VersionQueryParams) ([]*ent.Version, int, error) {
	// Build base query with filters
	baseQuery := r.client.Version.Query().
		Where(version.HasApplicationWith(application.ID(applicationID)))

	if !params.IncludeDrafts {
		baseQuery = baseQuery.Where(version.Draft(false))
	}

	// Apply version filter if provided (prefix match)
	if params.VersionFilter != "" {
		baseQuery = baseQuery.Where(version.VersionHasPrefix(params.VersionFilter))
	}

	// Clone query for count (before pagination)
	countQuery := baseQuery.Clone()
	total, err := countQuery.Count(ctx)
	if err != nil {
		return nil, 0, err
	}

	// Apply pagination and ordering
	versions, err := baseQuery.
		Order(ent.Desc(version.FieldCreatedAt)).
		Limit(params.Limit).
		Offset(params.Offset).
		All(ctx)
	if err != nil {
		return nil, 0, err
	}

	return versions, total, nil
}

// GetByPublicID retrieves a version by its public ID within an application
func (r *versionRepository) GetByPublicID(ctx context.Context, publicID uuid.UUID, applicationID int) (*ent.Version, error) {
	return r.client.Version.Query().
		Where(
			version.PublicID(publicID),
			version.HasApplicationWith(application.ID(applicationID)),
		).
		Only(ctx)
}

// GetByVersion retrieves a version by its version string within an
// application. The string is unique per application, drafts included.
func (r *versionRepository) GetByVersion(ctx context.Context, versionStr string, applicationID int) (*ent.Version, error) {
	return r.client.Version.Query().
		Where(
			version.Version(versionStr),
			version.HasApplicationWith(application.ID(applicationID)),
		).
		Only(ctx)
}

// GetByPublicIDWithEdges retrieves a version by its public ID with all parent edges loaded
func (r *versionRepository) GetByPublicIDWithEdges(ctx context.Context, publicID uuid.UUID) (*ent.Version, error) {
	return r.client.Version.Query().
		Where(version.PublicID(publicID)).
		WithApplication(func(q *ent.ApplicationQuery) {
			q.WithApplicationgroup(func(aq *ent.ApplicationGroupQuery) {
				aq.WithOrganization()
			})
		}).
		Only(ctx)
}

// Create creates a new version
func (r *versionRepository) Create(ctx context.Context, versionStr string, draft bool, metadata map[string]interface{}, applicationID int) (*ent.Version, error) {
	create := r.client.Version.Create().
		SetVersion(versionStr).
		SetDraft(draft).
		SetApplicationID(applicationID)

	if metadata != nil {
		create = create.SetMetadata(metadata)
	}

	return create.Save(ctx)
}

// Update updates a version within an application
func (r *versionRepository) Update(ctx context.Context, publicID uuid.UUID, versionStr *string, metadata map[string]interface{}, applicationID int) (*ent.Version, error) {
	ver, err := r.GetByPublicID(ctx, publicID, applicationID)
	if err != nil {
		return nil, err
	}

	update := ver.Update()

	if versionStr != nil {
		update = update.SetVersion(*versionStr)
	}

	if metadata != nil {
		update = update.SetMetadata(metadata)
	}

	return update.Save(ctx)
}

// Delete deletes a version within an application. It is refused with a
// *TargetLockedError while a rollout of the version has deploy targets it has
// not reached.
func (r *versionRepository) Delete(ctx context.Context, publicID uuid.UUID, applicationID int) error {
	_, err := inTx(ctx, r.client, false, func(tx *ent.Tx) (struct{}, error) {
		// The lock creating a rollout takes, so none of this version can be
		// created between the check and the delete.
		if _, err := tx.Application.Query().Where(application.ID(applicationID)).ForUpdate().OnlyID(ctx); err != nil {
			return struct{}{}, err
		}
		ver, err := tx.Version.Query().
			Where(version.PublicID(publicID), version.HasApplicationWith(application.ID(applicationID))).
			Only(ctx)
		if err != nil {
			return struct{}{}, err
		}
		// A rollout with deploy targets ahead of it still has this version
		// to deploy to them.
		locked, err := anyTargetLock(ctx, tx.RolloutTarget, applicationID,
			rollouttarget.HasRolloutWith(rollout.VersionID(ver.ID)))
		if err != nil {
			return struct{}{}, err
		}
		if locked != nil {
			return struct{}{}, locked
		}
		return struct{}{}, tx.Version.DeleteOne(ver).Exec(ctx)
	})
	return err
}

// Publish publishes a draft version (sets draft to false)
func (r *versionRepository) Publish(ctx context.Context, publicID uuid.UUID, applicationID int) (*ent.Version, error) {
	ver, err := r.GetByPublicID(ctx, publicID, applicationID)
	if err != nil {
		return nil, err
	}

	return ver.Update().
		SetDraft(false).
		Save(ctx)
}
