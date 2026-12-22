package repository

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"launchbay/ent"
	"launchbay/ent/application"
	"launchbay/ent/applicationcurrentversion"
	"launchbay/ent/applicationgroup"
	"launchbay/ent/connectedapp"
	"launchbay/ent/deploy"
	"launchbay/ent/deploylog"
	"launchbay/ent/deploystep"
	"launchbay/ent/dimensiongroup"
	"launchbay/ent/logline"
	"launchbay/ent/openvalue"
	"launchbay/ent/rollouttarget"
	"launchbay/ent/satellitejob"
	"launchbay/ent/version"
	"launchbay/internal/logic"
	"launchbay/internal/secretref"
	"maps"
	"reflect"
	"time"

	"entgo.io/ent/dialect/sql"
	"github.com/google/uuid"
)

// DeployQueryParams defines filtering and pagination options for deploy queries
type DeployQueryParams struct {
	Status        string // Filter by status (optional)
	VersionFilter string // Filter deploys by version string prefix (optional)
	Limit         int
	Offset        int
}

// DeploySearchParams narrows a search of an organization's deploys. Every
// field left at its zero value is no restriction.
type DeploySearchParams struct {
	ApplicationID *int
	// Targets holds dimension values every deploy's target must have. Other
	// dimensions are not restricted.
	Targets       map[string]string
	Statuses      []string
	StartedAfter  *time.Time
	StartedBefore *time.Time
	Limit         int
	Offset        int
}

// DeployRepository defines the interface for deploy data access
type DeployRepository interface {
	SearchByOrganizationID(ctx context.Context, organizationID int, params DeploySearchParams) ([]*ent.Deploy, error)
	GetAllByVersionID(ctx context.Context, versionID int) ([]*ent.Deploy, error)
	GetAllByApplicationID(ctx context.Context, applicationID int) ([]*ent.Deploy, error)
	GetAllByApplicationIDPaginated(ctx context.Context, applicationID int, params DeployQueryParams) ([]*ent.Deploy, int, error)
	GetByPublicID(ctx context.Context, publicID uuid.UUID, applicationID int) (*ent.Deploy, error)
	GetByPublicIDOnly(ctx context.Context, publicID uuid.UUID) (*ent.Deploy, error)
	GetByIDWithSteps(ctx context.Context, id int) (*ent.Deploy, error)
	GetAllByOrganizationID(ctx context.Context, organizationID int) ([]*ent.Deploy, error)
	GetExecutingByApplicationID(ctx context.Context, applicationID int) ([]*ent.Deploy, error)
	GetLiveByApplicationID(ctx context.Context, applicationID int) ([]*ent.Deploy, error)
	GetTargetsByApplicationID(ctx context.Context, applicationID int) ([]map[string]string, error)
	GetFinishedTargetsByApplicationID(ctx context.Context, applicationID int) ([]map[string]string, error)
	DeleteFinishedByTargets(ctx context.Context, applicationID int, dimensionGroup *ent.DimensionGroup, targets []map[string]string) (int, error)
	// Create records a deploy, and makes each of openValues (the target's
	// values on open dimensions) an active open value of the application,
	// in the same transaction.
	//
	// rolloutTargetID is the rollout target the deploy is made for, or nil
	// for a deploy made on its own. The target is marked started in the same
	// transaction, so a rollout can never create a second deploy for it.
	Create(ctx context.Context, validatedGroup *ent.DimensionGroup, targets map[string]string, openValues map[string]string, variables map[string]any, secretReferences []secretref.DeployReference, versionID int, applicationID int, createdBy DeployCreatedBy, forced *ForcedDeploy, rolloutTargetID *int) (*ent.Deploy, error)
	Update(ctx context.Context, publicID uuid.UUID, status *string, finished *time.Time, applicationID int) (*ent.Deploy, error)
	Delete(ctx context.Context, publicID uuid.UUID, applicationID int) error
	SetCancelling(ctx context.Context, deployID int) (*ent.Deploy, error)
	SetCancelled(ctx context.Context, deployID int) (*ent.Deploy, error)
	// MarkSuccess marks a deploy successful and makes its version current on
	// its deploy target, in one transaction holding the application's row
	// lock. Retiring an open value takes the same lock, so it sees either a
	// live deploy or a finished one with its current version recorded, never
	// the moment in between.
	MarkSuccess(ctx context.Context, deployID int) (*ent.Deploy, error)
	// TargetLock returns the lock a rollout has on the application's deploy
	// target, as a *TargetLockedError, or nil when nothing has it locked.
	// except, when set, is a rollout target whose own lock does not count.
	TargetLock(ctx context.Context, applicationID int, targets map[string]string, except *int) (*TargetLockedError, error)
	// LockedTargets returns the rollout targets that lock one of the
	// application's deploy targets, each with its rollout, in the order the
	// rollouts were created and then the rollout's own.
	LockedTargets(ctx context.Context, applicationID int) ([]*ent.RolloutTarget, error)
	// TargetFreeze returns the deploy freeze covering the application's deploy
	// target, as a *TargetFrozenError, or nil when none does.
	TargetFreeze(ctx context.Context, applicationID int, targets map[string]string) (*TargetFrozenError, error)
	// DeployFreezes returns the application's deploy freezes, oldest first.
	DeployFreezes(ctx context.Context, applicationID int) ([]*ent.DeployFreeze, error)
	// OpenValuesOf returns every open value recorded for the application,
	// active or retired, by dimension.
	OpenValuesOf(ctx context.Context, applicationID int) (map[string][]string, error)
}

// LiveDeployStatuses are the statuses of a deploy that has not finished.
var LiveDeployStatuses = []deploy.Status{
	deploy.StatusPending, deploy.StatusAccepted, deploy.StatusRunning, deploy.StatusCancelling,
}

// ErrTargetBusy is returned when a deploy to the same target has not finished:
// it is in one of LiveDeployStatuses. Creating a deploy checks this again under the
// application's lock, so two deploys created at once cannot both pass, such as
// two that leave out a rotating dimension and are picked the same value.
var ErrTargetBusy = errors.New("another deploy to the same target is still in progress")

// ErrDimensionGroupChanged is returned when a write depends on deploy targets
// worked out from the application's dimension group, and the group changed in
// between: the application was reassigned, or the group edited.
var ErrDimensionGroupChanged = errors.New("the application's dimension group changed since its deploy targets were worked out")

func (r *deployRepository) TargetLock(ctx context.Context, applicationID int, targets map[string]string, except *int) (*TargetLockedError, error) {
	return targetLock(ctx, r.client.RolloutTarget, applicationID, targets, except)
}

func (r *deployRepository) LockedTargets(ctx context.Context, applicationID int) ([]*ent.RolloutTarget, error) {
	return r.client.RolloutTarget.Query().
		Where(lockedTargetsOf(applicationID)).
		WithRollout().
		Order(ent.Asc(rollouttarget.FieldRolloutID), ent.Asc(rollouttarget.FieldPosition)).
		All(ctx)
}

func (r *deployRepository) TargetFreeze(ctx context.Context, applicationID int, targets map[string]string) (*TargetFrozenError, error) {
	return targetFreeze(ctx, r.client.DeployFreeze, applicationID, targets)
}

func (r *deployRepository) DeployFreezes(ctx context.Context, applicationID int) ([]*ent.DeployFreeze, error) {
	return deployFreezesOf(ctx, r.client.DeployFreeze, applicationID)
}

// ErrRolloutTargetStarted is returned when a deploy is created for a rollout
// target that already had one created.
var ErrRolloutTargetStarted = errors.New("a deploy was already created for this rollout target")

// withRollout loads, with a deploy's rollout target, the rollout it is part of.
func withRollout(q *ent.RolloutTargetQuery) { q.WithRollout() }

// DeployCreatedBy is who started a deploy. The zero value is a deploy
// started with an API key.
type DeployCreatedBy struct {
	// UserID is the user who started it.
	UserID *int
	// ConnectedAppID is the public ID of the connected app the user started
	// it through, when it came in under a grant.
	ConnectedAppID *uuid.UUID
}

// ForcedDeploy is what a deploy forced past its deployment requirements
// records: why, which deployment rules it broke, and who forced it.
type ForcedDeploy struct {
	Reason          string
	DeploymentRules []string
	By              string
}

// deployRepository implements DeployRepository
type deployRepository struct {
	client *ent.Client
}

// NewDeployRepository creates a new deploy repository
func NewDeployRepository(client *ent.Client) DeployRepository {
	return &deployRepository{
		client: client,
	}
}

// GetAllByVersionID retrieves all deploys for a specific version
func (r *deployRepository) GetAllByVersionID(ctx context.Context, versionID int) ([]*ent.Deploy, error) {
	return r.client.Deploy.Query().
		Where(deploy.HasVersionWith(version.ID(versionID))).
		Order(ent.Desc(deploy.FieldStarted)).
		All(ctx)
}

// GetAllByApplicationID retrieves all deploys for a specific application
func (r *deployRepository) GetAllByApplicationID(ctx context.Context, applicationID int) ([]*ent.Deploy, error) {
	return r.client.Deploy.Query().
		Where(deploy.HasApplicationWith(application.ID(applicationID))).
		WithVersion().
		WithCreatedBy().
		WithConnectedApp().
		WithRolloutTarget(withRollout).
		Order(ent.Desc(deploy.FieldStarted)).
		All(ctx)
}

// GetAllByApplicationIDPaginated retrieves deploys for an application with pagination and filtering
// Returns the deploys, total count, and any error
func (r *deployRepository) GetAllByApplicationIDPaginated(ctx context.Context, applicationID int, params DeployQueryParams) ([]*ent.Deploy, int, error) {
	// Build base query with filters
	baseQuery := r.client.Deploy.Query().
		Where(deploy.HasApplicationWith(application.ID(applicationID)))

	// Apply status filter if provided
	if params.Status != "" {
		deployStatus := deploy.Status(params.Status)
		if err := deploy.StatusValidator(deployStatus); err == nil {
			baseQuery = baseQuery.Where(deploy.StatusEQ(deployStatus))
		}
	}

	// Apply version filter if provided (filter by version string prefix)
	if params.VersionFilter != "" {
		baseQuery = baseQuery.Where(
			deploy.HasVersionWith(version.VersionHasPrefix(params.VersionFilter)),
		)
	}

	// Clone query for count (before pagination)
	countQuery := baseQuery.Clone()
	total, err := countQuery.Count(ctx)
	if err != nil {
		return nil, 0, err
	}

	// Apply pagination, eager loading, and ordering
	deploys, err := baseQuery.
		WithVersion().
		WithCreatedBy().
		WithConnectedApp().
		WithRolloutTarget(withRollout).
		Order(ent.Desc(deploy.FieldStarted)).
		Limit(params.Limit).
		Offset(params.Offset).
		All(ctx)
	if err != nil {
		return nil, 0, err
	}

	return deploys, total, nil
}

// SearchByOrganizationID returns an organization's deploys matching params,
// newest first, with each one's application and application group, version
// and creator loaded.
func (r *deployRepository) SearchByOrganizationID(ctx context.Context, organizationID int, params DeploySearchParams) ([]*ent.Deploy, error) {
	query := r.client.Deploy.Query().
		Where(deploy.HasApplicationWith(application.HasApplicationgroupWith(applicationgroup.OrganizationID(organizationID))))

	if params.ApplicationID != nil {
		query = query.Where(deploy.HasApplicationWith(application.ID(*params.ApplicationID)))
	}
	if len(params.Statuses) > 0 {
		statuses := make([]deploy.Status, len(params.Statuses))
		for i, s := range params.Statuses {
			statuses[i] = deploy.Status(s)
		}
		query = query.Where(deploy.StatusIn(statuses...))
	}
	if params.StartedAfter != nil {
		query = query.Where(deploy.StartedGTE(*params.StartedAfter))
	}
	if params.StartedBefore != nil {
		query = query.Where(deploy.StartedLT(*params.StartedBefore))
	}
	if len(params.Targets) > 0 {
		// jsonb containment: the deploy's targets hold at least these
		// dimension values. The values travel as a query argument.
		contained, err := json.Marshal(params.Targets)
		if err != nil {
			return nil, fmt.Errorf("encode target filter: %w", err)
		}
		query = query.Where(func(s *sql.Selector) {
			s.Where(sql.P(func(b *sql.Builder) {
				b.Ident(s.C(deploy.FieldTargets)).WriteString(" @> ").Arg(string(contained)).WriteString("::jsonb")
			}))
		})
	}

	return query.
		WithApplication(func(aq *ent.ApplicationQuery) { aq.WithApplicationgroup() }).
		WithVersion().
		WithCreatedBy().
		WithConnectedApp().
		WithRolloutTarget(withRollout).
		Order(ent.Desc(deploy.FieldStarted), ent.Desc(deploy.FieldID)).
		Limit(params.Limit).
		Offset(params.Offset).
		All(ctx)
}

// GetByPublicID retrieves a deploy by its public ID within an application
func (r *deployRepository) GetByPublicID(ctx context.Context, publicID uuid.UUID, applicationID int) (*ent.Deploy, error) {
	return r.client.Deploy.Query().
		Where(
			deploy.PublicID(publicID),
			deploy.HasApplicationWith(application.ID(applicationID)),
		).
		WithVersion().
		WithCreatedBy().
		WithConnectedApp().
		WithRolloutTarget(withRollout).
		// Steps are part of the detail view: a deploy's progress is only
		// legible step by step. Ordered by index here; the service puts the
		// hooks themselves into execution order, which is not alphabetical.
		WithSteps(func(sq *ent.DeployStepQuery) {
			sq.Order(ent.Asc(deploystep.FieldStepIndex))
		}).
		Only(ctx)
}

// GetByPublicIDOnly retrieves a deploy by its public ID without version restriction
// Loads Application with Organization for access to organization ID
func (r *deployRepository) GetByPublicIDOnly(ctx context.Context, publicID uuid.UUID) (*ent.Deploy, error) {
	return r.client.Deploy.Query().
		Where(deploy.PublicID(publicID)).
		WithApplication(func(aq *ent.ApplicationQuery) {
			aq.WithApplicationgroup(func(agq *ent.ApplicationGroupQuery) {
				agq.WithOrganization()
			})
		}).
		Only(ctx)
}

// GetByIDWithSteps retrieves a deploy by its internal ID with all deploy steps loaded
func (r *deployRepository) GetByIDWithSteps(ctx context.Context, id int) (*ent.Deploy, error) {
	return r.client.Deploy.Query().
		Where(deploy.ID(id)).
		WithSteps().
		Only(ctx)
}

// GetAllByOrganizationID retrieves all deploys for a specific organization with related data
func (r *deployRepository) GetAllByOrganizationID(ctx context.Context, organizationID int) ([]*ent.Deploy, error) {
	return r.client.Deploy.Query().
		WithVersion(func(vq *ent.VersionQuery) {
			vq.WithApplication(func(aq *ent.ApplicationQuery) {
				aq.WithApplicationgroup()
			})
		}).
		WithApplication(func(aq *ent.ApplicationQuery) {
			aq.WithApplicationgroup()
			// The overview reports which of an application's deploy targets
			// its dimension group still permits, which needs the group.
			aq.WithDimensiongroup()
		}).
		Order(ent.Desc(deploy.FieldStarted)).
		All(ctx)
}

// GetExecutingByApplicationID retrieves all currently executing (pending or running) deploys for an application
// This is an efficient indexed query on application_id and status - no nested queries needed
func (r *deployRepository) GetExecutingByApplicationID(ctx context.Context, applicationID int) ([]*ent.Deploy, error) {
	return r.client.Deploy.Query().
		Where(
			deploy.HasApplicationWith(application.ID(applicationID)),
			deploy.Or(
				deploy.StatusEQ(deploy.StatusPending),
				deploy.StatusEQ(deploy.StatusRunning),
			),
		).
		WithVersion(). // Load version to get version string
		Order(ent.Desc(deploy.FieldStarted)).
		All(ctx)
}

// GetLiveByApplicationID returns the application's deploys that have not
// finished, newest first.
func (r *deployRepository) GetLiveByApplicationID(ctx context.Context, applicationID int) ([]*ent.Deploy, error) {
	return liveDeploysQuery(r.client.Deploy, applicationID).All(ctx)
}

// GetTargetsByApplicationID returns the deploy target of every one of the
// application's deploys, one entry per deploy, reading nothing else.
func (r *deployRepository) GetTargetsByApplicationID(ctx context.Context, applicationID int) ([]map[string]string, error) {
	deploys, err := r.client.Deploy.Query().
		Where(deploy.HasApplicationWith(application.ID(applicationID))).
		Select(deploy.FieldTargets).
		All(ctx)
	if err != nil {
		return nil, err
	}
	targets := make([]map[string]string, len(deploys))
	for i, dep := range deploys {
		targets[i] = dep.Targets
	}
	return targets, nil
}

// GetFinishedTargetsByApplicationID returns the deploy target of every one of
// the application's deploys that has finished, one entry per deploy.
func (r *deployRepository) GetFinishedTargetsByApplicationID(ctx context.Context, applicationID int) ([]map[string]string, error) {
	deploys, err := finishedDeploysQuery(r.client.Deploy, applicationID).
		Select(deploy.FieldTargets).
		All(ctx)
	if err != nil {
		return nil, err
	}
	targets := make([]map[string]string, len(deploys))
	for i, dep := range deploys {
		targets[i] = dep.Targets
	}
	return targets, nil
}

// DeleteFinishedByTargets permanently deletes the application's finished
// deploys to any of the targets, with everything each one owns: its steps,
// satellite jobs, deploy logs, log lines and current-version rows. Versions are
// not owned by a deploy and stay. It returns how many deploys it deleted.
//
// The targets were worked out from dimensionGroup as it was read. The delete
// holds the application's row lock and the group's, and is refused with
// ErrDimensionGroupChanged if the application has been reassigned or the
// group edited since, so it never deletes a deploy whose target has become
// valid again in the meantime.
func (r *deployRepository) DeleteFinishedByTargets(ctx context.Context, applicationID int, dimensionGroup *ent.DimensionGroup, targets []map[string]string) (int, error) {
	if len(targets) == 0 {
		return 0, nil
	}
	wanted := logic.NewCombinationSet(targets)

	tx, err := r.client.Tx(ctx)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()

	app, err := tx.Application.Query().Where(application.ID(applicationID)).ForUpdate().Only(ctx)
	if err != nil {
		return 0, err
	}
	if app.DimensionGroupID != dimensionGroup.ID {
		return 0, ErrDimensionGroupChanged
	}
	group, err := tx.DimensionGroup.Query().Where(dimensiongroup.ID(dimensionGroup.ID)).ForUpdate().Only(ctx)
	if err != nil {
		return 0, err
	}
	if !reflect.DeepEqual(group.Config, dimensionGroup.Config) {
		return 0, ErrDimensionGroupChanged
	}

	deploys, err := finishedDeploysQuery(tx.Deploy, applicationID).
		Select(deploy.FieldID, deploy.FieldTargets).
		All(ctx)
	if err != nil {
		return 0, err
	}
	var ids []int
	for _, dep := range deploys {
		if wanted.Contains(dep.Targets) {
			ids = append(ids, dep.ID)
		}
	}
	if len(ids) == 0 {
		return 0, nil
	}

	deleted, err := deleteDeploys(ctx, tx, ids)
	if err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return deleted, nil
}

// deleteDeploys permanently deletes the deploys with everything each one
// owns: its steps, satellite jobs, deploy logs, log lines and current-version
// rows. It returns how many deploys it deleted.
func deleteDeploys(ctx context.Context, tx *ent.Tx, ids []int) (int, error) {
	if len(ids) == 0 {
		return 0, nil
	}
	// None of a deploy's edges cascade, so what it owns goes first. Satellite jobs
	// and log lines also reference the deploy's steps, so they go before the
	// steps.
	if _, err := tx.LogLine.Delete().Where(logline.DeployIDIn(ids...)).Exec(ctx); err != nil {
		return 0, err
	}
	if _, err := tx.SatelliteJob.Delete().Where(satellitejob.DeployIDIn(ids...)).Exec(ctx); err != nil {
		return 0, err
	}
	if _, err := tx.DeployLog.Delete().Where(deploylog.DeployIDIn(ids...)).Exec(ctx); err != nil {
		return 0, err
	}
	if _, err := tx.ApplicationCurrentVersion.Delete().Where(applicationcurrentversion.CurrentDeployIDIn(ids...)).Exec(ctx); err != nil {
		return 0, err
	}
	if _, err := tx.DeployStep.Delete().Where(deploystep.HasDeployWith(deploy.IDIn(ids...))).Exec(ctx); err != nil {
		return 0, err
	}
	return tx.Deploy.Delete().Where(deploy.IDIn(ids...)).Exec(ctx)
}

func finishedDeploysQuery(client *ent.DeployClient, applicationID int) *ent.DeployQuery {
	return client.Query().
		Where(
			deploy.HasApplicationWith(application.ID(applicationID)),
			deploy.StatusNotIn(LiveDeployStatuses...),
		)
}

func liveDeploysQuery(client *ent.DeployClient, applicationID int) *ent.DeployQuery {
	return client.Query().
		Where(
			deploy.HasApplicationWith(application.ID(applicationID)),
			deploy.StatusIn(LiveDeployStatuses...),
		).
		WithVersion().
		Order(ent.Desc(deploy.FieldStarted))
}

// Create creates a new deploy.
//
// The targets were validated against validatedGroup. The insert holds the
// application's row lock, which reassigning its dimension group and changing
// a dimension's type also take, and is refused with ErrDimensionGroupChanged
// if the application has been reassigned or the group edited since. Without
// that, a deploy validated against the old group could land just after a
// reassign that found nothing live, or just after a dimension became open or
// fixed with its open values worked out without it.
func (r *deployRepository) Create(ctx context.Context, validatedGroup *ent.DimensionGroup, targets map[string]string, openValues map[string]string, variables map[string]any, secretReferences []secretref.DeployReference, versionID int, applicationID int, createdBy DeployCreatedBy, forced *ForcedDeploy, rolloutTargetID *int) (*ent.Deploy, error) {
	var connectedAppID *int
	if createdBy.ConnectedAppID != nil {
		id, err := r.client.ConnectedApp.Query().
			Where(connectedapp.PublicID(*createdBy.ConnectedAppID)).
			OnlyID(ctx)
		if err != nil {
			return nil, fmt.Errorf("find connected app %s: %w", *createdBy.ConnectedAppID, err)
		}
		connectedAppID = &id
	}

	tx, err := r.client.Tx(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	app, err := tx.Application.Query().Where(application.ID(applicationID)).ForUpdate().Only(ctx)
	if err != nil {
		return nil, err
	}
	if app.DimensionGroupID != validatedGroup.ID {
		return nil, ErrDimensionGroupChanged
	}
	group, err := tx.DimensionGroup.Query().Where(dimensiongroup.ID(validatedGroup.ID)).ForShare().Only(ctx)
	if err != nil {
		return nil, err
	}
	if !reflect.DeepEqual(group.Config, validatedGroup.Config) {
		return nil, ErrDimensionGroupChanged
	}
	live, err := tx.Deploy.Query().
		Where(
			deploy.HasApplicationWith(application.ID(applicationID)),
			deploy.StatusIn(LiveDeployStatuses...),
		).
		All(ctx)
	if err != nil {
		return nil, err
	}
	for _, d := range live {
		if maps.Equal(d.Targets, targets) {
			return nil, ErrTargetBusy
		}
	}
	// A deploy target a rollout has locked takes that rollout's deploy and no
	// other. Creating a rollout sets its locks under the lock held here.
	locked, err := targetLock(ctx, tx.RolloutTarget, applicationID, targets, rolloutTargetID)
	if err != nil {
		return nil, err
	}
	if locked != nil {
		return nil, locked
	}
	// Creating a deploy freeze takes the lock held here too.
	frozen, err := targetFreeze(ctx, tx.DeployFreeze, applicationID, targets)
	if err != nil {
		return nil, err
	}
	if frozen != nil {
		return nil, frozen
	}

	create := tx.Deploy.Create().
		SetTargets(targets).
		SetVariables(variables).
		SetSecretReferences(secretReferences).
		SetVersionID(versionID).
		SetApplicationID(applicationID)
	if createdBy.UserID != nil {
		create = create.SetCreatedByUserID(*createdBy.UserID)
	}
	if connectedAppID != nil {
		create = create.SetConnectedAppID(*connectedAppID)
	}
	if forced != nil {
		create = create.SetForcedReason(forced.Reason).SetForcedDeploymentRules(forced.DeploymentRules).SetForcedBy(forced.By)
	}

	if rolloutTargetID != nil {
		create = create.SetRolloutTargetID(*rolloutTargetID)
		// Only a target that has not been started takes a deploy: with the
		// unique rollout_target_id this is what keeps a rollout that is moved
		// on twice at once from deploying to one target twice.
		started, err := tx.RolloutTarget.Update().
			Where(rollouttarget.ID(*rolloutTargetID), rollouttarget.Started(false)).
			SetStarted(true).
			Save(ctx)
		if err != nil {
			return nil, err
		}
		if started == 0 {
			return nil, ErrRolloutTargetStarted
		}
	}

	dep, err := create.Save(ctx)
	if err != nil {
		return nil, err
	}
	// The application row is locked above, so no other deploy to it can
	// record the same value between the read and the write.
	if err := activateOpenValues(ctx, tx, app, openValues); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}

	// Reload with version relationship for consistent DTO conversion
	return r.GetByPublicID(ctx, dep.PublicID, applicationID)
}

// activateOpenValues makes each open value active for the application: a
// value not seen before is recorded, and one already recorded is kept and
// made active, whatever it was.
func activateOpenValues(ctx context.Context, tx *ent.Tx, app *ent.Application, openValues map[string]string) error {
	if len(openValues) == 0 {
		return nil
	}
	orgID, err := tx.Application.Query().
		Where(application.ID(app.ID)).
		QueryApplicationgroup().
		QueryOrganization().
		OnlyID(ctx)
	if err != nil {
		return fmt.Errorf("find the application's organization: %w", err)
	}
	for dimension, value := range openValues {
		existing, err := tx.OpenValue.Query().
			Where(
				openvalue.ApplicationID(app.ID),
				openvalue.Dimension(dimension),
				openvalue.Value(value),
			).
			Only(ctx)
		switch {
		case ent.IsNotFound(err):
			err = tx.OpenValue.Create().
				SetOrganizationID(orgID).
				SetApplicationID(app.ID).
				SetDimension(dimension).
				SetValue(value).
				Exec(ctx)
		case err == nil && existing.Status != openvalue.StatusActive:
			err = existing.Update().SetStatus(openvalue.StatusActive).Exec(ctx)
		}
		if err != nil {
			return fmt.Errorf("record open value %s=%s: %w", dimension, value, err)
		}
	}
	return nil
}

// Update updates a deploy within an application
func (r *deployRepository) Update(ctx context.Context, publicID uuid.UUID, status *string, finished *time.Time, applicationID int) (*ent.Deploy, error) {
	dep, err := r.GetByPublicID(ctx, publicID, applicationID)
	if err != nil {
		return nil, err
	}

	update := dep.Update()

	if status != nil {
		// Convert string to deploy.Status enum
		deployStatus := deploy.Status(*status)
		// Validate the status
		if err := deploy.StatusValidator(deployStatus); err != nil {
			return nil, fmt.Errorf("invalid status value: %w", err)
		}
		update = update.SetStatus(deployStatus)
	}

	if finished != nil {
		update = update.SetFinished(*finished)
	}

	return update.Save(ctx)
}

// Delete deletes a deploy within an application
func (r *deployRepository) Delete(ctx context.Context, publicID uuid.UUID, applicationID int) error {
	dep, err := r.GetByPublicID(ctx, publicID, applicationID)
	if err != nil {
		return err
	}

	return r.client.Deploy.DeleteOne(dep).Exec(ctx)
}

// SetCancelling sets the deploy status to "cancelling"
func (r *deployRepository) SetCancelling(ctx context.Context, deployID int) (*ent.Deploy, error) {
	return r.client.Deploy.UpdateOneID(deployID).
		SetStatus(deploy.StatusCancelling).
		Save(ctx)
}

func (r *deployRepository) MarkSuccess(ctx context.Context, deployID int) (*ent.Deploy, error) {
	tx, err := r.client.Tx(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	applicationID, err := tx.Deploy.Query().Where(deploy.ID(deployID)).QueryApplication().OnlyID(ctx)
	if err != nil {
		return nil, fmt.Errorf("find the deploy's application: %w", err)
	}
	if _, err := tx.Application.Query().Where(application.ID(applicationID)).ForUpdate().OnlyID(ctx); err != nil {
		return nil, err
	}
	dep, err := tx.Deploy.UpdateOneID(deployID).
		SetStatus(deploy.StatusSuccess).
		SetFinished(time.Now()).
		Save(ctx)
	if err != nil {
		return nil, fmt.Errorf("mark deploy successful: %w", err)
	}
	versionID, err := dep.QueryVersion().OnlyID(ctx)
	if err != nil {
		return nil, fmt.Errorf("find the deploy's version: %w", err)
	}
	if _, err := NewApplicationCurrentVersionRepository(tx.Client()).
		UpsertCurrentVersion(ctx, applicationID, dep.Targets, versionID, dep.ID); err != nil {
		return nil, fmt.Errorf("update current version: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return dep, nil
}

func (r *deployRepository) OpenValuesOf(ctx context.Context, applicationID int) (map[string][]string, error) {
	values, err := r.client.OpenValue.Query().Where(openvalue.ApplicationID(applicationID)).All(ctx)
	if err != nil {
		return nil, err
	}
	byDimension := make(map[string][]string)
	for _, v := range values {
		byDimension[v.Dimension] = append(byDimension[v.Dimension], v.Value)
	}
	return byDimension, nil
}

// SetCancelled sets the deploy status to "cancelled" and sets finished time
func (r *deployRepository) SetCancelled(ctx context.Context, deployID int) (*ent.Deploy, error) {
	return r.client.Deploy.UpdateOneID(deployID).
		SetStatus(deploy.StatusCancelled).
		SetFinished(time.Now()).
		Save(ctx)
}
