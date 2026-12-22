package service

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"launchbay/ent"
	"launchbay/internal/dto"
	apperrors "launchbay/internal/errors"
	"launchbay/internal/logic"
	"launchbay/internal/repository"

	"github.com/google/uuid"
)

// DeployFreezeService lists, creates and lifts an application's deploy
// freezes. See "Deploy Freeze" in the backend glossary. What a freeze refuses
// is decided where deploys and rollouts are created.
type DeployFreezeService interface {
	// List returns the application's deploy freezes, oldest first.
	List(ctx context.Context, orgPublicID, appGroupPublicID, appPublicID uuid.UUID) ([]dto.DeployFreezeListResponseModel, error)
	// Create freezes the deploy targets the request names. by is who asked,
	// as it is shown.
	Create(ctx context.Context, orgPublicID, appGroupPublicID, appPublicID uuid.UUID, req dto.CreateDeployFreezeRequestModel, by string) (*dto.DeployFreezeDetailResponseModel, error)
	// Lift deletes a deploy freeze, returning what it was.
	Lift(ctx context.Context, orgPublicID, appGroupPublicID, appPublicID, freezePublicID uuid.UUID) (*dto.DeployFreezeDetailResponseModel, error)
}

type deployFreezeService struct {
	orgRepo      repository.OrganizationRepository
	appGroupRepo repository.ApplicationGroupRepository
	appRepo      repository.ApplicationRepository
	repo         repository.DeployFreezeRepository
}

// NewDeployFreezeService creates a DeployFreezeService.
func NewDeployFreezeService(
	orgRepo repository.OrganizationRepository,
	appGroupRepo repository.ApplicationGroupRepository,
	appRepo repository.ApplicationRepository,
	repo repository.DeployFreezeRepository,
) DeployFreezeService {
	return &deployFreezeService{orgRepo: orgRepo, appGroupRepo: appGroupRepo, appRepo: appRepo, repo: repo}
}

func (s *deployFreezeService) application(ctx context.Context, orgPublicID, appGroupPublicID, appPublicID uuid.UUID) (*ent.Organization, *ent.Application, error) {
	org, err := s.orgRepo.GetByPublicID(ctx, orgPublicID)
	if err != nil {
		return nil, nil, notFoundOr(err, apperrors.NewNotFoundError("organization not found"))
	}
	appGroup, err := s.appGroupRepo.GetByPublicID(ctx, appGroupPublicID, org.ID)
	if err != nil {
		return nil, nil, notFoundOr(err, apperrors.NewNotFoundError("application group not found"))
	}
	app, err := s.appRepo.GetByPublicID(ctx, appPublicID, appGroup.ID)
	if err != nil {
		return nil, nil, notFoundOr(err, apperrors.NewNotFoundError("application not found"))
	}
	return org, app, nil
}

func (s *deployFreezeService) List(ctx context.Context, orgPublicID, appGroupPublicID, appPublicID uuid.UUID) ([]dto.DeployFreezeListResponseModel, error) {
	_, app, err := s.application(ctx, orgPublicID, appGroupPublicID, appPublicID)
	if err != nil {
		return nil, err
	}
	freezes, err := s.repo.ListByApplicationID(ctx, app.ID)
	if err != nil {
		return nil, err
	}
	return deployFreezeList(freezes), nil
}

func (s *deployFreezeService) Create(ctx context.Context, orgPublicID, appGroupPublicID, appPublicID uuid.UUID, req dto.CreateDeployFreezeRequestModel, by string) (*dto.DeployFreezeDetailResponseModel, error) {
	org, app, err := s.application(ctx, orgPublicID, appGroupPublicID, appPublicID)
	if err != nil {
		return nil, err
	}
	reason := strings.TrimSpace(req.Reason)
	if reason == "" {
		return nil, apperrors.NewValidationError("a deploy freeze needs a reason")
	}

	// A freeze that names something the dimension group does not have would
	// cover nothing, and look as though it did.
	config, err := dimensionConfigFor(app.Edges.Dimensiongroup)
	if err != nil {
		return nil, err
	}
	if problems := logic.DimensionMatchProblems("deploy freeze", req.Dimensions, config); len(problems) > 0 {
		return nil, apperrors.NewValidationError(strings.Join(problems, "; "))
	}

	dimensions := req.Dimensions
	if dimensions == nil {
		dimensions = map[string][]string{}
	}
	created, err := s.repo.Create(ctx, repository.NewDeployFreeze{
		OrganizationID:   org.ID,
		ApplicationID:    app.ID,
		DimensionGroupID: app.DimensionGroupID,
		Dimensions:       dimensions,
		Reason:           reason,
		CreatedBy:        by,
	})
	if errors.Is(err, repository.ErrDimensionGroupChanged) {
		return nil, apperrors.NewConflictError("the application's dimension group was reassigned while the deploy freeze was being created; check what it should cover and try again")
	}
	if err != nil {
		return nil, err
	}
	detail := dto.DeployFreezeDetailResponseModel(deployFreezeDTO(created))
	return &detail, nil
}

func (s *deployFreezeService) Lift(ctx context.Context, orgPublicID, appGroupPublicID, appPublicID, freezePublicID uuid.UUID) (*dto.DeployFreezeDetailResponseModel, error) {
	_, app, err := s.application(ctx, orgPublicID, appGroupPublicID, appPublicID)
	if err != nil {
		return nil, err
	}
	lifted, err := s.repo.Delete(ctx, freezePublicID, app.ID)
	if err != nil {
		return nil, notFoundOr(err, apperrors.NewNotFoundError("deploy freeze not found"))
	}
	detail := dto.DeployFreezeDetailResponseModel(deployFreezeDTO(lifted))
	return &detail, nil
}

func deployFreezeDTO(freeze *ent.DeployFreeze) dto.DeployFreezeListResponseModel {
	return dto.DeployFreezeListResponseModel{
		ID:         freeze.PublicID,
		Dimensions: freeze.Dimensions,
		Reason:     freeze.Reason,
		CreatedBy:  freeze.CreatedBy,
		CreatedAt:  freeze.CreatedAt,
	}
}

func deployFreezeList(freezes []*ent.DeployFreeze) []dto.DeployFreezeListResponseModel {
	list := make([]dto.DeployFreezeListResponseModel, len(freezes))
	for i, freeze := range freezes {
		list[i] = deployFreezeDTO(freeze)
	}
	return list
}

// targetFrozenMessage says a deploy target is frozen, by whom and why, and
// what would let a deploy through.
func targetFrozenMessage(frozen *repository.TargetFrozenError) string {
	return fmt.Sprintf("the deploy target (%s) is frozen by %s: %q; nothing can deploy to it, forced or not, until deploy freeze %s is lifted",
		describeTarget(frozen.Targets), frozen.Freeze.CreatedBy, frozen.Freeze.Reason, frozen.Freeze.PublicID)
}
