package service

import (
	"context"
	"fmt"
	"launchbay/ent"
	"launchbay/internal/dto"
	apperrors "launchbay/internal/errors"
	"launchbay/internal/logger"
	"launchbay/internal/logic"
	"launchbay/internal/repository"
	"launchbay/internal/util"
	"launchbay/internal/validation"

	"github.com/google/uuid"
)

// VersionQueryParams defines filtering and pagination options for version queries
type VersionQueryParams struct {
	IncludeDrafts bool
	VersionFilter string
	Limit         int
	Offset        int
}

// VersionService defines the interface for version business logic
type VersionService interface {
	GetAllByApplicationPublicID(ctx context.Context, orgPublicID uuid.UUID, appGroupPublicID uuid.UUID, appPublicID uuid.UUID, includeDrafts bool) ([]dto.VersionListResponseModel, error)
	GetAllByApplicationPublicIDPaginated(ctx context.Context, orgPublicID uuid.UUID, appGroupPublicID uuid.UUID, appPublicID uuid.UUID, params VersionQueryParams) (dto.PaginatedResponse[dto.VersionListResponseModel], error)
	GetByPublicID(ctx context.Context, publicID uuid.UUID, orgPublicID uuid.UUID, appGroupPublicID uuid.UUID, appPublicID uuid.UUID) (*dto.VersionDetailResponseModel, error)
	GetByVersion(ctx context.Context, versionStr string, orgPublicID uuid.UUID, appGroupPublicID uuid.UUID, appPublicID uuid.UUID) (*dto.VersionDetailResponseModel, error)
	LookupByPublicID(ctx context.Context, publicID uuid.UUID) (*dto.VersionLookupResponseModel, error)
	Create(ctx context.Context, orgPublicID uuid.UUID, appGroupPublicID uuid.UUID, appPublicID uuid.UUID, req dto.CreateVersionRequestModel) (*dto.VersionDetailResponseModel, error)
	Update(ctx context.Context, publicID uuid.UUID, orgPublicID uuid.UUID, appGroupPublicID uuid.UUID, appPublicID uuid.UUID, req dto.UpdateVersionRequestModel) (*dto.VersionDetailResponseModel, error)
	Publish(ctx context.Context, publicID uuid.UUID, orgPublicID uuid.UUID, appGroupPublicID uuid.UUID, appPublicID uuid.UUID) (*dto.VersionDetailResponseModel, error)
	Delete(ctx context.Context, publicID uuid.UUID, orgPublicID uuid.UUID, appGroupPublicID uuid.UUID, appPublicID uuid.UUID) error
	GetReleaseTree(ctx context.Context, orgPublicID uuid.UUID, appGroupPublicID uuid.UUID, appPublicID uuid.UUID, before string, releases int) (*dto.ReleaseTreeDetailResponseModel, error)
}

// versionService implements VersionService
type versionService struct {
	repo         repository.VersionRepository
	appRepo      repository.ApplicationRepository
	appGroupRepo repository.ApplicationGroupRepository
	orgRepo      repository.OrganizationRepository
	// currentVersionRepo says which versions are live where, for the release
	// tree.
	currentVersionRepo repository.ApplicationCurrentVersionRepository
}

// NewVersionService creates a new version service
func NewVersionService(repo repository.VersionRepository, appRepo repository.ApplicationRepository, appGroupRepo repository.ApplicationGroupRepository, orgRepo repository.OrganizationRepository, currentVersionRepo repository.ApplicationCurrentVersionRepository) VersionService {
	return &versionService{
		repo:               repo,
		appRepo:            appRepo,
		appGroupRepo:       appGroupRepo,
		orgRepo:            orgRepo,
		currentVersionRepo: currentVersionRepo,
	}
}

// GetAllByApplicationPublicID retrieves all versions for an application
func (s *versionService) GetAllByApplicationPublicID(ctx context.Context, orgPublicID uuid.UUID, appGroupPublicID uuid.UUID, appPublicID uuid.UUID, includeDrafts bool) ([]dto.VersionListResponseModel, error) {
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

	versions, err := s.repo.GetAllByApplicationID(ctx, app.ID, includeDrafts)
	if err != nil {
		return nil, err
	}

	response := make([]dto.VersionListResponseModel, len(versions))
	for i, ver := range versions {
		response[i] = s.toListDTO(ver, deref(app.InfoURLKey))
	}

	return response, nil
}

// GetAllByApplicationPublicIDPaginated retrieves versions for an application with pagination and filtering
func (s *versionService) GetAllByApplicationPublicIDPaginated(ctx context.Context, orgPublicID uuid.UUID, appGroupPublicID uuid.UUID, appPublicID uuid.UUID, params VersionQueryParams) (dto.PaginatedResponse[dto.VersionListResponseModel], error) {
	org, err := s.orgRepo.GetByPublicID(ctx, orgPublicID)
	if err != nil {
		return dto.PaginatedResponse[dto.VersionListResponseModel]{}, err
	}

	appGroup, err := s.appGroupRepo.GetByPublicID(ctx, appGroupPublicID, org.ID)
	if err != nil {
		return dto.PaginatedResponse[dto.VersionListResponseModel]{}, err
	}

	app, err := s.appRepo.GetByPublicID(ctx, appPublicID, appGroup.ID)
	if err != nil {
		return dto.PaginatedResponse[dto.VersionListResponseModel]{}, err
	}

	repoParams := repository.VersionQueryParams{
		IncludeDrafts: params.IncludeDrafts,
		VersionFilter: params.VersionFilter,
		Limit:         params.Limit,
		Offset:        params.Offset,
	}

	versions, total, err := s.repo.GetAllByApplicationIDPaginated(ctx, app.ID, repoParams)
	if err != nil {
		return dto.PaginatedResponse[dto.VersionListResponseModel]{}, err
	}

	response := make([]dto.VersionListResponseModel, len(versions))
	for i, ver := range versions {
		response[i] = s.toListDTO(ver, deref(app.InfoURLKey))
	}

	return dto.NewPaginatedResponse(response, total, params.Limit, params.Offset), nil
}

// GetByPublicID retrieves a version by its public ID within an application
func (s *versionService) GetByPublicID(ctx context.Context, publicID uuid.UUID, orgPublicID uuid.UUID, appGroupPublicID uuid.UUID, appPublicID uuid.UUID) (*dto.VersionDetailResponseModel, error) {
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

	ver, err := s.repo.GetByPublicID(ctx, publicID, app.ID)
	if err != nil {
		return nil, err
	}

	response := s.toDetailDTO(ver)
	return &response, nil
}

// GetByVersion retrieves a version by its version string within an application
func (s *versionService) GetByVersion(ctx context.Context, versionStr string, orgPublicID uuid.UUID, appGroupPublicID uuid.UUID, appPublicID uuid.UUID) (*dto.VersionDetailResponseModel, error) {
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

	ver, err := s.repo.GetByVersion(ctx, versionStr, app.ID)
	if err != nil {
		return nil, err
	}

	response := s.toDetailDTO(ver)
	return &response, nil
}

// LookupByPublicID retrieves a version by its public ID with parent IDs (simplified lookup)
func (s *versionService) LookupByPublicID(ctx context.Context, publicID uuid.UUID) (*dto.VersionLookupResponseModel, error) {
	// Query version with edges loaded
	ver, err := s.repo.GetByPublicIDWithEdges(ctx, publicID)
	if err != nil {
		return nil, err
	}

	// Extract parent IDs from edges
	if ver.Edges.Application == nil {
		return nil, fmt.Errorf("version has no application")
	}
	if ver.Edges.Application.Edges.Applicationgroup == nil {
		return nil, fmt.Errorf("application has no application group")
	}
	if ver.Edges.Application.Edges.Applicationgroup.Edges.Organization == nil {
		return nil, fmt.Errorf("application group has no organization")
	}

	return &dto.VersionLookupResponseModel{
		ID:             ver.PublicID,
		Version:        ver.Version,
		Draft:          ver.Draft,
		OrganizationID: ver.Edges.Application.Edges.Applicationgroup.Edges.Organization.PublicID,
		AppGroupID:     ver.Edges.Application.Edges.Applicationgroup.PublicID,
		ApplicationID:  ver.Edges.Application.PublicID,
	}, nil
}

// Create creates a new version
func (s *versionService) Create(ctx context.Context, orgPublicID uuid.UUID, appGroupPublicID uuid.UUID, appPublicID uuid.UUID, req dto.CreateVersionRequestModel) (*dto.VersionDetailResponseModel, error) {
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

	if err := validateMetadataKeys(req.Metadata); err != nil {
		return nil, err
	}

	// Determine if this is a draft (default to false)
	draft := false
	if req.Draft != nil {
		draft = *req.Draft
	}

	// Only validate version against application's version requirements if not a draft
	if !draft {
		versionRequirements := util.ConvertMapToVersionRequirements(app.VersionRequirements)
		if err := validation.ValidateVersionAgainstRequirements(req.Version, req.Metadata, versionRequirements, true); err != nil {
			return nil, err
		}
	}

	ver, err := s.repo.Create(ctx, req.Version, draft, req.Metadata, app.ID)
	if err != nil {
		if ent.IsConstraintError(err) {
			logger.Warn("Attempted to create duplicate version", "version", req.Version, "applicationID", app.ID, "error", err)
			return nil, apperrors.NewValidationErrorf("version %q already exists for this application", req.Version)
		}
		return nil, err
	}

	response := s.toDetailDTO(ver)
	return &response, nil
}

// Update updates a version within an application
func (s *versionService) Update(ctx context.Context, publicID uuid.UUID, orgPublicID uuid.UUID, appGroupPublicID uuid.UUID, appPublicID uuid.UUID, req dto.UpdateVersionRequestModel) (*dto.VersionDetailResponseModel, error) {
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

	// Get the existing version to determine final values
	existingVer, err := s.repo.GetByPublicID(ctx, publicID, app.ID)
	if err != nil {
		return nil, err
	}

	var version *string

	// Determine final version string and metadata for validation
	finalVersion := existingVer.Version
	finalMetadata := existingVer.Metadata
	isDraft := existingVer.Draft

	if req.Version != "" {
		version = &req.Version
		finalVersion = req.Version
	}

	if req.Metadata != nil {
		if err := validateMetadataKeys(req.Metadata); err != nil {
			return nil, err
		}
		finalMetadata = req.Metadata
	}

	if !isDraft {
		// Validate version against application's version requirements
		versionRequirements := util.ConvertMapToVersionRequirements(app.VersionRequirements)
		//we'll check artifacts separately so don't do that here
		if err := validation.ValidateVersionAgainstRequirements(finalVersion, finalMetadata, versionRequirements, false); err != nil {
			return nil, err
		}
		if err := validation.ValidateVersionArtifacts(ctx, existingVer, versionRequirements); err != nil {
			return nil, err
		}
	}

	ver, err := s.repo.Update(ctx, publicID, version, req.Metadata, app.ID)
	if err != nil {
		return nil, err
	}

	response := s.toDetailDTO(ver)
	return &response, nil
}

// validateMetadataKeys refuses top-level metadata keys that cannot be
// template variables. Every key becomes one when the version is deployed, so
// one such key fails every step of every deploy of it. Keys nested inside a
// value are not variables and are not checked. Drafts are held to it too, and
// publishing checks again.
func validateMetadataKeys(metadata map[string]interface{}) error {
	keys := make([]string, 0, len(metadata))
	for key := range metadata {
		keys = append(keys, key)
	}
	if err := logic.ValidateVariableNames("version metadata key", keys); err != nil {
		return apperrors.NewValidationError(err.Error())
	}
	return nil
}

// Publish publishes a draft version (validates and sets draft to false)
func (s *versionService) Publish(ctx context.Context, publicID uuid.UUID, orgPublicID uuid.UUID, appGroupPublicID uuid.UUID, appPublicID uuid.UUID) (*dto.VersionDetailResponseModel, error) {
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

	// Get the version to validate
	ver, err := s.repo.GetByPublicID(ctx, publicID, app.ID)
	if err != nil {
		return nil, err
	}

	// A draft saved before metadata keys were checked could still carry one
	// that would fail every deploy of it.
	if err := validateMetadataKeys(ver.Metadata); err != nil {
		return nil, err
	}

	// Validate version against application's version requirements before publishing
	versionRequirements := util.ConvertMapToVersionRequirements(app.VersionRequirements)
	//we'll check artifacts separately so don't do that here
	if err := validation.ValidateVersionAgainstRequirements(ver.Version, ver.Metadata, versionRequirements, false); err != nil {
		return nil, err
	}

	if err := validation.ValidateVersionArtifacts(ctx, ver, versionRequirements); err != nil {
		return nil, err
	}

	// Publish the version
	publishedVer, err := s.repo.Publish(ctx, publicID, app.ID)
	if err != nil {
		return nil, err
	}

	response := s.toDetailDTO(publishedVer)
	return &response, nil
}

// Delete deletes a version within an application
func (s *versionService) Delete(ctx context.Context, publicID uuid.UUID, orgPublicID uuid.UUID, appGroupPublicID uuid.UUID, appPublicID uuid.UUID) error {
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

	err = s.repo.Delete(ctx, publicID, app.ID)
	if locked, ok := repository.IsTargetLockedError(err); ok {
		return apperrors.NewConflictError(fmt.Sprintf(
			"the version cannot be deleted while rollout %s has yet to deploy it to (%s); stop the rollout, or wait for it to end",
			locked.RolloutID, describeTarget(locked.Targets)))
	}
	return err
}

// toListDTO converts an Ent version to a list DTO, with its info URL by the
// application's info URL key.
func (s *versionService) toListDTO(ver *ent.Version, infoURLKey string) dto.VersionListResponseModel {
	return dto.VersionListResponseModel{
		ID:        ver.PublicID,
		Version:   ver.Version,
		Draft:     ver.Draft,
		CreatedAt: ver.CreatedAt,
		InfoURL:   logic.InfoURL(ver.Metadata, infoURLKey),
	}
}

// toDetailDTO converts an Ent version to a detail DTO
func (s *versionService) toDetailDTO(ver *ent.Version) dto.VersionDetailResponseModel {
	return dto.VersionDetailResponseModel{
		ID:        ver.PublicID,
		Version:   ver.Version,
		Draft:     ver.Draft,
		CreatedAt: ver.CreatedAt,
		Metadata:  ver.Metadata,
	}
}
