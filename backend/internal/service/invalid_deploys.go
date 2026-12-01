package service

import (
	"context"
	"errors"
	"launchbay/ent"
	"launchbay/internal/dto"
	apperrors "launchbay/internal/errors"
	"launchbay/internal/logic"
	"launchbay/internal/repository"

	"github.com/google/uuid"
)

// InvalidDeploysService finds and deletes an application's deploys to invalid
// combinations: deploy targets its current dimension group does not permit.
// Only finished deploys count; one that has not finished is still being
// worked on.
type InvalidDeploysService interface {
	Get(ctx context.Context, orgPublicID, appGroupPublicID, appPublicID uuid.UUID) (*dto.InvalidDeploysResponseModel, error)
	Delete(ctx context.Context, orgPublicID, appGroupPublicID, appPublicID uuid.UUID) (*dto.DeleteInvalidDeploysResponseModel, error)
}

type invalidDeploysService struct {
	orgRepo      repository.OrganizationRepository
	appGroupRepo repository.ApplicationGroupRepository
	appRepo      repository.ApplicationRepository
	deployRepo   repository.DeployRepository
}

// NewInvalidDeploysService creates an InvalidDeploysService.
func NewInvalidDeploysService(
	orgRepo repository.OrganizationRepository,
	appGroupRepo repository.ApplicationGroupRepository,
	appRepo repository.ApplicationRepository,
	deployRepo repository.DeployRepository,
) InvalidDeploysService {
	return &invalidDeploysService{
		orgRepo:      orgRepo,
		appGroupRepo: appGroupRepo,
		appRepo:      appRepo,
		deployRepo:   deployRepo,
	}
}

// invalidDeploys is what an application's invalid deploys were worked out
// against, and what they are.
type invalidDeploys struct {
	app          *ent.Application
	group        *ent.DimensionGroup
	count        int
	combinations []map[string]string
}

func (s *invalidDeploysService) find(ctx context.Context, orgPublicID, appGroupPublicID, appPublicID uuid.UUID) (*invalidDeploys, error) {
	org, err := s.orgRepo.GetByPublicID(ctx, orgPublicID)
	if err != nil {
		return nil, notFoundOr(err, apperrors.NewNotFoundError("organization not found"))
	}
	appGroup, err := s.appGroupRepo.GetByPublicID(ctx, appGroupPublicID, org.ID)
	if err != nil {
		return nil, notFoundOr(err, apperrors.NewNotFoundError("application group not found"))
	}
	app, err := s.appRepo.GetByPublicID(ctx, appPublicID, appGroup.ID)
	if err != nil {
		return nil, notFoundOr(err, apperrors.NewNotFoundError("application not found"))
	}

	checker, err := deployTargetCheckerFor(app.Edges.Dimensiongroup)
	if err != nil {
		return nil, err
	}
	targets, err := s.deployRepo.GetFinishedTargetsByApplicationID(ctx, app.ID)
	if err != nil {
		return nil, err
	}

	result := &invalidDeploys{
		app:          app,
		group:        app.Edges.Dimensiongroup,
		combinations: logic.InvalidCombinations(checker, targets),
	}
	invalid := logic.NewCombinationSet(result.combinations)
	for _, target := range targets {
		if invalid.Contains(target) {
			result.count++
		}
	}
	return result, nil
}

// Get reports how many of the application's finished deploys are to invalid
// combinations, and which combinations those are.
func (s *invalidDeploysService) Get(ctx context.Context, orgPublicID, appGroupPublicID, appPublicID uuid.UUID) (*dto.InvalidDeploysResponseModel, error) {
	found, err := s.find(ctx, orgPublicID, appGroupPublicID, appPublicID)
	if err != nil {
		return nil, err
	}
	combinations := found.combinations
	if combinations == nil {
		combinations = []map[string]string{}
	}
	return &dto.InvalidDeploysResponseModel{
		InvalidDeployCount:  found.count,
		InvalidCombinations: combinations,
	}, nil
}

// Delete permanently deletes the application's finished deploys to invalid
// combinations, with everything they own. Deploys to valid combinations and
// versions are never touched.
func (s *invalidDeploysService) Delete(ctx context.Context, orgPublicID, appGroupPublicID, appPublicID uuid.UUID) (*dto.DeleteInvalidDeploysResponseModel, error) {
	found, err := s.find(ctx, orgPublicID, appGroupPublicID, appPublicID)
	if err != nil {
		return nil, err
	}
	if found.group == nil {
		return &dto.DeleteInvalidDeploysResponseModel{}, nil
	}

	deleted, err := s.deployRepo.DeleteFinishedByTargets(ctx, found.app.ID, found.group, found.combinations)
	if errors.Is(err, repository.ErrDimensionGroupChanged) {
		return nil, apperrors.NewConflictError("the application's dimension group changed while its invalid deploys were being deleted; nothing was deleted, check what is invalid now and try again")
	}
	if err != nil {
		return nil, err
	}
	return &dto.DeleteInvalidDeploysResponseModel{DeletedDeployCount: deleted}, nil
}
