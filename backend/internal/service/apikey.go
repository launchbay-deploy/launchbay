package service

import (
	"context"
	"fmt"
	"launchbay/ent"
	"launchbay/internal/auth"
	"launchbay/internal/dto"
	"launchbay/internal/repository"
	"time"

	"github.com/google/uuid"
)

// APIKeyService defines the interface for API key business logic
type APIKeyService interface {
	Create(ctx context.Context, orgPublicID uuid.UUID, req dto.CreateAPIKeyRequestModel) (*dto.CreateAPIKeyResponseModel, error)
	List(ctx context.Context, orgPublicID uuid.UUID) ([]dto.APIKeyListResponseModel, error)
	GetByPublicID(ctx context.Context, orgPublicID, keyPublicID uuid.UUID) (*dto.APIKeyDetailResponseModel, error)
	Deactivate(ctx context.Context, orgPublicID, keyPublicID uuid.UUID) error
	Delete(ctx context.Context, orgPublicID, keyPublicID uuid.UUID) error
}

// apiKeyService implements APIKeyService
type apiKeyService struct {
	repo    repository.APIKeyRepository
	orgRepo repository.OrganizationRepository
}

// NewAPIKeyService creates a new API key service
func NewAPIKeyService(
	repo repository.APIKeyRepository,
	orgRepo repository.OrganizationRepository,
) APIKeyService {
	return &apiKeyService{
		repo:    repo,
		orgRepo: orgRepo,
	}
}

// Create creates a new API key for an organization
func (s *apiKeyService) Create(ctx context.Context, orgPublicID uuid.UUID, req dto.CreateAPIKeyRequestModel) (*dto.CreateAPIKeyResponseModel, error) {
	// Get organization
	org, err := s.orgRepo.GetByPublicID(ctx, orgPublicID)
	if err != nil {
		return nil, fmt.Errorf("organization not found")
	}

	// Parse expiration date if provided
	var expiresAt *time.Time
	if req.ExpiresAt != nil {
		parsed, err := time.Parse(time.RFC3339, *req.ExpiresAt)
		if err != nil {
			return nil, fmt.Errorf("invalid expires_at format, use ISO8601/RFC3339")
		}
		expiresAt = &parsed
	}

	// Generate API key
	key, prefix, hash, err := auth.GenerateAPIKey()
	if err != nil {
		return nil, fmt.Errorf("failed to generate API key: %w", err)
	}

	// Get user ID from context if available (for tracking who created the key)
	var createdByUserID *int
	if authCtx := auth.GetAuthContext(ctx); authCtx != nil && authCtx.AuthType == auth.AuthTypeUser {
		// Would need to look up internal user ID from public ID
		// For now, leave as nil
	}

	// Create API key in database
	apiKey, err := s.repo.Create(ctx, org.ID, req.Name, hash, prefix, expiresAt, createdByUserID)
	if err != nil {
		return nil, fmt.Errorf("failed to create API key: %w", err)
	}

	// Return response with full key (only time it's shown)
	response := &dto.CreateAPIKeyResponseModel{
		ID:        apiKey.PublicID,
		Name:      apiKey.Name,
		Key:       key, // IMPORTANT: Only shown once
		KeyPrefix: apiKey.KeyPrefix,
		CreatedAt: apiKey.CreatedAt.Format(time.RFC3339),
	}

	if !apiKey.ExpiresAt.IsZero() {
		expiresAtStr := apiKey.ExpiresAt.Format(time.RFC3339)
		response.ExpiresAt = &expiresAtStr
	}

	return response, nil
}

// List retrieves all API keys for an organization
func (s *apiKeyService) List(ctx context.Context, orgPublicID uuid.UUID) ([]dto.APIKeyListResponseModel, error) {
	// Get organization
	org, err := s.orgRepo.GetByPublicID(ctx, orgPublicID)
	if err != nil {
		return nil, fmt.Errorf("organization not found")
	}

	// Get all API keys
	keys, err := s.repo.ListByOrganizationID(ctx, org.ID)
	if err != nil {
		return nil, err
	}

	// Convert to response models
	response := make([]dto.APIKeyListResponseModel, len(keys))
	for i, key := range keys {
		response[i] = s.toListDTO(key)
	}

	return response, nil
}

// GetByPublicID retrieves a single API key by its public ID
func (s *apiKeyService) GetByPublicID(ctx context.Context, orgPublicID, keyPublicID uuid.UUID) (*dto.APIKeyDetailResponseModel, error) {
	// Get organization
	org, err := s.orgRepo.GetByPublicID(ctx, orgPublicID)
	if err != nil {
		return nil, fmt.Errorf("organization not found")
	}

	// Get API key
	key, err := s.repo.GetByPublicID(ctx, keyPublicID, org.ID)
	if err != nil {
		return nil, fmt.Errorf("API key not found")
	}

	response := s.toDetailDTO(key)
	return &response, nil
}

// Deactivate marks an API key as inactive
func (s *apiKeyService) Deactivate(ctx context.Context, orgPublicID, keyPublicID uuid.UUID) error {
	// Get organization
	org, err := s.orgRepo.GetByPublicID(ctx, orgPublicID)
	if err != nil {
		return fmt.Errorf("organization not found")
	}

	return s.repo.Deactivate(ctx, keyPublicID, org.ID)
}

// Delete removes an API key
func (s *apiKeyService) Delete(ctx context.Context, orgPublicID, keyPublicID uuid.UUID) error {
	// Get organization
	org, err := s.orgRepo.GetByPublicID(ctx, orgPublicID)
	if err != nil {
		return fmt.Errorf("organization not found")
	}

	return s.repo.Delete(ctx, keyPublicID, org.ID)
}

// toListDTO converts an API key entity to list response model
func (s *apiKeyService) toListDTO(key *ent.APIKey) dto.APIKeyListResponseModel {
	response := dto.APIKeyListResponseModel{
		ID:        key.PublicID,
		Name:      key.Name,
		KeyPrefix: key.KeyPrefix,
		IsActive:  key.IsActive,
		CreatedAt: key.CreatedAt.Format(time.RFC3339),
	}

	if !key.LastUsedAt.IsZero() {
		lastUsedAt := key.LastUsedAt.Format(time.RFC3339)
		response.LastUsedAt = &lastUsedAt
	}

	if !key.ExpiresAt.IsZero() {
		expiresAt := key.ExpiresAt.Format(time.RFC3339)
		response.ExpiresAt = &expiresAt
	}

	return response
}

// toDetailDTO converts an API key entity to detail response model
func (s *apiKeyService) toDetailDTO(key *ent.APIKey) dto.APIKeyDetailResponseModel {
	response := dto.APIKeyDetailResponseModel{
		ID:        key.PublicID,
		Name:      key.Name,
		KeyPrefix: key.KeyPrefix,
		IsActive:  key.IsActive,
		CreatedAt: key.CreatedAt.Format(time.RFC3339),
	}

	if !key.LastUsedAt.IsZero() {
		lastUsedAt := key.LastUsedAt.Format(time.RFC3339)
		response.LastUsedAt = &lastUsedAt
	}

	if !key.ExpiresAt.IsZero() {
		expiresAt := key.ExpiresAt.Format(time.RFC3339)
		response.ExpiresAt = &expiresAt
	}

	return response
}
