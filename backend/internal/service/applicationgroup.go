package service

import (
	"context"
	"launchbay/ent"
	"launchbay/internal/dto"
	"launchbay/internal/repository"

	"github.com/google/uuid"
)

// ApplicationGroupService defines the interface for application group business logic
type ApplicationGroupService interface {
	GetAllByOrganizationPublicID(ctx context.Context, orgPublicID uuid.UUID) ([]dto.ApplicationGroupListResponseModel, error)
	GetByPublicID(ctx context.Context, publicID uuid.UUID, orgPublicID uuid.UUID) (*dto.ApplicationGroupDetailResponseModel, error)
	Create(ctx context.Context, orgPublicID uuid.UUID, req dto.CreateApplicationGroupRequestModel) (*dto.ApplicationGroupDetailResponseModel, error)
	Update(ctx context.Context, publicID uuid.UUID, orgPublicID uuid.UUID, req dto.UpdateApplicationGroupRequestModel) (*dto.ApplicationGroupDetailResponseModel, error)
	Delete(ctx context.Context, publicID uuid.UUID, orgPublicID uuid.UUID) error
	// Resolve finds an application group by its ID or its name.
	Resolve(ctx context.Context, orgPublicID uuid.UUID, idOrName string) (*dto.ApplicationGroupListResponseModel, error)
}

// applicationGroupService implements ApplicationGroupService
type applicationGroupService struct {
	repo    repository.ApplicationGroupRepository
	orgRepo repository.OrganizationRepository
}

// NewApplicationGroupService creates a new application group service
func NewApplicationGroupService(repo repository.ApplicationGroupRepository, orgRepo repository.OrganizationRepository) ApplicationGroupService {
	return &applicationGroupService{
		repo:    repo,
		orgRepo: orgRepo,
	}
}

// GetAllByOrganizationPublicID retrieves all application groups for an organization
func (s *applicationGroupService) GetAllByOrganizationPublicID(ctx context.Context, orgPublicID uuid.UUID) ([]dto.ApplicationGroupListResponseModel, error) {
	org, err := s.orgRepo.GetByPublicID(ctx, orgPublicID)
	if err != nil {
		return nil, err
	}

	groups, err := s.repo.GetAllByOrganizationID(ctx, org.ID)
	if err != nil {
		return nil, err
	}

	response := make([]dto.ApplicationGroupListResponseModel, len(groups))
	for i, group := range groups {
		response[i] = s.toListDTO(group)
	}

	return response, nil
}

// GetByPublicID retrieves an application group by its public ID within an organization
func (s *applicationGroupService) GetByPublicID(ctx context.Context, publicID uuid.UUID, orgPublicID uuid.UUID) (*dto.ApplicationGroupDetailResponseModel, error) {
	org, err := s.orgRepo.GetByPublicID(ctx, orgPublicID)
	if err != nil {
		return nil, err
	}

	group, err := s.repo.GetByPublicID(ctx, publicID, org.ID)
	if err != nil {
		return nil, err
	}

	response := s.toDetailDTO(group)
	return &response, nil
}

// Create creates a new application group
func (s *applicationGroupService) Create(ctx context.Context, orgPublicID uuid.UUID, req dto.CreateApplicationGroupRequestModel) (*dto.ApplicationGroupDetailResponseModel, error) {
	// Get organization to find its internal ID
	org, err := s.orgRepo.GetByPublicID(ctx, orgPublicID)
	if err != nil {
		return nil, err
	}

	group, err := s.repo.Create(ctx, req.Name, org.ID)
	if err != nil {
		return nil, err
	}

	response := s.toDetailDTO(group)
	return &response, nil
}

// Update updates an application group within an organization
func (s *applicationGroupService) Update(ctx context.Context, publicID uuid.UUID, orgPublicID uuid.UUID, req dto.UpdateApplicationGroupRequestModel) (*dto.ApplicationGroupDetailResponseModel, error) {
	org, err := s.orgRepo.GetByPublicID(ctx, orgPublicID)
	if err != nil {
		return nil, err
	}

	var name *string

	if req.Name != "" {
		name = &req.Name
	}

	group, err := s.repo.Update(ctx, publicID, name, org.ID)
	if err != nil {
		return nil, err
	}

	response := s.toDetailDTO(group)
	return &response, nil
}

// Delete deletes an application group within an organization
func (s *applicationGroupService) Delete(ctx context.Context, publicID uuid.UUID, orgPublicID uuid.UUID) error {
	org, err := s.orgRepo.GetByPublicID(ctx, orgPublicID)
	if err != nil {
		return err
	}

	return s.repo.Delete(ctx, publicID, org.ID)
}

// toListDTO converts an Ent application group to a list DTO
func (s *applicationGroupService) toListDTO(group *ent.ApplicationGroup) dto.ApplicationGroupListResponseModel {
	return dto.ApplicationGroupListResponseModel{
		ID:   group.PublicID,
		Name: group.Name,
	}
}

// toDetailDTO converts an Ent application group to a detail DTO
func (s *applicationGroupService) toDetailDTO(group *ent.ApplicationGroup) dto.ApplicationGroupDetailResponseModel {
	return dto.ApplicationGroupDetailResponseModel{
		ID:   group.PublicID,
		Name: group.Name,
	}
}

func (s *applicationGroupService) Resolve(ctx context.Context, orgPublicID uuid.UUID, idOrName string) (*dto.ApplicationGroupListResponseModel, error) {
	groups, err := s.GetAllByOrganizationPublicID(ctx, orgPublicID)
	if err != nil {
		return nil, err
	}
	return resolveByIDOrName(groups, idOrName, "application group",
		func(g dto.ApplicationGroupListResponseModel) uuid.UUID { return g.ID },
		func(g dto.ApplicationGroupListResponseModel) string { return g.Name })
}
