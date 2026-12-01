package service

import (
	"context"
	"errors"
	"fmt"
	"launchbay/ent"
	"launchbay/internal/dto"
	apperrors "launchbay/internal/errors"
	"launchbay/internal/logic"
	"launchbay/internal/precondition"
	"launchbay/internal/repository"
	"strings"

	"github.com/google/uuid"
)

// DimensionGroupService defines the interface for dimension group business logic
type DimensionGroupService interface {
	GetAllByOrganizationPublicID(ctx context.Context, orgPublicID uuid.UUID) ([]dto.DimensionGroupListResponseModel, error)
	// GetByPublicID, Create and Update return the dimension group with its
	// ETag. Update and Delete refuse with precondition.ErrStale unless
	// ifMatch names the group as stored. Every write checks everything and
	// keeps nothing when dryRun is set.
	GetByPublicID(ctx context.Context, publicID uuid.UUID, orgPublicID uuid.UUID) (*dto.DimensionGroupDetailResponseModel, string, error)
	Create(ctx context.Context, orgPublicID uuid.UUID, req dto.CreateDimensionGroupRequestModel, dryRun bool) (*dto.DimensionGroupDetailResponseModel, string, error)
	Update(ctx context.Context, publicID uuid.UUID, orgPublicID uuid.UUID, req dto.UpdateDimensionGroupRequestModel, ifMatch string, dryRun bool) (*dto.DimensionGroupDetailResponseModel, string, error)
	Delete(ctx context.Context, publicID uuid.UUID, orgPublicID uuid.UUID, ifMatch string, dryRun bool) error
	GetAllValidCombinations(ctx context.Context, publicID uuid.UUID, orgPublicID uuid.UUID) (*dto.DimensionGroupValidCombinationsResponseModel, error)
	FilterValidCombinations(ctx context.Context, publicID uuid.UUID, orgPublicID uuid.UUID, filters map[string]string) (*dto.FilterValidCombinationsResponseModel, error)
	// Resolve finds a dimension group by its ID or its name.
	Resolve(ctx context.Context, orgPublicID uuid.UUID, idOrName string) (*dto.DimensionGroupListResponseModel, error)
}

// dimensionGroupService implements DimensionGroupService
type dimensionGroupService struct {
	repo    repository.DimensionGroupRepository
	orgRepo repository.OrganizationRepository
}

// NewDimensionGroupService creates a new dimension group service
func NewDimensionGroupService(repo repository.DimensionGroupRepository, orgRepo repository.OrganizationRepository) DimensionGroupService {
	return &dimensionGroupService{
		repo:    repo,
		orgRepo: orgRepo,
	}
}

// GetAllByOrganizationPublicID retrieves all dimension groups for an organization
func (s *dimensionGroupService) GetAllByOrganizationPublicID(ctx context.Context, orgPublicID uuid.UUID) ([]dto.DimensionGroupListResponseModel, error) {
	org, err := s.orgRepo.GetByPublicID(ctx, orgPublicID)
	if err != nil {
		return nil, err
	}

	groups, err := s.repo.GetAllByOrganizationID(ctx, org.ID)
	if err != nil {
		return nil, err
	}

	response := make([]dto.DimensionGroupListResponseModel, len(groups))
	for i, group := range groups {
		response[i] = s.toListDTO(group)
	}

	return response, nil
}

// GetByPublicID retrieves a dimension group by its public ID within an organization
func (s *dimensionGroupService) GetByPublicID(ctx context.Context, publicID uuid.UUID, orgPublicID uuid.UUID) (*dto.DimensionGroupDetailResponseModel, string, error) {
	org, err := s.orgRepo.GetByPublicID(ctx, orgPublicID)
	if err != nil {
		return nil, "", err
	}

	group, err := s.repo.GetByPublicID(ctx, publicID, org.ID)
	if err != nil {
		return nil, "", err
	}

	response := s.toDetailDTO(group)
	return &response, repository.DimensionGroupETag(group), nil
}

// Create creates a new dimension group
func (s *dimensionGroupService) Create(ctx context.Context, orgPublicID uuid.UUID, req dto.CreateDimensionGroupRequestModel, dryRun bool) (*dto.DimensionGroupDetailResponseModel, string, error) {
	// Get organization to find its internal ID
	org, err := s.orgRepo.GetByPublicID(ctx, orgPublicID)
	if err != nil {
		return nil, "", err
	}

	config, err := preparedConfig(req.Config)
	if err != nil {
		return nil, "", err
	}

	group, err := s.repo.Create(ctx, req.Name, req.Description, config, org.ID, dryRun)
	if err != nil {
		return nil, "", err
	}

	response := s.toDetailDTO(group)
	return &response, repository.DimensionGroupETag(group), nil
}

// Update updates a dimension group within an organization
func (s *dimensionGroupService) Update(ctx context.Context, publicID uuid.UUID, orgPublicID uuid.UUID, req dto.UpdateDimensionGroupRequestModel, ifMatch string, dryRun bool) (*dto.DimensionGroupDetailResponseModel, string, error) {
	org, err := s.orgRepo.GetByPublicID(ctx, orgPublicID)
	if err != nil {
		return nil, "", err
	}

	var name, description *string

	if req.Name != "" {
		name = &req.Name
	}

	if req.Description != "" {
		description = &req.Description
	}

	// A changed type is checked before the config itself: the rules naming a
	// dimension being made open are among its blockers, and listing them with
	// the rest says more than refusing the first one.
	var change repository.TypeChange
	if req.Config != nil {
		existing, err := s.repo.GetByPublicID(ctx, publicID, org.ID)
		if err != nil {
			return nil, "", err
		}
		// The checks below read the group as it is now. A caller who read an
		// older version is told so first, not refused over a change they
		// never saw; the save checks If-Match again under the group's lock.
		if !precondition.Matches(ifMatch, repository.DimensionGroupETag(existing)) {
			return nil, "", precondition.ErrStale
		}
		previous, err := s.mapToConfig(existing.Config)
		if err != nil {
			return nil, "", err
		}
		change.Opened, change.Fixed = req.Config.ChangedTypes(previous)
		for _, dimension := range change.Fixed {
			if len(req.Config.Dimensions[dimension]) == 0 {
				return nil, "", apperrors.NewValidationError(fmt.Sprintf(
					"dimension %q is being made %s, so it needs its values listed", dimension, req.Config.TypeOf(dimension)))
			}
		}
		if len(change.Opened) > 0 {
			apps, err := s.repo.ApplicationsOn(ctx, existing.ID)
			if err != nil {
				return nil, "", err
			}
			if blockers := openingBlockers(req.Config, apps, change.Opened); len(blockers) > 0 {
				return nil, "", openingRefusal(change.Opened, blockers)
			}
		}
	}

	config, err := preparedConfig(req.Config)
	if err != nil {
		return nil, "", err
	}

	group, err := s.repo.Update(ctx, publicID, name, description, config, org.ID, change, ifMatch, dryRun)
	var active *repository.ActiveOpenValuesError
	if errors.As(err, &active) {
		return nil, "", fixingRefusal(change.Fixed, active)
	}
	if err != nil {
		return nil, "", err
	}

	response := s.toDetailDTO(group)
	return &response, repository.DimensionGroupETag(group), nil
}

// Delete deletes a dimension group within an organization
func (s *dimensionGroupService) Delete(ctx context.Context, publicID uuid.UUID, orgPublicID uuid.UUID, ifMatch string, dryRun bool) error {
	org, err := s.orgRepo.GetByPublicID(ctx, orgPublicID)
	if err != nil {
		return err
	}

	err = s.repo.Delete(ctx, publicID, org.ID, ifMatch, dryRun)
	var inUse *repository.DimensionGroupInUseError
	if errors.As(err, &inUse) {
		names := make([]string, len(inUse.Applications))
		for i, app := range inUse.Applications {
			names[i] = app.Name
		}
		return apperrors.NewConflictError(fmt.Sprintf(
			"the dimension group is used by %s; reassign them to another dimension group first", strings.Join(names, ", ")))
	}
	return err
}

// GetAllValidCombinations retrieves all valid combinations for a dimension group within an organization
func (s *dimensionGroupService) GetAllValidCombinations(ctx context.Context, publicID uuid.UUID, orgPublicID uuid.UUID) (*dto.DimensionGroupValidCombinationsResponseModel, error) {
	org, err := s.orgRepo.GetByPublicID(ctx, orgPublicID)
	if err != nil {
		return nil, err
	}

	group, err := s.repo.GetByPublicID(ctx, publicID, org.ID)
	if err != nil {
		return nil, err
	}

	config, err := s.mapToConfig(group.Config)
	if err != nil {
		return nil, err
	}

	validator := logic.NewDimensionValidatorFromConfig(config)
	combinations := validator.GetAllValidCombinations()
	openDimensions := make([][]string, len(combinations))
	for i, combination := range combinations {
		openDimensions[i] = validator.OpenDimensionsThatApply(combination)
		if openDimensions[i] == nil {
			openDimensions[i] = []string{}
		}
	}

	return &dto.DimensionGroupValidCombinationsResponseModel{
		Dimensions:     config.DimensionNames(),
		Combinations:   combinations,
		OpenDimensions: openDimensions,
		Total:          len(combinations),
	}, nil
}

// FilterValidCombinations retrieves valid dimension values based on provided filters
func (s *dimensionGroupService) FilterValidCombinations(ctx context.Context, publicID uuid.UUID, orgPublicID uuid.UUID, filters map[string]string) (*dto.FilterValidCombinationsResponseModel, error) {
	org, err := s.orgRepo.GetByPublicID(ctx, orgPublicID)
	if err != nil {
		return nil, err
	}

	group, err := s.repo.GetByPublicID(ctx, publicID, org.ID)
	if err != nil {
		return nil, err
	}

	config, err := s.mapToConfig(group.Config)
	if err != nil {
		return nil, err
	}

	validator := logic.NewDimensionValidatorFromConfig(config)
	allPossibleValues := validator.PossibleValues(filters)
	dimensions := config.DimensionNames()
	// An open dimension declares no values to offer.
	for _, dimension := range config.OpenDimensions() {
		allPossibleValues[dimension] = []string{}
	}

	// For dimensions that are already in filters, only return the selected value
	possibleValues := make(map[string][]string)
	for dimension, values := range allPossibleValues {
		if selectedValue, isSelected := filters[dimension]; isSelected {
			possibleValues[dimension] = []string{selectedValue}
		} else {
			possibleValues[dimension] = values
		}
	}

	return &dto.FilterValidCombinationsResponseModel{
		Dimensions:     dimensions,
		PossibleValues: possibleValues,
		AppliedFilters: filters,
	}, nil
}

// toListDTO converts an Ent dimension group to a list DTO
func (s *dimensionGroupService) toListDTO(group *ent.DimensionGroup) dto.DimensionGroupListResponseModel {
	return dto.DimensionGroupListResponseModel{
		ETag:        repository.DimensionGroupETag(group),
		ID:          group.PublicID,
		Name:        group.Name,
		Description: group.Description,
	}
}

// toDetailDTO converts an Ent dimension group to a detail DTO
func (s *dimensionGroupService) toDetailDTO(group *ent.DimensionGroup) dto.DimensionGroupDetailResponseModel {
	config, _ := s.mapToConfig(group.Config)
	// Filled on the way out as well as on the way in, so that a group stored
	// before colors existed still answers with one per value and nothing has to
	// be migrated.
	config = config.WithValueColors().WithDimensionTypes()

	return dto.DimensionGroupDetailResponseModel{
		ID:          group.PublicID,
		Name:        group.Name,
		Description: group.Description,
		Config:      config,
	}
}

// preparedConfig validates the dimension names, types, values, colors and rules a caller
// supplied and fills in the colors and types it left out, so that what is stored is what the next read will return.
func preparedConfig(config *logic.DimensionConfig) (*logic.DimensionConfig, error) {
	if config == nil {
		return nil, nil
	}
	if err := config.ValidateDimensionNames(); err != nil {
		return nil, apperrors.NewValidationError(err.Error())
	}
	if err := config.ValidateDimensionTypes(); err != nil {
		return nil, apperrors.NewValidationError(err.Error())
	}
	if err := config.ValidateDimensionValues(); err != nil {
		return nil, apperrors.NewValidationError(err.Error())
	}
	if err := config.ValidateValueColors(); err != nil {
		return nil, apperrors.NewValidationError(err.Error())
	}
	if err := config.ValidateRules(); err != nil {
		return nil, apperrors.NewValidationError(err.Error())
	}
	return config.WithValueColors().WithDimensionTypes(), nil
}

// mapToConfig converts map[string]interface{} to DimensionConfig
func (s *dimensionGroupService) mapToConfig(configMap map[string]interface{}) (*logic.DimensionConfig, error) {
	return logic.DimensionConfigFromMap(configMap)
}

func (s *dimensionGroupService) Resolve(ctx context.Context, orgPublicID uuid.UUID, idOrName string) (*dto.DimensionGroupListResponseModel, error) {
	groups, err := s.GetAllByOrganizationPublicID(ctx, orgPublicID)
	if err != nil {
		return nil, err
	}
	return resolveByIDOrName(groups, idOrName, "dimension group",
		func(g dto.DimensionGroupListResponseModel) uuid.UUID { return g.ID },
		func(g dto.DimensionGroupListResponseModel) string { return g.Name })
}
