package repository

import (
	"context"
	"errors"
	"fmt"

	"launchbay/ent"
	"launchbay/ent/application"
	"launchbay/ent/deployfreeze"
	"launchbay/internal/logic"

	"github.com/google/uuid"
)

// A deploy freeze refuses every deploy to the deploy targets it covers, for
// as long as it exists. See "Deploy Freeze" in the backend glossary and
// adr/deploy-freezes/deploy-freezes.md.
//
// Creating one takes the application's row lock, as creating a deploy or a
// rollout does before it looks for freezes. So of a freeze and a deploy
// created at the same moment, either the deploy came first and runs, or it
// sees the freeze.

// TargetFrozenError refuses a deploy because a deploy freeze covers its
// deploy target.
type TargetFrozenError struct {
	// Targets is the frozen deploy target.
	Targets map[string]string
	Freeze  *ent.DeployFreeze
}

func (e *TargetFrozenError) Error() string {
	return fmt.Sprintf("the deploy target %v is frozen by deploy freeze %s", e.Targets, e.Freeze.PublicID)
}

// IsTargetFrozenError reports whether err is a *TargetFrozenError, and returns it.
func IsTargetFrozenError(err error) (*TargetFrozenError, bool) {
	var frozen *TargetFrozenError
	ok := errors.As(err, &frozen)
	return frozen, ok
}

// deployFreezesOf returns an application's deploy freezes, oldest first.
func deployFreezesOf(ctx context.Context, client *ent.DeployFreezeClient, applicationID int) ([]*ent.DeployFreeze, error) {
	return client.Query().
		Where(deployfreeze.ApplicationID(applicationID)).
		Order(ent.Asc(deployfreeze.FieldID)).
		All(ctx)
}

// targetFreeze returns the oldest deploy freeze covering an application's
// deploy target as a *TargetFrozenError, or nil when none does.
func targetFreeze(ctx context.Context, client *ent.DeployFreezeClient, applicationID int, targets map[string]string) (*TargetFrozenError, error) {
	freezes, err := deployFreezesOf(ctx, client, applicationID)
	if err != nil {
		return nil, err
	}
	for _, freeze := range freezes {
		if logic.MatchesDeployTarget(freeze.Dimensions, targets) {
			return &TargetFrozenError{Targets: targets, Freeze: freeze}, nil
		}
	}
	return nil, nil
}

// NewDeployFreeze is a deploy freeze to record.
type NewDeployFreeze struct {
	OrganizationID int
	ApplicationID  int
	// DimensionGroupID is the group Dimensions was checked against.
	DimensionGroupID int
	Dimensions       map[string][]string
	Reason           string
	CreatedBy        string
}

// DeployFreezeRepository defines the interface for deploy freeze data access
type DeployFreezeRepository interface {
	// Create records a deploy freeze, holding the application's row lock. It
	// is refused with ErrDimensionGroupChanged when the application has been
	// reassigned since its dimensions were checked.
	Create(ctx context.Context, freeze NewDeployFreeze) (*ent.DeployFreeze, error)
	// ListByApplicationID returns the application's freezes, oldest first.
	ListByApplicationID(ctx context.Context, applicationID int) ([]*ent.DeployFreeze, error)
	// Delete removes one of the application's freezes, returning what it was.
	Delete(ctx context.Context, publicID uuid.UUID, applicationID int) (*ent.DeployFreeze, error)
}

type deployFreezeRepository struct {
	client *ent.Client
}

// NewDeployFreezeRepository creates a new deploy freeze repository
func NewDeployFreezeRepository(client *ent.Client) DeployFreezeRepository {
	return &deployFreezeRepository{client: client}
}

func (r *deployFreezeRepository) Create(ctx context.Context, n NewDeployFreeze) (*ent.DeployFreeze, error) {
	return inTx(ctx, r.client, false, func(tx *ent.Tx) (*ent.DeployFreeze, error) {
		app, err := tx.Application.Query().Where(application.ID(n.ApplicationID)).ForUpdate().Only(ctx)
		if err != nil {
			return nil, err
		}
		if app.DimensionGroupID != n.DimensionGroupID {
			return nil, ErrDimensionGroupChanged
		}
		return tx.DeployFreeze.Create().
			SetOrganizationID(n.OrganizationID).
			SetApplicationID(n.ApplicationID).
			SetDimensions(n.Dimensions).
			SetReason(n.Reason).
			SetCreatedBy(n.CreatedBy).
			Save(ctx)
	})
}

func (r *deployFreezeRepository) ListByApplicationID(ctx context.Context, applicationID int) ([]*ent.DeployFreeze, error) {
	return deployFreezesOf(ctx, r.client.DeployFreeze, applicationID)
}

func (r *deployFreezeRepository) Delete(ctx context.Context, publicID uuid.UUID, applicationID int) (*ent.DeployFreeze, error) {
	freeze, err := r.client.DeployFreeze.Query().
		Where(deployfreeze.PublicID(publicID), deployfreeze.ApplicationID(applicationID)).
		Only(ctx)
	if err != nil {
		return nil, err
	}
	return freeze, r.client.DeployFreeze.DeleteOne(freeze).Exec(ctx)
}
