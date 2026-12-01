package repository

import (
	"context"
	"errors"
	"fmt"

	"launchbay/ent"
	"launchbay/ent/application"
	"launchbay/ent/applicationcurrentversion"
	"launchbay/ent/deploy"
	"launchbay/ent/openvalue"
	"launchbay/ent/predicate"
	"launchbay/ent/rollouttarget"

	"entgo.io/ent/dialect/sql"
	"entgo.io/ent/dialect/sql/sqljson"
	"github.com/google/uuid"
)

// OpenValueFilter narrows the open values listed. A nil field does not
// narrow.
type OpenValueFilter struct {
	Dimension *string
	Status    *openvalue.Status
}

// LiveDeployError is returned when an open value cannot be retired because a
// deploy to it has not finished.
type LiveDeployError struct {
	Value  *ent.OpenValue
	Deploy *ent.Deploy
}

func (e *LiveDeployError) Error() string {
	return fmt.Sprintf("%s=%s cannot be retired while a deploy to it has not finished: deploy %s to it is %s",
		e.Value.Dimension, e.Value.Value, e.Deploy.PublicID, e.Deploy.Status)
}

// OpenValueRepository reads and retires an application's open values.
type OpenValueRepository interface {
	// List returns the application's open values that pass filter, by
	// dimension and then value.
	List(ctx context.Context, applicationID int, filter OpenValueFilter) ([]*ent.OpenValue, error)
	// GetByValue returns the application's open value on dimension.
	GetByValue(ctx context.Context, applicationID int, dimension, value string) (*ent.OpenValue, error)
	// LastDeploy returns the most recent deploy to a deploy target carrying
	// the open value, whatever its status, or nil when there is none.
	LastDeploy(ctx context.Context, value *ent.OpenValue) (*ent.Deploy, error)
	// Retire makes the open value retired and deletes the current-version
	// rows of every deploy target carrying it. Deploys are kept. It is
	// refused with a *LiveDeployError while a deploy to such a target has
	// not finished. Retiring a retired value changes nothing.
	Retire(ctx context.Context, applicationID int, publicID uuid.UUID) (*ent.OpenValue, error)
}

type openValueRepository struct {
	client *ent.Client
}

// NewOpenValueRepository creates an OpenValueRepository.
func NewOpenValueRepository(client *ent.Client) OpenValueRepository {
	return &openValueRepository{client: client}
}

func (r *openValueRepository) List(ctx context.Context, applicationID int, filter OpenValueFilter) ([]*ent.OpenValue, error) {
	query := r.client.OpenValue.Query().Where(openvalue.ApplicationID(applicationID))
	if filter.Dimension != nil {
		query = query.Where(openvalue.Dimension(*filter.Dimension))
	}
	if filter.Status != nil {
		query = query.Where(openvalue.StatusEQ(*filter.Status))
	}
	return query.Order(ent.Asc(openvalue.FieldDimension), ent.Asc(openvalue.FieldValue)).All(ctx)
}

func (r *openValueRepository) GetByValue(ctx context.Context, applicationID int, dimension, value string) (*ent.OpenValue, error) {
	return r.client.OpenValue.Query().
		Where(openvalue.ApplicationID(applicationID), openvalue.Dimension(dimension), openvalue.Value(value)).
		Only(ctx)
}

func (r *openValueRepository) LastDeploy(ctx context.Context, value *ent.OpenValue) (*ent.Deploy, error) {
	dep, err := r.client.Deploy.Query().
		Where(deploysCarrying(value)).
		WithVersion().
		Order(ent.Desc(deploy.FieldStarted), ent.Desc(deploy.FieldID)).
		First(ctx)
	if ent.IsNotFound(err) {
		return nil, nil
	}
	return dep, err
}

func (r *openValueRepository) Retire(ctx context.Context, applicationID int, publicID uuid.UUID) (*ent.OpenValue, error) {
	tx, err := r.client.Tx(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	// Creating a deploy takes the same lock, so no deploy to the value can
	// start between the check below and the commit.
	if _, err := tx.Application.Query().Where(application.ID(applicationID)).ForUpdate().OnlyID(ctx); err != nil {
		return nil, err
	}
	value, err := tx.OpenValue.Query().
		Where(openvalue.ApplicationID(applicationID), openvalue.PublicID(publicID)).
		Only(ctx)
	if err != nil {
		return nil, err
	}
	if value.Status == openvalue.StatusRetired {
		return value, nil
	}

	live, err := tx.Deploy.Query().
		Where(deploysCarrying(value), deploy.StatusIn(LiveDeployStatuses...)).
		Order(ent.Asc(deploy.FieldStarted)).
		First(ctx)
	switch {
	case err == nil:
		return nil, &LiveDeployError{Value: value, Deploy: live}
	case !ent.IsNotFound(err):
		return nil, err
	}

	// A rollout that has yet to deploy to the value would bring it straight
	// back.
	locked, err := anyTargetLock(ctx, tx.RolloutTarget, applicationID,
		predicate.RolloutTarget(jsonValueIs(rollouttarget.FieldTargets, value.Dimension, value.Value)))
	if err != nil {
		return nil, err
	}
	if locked != nil {
		return nil, locked
	}

	if _, err := tx.ApplicationCurrentVersion.Delete().
		Where(
			applicationcurrentversion.ApplicationID(applicationID),
			predicate.ApplicationCurrentVersion(jsonValueIs(applicationcurrentversion.FieldDimensionCombination, value.Dimension, value.Value)),
		).
		Exec(ctx); err != nil {
		return nil, fmt.Errorf("delete current versions of %s=%s: %w", value.Dimension, value.Value, err)
	}
	value, err = value.Update().SetStatus(openvalue.StatusRetired).Save(ctx)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return value, nil
}

// deploysCarrying matches the application's deploys to deploy targets with
// the open value on its dimension.
func deploysCarrying(value *ent.OpenValue) predicate.Deploy {
	return deploy.And(
		deploy.HasApplicationWith(application.ID(value.ApplicationID)),
		predicate.Deploy(jsonValueIs(deploy.FieldTargets, value.Dimension, value.Value)),
	)
}

// jsonValueIs matches rows whose JSON object column has value under key.
func jsonValueIs(column, key, value string) func(*sql.Selector) {
	return func(s *sql.Selector) {
		s.Where(sqljson.ValueEQ(s.C(column), value, sqljson.Path(key)))
	}
}

// IsLiveDeployError reports whether err is a *LiveDeployError, and returns it.
func IsLiveDeployError(err error) (*LiveDeployError, bool) {
	var live *LiveDeployError
	ok := errors.As(err, &live)
	return live, ok
}
