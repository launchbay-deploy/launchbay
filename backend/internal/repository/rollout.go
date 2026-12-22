package repository

import (
	"context"
	"fmt"
	"maps"
	"time"

	"launchbay/ent"
	"launchbay/ent/application"
	"launchbay/ent/connectedapp"
	"launchbay/ent/predicate"
	"launchbay/ent/rollout"
	"launchbay/ent/rollouttarget"

	"github.com/google/uuid"
)

// NewRollout is a rollout to record, with its deploy targets in order.
type NewRollout struct {
	OrganizationID int
	ApplicationID  int
	VersionID      int
	Mode           rollout.Mode
	OnFailure      rollout.OnFailure
	Targets        []map[string]string
	ForceReason    *string
	// CreatedByUserID is the user who created it; nil when an API key did.
	CreatedByUserID *int
	// ConnectedAppID is the public ID of the connected app the user created
	// it through, when it came in under a grant.
	ConnectedAppID *uuid.UUID
	APIKeyPrefix   string
}

// RolloutRepository defines the interface for rollout data access
type RolloutRepository interface {
	// Create records a rollout and its deploy targets, none of them started
	// and each of them locked. It holds the application's row lock, which
	// creating a deploy also takes, and is refused with ErrTargetBusy when
	// one of the targets has a deploy that has not finished, with a
	// *TargetLockedError when another rollout has one locked, or with a
	// *TargetFrozenError when a deploy freeze covers one.
	Create(ctx context.Context, rollout NewRollout) (*ent.Rollout, error)
	// GetByPublicID returns one of an application's rollouts, with its deploy
	// targets in order and the deploy each has.
	GetByPublicID(ctx context.Context, publicID uuid.UUID, applicationID int) (*ent.Rollout, error)
	// ListByApplicationID returns a page of an application's rollouts, newest
	// first, and how many it has.
	ListByApplicationID(ctx context.Context, applicationID int, limit, offset int) ([]*ent.Rollout, int, error)
	// UnfinishedPublicIDs returns the rollouts that have not ended, oldest
	// first.
	UnfinishedPublicIDs(ctx context.Context) ([]uuid.UUID, error)
	// WithLocked runs fn holding the rollout's row lock, so that a rollout is
	// only ever moved on by one caller at a time, and commits what fn did
	// through the handle it is given. The lock is on the rollout alone:
	// creating a deploy for one of its targets does not wait on it.
	WithLocked(ctx context.Context, publicID uuid.UUID, fn func(locked *LockedRollout) error) error
}

// LockedRollout is a rollout whose row lock is held.
type LockedRollout struct {
	// Rollout is the rollout as it stood when the lock was taken, with its
	// application (and that application's group and organization), version,
	// creator and connected app.
	Rollout *ent.Rollout
	tx      *ent.Tx
}

// Targets returns the rollout's deploy targets in order, each with its deploy,
// as they stand now: a deploy committed since the lock was taken is seen.
func (l *LockedRollout) Targets(ctx context.Context) ([]*ent.RolloutTarget, error) {
	return l.tx.RolloutTarget.Query().
		Where(rollouttarget.RolloutID(l.Rollout.ID)).
		WithDeploy().
		Order(ent.Asc(rollouttarget.FieldPosition)).
		All(ctx)
}

// Refuse records that a deploy target's deploy was refused when its turn
// came. The rollout is finished with the target, so its lock is released.
func (l *LockedRollout) Refuse(ctx context.Context, targetID int, reason string) error {
	return l.tx.RolloutTarget.UpdateOneID(targetID).SetRefusedReason(reason).ClearLockKey().Exec(ctx)
}

// Release unlocks a deploy target the rollout is finished with: its deploy to
// the target has ended.
func (l *LockedRollout) Release(ctx context.Context, targetID int) error {
	return l.tx.RolloutTarget.UpdateOneID(targetID).ClearLockKey().Exec(ctx)
}

// release unlocks the deploy targets the rollout still has locked that match
// narrow, or all of them.
func (l *LockedRollout) release(ctx context.Context, narrow ...predicate.RolloutTarget) error {
	return l.tx.RolloutTarget.Update().
		Where(rollouttarget.RolloutID(l.Rollout.ID), rollouttarget.LockKeyNotNil()).
		Where(narrow...).
		ClearLockKey().
		Exec(ctx)
}

// Stop records that the rollout has been told to create no more deploys, and
// by whom.
//
// A stopping rollout creates no more deploys, so the deploy targets it has
// not reached are released here, without waiting for the deploy under way.
// The target that deploy is to stays locked until it has ended.
func (l *LockedRollout) Stop(ctx context.Context, by string) error {
	if err := l.release(ctx, rollouttarget.Started(false)); err != nil {
		return err
	}
	return l.tx.Rollout.UpdateOneID(l.Rollout.ID).
		SetStatus(rollout.StatusStopping).
		SetStoppedBy(by).
		Exec(ctx)
}

// End ends the rollout with status, and reason when it did not succeed, and
// releases whatever it still had locked.
func (l *LockedRollout) End(ctx context.Context, status rollout.Status, reason string) error {
	if err := l.release(ctx); err != nil {
		return err
	}
	return l.tx.Rollout.UpdateOneID(l.Rollout.ID).
		SetStatus(status).
		SetFinished(time.Now()).
		SetEndedReason(reason).
		Exec(ctx)
}

type rolloutRepository struct {
	client *ent.Client
}

// NewRolloutRepository creates a new rollout repository
func NewRolloutRepository(client *ent.Client) RolloutRepository {
	return &rolloutRepository{client: client}
}

func (r *rolloutRepository) Create(ctx context.Context, n NewRollout) (*ent.Rollout, error) {
	var connectedAppID *int
	if n.ConnectedAppID != nil {
		id, err := r.client.ConnectedApp.Query().Where(connectedapp.PublicID(*n.ConnectedAppID)).OnlyID(ctx)
		if err != nil {
			return nil, fmt.Errorf("find connected app %s: %w", *n.ConnectedAppID, err)
		}
		connectedAppID = &id
	}

	created, err := inTx(ctx, r.client, false, func(tx *ent.Tx) (*ent.Rollout, error) {
		// The lock creating a deploy takes: no deploy to one of the targets
		// can be created between the checks below and the commit, and none
		// that is being created can miss the locks set here.
		if _, err := tx.Application.Query().Where(application.ID(n.ApplicationID)).ForUpdate().OnlyID(ctx); err != nil {
			return nil, err
		}
		live, err := liveDeploysQuery(tx.Deploy, n.ApplicationID).All(ctx)
		if err != nil {
			return nil, err
		}
		for _, target := range n.Targets {
			for _, dep := range live {
				if maps.Equal(dep.Targets, target) {
					return nil, &TargetBusyError{Targets: target}
				}
			}
			locked, err := targetLock(ctx, tx.RolloutTarget, n.ApplicationID, target, nil)
			if err != nil {
				return nil, err
			}
			if locked != nil {
				return nil, locked
			}
			frozen, err := targetFreeze(ctx, tx.DeployFreeze, n.ApplicationID, target)
			if err != nil {
				return nil, err
			}
			if frozen != nil {
				return nil, frozen
			}
		}

		kind := rollout.CreatedByKindAPIKey
		if n.CreatedByUserID != nil {
			kind = rollout.CreatedByKindUser
		}
		created, err := tx.Rollout.Create().
			SetOrganizationID(n.OrganizationID).
			SetApplicationID(n.ApplicationID).
			SetVersionID(n.VersionID).
			SetMode(n.Mode).
			SetOnFailure(n.OnFailure).
			SetNillableForceReason(n.ForceReason).
			SetCreatedByKind(kind).
			SetNillableCreatedByUserID(n.CreatedByUserID).
			SetNillableConnectedAppID(connectedAppID).
			SetAPIKeyPrefix(n.APIKeyPrefix).
			Save(ctx)
		if err != nil {
			return nil, err
		}
		targets := make([]*ent.RolloutTargetCreate, len(n.Targets))
		for position, target := range n.Targets {
			targets[position] = tx.RolloutTarget.Create().
				SetRolloutID(created.ID).
				SetPosition(position).
				SetTargets(target).
				SetLockKey(rolloutLockKey(n.ApplicationID, target))
		}
		if err := tx.RolloutTarget.CreateBulk(targets...).Exec(ctx); err != nil {
			return nil, err
		}
		return created, nil
	})
	if err != nil {
		return nil, err
	}
	return r.GetByPublicID(ctx, created.PublicID, n.ApplicationID)
}

// withRolloutDetail loads what a rollout's detail view shows.
func withRolloutDetail(q *ent.RolloutQuery) *ent.RolloutQuery {
	return q.
		WithVersion().
		WithCreatedBy().
		WithConnectedApp().
		WithTargets(func(tq *ent.RolloutTargetQuery) {
			tq.WithDeploy().Order(ent.Asc(rollouttarget.FieldPosition))
		})
}

func (r *rolloutRepository) GetByPublicID(ctx context.Context, publicID uuid.UUID, applicationID int) (*ent.Rollout, error) {
	return withRolloutDetail(r.client.Rollout.Query().
		Where(rollout.PublicID(publicID), rollout.ApplicationID(applicationID))).
		Only(ctx)
}

func (r *rolloutRepository) ListByApplicationID(ctx context.Context, applicationID int, limit, offset int) ([]*ent.Rollout, int, error) {
	query := r.client.Rollout.Query().Where(rollout.ApplicationID(applicationID))
	total, err := query.Clone().Count(ctx)
	if err != nil {
		return nil, 0, err
	}
	rollouts, err := withRolloutDetail(query).
		Order(ent.Desc(rollout.FieldCreatedAt), ent.Desc(rollout.FieldID)).
		Limit(limit).
		Offset(offset).
		All(ctx)
	if err != nil {
		return nil, 0, err
	}
	return rollouts, total, nil
}

func (r *rolloutRepository) UnfinishedPublicIDs(ctx context.Context) ([]uuid.UUID, error) {
	var ids []uuid.UUID
	err := r.client.Rollout.Query().
		Where(rollout.StatusIn(UnfinishedRolloutStatuses...)).
		Order(ent.Asc(rollout.FieldID)).
		Select(rollout.FieldPublicID).
		Scan(ctx, &ids)
	return ids, err
}

// UnfinishedRolloutStatuses are the statuses of a rollout that has not ended.
var UnfinishedRolloutStatuses = []rollout.Status{rollout.StatusRunning, rollout.StatusStopping}

func (r *rolloutRepository) WithLocked(ctx context.Context, publicID uuid.UUID, fn func(locked *LockedRollout) error) error {
	_, err := inTx(ctx, r.client, false, func(tx *ent.Tx) (struct{}, error) {
		// Locked on its own, then read with what goes with it: FOR UPDATE
		// does not reach across the joins eager loading makes.
		id, err := tx.Rollout.Query().Where(rollout.PublicID(publicID)).ForUpdate().OnlyID(ctx)
		if err != nil {
			return struct{}{}, err
		}
		locked, err := tx.Rollout.Query().
			Where(rollout.ID(id)).
			WithApplication(func(aq *ent.ApplicationQuery) {
				aq.WithApplicationgroup(func(agq *ent.ApplicationGroupQuery) { agq.WithOrganization() })
			}).
			WithVersion().
			WithCreatedBy().
			WithConnectedApp().
			Only(ctx)
		if err != nil {
			return struct{}{}, err
		}
		return struct{}{}, fn(&LockedRollout{Rollout: locked, tx: tx})
	})
	return err
}
