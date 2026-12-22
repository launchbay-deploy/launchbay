package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"launchbay/ent"
	"launchbay/ent/deploy"
	"launchbay/internal/dto"
	apperrors "launchbay/internal/errors"
	"launchbay/internal/execution"
	"launchbay/internal/logger"
	"launchbay/internal/logic"
	"launchbay/internal/queue"
	"launchbay/internal/repository"
	"launchbay/internal/satellitemsg"
	"launchbay/internal/secretref"
	"launchbay/internal/secrets"
	"launchbay/internal/targetvar"
	"launchbay/internal/templatevar"
	"launchbay/internal/util"
	"launchbay/internal/validation"
	"maps"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
)

// DeployQueryParams defines filtering and pagination options for deploy queries
type DeployQueryParams struct {
	Status        string
	VersionFilter string
	Limit         int
	Offset        int
}

// DeployOrigin is who started a deploy. The zero value is a deploy started
// with an API key: no user, no connected app.
type DeployOrigin struct {
	// UserID is the public ID of the user who started it.
	UserID *uuid.UUID
	// ConnectedAppID is the public ID of the connected app the user started it
	// through, when it came in under a grant.
	ConnectedAppID *uuid.UUID
	// APIKeyPrefix names the API key it came in with, when no user started it.
	APIKeyPrefix string
}

// DeployService defines the interface for deploy business logic
type DeployService interface {
	GetAllByApplicationPublicID(ctx context.Context, orgPublicID uuid.UUID, appGroupPublicID uuid.UUID, appPublicID uuid.UUID) ([]dto.DeployListResponseModel, error)
	GetAllByApplicationPublicIDPaginated(ctx context.Context, orgPublicID uuid.UUID, appGroupPublicID uuid.UUID, appPublicID uuid.UUID, params DeployQueryParams) (dto.PaginatedResponse[dto.DeployListResponseModel], error)
	GetByPublicID(ctx context.Context, publicID uuid.UUID, orgPublicID uuid.UUID, appGroupPublicID uuid.UUID, appPublicID uuid.UUID) (*dto.DeployDetailResponseModel, error)
	GetDeploymentsOverview(ctx context.Context, orgPublicID uuid.UUID) (*dto.DeploymentsOverviewResponseModel, error)
	Create(ctx context.Context, orgPublicID uuid.UUID, appGroupPublicID uuid.UUID, appPublicID uuid.UUID, req dto.CreateDeployRequestModel, origin DeployOrigin) (*dto.DeployDetailResponseModel, error)
	// CreateForRollout creates the deploy a rollout makes for one of its
	// deploy targets. It is Create in every respect but two: the deploy
	// records the rollout target it was made for, and the request must name
	// every value, a rotating dimension's included.
	CreateForRollout(ctx context.Context, orgPublicID uuid.UUID, appGroupPublicID uuid.UUID, appPublicID uuid.UUID, req dto.CreateDeployRequestModel, origin DeployOrigin, rolloutTargetID int) (*dto.DeployDetailResponseModel, error)
	// CheckForRollout says whether CreateForRollout would refuse the request
	// now, by doing everything it does short of creating the deploy.
	CheckForRollout(ctx context.Context, orgPublicID uuid.UUID, appGroupPublicID uuid.UUID, appPublicID uuid.UUID, req dto.CreateDeployRequestModel, origin DeployOrigin) error
	Preflight(ctx context.Context, orgPublicID uuid.UUID, appGroupPublicID uuid.UUID, appPublicID uuid.UUID, req dto.CreateDeployRequestModel) (*dto.DeployPreflightResponseModel, error)
	Update(ctx context.Context, publicID uuid.UUID, orgPublicID uuid.UUID, appGroupPublicID uuid.UUID, appPublicID uuid.UUID, req dto.UpdateDeployRequestModel) (*dto.DeployDetailResponseModel, error)
	Delete(ctx context.Context, publicID uuid.UUID, orgPublicID uuid.UUID, appGroupPublicID uuid.UUID, appPublicID uuid.UUID) error
	Cancel(ctx context.Context, publicID uuid.UUID, orgPublicID uuid.UUID, appGroupPublicID uuid.UUID, appPublicID uuid.UUID, mode string) (*dto.DeployDetailResponseModel, error)
	MarkDeploySuccess(ctx context.Context, deployID int) error
	MarkDeployFailure(ctx context.Context, deployID int) error
	// Locate finds a deploy anywhere in the organization by its public ID
	// and says which application it belongs to.
	Locate(ctx context.Context, orgPublicID uuid.UUID, deployPublicID uuid.UUID) (*ApplicationRef, error)
	// Search lists the organization's deploys matching search, newest first.
	Search(ctx context.Context, orgPublicID uuid.UUID, search DeploySearch) (*DeploySearchResult, error)
}

const (
	// DefaultDeploySearchLimit is how many deploys a search returns when the
	// caller does not say.
	DefaultDeploySearchLimit = 20
	// MaxDeploySearchLimit is the most deploys one search returns.
	MaxDeploySearchLimit = 100
)

// DeploySearch narrows a search of an organization's deploys. Every field left
// at its zero value is no restriction.
type DeploySearch struct {
	ApplicationID *uuid.UUID
	// Target holds dimension values, all or some of a deploy target's. A
	// deploy matches when its target has every one of them.
	Target        map[string]string
	Statuses      []string
	StartedAfter  *time.Time
	StartedBefore *time.Time
	// Limit is the page size: zero means the default, and anything above the
	// maximum is capped.
	Limit  int
	Offset int
}

// DeploySearchItem is one deploy found by a search, with its application.
type DeploySearchItem struct {
	dto.DeployListResponseModel
	Application ApplicationRef
}

// DeploySearchResult is one page of a search.
type DeploySearchResult struct {
	Deploys []DeploySearchItem
	// Limit is the page size actually used.
	Limit int
	// HasMore is true when later pages have more deploys.
	HasMore bool
}

// deployService implements DeployService
type deployService struct {
	repo                      repository.DeployRepository
	versionRepo               repository.VersionRepository
	appRepo                   repository.ApplicationRepository
	appGroupRepo              repository.ApplicationGroupRepository
	orgRepo                   repository.OrganizationRepository
	dimensionGroupRepo        repository.DimensionGroupRepository
	satelliteRepo             repository.SatelliteRepository
	satelliteJobRepo          repository.SatelliteJobRepository
	currentVersionRepo        repository.ApplicationCurrentVersionRepository
	deployStepRepo            repository.DeployStepRepository
	userRepo                  repository.UserRepository
	stepSequenceSchemaService StepSequenceSchemaService
	storage                   ArtifactURLSigner
	secretPinner              DeployReferencePinner
}

// ArtifactURLSigner signs a download URL for an artifact in storage.
type ArtifactURLSigner interface {
	GenerateDownloadURL(ctx context.Context, objectPath string) (string, error)
}

// NewDeployService builds the deploy service. storage may be nil, when no
// artifact storage is configured: a deploy then gets no artifact URLs.
func NewDeployService(
	repo repository.DeployRepository,
	versionRepo repository.VersionRepository,
	appRepo repository.ApplicationRepository,
	appGroupRepo repository.ApplicationGroupRepository,
	orgRepo repository.OrganizationRepository,
	dimensionGroupRepo repository.DimensionGroupRepository,
	satelliteRepo repository.SatelliteRepository,
	satelliteJobRepo repository.SatelliteJobRepository,
	currentVersionRepo repository.ApplicationCurrentVersionRepository,
	deployStepRepo repository.DeployStepRepository,
	userRepo repository.UserRepository,
	stepSequenceSchemaService StepSequenceSchemaService,
	storage ArtifactURLSigner,
	secretPinner DeployReferencePinner,
) DeployService {
	return &deployService{
		repo:                      repo,
		versionRepo:               versionRepo,
		appRepo:                   appRepo,
		appGroupRepo:              appGroupRepo,
		orgRepo:                   orgRepo,
		dimensionGroupRepo:        dimensionGroupRepo,
		satelliteRepo:             satelliteRepo,
		satelliteJobRepo:          satelliteJobRepo,
		currentVersionRepo:        currentVersionRepo,
		deployStepRepo:            deployStepRepo,
		userRepo:                  userRepo,
		stepSequenceSchemaService: stepSequenceSchemaService,
		storage:                   storage,
		secretPinner:              secretPinner,
	}
}

// GetAllByApplicationPublicID retrieves all deploys for an application
func (s *deployService) GetAllByApplicationPublicID(ctx context.Context, orgPublicID uuid.UUID, appGroupPublicID uuid.UUID, appPublicID uuid.UUID) ([]dto.DeployListResponseModel, error) {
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

	deploys, err := s.repo.GetAllByApplicationID(ctx, app.ID)
	if err != nil {
		return nil, err
	}

	response := make([]dto.DeployListResponseModel, len(deploys))
	for i, dep := range deploys {
		response[i] = s.toListDTO(dep)
	}

	return response, nil
}

// GetAllByApplicationPublicIDPaginated retrieves deploys for an application with pagination and filtering
func (s *deployService) GetAllByApplicationPublicIDPaginated(ctx context.Context, orgPublicID uuid.UUID, appGroupPublicID uuid.UUID, appPublicID uuid.UUID, params DeployQueryParams) (dto.PaginatedResponse[dto.DeployListResponseModel], error) {
	org, err := s.orgRepo.GetByPublicID(ctx, orgPublicID)
	if err != nil {
		return dto.PaginatedResponse[dto.DeployListResponseModel]{}, err
	}

	appGroup, err := s.appGroupRepo.GetByPublicID(ctx, appGroupPublicID, org.ID)
	if err != nil {
		return dto.PaginatedResponse[dto.DeployListResponseModel]{}, err
	}

	app, err := s.appRepo.GetByPublicID(ctx, appPublicID, appGroup.ID)
	if err != nil {
		return dto.PaginatedResponse[dto.DeployListResponseModel]{}, err
	}

	repoParams := repository.DeployQueryParams{
		Status:        params.Status,
		VersionFilter: params.VersionFilter,
		Limit:         params.Limit,
		Offset:        params.Offset,
	}

	deploys, total, err := s.repo.GetAllByApplicationIDPaginated(ctx, app.ID, repoParams)
	if err != nil {
		return dto.PaginatedResponse[dto.DeployListResponseModel]{}, err
	}

	response := make([]dto.DeployListResponseModel, len(deploys))
	for i, dep := range deploys {
		response[i] = s.toListDTO(dep)
	}

	return dto.NewPaginatedResponse(response, total, params.Limit, params.Offset), nil
}

// Locate finds a deploy anywhere in the organization. A deploy in another
// organization is not found.
func (s *deployService) Locate(ctx context.Context, orgPublicID uuid.UUID, deployPublicID uuid.UUID) (*ApplicationRef, error) {
	notFound := apperrors.NewNotFoundError(fmt.Sprintf("deploy %s not found", deployPublicID))
	dep, err := s.repo.GetByPublicIDOnly(ctx, deployPublicID)
	if err != nil {
		return nil, notFoundOr(err, notFound)
	}
	app := dep.Edges.Application
	if app == nil || app.Edges.Applicationgroup == nil || app.Edges.Applicationgroup.Edges.Organization == nil ||
		app.Edges.Applicationgroup.Edges.Organization.PublicID != orgPublicID {
		return nil, notFound
	}
	return applicationRef(app), nil
}

// Search lists the organization's deploys matching search, newest first, one
// page at a time.
func (s *deployService) Search(ctx context.Context, orgPublicID uuid.UUID, search DeploySearch) (*DeploySearchResult, error) {
	org, err := s.orgRepo.GetByPublicID(ctx, orgPublicID)
	if err != nil {
		return nil, notFoundOr(err, apperrors.NewNotFoundError("organization not found"))
	}

	limit := search.Limit
	if limit <= 0 {
		limit = DefaultDeploySearchLimit
	}
	limit = min(limit, MaxDeploySearchLimit)
	if search.Offset < 0 {
		return nil, apperrors.NewValidationError("offset cannot be negative")
	}

	for _, status := range search.Statuses {
		if err := deploy.StatusValidator(deploy.Status(status)); err != nil {
			return nil, apperrors.NewValidationErrorf("unknown deploy status %q; a deploy's status is one of: %s",
				status, strings.Join(DeployStatuses(), ", "))
		}
	}

	params := repository.DeploySearchParams{
		Targets:       search.Target,
		Statuses:      search.Statuses,
		StartedAfter:  search.StartedAfter,
		StartedBefore: search.StartedBefore,
		// One more than asked for says whether there is another page.
		Limit:  limit + 1,
		Offset: search.Offset,
	}
	if search.ApplicationID != nil {
		app, err := s.appRepo.GetByPublicIDWithGroup(ctx, *search.ApplicationID, org.ID)
		if err != nil {
			return nil, notFoundOr(err, apperrors.NewNotFoundError("application not found"))
		}
		params.ApplicationID = &app.ID
	}

	deploys, err := s.repo.SearchByOrganizationID(ctx, org.ID, params)
	if err != nil {
		return nil, err
	}

	result := &DeploySearchResult{Deploys: []DeploySearchItem{}, Limit: limit}
	if len(deploys) > limit {
		deploys = deploys[:limit]
		result.HasMore = true
	}
	for _, dep := range deploys {
		item := DeploySearchItem{DeployListResponseModel: s.toListDTO(dep)}
		if dep.Edges.Application != nil {
			item.Application = *applicationRef(dep.Edges.Application)
		}
		result.Deploys = append(result.Deploys, item)
	}
	return result, nil
}

// DeployStatuses are every status a deploy can have.
func DeployStatuses() []string {
	values := []deploy.Status{
		deploy.StatusPending, deploy.StatusAccepted, deploy.StatusRunning, deploy.StatusSuccess,
		deploy.StatusFailure, deploy.StatusCancelling, deploy.StatusCancelled,
	}
	out := make([]string, len(values))
	for i, v := range values {
		out[i] = string(v)
	}
	return out
}

// GetByPublicID retrieves a deploy by its public ID within an application
func (s *deployService) GetByPublicID(ctx context.Context, publicID uuid.UUID, orgPublicID uuid.UUID, appGroupPublicID uuid.UUID, appPublicID uuid.UUID) (*dto.DeployDetailResponseModel, error) {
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

	dep, err := s.repo.GetByPublicID(ctx, publicID, app.ID)
	if err != nil {
		return nil, err
	}

	response := s.toDetailDTO(dep)
	return &response, nil
}

// Create creates a new deploy with target validation
func (s *deployService) Create(ctx context.Context, orgPublicID uuid.UUID, appGroupPublicID uuid.UUID, appPublicID uuid.UUID, req dto.CreateDeployRequestModel, origin DeployOrigin) (*dto.DeployDetailResponseModel, error) {
	return s.create(ctx, orgPublicID, appGroupPublicID, appPublicID, req, origin, nil)
}

// CreateForRollout creates the deploy a rollout makes for one of its deploy
// targets.
func (s *deployService) CreateForRollout(ctx context.Context, orgPublicID uuid.UUID, appGroupPublicID uuid.UUID, appPublicID uuid.UUID, req dto.CreateDeployRequestModel, origin DeployOrigin, rolloutTargetID int) (*dto.DeployDetailResponseModel, error) {
	return s.create(ctx, orgPublicID, appGroupPublicID, appPublicID, req, origin, &rolloutTargetID)
}

// CheckForRollout says whether CreateForRollout would refuse the request now.
func (s *deployService) CheckForRollout(ctx context.Context, orgPublicID uuid.UUID, appGroupPublicID uuid.UUID, appPublicID uuid.UUID, req dto.CreateDeployRequestModel, origin DeployOrigin) error {
	_, err := s.prepare(ctx, orgPublicID, appGroupPublicID, appPublicID, req, origin, &rolloutDeploy{})
	return err
}

// IsDeployRefusal reports whether an error from creating a deploy says the
// deploy is refused, as opposed to something having gone wrong that may pass:
// a refusal is the same next time, and a database or backend that did not
// answer is not.
func IsDeployRefusal(err error) bool {
	var validation *apperrors.ValidationError
	var requirements *RequirementsRefusal
	var appErr *apperrors.AppError
	switch {
	case errors.As(err, &validation), errors.As(err, &requirements):
		return true
	case errors.As(err, &appErr):
		return appErr.Code >= 400 && appErr.Code < 500
	default:
		// The application, version or user the deploy needs is gone.
		return ent.IsNotFound(err)
	}
}

// preparedDeploy is a deploy that has passed every check and had everything
// decided that is decided when a deploy is created, and only needs recording.
type preparedDeploy struct {
	app              *ent.Application
	dimGroup         *ent.DimensionGroup
	version          *ent.Version
	targets          map[string]string
	openValues       map[string]string
	variables        map[string]any
	secretReferences []secretref.DeployReference
	createdBy        repository.DeployCreatedBy
	forced           *repository.ForcedDeploy
}

// create is Create, for a deploy made on its own (rolloutTargetID nil) or by
// a rollout for one of its deploy targets.
func (s *deployService) create(ctx context.Context, orgPublicID uuid.UUID, appGroupPublicID uuid.UUID, appPublicID uuid.UUID, req dto.CreateDeployRequestModel, origin DeployOrigin, rolloutTargetID *int) (*dto.DeployDetailResponseModel, error) {
	var forRollout *rolloutDeploy
	if rolloutTargetID != nil {
		forRollout = &rolloutDeploy{targetID: rolloutTargetID}
	}
	p, err := s.prepare(ctx, orgPublicID, appGroupPublicID, appPublicID, req, origin, forRollout)
	if err != nil {
		return nil, err
	}

	dep, err := s.repo.Create(ctx, p.dimGroup, p.targets, p.openValues, p.variables, p.secretReferences, p.version.ID, p.app.ID, p.createdBy, p.forced, rolloutTargetID)
	if errors.Is(err, repository.ErrTargetBusy) {
		return nil, apperrors.NewValidationErrorf("cannot deploy: another deploy is already in progress for the same targets (%v); wait for it to finish", p.targets)
	}
	if errors.Is(err, repository.ErrDimensionGroupChanged) {
		return nil, apperrors.NewValidationError("cannot deploy: the application's dimension group was reassigned or edited while the deploy was being created; check the targets and try again")
	}
	if locked, ok := repository.IsTargetLockedError(err); ok {
		return nil, apperrors.NewValidationError("cannot deploy: " + targetLockedMessage(locked))
	}
	if frozen, ok := repository.IsTargetFrozenError(err); ok {
		return nil, apperrors.NewValidationError("cannot deploy: " + targetFrozenMessage(frozen))
	}
	if err != nil {
		return nil, err
	}

	// Insert initialize deploy job into River queue
	// This will parse the step sequence and create the execution plan
	logger.Debug("Inserting initialize deploy job into River queue", "deploy_id", dep.PublicID.String())
	if err := queue.InsertInitializeDeployJob(ctx, dep.PublicID.String()); err != nil {
		//TODO: if this fails we should delete the deploy from the database and return an error
		logger.Error("Failed to insert initialize deploy job into River queue", "error", err)
	}

	response := s.toDetailDTO(dep)
	return &response, nil
}

// rolloutDeploy says a deploy is being prepared for a rollout, which changes
// two things: the request must name every value, a rotating dimension's
// included, and the lock of the rollout target it is for does not refuse it.
type rolloutDeploy struct {
	// targetID is the rollout target the deploy is for; nil while a rollout
	// that does not exist yet is being checked, when every lock refuses.
	targetID *int
}

// targetLockedMessage says a deploy target is locked, by which rollout, and
// what releases it.
func targetLockedMessage(locked *repository.TargetLockedError) string {
	return fmt.Sprintf("the deploy target (%s) is locked by rollout %s; nothing else can deploy to it until that rollout has finished with it, or has been stopped before reaching it",
		describeTarget(locked.Targets), locked.RolloutID)
}

// prepare runs every check a deploy must pass and decides everything that is
// decided when a deploy is created: the target variables' values, the secrets
// pinned, whether it is forced. forRollout is set for a rollout's deploy.
func (s *deployService) prepare(ctx context.Context, orgPublicID uuid.UUID, appGroupPublicID uuid.UUID, appPublicID uuid.UUID, req dto.CreateDeployRequestModel, origin DeployOrigin, forRollout *rolloutDeploy) (*preparedDeploy, error) {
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
	if err := checkForce(app, req.Force); err != nil {
		return nil, err
	}

	// A rotating dimension left out is picked before anything else looks at
	// the target, so every check below, and the deploy, see the whole of it.
	picked, err := s.pickRotatingValue(ctx, app, req.Targets, req.VersionID)
	if err != nil {
		return nil, err
	}
	if forRollout != nil && !maps.Equal(picked, req.Targets) {
		return nil, apperrors.NewValidationErrorf("the deploy target %v leaves out a rotating dimension's value: a rollout names every value, and never has one picked", req.Targets)
	}
	req.Targets = picked

	// A deploy runs the application's step sequence, so one without any has
	// nothing to run and is refused rather than left waiting forever.
	if err := refuseMissingStepSequence(app); err != nil {
		return nil, err
	}
	if err := s.stepSequenceSchemaService.ValidateStepSequenceDefinition(ctx, orgPublicID, app.StepSequenceDefinition); err != nil {
		// A refusal, like every other check here: the caller is told why,
		// and a rollout records it rather than trying again.
		return nil, apperrors.NewValidationErrorf("invalid step sequence definition: %v", err)
	}

	// Load dimension group from application (already loaded by GetByPublicID with WithDimensiongroup)
	dimGroup, err := app.QueryDimensiongroup().Only(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to load dimension group: %w", err)
	}

	// Validate targets against dimension group config
	var openValues map[string]string
	if dimGroup.Config != nil {
		checker, err := s.deployTargetCheckerForApplication(ctx, dimGroup, app.ID)
		if err != nil {
			return nil, err
		}

		if check := checker.Check(req.Targets); !check.Valid {
			return nil, refuseInvalidTarget(check)
		}
		// Recorded as the application's open values with the deploy.
		openValues = checker.OpenPart(req.Targets)
	}

	// A frozen deploy target takes no deploy, whatever the version, forced or
	// not and a rollout's as much as any other. Said before the deployment
	// requirements, since nothing done about those would help. Checked again,
	// under the application's lock, when the deploy is recorded.
	frozen, err := s.repo.TargetFreeze(ctx, app.ID, req.Targets)
	if err != nil {
		return nil, err
	}
	if frozen != nil {
		return nil, apperrors.NewValidationError("cannot deploy: " + targetFrozenMessage(frozen))
	}

	ver, err := s.versionRepo.GetByPublicID(ctx, req.VersionID, app.ID)
	if err != nil {
		return nil, err
	}

	// The version currently deployed to the same target, which this deploy
	// replaces. Deployment requirements judge the deploy against it.
	current, err := currentVersionOf(ctx, s.currentVersionRepo, app.ID, req.Targets)
	if err != nil {
		return nil, err
	}

	// A force sets aside every refusal, and nothing else below; the deploy is
	// marked forced only when there was one to set aside.
	refusals := deploymentRefusals(app, ver, current, req.Targets)
	if req.Force == nil {
		if err := validation.RefusalError(refusals); err != nil {
			return nil, err
		}
	}

	// Check for conflicting deploys with the same targets
	conflictingDeploy, err := s.checkForConflictingDeploy(ctx, app.ID, req.Targets)
	if err != nil {
		return nil, err
	}
	if conflictingDeploy != nil {
		// Load version for the conflicting deploy to provide helpful error message
		conflictingVersion, _ := conflictingDeploy.QueryVersion().Only(ctx)
		versionStr := "unknown"
		if conflictingVersion != nil {
			versionStr = conflictingVersion.Version
		}
		return nil, apperrors.NewValidationErrorf("cannot deploy: another deploy (version %s, deploy %s) is already in progress for the same targets (%v)",
			versionStr, conflictingDeploy.PublicID.String(), req.Targets)
	}

	// A deploy target a rollout has locked takes that rollout's deploy and no
	// other, forced or not. Checked again, under the application's lock, when
	// the deploy is recorded.
	var ownRolloutTarget *int
	if forRollout != nil {
		ownRolloutTarget = forRollout.targetID
	}
	locked, err := s.repo.TargetLock(ctx, app.ID, req.Targets, ownRolloutTarget)
	if err != nil {
		return nil, err
	}
	if locked != nil {
		return nil, apperrors.NewValidationError("cannot deploy: " + targetLockedMessage(locked))
	}

	// The template variables the deploy's steps read, each under the
	// namespace it comes from, so no dimension, metadata key or artifact name
	// can take another's place. See adr/target-variables/one-variable-model.md.
	deployContext := templatevar.DeployContext{
		Target:      req.Targets,
		VersionName: ver.Version,
		Metadata:    ver.Metadata,
	}

	// Who started the deploy, when a user did. A user that cannot be found
	// leaves the deploy without one rather than failing it.
	createdBy := repository.DeployCreatedBy{ConnectedAppID: origin.ConnectedAppID}
	// Who forced it, should it be forced: the user's handle, as created_by
	// shows it, or the API key's prefix.
	forcedBy := "API key " + origin.APIKeyPrefix
	if origin.UserID != nil {
		forcedBy = "user " + origin.UserID.String()
		if createdByUser, err := s.userRepo.GetByPublicIDOnly(ctx, *origin.UserID); err == nil {
			createdBy.UserID = &createdByUser.ID
			deployContext.DeployedBy = createdByUser.Username
			forcedBy = createdByUser.Username
		}
	}
	var forced *repository.ForcedDeploy
	if req.Force != nil && len(refusals) > 0 {
		forced = &repository.ForcedDeploy{
			Reason:          strings.TrimSpace(req.Force.Reason),
			DeploymentRules: validation.RefusedDeploymentRules(refusals),
			By:              forcedBy,
		}
	}

	if current != nil {
		deployContext.PreviousVersion = current.Version
	}

	// Download URLs for the artifacts the step sequence asks for. One that
	// cannot be had refuses the deploy below if a step reads it.
	var unavailableArtifacts map[string]string
	artifactsFailed := false
	if app.StepSequenceDefinition != nil {
		urls, unavailable, err := s.artifactURLs(ctx, app.StepSequenceDefinition, ver)
		if err != nil {
			logger.Error("Failed to sign artifact download URLs", "error", err, "version", ver.Version)
		}
		deployContext.ArtifactURLs = urls
		unavailableArtifacts = unavailable
		artifactsFailed = err != nil
	}

	// Target variables are resolved now and kept with the deploy, so a later
	// edit does not change what it runs with.
	// See adr/target-variables/target-variables.md.
	targetVariables, ties := logic.ResolveTargetVariables(app.TargetVariables, req.Targets)
	deployContext.Vars = targetVariables

	// Entries that tie with different values are refused when saved, but a
	// later change to the dimension group or a reassign can still make them
	// tie on this target. Neither value is picked silently, whether or not a
	// step reads the variable.
	if err := refuseTiedTargetVariables(ties, req.Targets); err != nil {
		return nil, err
	}

	// A step reading a target variable with no value is refused now, rather
	// than rendering it empty: a target variable is declared, so a gap is a
	// mistake to report, not a default.
	if err := refuseTargetVariablesWithNoValue(app, targetVariables, req.Targets); err != nil {
		return nil, err
	}

	// Every other template variable a step reads must be in the context it
	// will be rendered with, or the deploy is refused now rather than a step
	// rendering it empty. The step sequence was checked when it was saved,
	// but the version's metadata and artifacts are only known now, and the
	// dimension group may have changed since. A default filter, a tag, or an
	// {% if %} that tests the name says it is optional. See
	// adr/target-variables/one-variable-model.md.
	if undefined := deployContext.Undefined(app.StepSequenceDefinition, func(name string) string {
		if artifactsFailed {
			return "the version's artifacts could not be read"
		}
		return unavailableArtifacts[name]
	}); len(undefined) > 0 {
		return nil, apperrors.NewValidationErrorf(
			"cannot deploy version %s: the step sequence reads template variables nothing provides: %s",
			ver.Version, strings.Join(templatevar.Messages(undefined), "; "))
	}

	// Every {{ secrets.NAME }} in the step sequence must match a secret for
	// this application and target, or the deploy is rejected now rather than
	// failing a step later. The matches are pinned on the deploy: the worker
	// turns each into a placeholder token, and the satellite turns the token into
	// a value. See adr/secrets/satellite-side-resolution.md.
	//
	// A secret-valued target variable's entry names a secret, which is pinned
	// the same way; the variable's recorded value becomes that reference's
	// placeholder token, so a step reading it gets the token and resolution
	// and masking happen as for {{ secrets.NAME }}.
	// See adr/target-variables/one-variable-model.md.
	secretReferences, err := s.pinSecretReferences(ctx, appGroup.OrganizationID, appGroup.ID, app, req.Targets, targetVariables)
	if err != nil {
		return nil, err
	}
	// targetVariables is the map deployContext.Vars holds, and Variables()
	// keeps it rather than copying it, so this is what the deploy records:
	// the token, where the secret's name was.
	for name, ref := range secretref.ByTargetVariable(secretReferences) {
		targetVariables[name] = ref.Token
	}
	variables := deployContext.Variables()

	return &preparedDeploy{
		app:              app,
		dimGroup:         dimGroup,
		version:          ver,
		targets:          req.Targets,
		openValues:       openValues,
		variables:        variables,
		secretReferences: secretReferences,
		createdBy:        createdBy,
		forced:           forced,
	}, nil
}

// pinSecretReferences finds every secret reference in the application's step
// sequence and every secret a secret-valued target variable's entry names for
// the target, and pins each to the secret it will use. targetVariables is what
// the target variables resolved to, where a secret-valued one's value is the
// name of its secret; it is not modified.
func (s *deployService) pinSecretReferences(ctx context.Context, orgID, groupID int, app *ent.Application, target map[string]string, targetVariables map[string]string) ([]secretref.DeployReference, error) {
	if malformed := secrets.FindMalformed(app.StepSequenceDefinition); len(malformed) > 0 {
		return nil, apperrors.NewValidationError(fmt.Sprintf(
			"the step sequence mentions secrets in a form that cannot be resolved; write {{ secrets.NAME }} exactly: %s",
			secrets.DescribeMalformed(malformed)))
	}

	var wanted []SecretToPin
	var described []string
	for _, name := range secrets.ReferenceNames(secrets.FindReferences(app.StepSequenceDefinition)) {
		wanted = append(wanted, SecretToPin{Name: name})
		described = append(described, name)
	}
	for _, variable := range app.TargetVariables {
		secretName, ok := targetVariables[variable.Name]
		if !ok || !variable.IsSecretValued() {
			continue
		}
		wanted = append(wanted, SecretToPin{Name: secretName, TargetVariable: variable.Name})
		described = append(described, secretName+" (target variable "+variable.Name+")")
	}
	if len(wanted) == 0 {
		return nil, nil
	}
	if s.secretPinner == nil {
		return nil, apperrors.NewValidationError(fmt.Sprintf(
			"the deploy needs secrets (%s) but secrets are not configured on this server", strings.Join(described, ", ")))
	}
	return s.secretPinner.PinDeployReferences(ctx, orgID, groupID, app.ID, target, wanted)
}

// refuseTargetVariablesWithNoValue refuses a deploy whose step sequence reads
// a target variable the application does not declare, or one with no entry
// for the deploy target, naming all of them at once. values is what the target
// variables resolved to for target. See adr/target-variables/target-variables.md.
func refuseTargetVariablesWithNoValue(app *ent.Application, values map[string]string, target map[string]string) error {
	referenced := templatevar.RequiredTargetVariables(app.StepSequenceDefinition)
	undefined, unmatched := logic.TargetVariablesWithNoValue(app.TargetVariables, values, referenced)
	if len(undefined) == 0 && len(unmatched) == 0 {
		return nil
	}
	var problems []string
	if len(undefined) > 0 {
		problems = append(problems, "the application does not declare "+strings.Join(undefined, ", "))
	}
	if len(unmatched) > 0 {
		verb := " has"
		if len(unmatched) > 1 {
			verb = " have"
		}
		problems = append(problems, strings.Join(unmatched, ", ")+verb+" no entry for this deploy target")
	}
	return apperrors.NewValidationErrorf(
		"cannot deploy: the step sequence reads target variables with no value for the deploy target (%s): %s",
		secrets.Describe(target), strings.Join(problems, "; "))
}

// refuseTiedTargetVariables refuses a deploy to a target on which entries of a
// target variable tie with different values (see logic.ApplicableEntry),
// naming each such variable and its entries at once.
// See adr/target-variables/target-variables.md.
func refuseTiedTargetVariables(ties []logic.TargetVariableTie, target map[string]string) error {
	if len(ties) == 0 {
		return nil
	}
	problems := make([]string, 0, len(ties))
	for _, tie := range ties {
		problems = append(problems, tie.Name+" ("+logic.DescribeTiedEntries(tie.Entries)+")")
	}
	return apperrors.NewValidationErrorf(
		"cannot deploy: target variables have entries that tie with different values for the deploy target (%s): %s; give one a higher priority or make one name more dimensions",
		secrets.Describe(target), strings.Join(problems, "; "))
}

// Preflight validates targets without creating a deploy
func (s *deployService) Preflight(ctx context.Context, orgPublicID uuid.UUID, appGroupPublicID uuid.UUID, appPublicID uuid.UUID, req dto.CreateDeployRequestModel) (*dto.DeployPreflightResponseModel, error) {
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

	// Preflight reports the target a deploy would get, picked value and all,
	// or why nothing can be picked now.
	picked, err := s.pickRotatingValue(ctx, app, req.Targets, req.VersionID)
	if err != nil && !apperrors.IsValidationError(err) {
		return nil, err
	}
	if err != nil {
		return &dto.DeployPreflightResponseModel{
			Targets:           req.Targets,
			Valid:             false,
			ValidationMessage: err.Error(),
			Errors:            []dto.ValidationError{{Attribute: "targets", Error: err.Error()}},
		}, nil
	}
	req.Targets = picked

	// Load dimension group from application
	dimGroup, err := app.QueryDimensiongroup().Only(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to load dimension group: %w", err)
	}

	response := &dto.DeployPreflightResponseModel{
		Targets: req.Targets,
	}

	if err := refuseMissingStepSequence(app); err != nil {
		response.Valid = false
		response.ValidationMessage = err.Error()
		response.Errors = []dto.ValidationError{{Attribute: "step_sequence_definition", Error: err.Error()}}
		return response, nil
	}

	// Validate targets against dimension group config
	if dimGroup.Config != nil {
		checker, err := s.deployTargetCheckerForApplication(ctx, dimGroup, app.ID)
		if err != nil {
			return nil, err
		}

		check := checker.Check(req.Targets)
		if !check.Valid {
			// Targets don't match - provide detailed errors
			response.Valid = false
			response.ValidationMessage = "Invalid targets: the provided combination does not match any valid dimension combination"
			response.Errors = toValidationErrors(check.Problems)
			return response, nil
		}
		response.MatchedCombination = check.Combination
	}

	// A frozen deploy target refuses every deploy, and one a rollout has
	// locked every deploy but that rollout's, whatever the version and forced
	// or not.
	frozen, err := s.repo.TargetFreeze(ctx, app.ID, req.Targets)
	if err != nil {
		return nil, err
	}
	if frozen != nil {
		message := targetFrozenMessage(frozen)
		response.Valid = false
		response.ValidationMessage = message
		response.Errors = []dto.ValidationError{{Attribute: "targets", Error: message}}
		return response, nil
	}
	locked, err := s.repo.TargetLock(ctx, app.ID, req.Targets, nil)
	if err != nil {
		return nil, err
	}
	if locked != nil {
		message := targetLockedMessage(locked)
		response.Valid = false
		response.ValidationMessage = message
		response.Errors = []dto.ValidationError{{Attribute: "targets", Error: message}}
		return response, nil
	}

	ver, err := s.versionRepo.GetByPublicID(ctx, req.VersionID, app.ID)
	if err != nil {
		return nil, err
	}
	current, err := currentVersionOf(ctx, s.currentVersionRepo, app.ID, response.Targets)
	if err != nil {
		return nil, err
	}
	s.preflightRequirements(response, app, ver, current, req.Force)
	return response, nil
}

// preflightRequirements says what the deployment requirements make of a
// deploy whose target is otherwise valid: every refusal, whether the
// application allows forcing, and whether the request's force would set the
// refusals aside, as creating the deploy would.
func (s *deployService) preflightRequirements(response *dto.DeployPreflightResponseModel, app *ent.Application, ver, current *ent.Version, force *dto.DeployForceRequestModel) {
	refusals := deploymentRefusals(app, ver, current, response.Targets)
	response.Refusals = refusalDTOs(refusals)
	response.AllowForcedDeploys = app.AllowForcedDeploys

	if err := checkForce(app, force); err != nil {
		response.Valid = false
		response.ValidationMessage = err.Error()
		response.Errors = []dto.ValidationError{{Attribute: "force", Error: err.Error()}}
		return
	}
	if len(refusals) > 0 && force == nil {
		err := validation.RefusalError(refusals)
		response.Valid = false
		response.ValidationMessage = err.Error()
		response.Errors = []dto.ValidationError{{Attribute: "deployment_requirements", Error: err.Error()}}
		return
	}

	response.Valid = true
	response.WouldBeForced = len(refusals) > 0
	if response.WouldBeForced {
		response.ValidationMessage = "Targets are valid; the force sets aside " + validation.RefusalError(refusals).Error()
		return
	}
	response.ValidationMessage = "Targets match a valid dimension combination and pass all deployment requirements"
}

// refuseInvalidTarget refuses a deploy to a target that is not a valid
// combination. Which dimensions apply to a target is not obvious from the
// target alone, and nor is the form an open value must take, so a problem
// with either is named; a wrong value is shown by preflight, as it always was.
func refuseInvalidTarget(check logic.DeployTargetCheck) error {
	message := "invalid targets: the provided combination does not match any valid dimension combination"
	var applies []string
	for _, problem := range check.Problems {
		if problem.AboutApplies() || problem.AboutOpenValue() {
			applies = append(applies, problem.Describe())
		}
	}
	if len(applies) > 0 {
		sort.Strings(applies)
		message += ": " + strings.Join(applies, "; ")
	}
	return apperrors.NewValidationError(message)
}

// toValidationErrors says why a deploy target is not valid, as preflight
// reports it.
func toValidationErrors(problems []logic.DeployTargetProblem) []dto.ValidationError {
	var errors []dto.ValidationError
	for _, problem := range problems {
		errors = append(errors, dto.ValidationError{
			Attribute:     problem.Dimension,
			ProvidedValue: problem.Value,
			Error:         problem.Reason,
			ValidValues:   problem.ValidValues,
		})
	}
	return errors
}

// targetsMatchCombination checks if the provided targets match a valid combination
func (s *deployService) targetsMatchCombination(targets map[string]string, validCombo map[string]string) bool {
	if len(targets) != len(validCombo) {
		return false
	}

	for key, value := range targets {
		if validValue, exists := validCombo[key]; !exists || validValue != value {
			return false
		}
	}

	return true
}

// checkForConflictingDeploy returns a deploy to the same targets that has not
// finished, or nil if there is none. Every live status counts, not only
// pending and running: a deploy that is accepted is about to run, and one that
// is cancelling is still working through its current step.
func (s *deployService) checkForConflictingDeploy(ctx context.Context, applicationID int, targets map[string]string) (*ent.Deploy, error) {
	liveDeploys, err := s.repo.GetLiveByApplicationID(ctx, applicationID)
	if err != nil {
		return nil, fmt.Errorf("failed to check for conflicting deploys: %w", err)
	}

	for _, deploy := range liveDeploys {
		if s.targetsMatchCombination(targets, deploy.Targets) {
			return deploy, nil
		}
	}

	return nil, nil
}

// Update updates a deploy within an application
func (s *deployService) Update(ctx context.Context, publicID uuid.UUID, orgPublicID uuid.UUID, appGroupPublicID uuid.UUID, appPublicID uuid.UUID, req dto.UpdateDeployRequestModel) (*dto.DeployDetailResponseModel, error) {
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

	var status *string

	if req.Status != "" {
		status = &req.Status
	}

	dep, err := s.repo.Update(ctx, publicID, status, req.Finished, app.ID)
	if err != nil {
		return nil, err
	}

	response := s.toDetailDTO(dep)
	return &response, nil
}

// Delete deletes a deploy within an application
func (s *deployService) Delete(ctx context.Context, publicID uuid.UUID, orgPublicID uuid.UUID, appGroupPublicID uuid.UUID, appPublicID uuid.UUID) error {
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

	return s.repo.Delete(ctx, publicID, app.ID)
}

// Cancel cancels a deploy with the specified mode (soft or hard)
func (s *deployService) Cancel(ctx context.Context, publicID uuid.UUID, orgPublicID uuid.UUID, appGroupPublicID uuid.UUID, appPublicID uuid.UUID, mode string) (*dto.DeployDetailResponseModel, error) {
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

	dep, err := s.repo.GetByPublicID(ctx, publicID, app.ID)
	if err != nil {
		return nil, err
	}

	// Validate that the deploy can be cancelled
	if dep.Status != "pending" && dep.Status != "running" {
		return nil, apperrors.NewValidationErrorf("cannot cancel deploy with status '%s': only pending or running deploys can be cancelled", dep.Status)
	}

	if mode == "soft" {
		// Soft cancel: set status to "cancelling" and let workers handle it
		_, err = s.repo.SetCancelling(ctx, dep.ID)
		if err != nil {
			return nil, fmt.Errorf("failed to set deploy status to cancelling: %w", err)
		}

		logger.Info("Soft cancel initiated for deploy",
			"deploy_id", dep.PublicID,
		)

		// Publish status update to NATS for WebSocket clients
		s.publishDeployStatus(dep.PublicID, "cancelling", false)

	} else if mode == "hard" {
		// Hard cancel: immediately cancel all River jobs, satellite jobs, and mark as cancelled

		// Cancel River jobs
		cancelledJobs, err := queue.CancelDeployJobs(ctx, dep.PublicID.String())
		if err != nil {
			logger.Warn("Failed to cancel some River jobs",
				"deploy_id", dep.PublicID,
				"error", err,
			)
			// Continue with cancellation even if some jobs fail to cancel
		}

		logger.Info("Cancelled River jobs for deploy",
			"deploy_id", dep.PublicID,
			"cancelled_count", cancelledJobs,
		)

		// Cancel running satellite jobs
		runningSatelliteJobs, err := s.satelliteJobRepo.GetRunningByDeployID(ctx, dep.ID)
		if err != nil {
			logger.Warn("Failed to get running satellite jobs",
				"deploy_id", dep.PublicID,
				"error", err,
			)
		} else if len(runningSatelliteJobs) > 0 {
			logger.Info("Found running satellite jobs to cancel",
				"deploy_id", dep.PublicID,
				"count", len(runningSatelliteJobs),
			)

			for _, satelliteJob := range runningSatelliteJobs {
				// Send cancel command to the satellite
				if satelliteJob.Edges.Satellite != nil {
					cancelMsg := satellitemsg.NewCancelJobMessage(
						satelliteJob.PublicID.String(),
						dep.PublicID.String(),
						"deploy cancelled by user",
					)
					if err := queue.PublishBroadcastToSatellite(ctx, satelliteJob.Edges.Satellite.PublicID.String(), cancelMsg); err != nil {
						logger.Warn("Failed to send cancel command to satellite",
							"satellite_job_id", satelliteJob.PublicID,
							"satellite_id", satelliteJob.Edges.Satellite.PublicID,
							"error", err,
						)
					} else {
						logger.Info("Sent cancel command to satellite",
							"satellite_job_id", satelliteJob.PublicID,
							"satellite_id", satelliteJob.Edges.Satellite.PublicID,
						)
					}
				}

				// Mark the satellite job as cancelled in the database
				if _, err := s.satelliteJobRepo.MarkAsCancelled(ctx, satelliteJob.ID); err != nil {
					logger.Warn("Failed to mark satellite job as cancelled",
						"satellite_job_id", satelliteJob.PublicID,
						"error", err,
					)
				}
			}

			logger.Info("Processed satellite job cancellations",
				"deploy_id", dep.PublicID,
				"cancelled_count", len(runningSatelliteJobs),
			)
		}

		// Mark remaining steps as skipped
		skippedSteps, err := s.deployStepRepo.MarkRemainingAsSkipped(ctx, dep.ID)
		if err != nil {
			logger.Warn("Failed to mark remaining steps as skipped",
				"deploy_id", dep.PublicID,
				"error", err,
			)
		}

		logger.Info("Marked remaining steps as skipped",
			"deploy_id", dep.PublicID,
			"skipped_count", skippedSteps,
		)

		// Set deploy status to cancelled
		_, err = s.repo.SetCancelled(ctx, dep.ID)
		if err != nil {
			return nil, fmt.Errorf("failed to set deploy status to cancelled: %w", err)
		}

		logger.Info("Hard cancel completed for deploy",
			"deploy_id", dep.PublicID,
		)

		// Publish status update to NATS for WebSocket clients
		s.publishDeployStatus(dep.PublicID, "cancelled", true)

	} else {
		return nil, apperrors.NewValidationErrorf("invalid cancel mode '%s': must be 'soft' or 'hard'", mode)
	}

	// Reload the deploy to get updated status
	updatedDep, err := s.repo.GetByPublicID(ctx, publicID, app.ID)
	if err != nil {
		return nil, err
	}

	response := s.toDetailDTO(updatedDep)
	return &response, nil
}

// findSuitableSatellite finds an active satellite that can handle the given deploy targets
// Returns nil if no suitable satellite is found
func (s *deployService) findSuitableSatellite(ctx context.Context, orgID int, deployTargets map[string]string) (*ent.Satellite, error) {
	// Get all active satellites for the organization
	allSatellites, err := s.satelliteRepo.GetAllByOrganizationID(ctx, orgID)
	if err != nil {
		return nil, err
	}

	// Filter to only active satellites
	var activeSatellites []*ent.Satellite
	for _, satellite := range allSatellites {
		if satellite.IsActive {
			activeSatellites = append(activeSatellites, satellite)
		}
	}

	if len(activeSatellites) == 0 {
		return nil, fmt.Errorf("no active satellites found")
	}

	// Find satellites that match the deploy targets
	var matchingSatellites []*ent.Satellite
	for _, satellite := range activeSatellites {
		if logic.SatelliteMatchesDeployTarget(satellite.Targets, deployTargets) {
			matchingSatellites = append(matchingSatellites, satellite)
		}
	}

	if len(matchingSatellites) == 0 {
		return nil, fmt.Errorf("no satellites match the deploy targets")
	}

	// If multiple satellites match, randomly select one
	if len(matchingSatellites) == 1 {
		return matchingSatellites[0], nil
	}

	// Random selection using simple modulo on current time nanoseconds
	selectedIndex := time.Now().UnixNano() % int64(len(matchingSatellites))
	return matchingSatellites[selectedIndex], nil
}

// toListDTO converts an Ent deploy to a list DTO
func (s *deployService) toListDTO(dep *ent.Deploy) dto.DeployListResponseModel {
	var finished *time.Time
	if !dep.Finished.IsZero() {
		finished = &dep.Finished
	}

	// Extract version info from edges
	var versionID uuid.UUID
	var version string
	if dep.Edges.Version != nil {
		versionID = dep.Edges.Version.PublicID
		version = dep.Edges.Version.Version
	}

	// Extract created_by user info from edges
	var createdBy *dto.DeployCreatedByModel
	if dep.Edges.CreatedBy != nil {
		createdBy = &dto.DeployCreatedByModel{
			ID:       dep.Edges.CreatedBy.PublicID,
			Username: dep.Edges.CreatedBy.Username,
			Name:     dep.Edges.CreatedBy.Name,
		}
	}

	return dto.DeployListResponseModel{
		ID:           dep.PublicID,
		VersionID:    versionID,
		Version:      version,
		Status:       dto.DeployStatus(dep.Status.String()),
		Targets:      dep.Targets,
		Started:      dep.Started,
		Finished:     finished,
		CreatedBy:    createdBy,
		ConnectedApp: deployConnectedApp(dep),
		Forced:       forcedDTO(dep),
		Rollout:      deployRollout(dep),
	}
}

// deployRollout names the rollout that made a deploy, if one did.
func deployRollout(dep *ent.Deploy) *dto.RolloutReferenceResponseModel {
	if dep.Edges.RolloutTarget == nil || dep.Edges.RolloutTarget.Edges.Rollout == nil {
		return nil
	}
	return &dto.RolloutReferenceResponseModel{ID: dep.Edges.RolloutTarget.Edges.Rollout.PublicID}
}

// deployConnectedApp names the connected app a deploy came through, if any.
func deployConnectedApp(dep *ent.Deploy) *dto.ConnectedAppReferenceResponseModel {
	if dep.Edges.ConnectedApp == nil {
		return nil
	}
	ref := connectedAppReference(dep.Edges.ConnectedApp)
	return &ref
}

// toDetailDTO converts an Ent deploy to a detail DTO
func (s *deployService) toDetailDTO(dep *ent.Deploy) dto.DeployDetailResponseModel {
	var finished *time.Time
	if !dep.Finished.IsZero() {
		finished = &dep.Finished
	}

	// Extract version info from edges
	var versionID uuid.UUID
	var version string
	if dep.Edges.Version != nil {
		versionID = dep.Edges.Version.PublicID
		version = dep.Edges.Version.Version
	}

	// Extract created_by user info from edges
	var createdBy *dto.DeployCreatedByModel
	if dep.Edges.CreatedBy != nil {
		createdBy = &dto.DeployCreatedByModel{
			ID:       dep.Edges.CreatedBy.PublicID,
			Username: dep.Edges.CreatedBy.Username,
			Name:     dep.Edges.CreatedBy.Name,
		}
	}

	// Convert hook statuses to typed enum
	hookStatuses := make(map[string]dto.HookStatus, len(dep.HookStatuses))
	for k, v := range dep.HookStatuses {
		hookStatuses[k] = dto.HookStatus(v)
	}

	return dto.DeployDetailResponseModel{
		ID:               dep.PublicID,
		VersionID:        versionID,
		Version:          version,
		Status:           dto.DeployStatus(dep.Status.String()),
		Targets:          dep.Targets,
		Variables:        shownVariables(dep.Variables, dep.SecretReferences),
		TargetVariables:  deployTargetVariables(dep.Variables, dep.SecretReferences),
		Started:          dep.Started,
		Finished:         finished,
		HookStatuses:     hookStatuses,
		CreatedBy:        createdBy,
		ConnectedApp:     deployConnectedApp(dep),
		Forced:           forcedDTO(dep),
		Rollout:          deployRollout(dep),
		SecretReferences: toDeploySecretReferences(dep.SecretReferences),
		Steps:            toDeploySteps(dep.Edges.Steps),
	}
}

// hookOrder is the order the hooks actually run in.
//
// Sorting by hook name would give execute, onFailure, post, pre, which is
// neither the order they run in nor an order anything would want to read.
var hookOrder = map[string]int{
	"pre":       0,
	"execute":   1,
	"post":      2,
	"onFailure": 3,
}

// toDeploySteps returns a deploy's steps in the order they run: by hook, then
// by index within the hook. A hook name the map does not know sorts last,
// keeping an unrecognised hook visible rather than dropping it.
func toDeploySteps(steps []*ent.DeployStep) []dto.DeployStepResponseModel {
	if len(steps) == 0 {
		return nil
	}

	ordered := make([]*ent.DeployStep, len(steps))
	copy(ordered, steps)
	sort.SliceStable(ordered, func(i, j int) bool {
		a, aKnown := hookOrder[ordered[i].HookName]
		b, bKnown := hookOrder[ordered[j].HookName]
		if !aKnown {
			a = len(hookOrder)
		}
		if !bKnown {
			b = len(hookOrder)
		}
		if a != b {
			return a < b
		}
		return ordered[i].StepIndex < ordered[j].StepIndex
	})

	out := make([]dto.DeployStepResponseModel, len(ordered))
	for i, step := range ordered {
		out[i] = dto.DeployStepResponseModel{
			ID:           step.PublicID,
			Hook:         step.HookName,
			StepIndex:    step.StepIndex,
			StepName:     step.StepName,
			StepType:     step.StepType,
			Status:       step.Status.String(),
			ErrorMessage: step.ErrorMessage,
		}
		if !step.StartedAt.IsZero() {
			startedAt := step.StartedAt
			out[i].StartedAt = &startedAt
		}
		if !step.CompletedAt.IsZero() {
			completedAt := step.CompletedAt
			out[i].CompletedAt = &completedAt
		}
	}
	return out
}

// deployTargetVariables reads the target variable values a deploy kept among
// its variables. Having been through the database they come back as a JSON
// object; a deploy created before target variables existed has none. A
// secret-valued target variable's kept value is a placeholder token, which is
// never shown: it reads as the secret refs say it was pinned to.
func deployTargetVariables(variables map[string]any, refs []secretref.DeployReference) map[string]dto.TargetVariableValueResponseModel {
	pinned := secretref.ByTargetVariable(refs)
	values := map[string]dto.TargetVariableValueResponseModel{}
	for name, value := range keptTargetVariables(variables) {
		if ref, ok := pinned[name]; ok {
			values[name] = dto.TargetVariableValueResponseModel{Secret: &dto.TargetVariableSecretResponseModel{
				Name: ref.Name, Scope: ref.Scope, Backend: ref.Backend,
			}}
			continue
		}
		values[name] = dto.TargetVariableValueResponseModel{Value: &value}
	}
	return values
}

// shownVariables is a deploy's variables as they may be shown: without the
// placeholder tokens secret-valued target variables are kept as, which the
// deploy's target variables show as the secret instead. The deploy's own
// variables are not modified.
func shownVariables(variables map[string]any, refs []secretref.DeployReference) map[string]any {
	hidden := secretref.ByTargetVariable(refs)
	if len(hidden) == 0 {
		return variables
	}
	shown := make(map[string]any, len(variables))
	for key, value := range variables {
		shown[key] = value
	}
	kept := map[string]any{}
	for name, value := range keptTargetVariables(variables) {
		if _, ok := hidden[name]; !ok {
			kept[name] = value
		}
	}
	shown[targetvar.Namespace] = kept
	return shown
}

// keptTargetVariables is the target variables a deploy kept among its
// variables, by name, as they were recorded.
func keptTargetVariables(variables map[string]any) map[string]string {
	values := map[string]string{}
	switch kept := variables[targetvar.Namespace].(type) {
	case map[string]string:
		for name, value := range kept {
			values[name] = value
		}
	case map[string]any:
		for name, value := range kept {
			if s, ok := value.(string); ok {
				values[name] = s
			}
		}
	}
	return values
}

func toDeploySecretReferences(refs []secretref.DeployReference) []dto.DeploySecretReferenceResponseModel {
	if len(refs) == 0 {
		return nil
	}
	out := make([]dto.DeploySecretReferenceResponseModel, len(refs))
	for i, ref := range refs {
		out[i] = dto.DeploySecretReferenceResponseModel{Name: ref.Name, Scope: ref.Scope, Backend: ref.Backend, TargetVariable: ref.TargetVariable}
	}
	return out
}

// dimensionConfigFor reads a dimension group's configuration: which dimensions
// it declares, what each may hold, and the rules that narrow them. A group with
// no configuration reads as one declaring nothing.
func dimensionConfigFor(dimGroup *ent.DimensionGroup) (logic.DimensionConfig, error) {
	if dimGroup == nil {
		return logic.DimensionConfig{}, nil
	}
	config, err := logic.DimensionConfigFromMap(dimGroup.Config)
	if err != nil {
		return logic.DimensionConfig{}, err
	}
	return *config, nil
}

// deployTargetCheckerFor returns what decides whether a deploy target is one a
// dimension group permits.
func deployTargetCheckerFor(dimGroup *ent.DimensionGroup) (*logic.DeployTargetChecker, error) {
	dimensionConfig, err := dimensionConfigFor(dimGroup)
	if err != nil {
		return nil, err
	}

	return logic.NewDeployTargetChecker(dimensionConfig), nil
}

// pickRotatingValue returns targets with the rotating dimension's value
// picked, when they leave it out and it applies; see logic.PickRotatingValue.
// Anything else is returned as it is, for the usual checks to judge.
func (s *deployService) pickRotatingValue(ctx context.Context, app *ent.Application, targets map[string]string, versionPublicID uuid.UUID) (map[string]string, error) {
	dimGroup, err := app.QueryDimensiongroup().Only(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to load dimension group: %w", err)
	}
	if dimGroup.Config == nil {
		return targets, nil
	}
	config, err := dimensionConfigFor(dimGroup)
	if err != nil {
		return nil, err
	}
	if _, ok := config.RotatingDimension(); !ok {
		return targets, nil
	}
	checker, err := s.deployTargetCheckerForApplication(ctx, dimGroup, app.ID)
	if err != nil {
		return nil, err
	}

	current, err := s.currentVersionRepo.GetAllCurrentVersionsForApplication(ctx, app.ID)
	if err != nil {
		return nil, err
	}
	history := logic.RotationHistory{
		LastSucceeded:  make(map[string]time.Time, len(current)),
		CurrentVersion: make(map[string]int, len(current)),
	}
	for _, cv := range current {
		key := logic.CombinationKey(cv.DimensionCombination)
		history.LastSucceeded[key] = cv.UpdatedAt
		history.CurrentVersion[key] = cv.CurrentVersionID
	}
	running, err := s.repo.GetLiveByApplicationID(ctx, app.ID)
	if err != nil {
		return nil, err
	}
	history.Live = make(map[string]logic.LiveSibling, len(running))
	for _, d := range running {
		history.Live[logic.CombinationKey(d.Targets)] = logic.LiveSibling{DeployID: d.PublicID.String(), Status: string(d.Status)}
	}
	// Fill compares each value's version with the one being deployed. A
	// version that does not exist matches none; the deploy is refused for it
	// further on.
	var versionID int
	if ver, err := s.versionRepo.GetByPublicID(ctx, versionPublicID, app.ID); err == nil {
		versionID = ver.ID
	} else if !ent.IsNotFound(err) {
		return nil, err
	}

	pick, err := logic.PickRotatingValue(&config, checker, targets, history, versionID)
	if err != nil {
		// Nothing can be picked while a sibling is deploying, or with fill
		// when every value already runs the version: the caller's to fix, by
		// waiting or naming a value.
		return nil, apperrors.NewValidationError(err.Error())
	}
	return pick.Target, nil
}

// deployTargetCheckerForApplication is deployTargetCheckerFor, also accepting
// the application's own open values from before their dimension was made
// open, whatever their form.
func (s *deployService) deployTargetCheckerForApplication(ctx context.Context, dimGroup *ent.DimensionGroup, applicationID int) (*logic.DeployTargetChecker, error) {
	checker, err := deployTargetCheckerFor(dimGroup)
	if err != nil {
		return nil, err
	}
	recorded, err := s.repo.OpenValuesOf(ctx, applicationID)
	if err != nil {
		return nil, err
	}
	return checker.Grandfathering(recorded), nil
}

// validCombinationsFor lists the deploy targets a dimension group permits, for
// callers that work through every one of them. To decide whether one target
// is permitted, use deployTargetCheckerFor.
func validCombinationsFor(dimGroup *ent.DimensionGroup) ([]map[string]string, error) {
	dimensionConfig, err := dimensionConfigFor(dimGroup)
	if err != nil {
		return nil, err
	}

	return logic.NewDimensionValidatorFromConfig(&dimensionConfig).GetAllValidCombinations(), nil
}

// GetDeploymentsOverview returns an overview of all deployments grouped by application
func (s *deployService) GetDeploymentsOverview(ctx context.Context, orgPublicID uuid.UUID) (*dto.DeploymentsOverviewResponseModel, error) {
	org, err := s.orgRepo.GetByPublicID(ctx, orgPublicID)
	if err != nil {
		return nil, err
	}

	// Get all deploys for the organization with related data
	deploys, err := s.repo.GetAllByOrganizationID(ctx, org.ID)
	if err != nil {
		return nil, err
	}

	// Group deploys by application
	appDeploysMap := make(map[int]*dto.DeploymentOverviewItemResponseModel)
	appHighestVersion := make(map[int]string)
	// The application itself and, in the order they appear, the deploy targets
	// its deploys were made against. Which of those the dimension group still
	// permits is answered once per application after the loop.
	type deployedTargets struct {
		app  *ent.Application
		used []map[string]string
	}
	targetsByApp := make(map[int]*deployedTargets)

	for _, deploy := range deploys {
		if deploy.Edges.Application == nil {
			continue
		}
		app := deploy.Edges.Application

		// Get version information
		var versionStr string
		if deploy.Edges.Version != nil {
			versionStr = deploy.Edges.Version.Version
		}

		// Get application group information
		var appGroupName string
		var appGroupPublicID uuid.UUID
		if app.Edges.Applicationgroup != nil {
			appGroupName = app.Edges.Applicationgroup.Name
			appGroupPublicID = app.Edges.Applicationgroup.PublicID
		}

		// Initialize the overview item if it doesn't exist
		if _, exists := appDeploysMap[app.ID]; !exists {
			// Get the highest available version for this application (excluding drafts)
			versions, err := s.versionRepo.GetAllByApplicationID(ctx, app.ID, false)
			if err == nil && len(versions) > 0 {
				// Versions are ordered by created_at DESC, so first one is the latest
				appHighestVersion[app.ID] = versions[0].Version
			}

			targetsByApp[app.ID] = &deployedTargets{app: app}
			appDeploysMap[app.ID] = &dto.DeploymentOverviewItemResponseModel{
				ID:                      app.PublicID,
				Application:             app.Name,
				ApplicationGroupId:      appGroupPublicID,
				ApplicationGroup:        appGroupName,
				HighestAvailableVersion: appHighestVersion[app.ID],
				Deploys:                 []dto.DeploymentItemResponseModel{},
			}
		}

		// Create deployment item
		deployItem := dto.DeploymentItemResponseModel{
			Version:    versionStr,
			Status:     deploy.Status.String(),
			CreatedAt:  deploy.Started,
			DeployedBy: nil, // Set to nil for now as requested
			Dimensions: deploy.Targets,
		}

		// Add to the application's deploys
		appDeploysMap[app.ID].Deploys = append(
			appDeploysMap[app.ID].Deploys,
			deployItem,
		)
		targetsByApp[app.ID].used = append(targetsByApp[app.ID].used, deploy.Targets)
	}

	// Which deploy targets each application's deploys used that its dimension
	// group no longer permits. Applications share dimension groups, so the
	// permitted set is worked out once per group rather than once per
	// application.
	checkerByGroup := make(map[int]*logic.DeployTargetChecker)
	for appID, item := range appDeploysMap {
		targets := targetsByApp[appID]
		if targets == nil || targets.app.Edges.Dimensiongroup == nil {
			continue
		}

		app := targets.app
		group := app.Edges.Dimensiongroup
		checker, cached := checkerByGroup[group.ID]
		if !cached {
			var err error
			checker, err = deployTargetCheckerFor(group)
			if err != nil {
				// A group whose configuration cannot be read says nothing
				// about which targets are retired, so none are reported and
				// the application is judged on every deploy, as before.
				logger.Error("Failed to read dimension group configuration",
					"error", err, "dimension_group", group.PublicID, "application", app.PublicID)
			}
			checkerByGroup[group.ID] = checker
		}

		item.InvalidCombinations = logic.InvalidCombinations(checker, targets.used)
	}

	// Get all current versions for the organization
	allCurrentVersions, err := s.currentVersionRepo.GetAllCurrentVersionsForOrganization(ctx, org.ID)
	if err != nil {
		// Log error but don't fail the request
		logger.Error("Failed to get current versions", "error", err)
	}

	// Group current versions by application
	for _, cv := range allCurrentVersions {
		if cv.Edges.Application == nil || cv.Edges.Version == nil || cv.Edges.Deploy == nil {
			continue
		}

		app := cv.Edges.Application
		if _, exists := appDeploysMap[app.ID]; exists {
			currentVersionInfo := dto.CurrentVersionInfo{
				VersionID:    cv.Edges.Version.PublicID,
				VersionName:  cv.Edges.Version.Version,
				DeployID:     cv.Edges.Deploy.PublicID,
				DeployStatus: cv.Edges.Deploy.Status.String(),
				UpdatedAt:    cv.UpdatedAt,
				Dimensions:   cv.DimensionCombination,
			}
			appDeploysMap[app.ID].CurrentVersions = append(appDeploysMap[app.ID].CurrentVersions, currentVersionInfo)
		}
	}

	// Convert map to slice
	result := make([]dto.DeploymentOverviewItemResponseModel, 0, len(appDeploysMap))
	for _, item := range appDeploysMap {
		result = append(result, *item)
	}

	return &dto.DeploymentsOverviewResponseModel{
		Deployments: result,
	}, nil
}

// MarkDeploySuccess marks a deploy as successful and updates current version tracking
// This is the single source of truth for marking deploys as successful
func (s *deployService) MarkDeploySuccess(ctx context.Context, deployID int) error {
	// The status and the current version are written together, under the
	// application's lock, so retiring an open value cannot fall between them.
	updatedDeploy, err := s.repo.MarkSuccess(ctx, deployID)
	if err != nil {
		return fmt.Errorf("failed to mark deploy as success: %w", err)
	}

	logger.Info("Marked deploy as success and updated current version",
		"deploy_id", updatedDeploy.PublicID,
		"targets", updatedDeploy.Targets,
	)

	// Publish status update to NATS for WebSocket clients
	s.publishDeployStatus(updatedDeploy.PublicID, "success", true)

	return nil
}

// MarkDeployFailure marks a deploy as failed
func (s *deployService) MarkDeployFailure(ctx context.Context, deployID int) error {
	// Load the deploy
	deploy, err := s.repo.GetByIDWithSteps(ctx, deployID)
	if err != nil {
		return fmt.Errorf("failed to load deploy: %w", err)
	}

	// Mark deploy as failure in database
	updatedDeploy, err := deploy.Update().
		SetStatus("failure").
		SetFinished(time.Now()).
		Save(ctx)
	if err != nil {
		return fmt.Errorf("failed to mark deploy as failure: %w", err)
	}

	logger.Info("Marked deploy as failure",
		"deploy_id", updatedDeploy.PublicID,
	)

	// Publish status update to NATS for WebSocket clients
	s.publishDeployStatus(updatedDeploy.PublicID, "failure", true)

	return nil
}

// artifactURLs signs a download URL for each artifact the step sequence
// definition asks for (spec.deploy.artifacts) that the version has, ready, by
// artifact name. unavailable says, by name, why each other one it asks for
// has none; a step that reads one is refused when the deploy is created.
func (s *deployService) artifactURLs(ctx context.Context, stepSequenceDef map[string]interface{}, ver *ent.Version) (urls map[string]string, unavailable map[string]string, err error) {
	// Parse step sequence definition
	stepSeqBytes, err := json.Marshal(stepSequenceDef)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to marshal step sequence definition: %w", err)
	}

	var stepSeq execution.StepSequence
	if err := json.Unmarshal(stepSeqBytes, &stepSeq); err != nil {
		return nil, nil, fmt.Errorf("failed to unmarshal step sequence definition: %w", err)
	}

	// Extract artifact references from deploy operation
	var artifactNames []string
	if stepSeq.Spec.Deploy != nil && len(stepSeq.Spec.Deploy.Artifacts) > 0 {
		for _, artifactRef := range stepSeq.Spec.Deploy.Artifacts {
			artifactNames = append(artifactNames, artifactRef.Name)
		}
	}

	// If no artifacts specified, nothing to do
	if len(artifactNames) == 0 {
		return nil, nil, nil
	}

	unavailable = make(map[string]string)
	if s.storage == nil {
		for _, name := range artifactNames {
			unavailable[name] = "artifact storage is not configured"
		}
		return nil, unavailable, nil
	}

	// Load artifacts for this version
	artifacts, err := ver.QueryArtifacts().All(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to load artifacts for version: %w", err)
	}

	// Build a map of artifact names to artifacts for quick lookup
	artifactMap := make(map[string]*ent.Artifact)
	for _, artifact := range artifacts {
		artifactMap[artifact.Name] = artifact
	}

	urls = make(map[string]string)
	for _, artifactName := range artifactNames {
		artifact, exists := artifactMap[artifactName]
		if !exists {
			unavailable[artifactName] = "the version has no artifact of that name"
			continue
		}

		// Only generate URLs for ready artifacts
		if artifact.Status != "ready" {
			unavailable[artifactName] = fmt.Sprintf("it is %s, not ready", artifact.Status)
			continue
		}

		// Generate presigned download URL
		downloadURL, err := s.storage.GenerateDownloadURL(ctx, artifact.StoragePath)
		if err != nil {
			logger.Error("Failed to generate download URL for artifact",
				"artifact_name", artifactName,
				"storage_path", artifact.StoragePath,
				"error", err,
			)
			unavailable[artifactName] = "its download URL could not be signed"
			continue
		}
		urls[artifactName] = downloadURL
	}

	return urls, unavailable, nil
}

// publishDeployStatus publishes deploy status changes to NATS for real-time WebSocket updates
func (s *deployService) publishDeployStatus(deployPublicID uuid.UUID, status string, finished bool) {
	message := map[string]interface{}{
		"type":     "status",
		"status":   status,
		"finished": finished,
	}
	messageBytes, err := json.Marshal(message)
	if err != nil {
		logger.Error("Failed to marshal deploy status message", "error", err, "deploy_id", deployPublicID)
		return
	}

	topic := fmt.Sprintf("deploy.%s.status", deployPublicID.String())
	if err := queue.Publish(topic, messageBytes); err != nil {
		logger.Error("Failed to publish deploy status to NATS", "error", err, "deploy_id", deployPublicID)
	}
}

// deploymentRefusals judges deploying ver to targets, whose current version
// is current (nil when it has none), against app's deployment requirements,
// read with the app's version scheme and Ordering Rule.
func deploymentRefusals(app *ent.Application, ver, current *ent.Version, targets map[string]string) []validation.Refusal {
	d := validation.Deployment{Version: versionFacts(ver)}
	if current != nil {
		facts := versionFacts(current)
		d.Current = &facts
		d.Downgrade = logic.NewVersionComparator(orderingRuleOf(app)).IsNewer(current, ver)
	}
	return validation.EvaluateDeploymentRequirements(
		util.ConvertMapToDeploymentRequirements(app.DeploymentRequirements),
		validation.VersionSchemeOf(util.ConvertMapToVersionRequirements(app.VersionRequirements)),
		d, targets)
}

func versionFacts(v *ent.Version) validation.VersionFacts {
	return validation.VersionFacts{Version: v.Version, Metadata: v.Metadata}
}

// currentVersionOf is the current version of the application's deploy target
// targets, or nil when it has none.
func currentVersionOf(ctx context.Context, repo repository.ApplicationCurrentVersionRepository, appID int, targets map[string]string) (*ent.Version, error) {
	cv, err := repo.GetCurrentVersionForDimensions(ctx, appID, targets)
	if ent.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("failed to load the deploy target's current version: %w", err)
	}
	return cv.Edges.Version, nil
}

// refuseMissingStepSequence refuses deploying an application that has no
// step sequence: one created before new applications got the example, and
// never given one since.
func refuseMissingStepSequence(app *ent.Application) error {
	if len(app.StepSequenceDefinition) == 0 {
		return apperrors.NewValidationErrorf("application %s has no step sequence: save one before deploying it", app.Name)
	}
	return nil
}

// checkForce refuses a force the application does not allow, or one without
// a reason. Whether there is anything to set aside is not asked here: a force
// is refused on an application that does not allow it even when nothing
// refuses the deploy.
func checkForce(app *ent.Application, force *dto.DeployForceRequestModel) error {
	if force == nil {
		return nil
	}
	if !app.AllowForcedDeploys {
		return apperrors.NewValidationErrorf("application %s does not allow forced deploys", app.Name)
	}
	if strings.TrimSpace(force.Reason) == "" {
		return apperrors.NewValidationError("a forced deploy needs a reason")
	}
	return nil
}

// forcedDTO is how the API shows that a deploy was forced, or nil.
func forcedDTO(dep *ent.Deploy) *dto.DeployForcedModel {
	if dep.ForcedReason == nil {
		return nil
	}
	return &dto.DeployForcedModel{Reason: *dep.ForcedReason, DeploymentRules: dep.ForcedDeploymentRules, ForcedBy: dep.ForcedBy}
}
