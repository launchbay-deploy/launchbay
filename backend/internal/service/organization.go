package service

import (
	"context"
	"launchbay/ent"
	"launchbay/internal/auth"
	"launchbay/internal/dto"
	apperrors "launchbay/internal/errors"
	"launchbay/internal/repository"

	"github.com/google/uuid"
)

// OrganizationService defines the interface for organization business logic
type OrganizationService interface {
	GetAll(ctx context.Context) ([]dto.OrganizationListResponseModel, error)
	GetByPublicID(ctx context.Context, publicID uuid.UUID) (*dto.OrganizationDetailResponseModel, error)
	Create(ctx context.Context, req dto.CreateOrganizationRequestModel) (*dto.OrganizationDetailResponseModel, error)
	Update(ctx context.Context, publicID uuid.UUID, req dto.UpdateOrganizationRequestModel) (*dto.OrganizationDetailResponseModel, error)
	Delete(ctx context.Context, publicID uuid.UUID) error
}

// organizationService implements OrganizationService
type organizationService struct {
	repo repository.OrganizationRepository
}

// NewOrganizationService creates a new organization service
func NewOrganizationService(repo repository.OrganizationRepository) OrganizationService {
	return &organizationService{
		repo: repo,
	}
}

// GetAll retrieves all organizations
func (s *organizationService) GetAll(ctx context.Context) ([]dto.OrganizationListResponseModel, error) {
	authCtx, err := auth.RequireAuthContext(ctx)
	if err != nil {
		return nil, err
	}

	orgs, err := s.repo.GetAll(ctx)
	filteredOrgs := make([]*ent.Organization, 0)
	for _, org := range orgs {
		if authCtx.OrganizationID != org.PublicID {
			continue
		} else {
			filteredOrgs = append(filteredOrgs, org)
		}
	}
	if err != nil {
		return nil, err
	}

	response := make([]dto.OrganizationListResponseModel, len(filteredOrgs))
	for i, org := range filteredOrgs {
		response[i] = s.toListDTO(org)
	}

	return response, nil
}

// GetByPublicID retrieves an organization by its public ID
func (s *organizationService) GetByPublicID(ctx context.Context, publicID uuid.UUID) (*dto.OrganizationDetailResponseModel, error) {
	org, err := s.repo.GetByPublicID(ctx, publicID)
	if err != nil {
		return nil, err
	}

	response := s.toDetailDTO(org)
	return &response, nil
}

// Create creates a new organization
func (s *organizationService) Create(ctx context.Context, req dto.CreateOrganizationRequestModel) (*dto.OrganizationDetailResponseModel, error) {
	org, err := s.repo.Create(ctx, req.Name, req.DisplayName)
	if err != nil {
		return nil, err
	}

	response := s.toDetailDTO(org)
	return &response, nil
}

// Update updates an organization
func (s *organizationService) Update(ctx context.Context, publicID uuid.UUID, req dto.UpdateOrganizationRequestModel) (*dto.OrganizationDetailResponseModel, error) {
	// An organization's name is its slug and appears in URLs, so it cannot
	// change. Callers may still send the current value; only a different one is
	// an error, and it is reported rather than silently discarded.
	if req.Name != nil {
		current, err := s.repo.GetByPublicID(ctx, publicID)
		if err != nil {
			return nil, err
		}
		if *req.Name != current.Name {
			return nil, apperrors.NewValidationErrorf(
				"organization name cannot be changed (it is the URL slug); it is %q. Change display_name instead.",
				current.Name,
			)
		}
	}

	org, err := s.repo.Update(ctx, publicID, req.DisplayName)
	if err != nil {
		return nil, err
	}

	response := s.toDetailDTO(org)
	return &response, nil
}

// Delete deletes an organization
func (s *organizationService) Delete(ctx context.Context, publicID uuid.UUID) error {
	return s.repo.Delete(ctx, publicID)
}

// toListDTO converts an Ent organization to a list DTO
func (s *organizationService) toListDTO(org *ent.Organization) dto.OrganizationListResponseModel {
	return dto.OrganizationListResponseModel{
		ID:          org.PublicID,
		DisplayName: org.DisplayName,
		Name:        org.Name,
	}
}

// toDetailDTO converts an Ent organization to a detail DTO
func (s *organizationService) toDetailDTO(org *ent.Organization) dto.OrganizationDetailResponseModel {
	return dto.OrganizationDetailResponseModel{
		ID:          org.PublicID,
		Name:        org.Name,
		DisplayName: org.DisplayName,
	}
}
