package service

import (
	"context"
	"fmt"
	"launchbay/ent"
	"launchbay/internal/dto"
	"launchbay/internal/logger"
	"launchbay/internal/repository"
	"launchbay/internal/storage"

	"github.com/google/uuid"
)

// ArtifactService defines the interface for artifact business logic
type ArtifactService interface {
	GetAllByVersionPublicID(ctx context.Context, orgPublicID uuid.UUID, appGroupPublicID uuid.UUID, appPublicID uuid.UUID, versionPublicID uuid.UUID) ([]dto.ArtifactListResponseModel, error)
	GetByPublicID(ctx context.Context, publicID uuid.UUID, orgPublicID uuid.UUID, appGroupPublicID uuid.UUID, appPublicID uuid.UUID, versionPublicID uuid.UUID) (*dto.ArtifactDetailResponseModel, error)
	RequestUpload(ctx context.Context, orgPublicID uuid.UUID, appGroupPublicID uuid.UUID, appPublicID uuid.UUID, versionPublicID uuid.UUID, req dto.RequestArtifactUploadRequestModel) (*dto.RequestArtifactUploadResponseModel, error)
	CompleteUpload(ctx context.Context, publicID uuid.UUID, orgPublicID uuid.UUID, appGroupPublicID uuid.UUID, appPublicID uuid.UUID, versionPublicID uuid.UUID, req dto.CompleteArtifactUploadRequestModel) (*dto.ArtifactDetailResponseModel, error)
	Delete(ctx context.Context, publicID uuid.UUID, orgPublicID uuid.UUID, appGroupPublicID uuid.UUID, appPublicID uuid.UUID, versionPublicID uuid.UUID) error
}

// artifactService implements ArtifactService
type artifactService struct {
	repo         repository.ArtifactRepository
	versionRepo  repository.VersionRepository
	appRepo      repository.ApplicationRepository
	appGroupRepo repository.ApplicationGroupRepository
	orgRepo      repository.OrganizationRepository
	storage      ArtifactStore
}

// ArtifactStore is the storage artifact uploads go to.
type ArtifactStore interface {
	// Backend is the kind of store, "gcs" or "s3", which an upload reports
	// as its upload_type.
	Backend() string
	GeneratePresignedURL(ctx context.Context, objectPath string, contentType string) (string, error)
	VerifyObject(ctx context.Context, objectPath string) (bool, error)
	DeleteObject(ctx context.Context, objectPath string) error
}

// ErrArtifactStorageNotConfigured is what uploading, completing an upload and
// deleting an artifact return when the installation has no artifact storage.
var ErrArtifactStorageNotConfigured = storage.ErrNotConfigured

// NewArtifactService creates a new artifact service. storage may be nil, when
// no artifact storage is configured: artifact records can then be read, and
// everything that needs storage returns ErrArtifactStorageNotConfigured.
func NewArtifactService(
	repo repository.ArtifactRepository,
	versionRepo repository.VersionRepository,
	appRepo repository.ApplicationRepository,
	appGroupRepo repository.ApplicationGroupRepository,
	orgRepo repository.OrganizationRepository,
	storage ArtifactStore,
) ArtifactService {
	return &artifactService{
		repo:         repo,
		versionRepo:  versionRepo,
		appRepo:      appRepo,
		appGroupRepo: appGroupRepo,
		orgRepo:      orgRepo,
		storage:      storage,
	}
}

// GetAllByVersionPublicID retrieves all artifacts for a version
func (s *artifactService) GetAllByVersionPublicID(ctx context.Context, orgPublicID uuid.UUID, appGroupPublicID uuid.UUID, appPublicID uuid.UUID, versionPublicID uuid.UUID) ([]dto.ArtifactListResponseModel, error) {
	org, err := s.orgRepo.GetByPublicID(ctx, orgPublicID)
	if err != nil {
		return nil, err
	}

	appGroup, err := s.appGroupRepo.GetByPublicID(ctx, appGroupPublicID, org.ID)
	if err != nil {
		return nil, err
	}

	app, err := s.appRepo.GetByPublicID(ctx, appPublicID, appGroup.ID)
	if err != nil {
		return nil, err
	}

	ver, err := s.versionRepo.GetByPublicID(ctx, versionPublicID, app.ID)
	if err != nil {
		return nil, err
	}

	artifacts, err := s.repo.GetAllByVersionID(ctx, ver.ID)
	if err != nil {
		return nil, err
	}

	response := make([]dto.ArtifactListResponseModel, len(artifacts))
	for i, art := range artifacts {
		response[i] = s.toListDTO(art)
	}

	return response, nil
}

// GetByPublicID retrieves an artifact by its public ID within a version
func (s *artifactService) GetByPublicID(ctx context.Context, publicID uuid.UUID, orgPublicID uuid.UUID, appGroupPublicID uuid.UUID, appPublicID uuid.UUID, versionPublicID uuid.UUID) (*dto.ArtifactDetailResponseModel, error) {
	org, err := s.orgRepo.GetByPublicID(ctx, orgPublicID)
	if err != nil {
		return nil, err
	}

	appGroup, err := s.appGroupRepo.GetByPublicID(ctx, appGroupPublicID, org.ID)
	if err != nil {
		return nil, err
	}

	app, err := s.appRepo.GetByPublicID(ctx, appPublicID, appGroup.ID)
	if err != nil {
		return nil, err
	}

	ver, err := s.versionRepo.GetByPublicID(ctx, versionPublicID, app.ID)
	if err != nil {
		return nil, err
	}

	art, err := s.repo.GetByPublicID(ctx, publicID, ver.ID)
	if err != nil {
		return nil, err
	}

	response := s.toDetailDTO(art)
	return &response, nil
}

// RequestUpload initiates an artifact upload and returns a presigned URL
func (s *artifactService) RequestUpload(ctx context.Context, orgPublicID uuid.UUID, appGroupPublicID uuid.UUID, appPublicID uuid.UUID, versionPublicID uuid.UUID, req dto.RequestArtifactUploadRequestModel) (*dto.RequestArtifactUploadResponseModel, error) {
	if s.storage == nil {
		return nil, ErrArtifactStorageNotConfigured
	}
	org, err := s.orgRepo.GetByPublicID(ctx, orgPublicID)
	if err != nil {
		return nil, err
	}

	appGroup, err := s.appGroupRepo.GetByPublicID(ctx, appGroupPublicID, org.ID)
	if err != nil {
		return nil, err
	}

	app, err := s.appRepo.GetByPublicID(ctx, appPublicID, appGroup.ID)
	if err != nil {
		return nil, err
	}

	ver, err := s.versionRepo.GetByPublicID(ctx, versionPublicID, app.ID)
	if err != nil {
		return nil, err
	}

	// Create the artifact record
	art, err := s.repo.Create(ctx, req.Name, req.Size, req.Checksum, ver.ID)
	if err != nil {
		return nil, err
	}

	// Generate the storage path: {org_id}/{app_id}/{version_id}/{artifact_id}/{filename}
	storagePath := fmt.Sprintf("%s/%s/%s/%s/%s", orgPublicID, appPublicID, versionPublicID, art.PublicID, req.Name)

	// Generate presigned URL for upload
	uploadURL, err := s.storage.GeneratePresignedURL(ctx, storagePath, "application/octet-stream")
	if err != nil {
		return nil, fmt.Errorf("failed to generate presigned URL: %w", err)
	}

	// Update the artifact with the storage path
	_, err = s.repo.UpdateStatus(ctx, art.PublicID, "pending", &storagePath, ver.ID)
	if err != nil {
		return nil, err
	}

	return &dto.RequestArtifactUploadResponseModel{
		ID:         art.PublicID,
		UploadURL:  uploadURL,
		UploadType: s.storage.Backend(),
	}, nil
}

// CompleteUpload marks an artifact upload as complete after verifying the upload
func (s *artifactService) CompleteUpload(ctx context.Context, publicID uuid.UUID, orgPublicID uuid.UUID, appGroupPublicID uuid.UUID, appPublicID uuid.UUID, versionPublicID uuid.UUID, req dto.CompleteArtifactUploadRequestModel) (*dto.ArtifactDetailResponseModel, error) {
	if s.storage == nil {
		return nil, ErrArtifactStorageNotConfigured
	}
	org, err := s.orgRepo.GetByPublicID(ctx, orgPublicID)
	if err != nil {
		return nil, err
	}

	appGroup, err := s.appGroupRepo.GetByPublicID(ctx, appGroupPublicID, org.ID)
	if err != nil {
		return nil, err
	}

	app, err := s.appRepo.GetByPublicID(ctx, appPublicID, appGroup.ID)
	if err != nil {
		return nil, err
	}

	ver, err := s.versionRepo.GetByPublicID(ctx, versionPublicID, app.ID)
	if err != nil {
		return nil, err
	}

	art, err := s.repo.GetByPublicID(ctx, publicID, ver.ID)
	if err != nil {
		return nil, err
	}

	// Determine the new status based on success
	newStatus := "ready"
	if !req.Success {
		newStatus = "failed"
	}

	// If successful, verify the object exists in storage
	if req.Success && art.StoragePath != "" {
		exists, err := s.storage.VerifyObject(ctx, art.StoragePath)

		if err != nil {
			logger.Error(fmt.Sprintf("failed to verify object in storage: %v\n", err))
			err := s.repo.Delete(ctx, publicID, ver.ID)
			if err != nil {
				return nil, fmt.Errorf("failed to delete artifact after failed verification: %w", err)
			}
			return nil, fmt.Errorf("failed to verify object in storage. Deleted artifact object: %w", err)

		}
		if !exists {
			newStatus = "failed"
		}
	}

	// Update the artifact status
	updatedArt, err := s.repo.UpdateStatus(ctx, publicID, newStatus, nil, ver.ID)
	if err != nil {
		return nil, err
	}

	response := s.toDetailDTO(updatedArt)
	return &response, nil
}

// Delete deletes an artifact and its storage
func (s *artifactService) Delete(ctx context.Context, publicID uuid.UUID, orgPublicID uuid.UUID, appGroupPublicID uuid.UUID, appPublicID uuid.UUID, versionPublicID uuid.UUID) error {
	if s.storage == nil {
		return ErrArtifactStorageNotConfigured
	}
	org, err := s.orgRepo.GetByPublicID(ctx, orgPublicID)
	if err != nil {
		return err
	}

	appGroup, err := s.appGroupRepo.GetByPublicID(ctx, appGroupPublicID, org.ID)
	if err != nil {
		return err
	}

	app, err := s.appRepo.GetByPublicID(ctx, appPublicID, appGroup.ID)
	if err != nil {
		return err
	}

	ver, err := s.versionRepo.GetByPublicID(ctx, versionPublicID, app.ID)
	if err != nil {
		return err
	}

	art, err := s.repo.GetByPublicID(ctx, publicID, ver.ID)
	if err != nil {
		return err
	}

	// Delete from storage if it exists
	if art.StoragePath != "" {
		if err := s.storage.DeleteObject(ctx, art.StoragePath); err != nil {
			// Log error but don't fail the deletion
			fmt.Printf("failed to delete artifact from storage: %v\n", err)
		}
	}

	return s.repo.Delete(ctx, publicID, ver.ID)
}

// toListDTO converts an Ent artifact to a list DTO
func (s *artifactService) toListDTO(art *ent.Artifact) dto.ArtifactListResponseModel {
	return dto.ArtifactListResponseModel{
		ID:        art.PublicID,
		Name:      art.Name,
		Size:      art.Size,
		Checksum:  art.Checksum,
		Status:    art.Status.String(),
		CreatedAt: art.CreatedAt,
	}
}

// toDetailDTO converts an Ent artifact to a detail DTO
func (s *artifactService) toDetailDTO(art *ent.Artifact) dto.ArtifactDetailResponseModel {
	return dto.ArtifactDetailResponseModel{
		ID:          art.PublicID,
		Name:        art.Name,
		Size:        art.Size,
		Checksum:    art.Checksum,
		Status:      art.Status.String(),
		StoragePath: art.StoragePath,
		CreatedAt:   art.CreatedAt,
		UpdatedAt:   art.UpdatedAt,
	}
}
