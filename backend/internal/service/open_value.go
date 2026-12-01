package service

import (
	"context"
	"fmt"

	"launchbay/ent"
	"launchbay/ent/openvalue"
	"launchbay/internal/dto"
	apperrors "launchbay/internal/errors"
	"launchbay/internal/repository"

	"github.com/google/uuid"
)

// OpenValueQuery narrows the open values listed. An empty field does not
// narrow.
type OpenValueQuery struct {
	Dimension string
	Status    dto.OpenValueStatus
}

// OpenValueService lists an application's open values and retires them. See
// "Open Value" and "Retire (an open value)" in the backend glossary.
type OpenValueService interface {
	// List returns the application's open values that match query, by
	// dimension and then value, each with its current versions and last
	// deploy.
	List(ctx context.Context, orgPublicID, appGroupPublicID, appPublicID uuid.UUID, query OpenValueQuery) ([]dto.OpenValueListResponseModel, error)
	// Retire retires one of the application's open values. It is refused as
	// a conflict while a deploy to it has not finished.
	Retire(ctx context.Context, orgPublicID, appGroupPublicID, appPublicID, openValuePublicID uuid.UUID) (*dto.OpenValueDetailResponseModel, error)
	// RetireByValue retires the application's open value named by its
	// dimension and value, as a connected app names it.
	RetireByValue(ctx context.Context, orgPublicID, appGroupPublicID, appPublicID uuid.UUID, dimension, value string) (*dto.OpenValueDetailResponseModel, error)
}

type openValueService struct {
	orgRepo            repository.OrganizationRepository
	appGroupRepo       repository.ApplicationGroupRepository
	appRepo            repository.ApplicationRepository
	currentVersionRepo repository.ApplicationCurrentVersionRepository
	repo               repository.OpenValueRepository
}

// NewOpenValueService creates an OpenValueService.
func NewOpenValueService(
	orgRepo repository.OrganizationRepository,
	appGroupRepo repository.ApplicationGroupRepository,
	appRepo repository.ApplicationRepository,
	currentVersionRepo repository.ApplicationCurrentVersionRepository,
	repo repository.OpenValueRepository,
) OpenValueService {
	return &openValueService{
		orgRepo:            orgRepo,
		appGroupRepo:       appGroupRepo,
		appRepo:            appRepo,
		currentVersionRepo: currentVersionRepo,
		repo:               repo,
	}
}

func (s *openValueService) application(ctx context.Context, orgPublicID, appGroupPublicID, appPublicID uuid.UUID) (*ent.Application, error) {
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
	return app, nil
}

func (s *openValueService) List(ctx context.Context, orgPublicID, appGroupPublicID, appPublicID uuid.UUID, query OpenValueQuery) ([]dto.OpenValueListResponseModel, error) {
	app, err := s.application(ctx, orgPublicID, appGroupPublicID, appPublicID)
	if err != nil {
		return nil, err
	}
	var filter repository.OpenValueFilter
	if query.Dimension != "" {
		filter.Dimension = &query.Dimension
	}
	if query.Status != "" {
		status := openvalue.Status(query.Status)
		filter.Status = &status
	}
	values, err := s.repo.List(ctx, app.ID, filter)
	if err != nil {
		return nil, err
	}
	if len(values) == 0 {
		return []dto.OpenValueListResponseModel{}, nil
	}
	current, err := s.currentVersionRepo.GetAllCurrentVersionsForApplication(ctx, app.ID)
	if err != nil {
		return nil, err
	}

	result := make([]dto.OpenValueListResponseModel, 0, len(values))
	for _, value := range values {
		detail, err := s.describe(ctx, value, current)
		if err != nil {
			return nil, err
		}
		result = append(result, dto.OpenValueListResponseModel(*detail))
	}
	return result, nil
}

func (s *openValueService) Retire(ctx context.Context, orgPublicID, appGroupPublicID, appPublicID, openValuePublicID uuid.UUID) (*dto.OpenValueDetailResponseModel, error) {
	app, err := s.application(ctx, orgPublicID, appGroupPublicID, appPublicID)
	if err != nil {
		return nil, err
	}
	return s.retire(ctx, app, openValuePublicID, "open value not found")
}

func (s *openValueService) RetireByValue(ctx context.Context, orgPublicID, appGroupPublicID, appPublicID uuid.UUID, dimension, value string) (*dto.OpenValueDetailResponseModel, error) {
	app, err := s.application(ctx, orgPublicID, appGroupPublicID, appPublicID)
	if err != nil {
		return nil, err
	}
	notFound := fmt.Sprintf("%s has no open value %s=%s: nothing has deployed to it", app.Name, dimension, value)
	found, err := s.repo.GetByValue(ctx, app.ID, dimension, value)
	if err != nil {
		return nil, notFoundOr(err, apperrors.NewNotFoundError(notFound))
	}
	return s.retire(ctx, app, found.PublicID, notFound)
}

func (s *openValueService) retire(ctx context.Context, app *ent.Application, openValuePublicID uuid.UUID, notFound string) (*dto.OpenValueDetailResponseModel, error) {
	value, err := s.repo.Retire(ctx, app.ID, openValuePublicID)
	if live, ok := repository.IsLiveDeployError(err); ok {
		return nil, apperrors.NewConflictError(live.Error() + ". Wait for it to finish, or cancel it, and retire again")
	}
	if locked, ok := repository.IsTargetLockedError(err); ok {
		return nil, apperrors.NewConflictError(fmt.Sprintf(
			"the value cannot be retired while rollout %s has yet to deploy to (%s); stop the rollout, or wait for it to end, and retire again",
			locked.RolloutID, describeTarget(locked.Targets)))
	}
	if err != nil {
		return nil, notFoundOr(err, apperrors.NewNotFoundError(notFound))
	}
	// A retired value has no current version, so none need reading.
	return s.describe(ctx, value, nil)
}

// describe is value with its current versions, out of current, and its last
// deploy.
func (s *openValueService) describe(ctx context.Context, value *ent.OpenValue, current []*ent.ApplicationCurrentVersion) (*dto.OpenValueDetailResponseModel, error) {
	detail := &dto.OpenValueDetailResponseModel{
		ID:              value.PublicID,
		Dimension:       value.Dimension,
		Value:           value.Value,
		Status:          dto.OpenValueStatus(value.Status),
		CreatedAt:       value.CreatedAt,
		UpdatedAt:       value.UpdatedAt,
		CurrentVersions: []dto.OpenValueCurrentVersionResponseModel{},
	}
	for _, cv := range current {
		if cv.DimensionCombination[value.Dimension] != value.Value || cv.Edges.Version == nil || cv.Edges.Deploy == nil {
			continue
		}
		detail.CurrentVersions = append(detail.CurrentVersions, dto.OpenValueCurrentVersionResponseModel{
			Targets:   cv.DimensionCombination,
			VersionID: cv.Edges.Version.PublicID,
			Version:   cv.Edges.Version.Version,
			DeployID:  cv.Edges.Deploy.PublicID,
			Since:     cv.UpdatedAt,
		})
	}

	last, err := s.repo.LastDeploy(ctx, value)
	if err != nil {
		return nil, err
	}
	if last != nil {
		detail.LastDeploy = &dto.OpenValueDeployResponseModel{
			ID:      last.PublicID,
			Status:  dto.DeployStatus(last.Status),
			Targets: last.Targets,
			Started: last.Started,
		}
		if last.Edges.Version != nil {
			detail.LastDeploy.VersionID = last.Edges.Version.PublicID
			detail.LastDeploy.Version = last.Edges.Version.Version
		}
		if !last.Finished.IsZero() {
			finished := last.Finished
			detail.LastDeploy.Finished = &finished
		}
	}
	return detail, nil
}
