package repository

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"launchbay/ent"
	"launchbay/ent/predicate"
	"launchbay/ent/rollout"
	"launchbay/ent/rollouttarget"

	"github.com/google/uuid"
)

// A rollout locks the deploy targets it has not finished with: nothing but
// that rollout can deploy to them. See "Locked" in the backend glossary and
// adr/rollouts/rollouts.md.
//
// The lock is the rollout target's lock_key, which names the application and
// the deploy target and is unique. It is set when the rollout is created and
// cleared when the rollout is finished with the target: when its deploy to
// the target has ended, as the rollout is next moved on; when that deploy is
// refused; for every target not yet reached when the rollout is stopped; and
// for whatever is left when the rollout ends.
//
// Every write that must respect a lock reads it holding the application's row
// lock, as creating a deploy already did for a deploy under way, and creating
// a rollout takes the same lock to set its own. So a deploy and a rollout for
// one deploy target cannot both go ahead, and the unique index refuses two
// rollouts whatever else happens.

// TargetBusyError refuses a rollout because one of its deploy targets has a
// deploy that has not finished. It is an ErrTargetBusy.
type TargetBusyError struct {
	Targets map[string]string
}

func (e *TargetBusyError) Error() string {
	return fmt.Sprintf("%s: %v", ErrTargetBusy.Error(), e.Targets)
}

func (e *TargetBusyError) Unwrap() error { return ErrTargetBusy }

// TargetLockedError refuses something because a rollout has a deploy target
// locked.
type TargetLockedError struct {
	// Targets is the locked deploy target.
	Targets map[string]string
	// RolloutID is the public ID of the rollout that has it locked.
	RolloutID uuid.UUID
}

func (e *TargetLockedError) Error() string {
	return fmt.Sprintf("the deploy target %v is locked by rollout %s", e.Targets, e.RolloutID)
}

// IsTargetLockedError reports whether err is a *TargetLockedError, and returns it.
func IsTargetLockedError(err error) (*TargetLockedError, bool) {
	var locked *TargetLockedError
	ok := errors.As(err, &locked)
	return locked, ok
}

// rolloutLockKey is the lock_key of an application's deploy target. The
// target is written as JSON, whose keys encoding/json sorts, so one deploy
// target always gives one key.
func rolloutLockKey(applicationID int, targets map[string]string) string {
	encoded, err := json.Marshal(targets)
	if err != nil {
		// A map of strings always encodes.
		panic(fmt.Sprintf("encode deploy target %v: %v", targets, err))
	}
	return fmt.Sprintf("%d:%s", applicationID, encoded)
}

// lockedTargetsOf matches the rollout targets that lock one of an
// application's deploy targets.
func lockedTargetsOf(applicationID int) predicate.RolloutTarget {
	return rollouttarget.And(
		rollouttarget.LockKeyNotNil(),
		rollouttarget.HasRolloutWith(rollout.ApplicationID(applicationID)),
	)
}

// targetLock returns the lock on an application's deploy target as a
// *TargetLockedError, or nil when nothing has it locked. except, when set, is
// a rollout target whose own lock does not count: the one a deploy is being
// created for.
func targetLock(ctx context.Context, client *ent.RolloutTargetClient, applicationID int, targets map[string]string, except *int) (*TargetLockedError, error) {
	query := client.Query().Where(rollouttarget.LockKey(rolloutLockKey(applicationID, targets)))
	if except != nil {
		query = query.Where(rollouttarget.IDNEQ(*except))
	}
	locking, err := query.WithRollout().First(ctx)
	if ent.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &TargetLockedError{Targets: targets, RolloutID: locking.Edges.Rollout.PublicID}, nil
}

// anyTargetLock returns one of the locks a rollout has on an application's
// deploy targets that match narrow, as a *TargetLockedError, or nil when
// there is none.
func anyTargetLock(ctx context.Context, client *ent.RolloutTargetClient, applicationID int, narrow ...predicate.RolloutTarget) (*TargetLockedError, error) {
	locking, err := client.Query().
		Where(lockedTargetsOf(applicationID)).
		Where(narrow...).
		WithRollout().
		Order(ent.Asc(rollouttarget.FieldID)).
		First(ctx)
	if ent.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &TargetLockedError{Targets: locking.Targets, RolloutID: locking.Edges.Rollout.PublicID}, nil
}
