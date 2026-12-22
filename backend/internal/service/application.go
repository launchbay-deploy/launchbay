package service

import (
	"context"
	"errors"
	"fmt"
	"launchbay/ent"
	"launchbay/ent/schema"
	"launchbay/internal/dto"
	apperrors "launchbay/internal/errors"
	"launchbay/internal/logger"
	"launchbay/internal/logic"
	"launchbay/internal/precondition"
	"launchbay/internal/repository"
	"launchbay/internal/util"
	"launchbay/internal/validation"
	"maps"
	"sort"
	"strings"

	"github.com/google/uuid"
)

// ApplicationService defines the interface for application business logic
type ApplicationService interface {
	GetAllByApplicationGroupPublicID(ctx context.Context, orgPublicID uuid.UUID, appGroupPublicID uuid.UUID) ([]dto.ApplicationListResponseModel, error)
	// GetByPublicID, Create and Update return the application with the ETag
	// of its settings (repository.ApplicationETag). Update and Delete refuse
	// with precondition.ErrStale unless ifMatch names the settings as stored.
	// Every write checks everything and keeps nothing when dryRun is set.
	GetByPublicID(ctx context.Context, publicID uuid.UUID, orgPublicID uuid.UUID, appGroupPublicID uuid.UUID) (*dto.ApplicationDetailResponseModel, string, error)
	Create(ctx context.Context, orgPublicID uuid.UUID, appGroupPublicID uuid.UUID, req dto.CreateApplicationRequestModel, dryRun bool) (*dto.ApplicationDetailResponseModel, string, error)
	Update(ctx context.Context, publicID uuid.UUID, orgPublicID uuid.UUID, appGroupPublicID uuid.UUID, req dto.UpdateApplicationRequestModel, ifMatch string, dryRun bool) (*dto.ApplicationDetailResponseModel, string, error)
	Delete(ctx context.Context, publicID uuid.UUID, orgPublicID uuid.UUID, appGroupPublicID uuid.UUID, ifMatch string, dryRun bool) error
	GetStepSequenceDefinition(ctx context.Context, publicID uuid.UUID, orgPublicID uuid.UUID, appGroupPublicID uuid.UUID) (*dto.StepSequenceDefinitionDetailResponseModel, string, error)
	UpdateStepSequenceDefinition(ctx context.Context, publicID uuid.UUID, orgPublicID uuid.UUID, appGroupPublicID uuid.UUID, req dto.UpdateStepSequenceDefinitionRequestModel, ifMatch string, dryRun bool) (*dto.StepSequenceDefinitionDetailResponseModel, string, error)
	// Describe is an application as GetByPublicID returns it, for a caller
	// that already holds the entity, such as one a write returned.
	Describe(ctx context.Context, app *ent.Application) (*dto.ApplicationDetailResponseModel, string)
	// Resolve finds an application in the organization by its public ID or,
	// failing that, by its name. See ApplicationRef.
	Resolve(ctx context.Context, orgPublicID uuid.UUID, idOrName string) (*ApplicationRef, error)
	// CheckDeploymentRequirements says, per deploy target, which deployment
	// requirements refuse the version there.
	CheckDeploymentRequirements(ctx context.Context, orgPublicID, appGroupPublicID, appPublicID, versionPublicID uuid.UUID, req dto.DeploymentRequirementsCheckRequestModel) (*dto.DeploymentRequirementsCheckResponseModel, error)
}

// ApplicationRef names an application and the application group it is in,
// which is what every per-application operation needs to address it.
type ApplicationRef struct {
	ID                   uuid.UUID
	Name                 string
	ApplicationGroupID   uuid.UUID
	ApplicationGroupName string
}

// applicationService implements ApplicationService
type applicationService struct {
	repo               repository.ApplicationRepository
	appGroupRepo       repository.ApplicationGroupRepository
	dimGroupRepo       repository.DimensionGroupRepository
	orgRepo            repository.OrganizationRepository
	currentVersionRepo repository.ApplicationCurrentVersionRepository
	versionRepo        repository.VersionRepository
	deployRepo         repository.DeployRepository
	cleanup            DeletedApplicationCleanup
}

// NewApplicationService creates a new application service. cleanup removes
// what a deleted application owned outside the database; it may be nil where
// nothing is stored there, as in tests that check none of it.
func NewApplicationService(repo repository.ApplicationRepository, appGroupRepo repository.ApplicationGroupRepository, dimGroupRepo repository.DimensionGroupRepository, orgRepo repository.OrganizationRepository, currentVersionRepo repository.ApplicationCurrentVersionRepository, versionRepo repository.VersionRepository, deployRepo repository.DeployRepository, cleanup DeletedApplicationCleanup) ApplicationService {
	return &applicationService{
		cleanup:            cleanup,
		repo:               repo,
		appGroupRepo:       appGroupRepo,
		dimGroupRepo:       dimGroupRepo,
		orgRepo:            orgRepo,
		currentVersionRepo: currentVersionRepo,
		versionRepo:        versionRepo,
		deployRepo:         deployRepo,
	}
}

// GetAllByApplicationGroupPublicID retrieves all applications for an application group
func (s *applicationService) GetAllByApplicationGroupPublicID(ctx context.Context, orgPublicID uuid.UUID, appGroupPublicID uuid.UUID) ([]dto.ApplicationListResponseModel, error) {
	org, err := s.orgRepo.GetByPublicID(ctx, orgPublicID)
	if err != nil {
		return nil, err
	}

	appGroup, err := s.appGroupRepo.GetByPublicID(ctx, appGroupPublicID, org.ID)
	if err != nil {
		return nil, err
	}

	applications, err := s.repo.GetAllByApplicationGroupID(ctx, appGroup.ID)
	if err != nil {
		return nil, err
	}

	response := make([]dto.ApplicationListResponseModel, len(applications))
	for i, app := range applications {
		response[i] = s.toListDTO(app)
	}

	return response, nil
}

// GetByPublicID retrieves an application by its public ID within an application group
func (s *applicationService) GetByPublicID(ctx context.Context, publicID uuid.UUID, orgPublicID uuid.UUID, appGroupPublicID uuid.UUID) (*dto.ApplicationDetailResponseModel, string, error) {
	app, err := s.find(ctx, publicID, orgPublicID, appGroupPublicID)
	if err != nil {
		return nil, "", err
	}

	response := s.toDetailDTO(ctx, app)
	return &response, repository.ApplicationETag(app), nil
}

func (s *applicationService) Describe(ctx context.Context, app *ent.Application) (*dto.ApplicationDetailResponseModel, string) {
	response := s.toDetailDTO(ctx, app)
	return &response, repository.ApplicationETag(app)
}

// find looks an application up by its public ID within its application
// group and organization.
func (s *applicationService) find(ctx context.Context, publicID uuid.UUID, orgPublicID uuid.UUID, appGroupPublicID uuid.UUID) (*ent.Application, error) {
	org, err := s.orgRepo.GetByPublicID(ctx, orgPublicID)
	if err != nil {
		return nil, err
	}

	appGroup, err := s.appGroupRepo.GetByPublicID(ctx, appGroupPublicID, org.ID)
	if err != nil {
		return nil, err
	}

	return s.repo.GetByPublicID(ctx, publicID, appGroup.ID)
}

// ExampleStepSequence is the step sequence every new application starts with:
// one step that waits a second. It is saved, not just shown, so a new
// application can be deployed straight away and the editor shows what the
// server has.
func ExampleStepSequence() map[string]interface{} {
	return map[string]interface{}{
		"name": "deploy",
		"type": "StepSequence/v1",
		"spec": map[string]interface{}{
			"deploy": map[string]interface{}{
				"hooks": map[string]interface{}{
					"execute": map[string]interface{}{
						"steps": []interface{}{
							map[string]interface{}{
								"name": "wait",
								"type": "stdlib.wait",
								"spec": map[string]interface{}{"waitTimeSecs": 1},
							},
						},
					},
				},
			},
		},
	}
}

// Create creates a new application, with the example step sequence.
func (s *applicationService) Create(ctx context.Context, orgPublicID uuid.UUID, appGroupPublicID uuid.UUID, req dto.CreateApplicationRequestModel, dryRun bool) (*dto.ApplicationDetailResponseModel, string, error) {
	// Get organization to find its internal ID
	org, err := s.orgRepo.GetByPublicID(ctx, orgPublicID)
	if err != nil {
		return nil, "", err
	}

	// Get application group to find its internal ID
	appGroup, err := s.appGroupRepo.GetByPublicID(ctx, appGroupPublicID, org.ID)
	if err != nil {
		return nil, "", err
	}

	// Get dimension group to find its internal ID and validate it belongs to the same org
	dimGroup, err := s.dimGroupRepo.GetByPublicID(ctx, req.DimensionGroupID, org.ID)
	if err != nil {
		return nil, "", err
	}

	// Convert VersionRequirements to map[string]interface{} if provided
	var versionRequirements map[string]interface{}
	if req.VersionRequirements != nil {
		versionRequirements = util.ConvertVersionRequirementsToMap(req.VersionRequirements)
	}

	// Convert DeploymentRequirements to map[string]interface{} if provided
	var deploymentRequirements map[string]interface{}
	if req.DeploymentRequirements != nil {
		if err := refuseOpenValuesInDeploymentRequirements(dimGroup, req.DeploymentRequirements); err != nil {
			return nil, "", err
		}
		deploymentRequirements = util.ConvertDeploymentRequirementsToMap(req.DeploymentRequirements)
	}
	keys := repository.MetadataKeySettings{ShadingKey: req.ShadingKey, LinkageKey: req.LinkageKey, InfoURLKey: trimmed(req.InfoURLKey)}
	if err := checkRequirementsSave(nil, dimGroup, req.VersionRequirements, req.DeploymentRequirements, keys); err != nil {
		return nil, "", err
	}

	name, err := s.checkName(ctx, appGroup.ID, req.Name, 0)
	if err != nil {
		return nil, "", err
	}

	app, err := s.repo.Create(ctx, name, appGroup.ID, dimGroup.ID, versionRequirements, deploymentRequirements, req.AllowForcedDeploys, keys, ExampleStepSequence(), dryRun)
	if err != nil {
		return nil, "", err
	}

	response := s.toDetailDTO(ctx, app)
	return &response, repository.ApplicationETag(app), nil
}

// Update updates an application within an application group
func (s *applicationService) Update(ctx context.Context, publicID uuid.UUID, orgPublicID uuid.UUID, appGroupPublicID uuid.UUID, req dto.UpdateApplicationRequestModel, ifMatch string, dryRun bool) (*dto.ApplicationDetailResponseModel, string, error) {
	org, err := s.orgRepo.GetByPublicID(ctx, orgPublicID)
	if err != nil {
		return nil, "", err
	}

	appGroup, err := s.appGroupRepo.GetByPublicID(ctx, appGroupPublicID, org.ID)
	if err != nil {
		return nil, "", err
	}

	var name *string
	var versionRequirements map[string]interface{}
	var deploymentRequirements map[string]interface{}

	if req.Name != nil {
		existing, err := s.repo.GetByPublicID(ctx, publicID, appGroup.ID)
		if err != nil {
			return nil, "", err
		}
		checked, err := s.checkName(ctx, appGroup.ID, *req.Name, existing.ID)
		if err != nil {
			return nil, "", err
		}
		name = &checked
	}

	if req.VersionRequirements != nil {
		versionRequirements = util.ConvertVersionRequirementsToMap(req.VersionRequirements)
	}

	keys := repository.MetadataKeySettings{ShadingKey: req.ShadingKey, LinkageKey: req.LinkageKey, InfoURLKey: trimmed(req.InfoURLKey)}
	if req.DeploymentRequirements != nil || req.VersionRequirements != nil || keys.ShadingKey != nil || keys.LinkageKey != nil {
		existing, err := s.repo.GetByPublicID(ctx, publicID, appGroup.ID)
		if err != nil {
			return nil, "", err
		}
		if req.DeploymentRequirements != nil {
			if err := refuseOpenValuesInDeploymentRequirements(existing.Edges.Dimensiongroup, req.DeploymentRequirements); err != nil {
				return nil, "", err
			}
			deploymentRequirements = util.ConvertDeploymentRequirementsToMap(req.DeploymentRequirements)
		}
		if err := checkRequirementsSave(existing, existing.Edges.Dimensiongroup, req.VersionRequirements, req.DeploymentRequirements, keys); err != nil {
			return nil, "", err
		}
	}

	app, err := s.repo.Update(ctx, publicID, name, versionRequirements, deploymentRequirements, req.AllowForcedDeploys, keys, appGroup.ID, ifMatch, dryRun)
	if err != nil {
		return nil, "", err
	}

	response := s.toDetailDTO(ctx, app)
	return &response, repository.ApplicationETag(app), nil
}

// checkName returns the name an application will be saved under: trimmed,
// not empty, and not taken by another application in the group, ignoring case.
// exceptID is the application being renamed, which may keep its own name or
// change only its case.
//
// Case is ignored because applications are also looked up by name, ignoring
// case (see Resolve), and two names that differ only by case would make that
// lookup ambiguous. The unique index on the name key enforces the same rule;
// checking here first is what lets the caller be told which name is taken.
func (s *applicationService) checkName(ctx context.Context, applicationGroupID int, name string, exceptID int) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", apperrors.NewValidationError("an application name cannot be empty")
	}

	siblings, err := s.repo.GetAllByApplicationGroupID(ctx, applicationGroupID)
	if err != nil {
		return "", err
	}
	for _, sibling := range siblings {
		if sibling.ID != exceptID && schema.ApplicationNameKey(sibling.Name) == schema.ApplicationNameKey(name) {
			return "", apperrors.NewConflictError(fmt.Sprintf("an application named %q already exists in this application group", sibling.Name))
		}
	}
	return name, nil
}

// Delete deletes an application within an application group
func (s *applicationService) Delete(ctx context.Context, publicID uuid.UUID, orgPublicID uuid.UUID, appGroupPublicID uuid.UUID, ifMatch string, dryRun bool) error {
	org, err := s.orgRepo.GetByPublicID(ctx, orgPublicID)
	if err != nil {
		return err
	}

	appGroup, err := s.appGroupRepo.GetByPublicID(ctx, appGroupPublicID, org.ID)
	if err != nil {
		return err
	}

	deleted, err := s.repo.Delete(ctx, publicID, appGroup.ID, ifMatch, dryRun)
	var unfinished *repository.UnfinishedDeploysError
	if errors.As(err, &unfinished) {
		return apperrors.NewConflictError(liveDeploysMessage("delete the application", unfinished.Deploys))
	}
	if err != nil || dryRun || s.cleanup == nil {
		return err
	}
	// The records are gone, so this cannot undo the delete: what fails to go
	// is logged and left.
	s.cleanup.CleanUp(ctx, org, deleted)
	return nil
}

// UpdateStepSequenceDefinition updates the step sequence definition for an application
func (s *applicationService) UpdateStepSequenceDefinition(ctx context.Context, publicID uuid.UUID, orgPublicID uuid.UUID, appGroupPublicID uuid.UUID, req dto.UpdateStepSequenceDefinitionRequestModel, ifMatch string, dryRun bool) (*dto.StepSequenceDefinitionDetailResponseModel, string, error) {
	org, err := s.orgRepo.GetByPublicID(ctx, orgPublicID)
	if err != nil {
		return nil, "", err
	}

	appGroup, err := s.appGroupRepo.GetByPublicID(ctx, appGroupPublicID, org.ID)
	if err != nil {
		return nil, "", err
	}

	app, err := s.repo.UpdateStepSequenceDefinition(ctx, publicID, appGroup.ID, req.StepSequenceDefinition, ifMatch, dryRun)
	if err != nil {
		return nil, "", err
	}

	response, etag := stepSequenceDetail(app)
	return response, etag, nil
}

// GetStepSequenceDefinition returns an application's step sequence and its
// ETag, which a save of the step sequence has to name.
func (s *applicationService) GetStepSequenceDefinition(ctx context.Context, publicID uuid.UUID, orgPublicID uuid.UUID, appGroupPublicID uuid.UUID) (*dto.StepSequenceDefinitionDetailResponseModel, string, error) {
	app, err := s.find(ctx, publicID, orgPublicID, appGroupPublicID)
	if err != nil {
		return nil, "", err
	}

	response, etag := stepSequenceDetail(app)
	return response, etag, nil
}

// stepSequenceDetail is an application's step sequence as the API shows it,
// with its ETag.
func stepSequenceDetail(app *ent.Application) (*dto.StepSequenceDefinitionDetailResponseModel, string) {
	return &dto.StepSequenceDefinitionDetailResponseModel{StepSequenceDefinition: app.StepSequenceDefinition},
		precondition.ETag(app.StepSequenceDefinition)
}

// toListDTO converts an Ent application to a list DTO
func (s *applicationService) toListDTO(app *ent.Application) dto.ApplicationListResponseModel {
	return dto.ApplicationListResponseModel{
		ETag:             repository.ApplicationETag(app),
		ID:               app.PublicID,
		Name:             app.Name,
		DimensionGroupID: app.Edges.Dimensiongroup.PublicID,
	}
}

// toDetailDTO converts an Ent application to a detail DTO
func (s *applicationService) toDetailDTO(ctx context.Context, app *ent.Application) dto.ApplicationDetailResponseModel {
	response := dto.ApplicationDetailResponseModel{
		ID:                      app.PublicID,
		Name:                    app.Name,
		DimensionGroupID:        app.Edges.Dimensiongroup.PublicID,
		VersionRequirements:     util.ConvertMapToVersionRequirements(app.VersionRequirements),
		DeploymentRequirements:  util.ConvertMapToDeploymentRequirements(app.DeploymentRequirements),
		AllowForcedDeploys:      app.AllowForcedDeploys,
		ShadingKey:              deref(app.ShadingKey),
		LinkageKey:              deref(app.LinkageKey),
		InfoURLKey:              deref(app.InfoURLKey),
		StepSequenceDefinition:  app.StepSequenceDefinition,
		CurrentDeployedVersions: []dto.CurrentDeployedVersion{},
		AvailableUpgrades:       []dto.AvailableUpgrade{},
	}

	// Get current deployed versions for this application
	currentVersions, err := s.currentVersionRepo.GetAllCurrentVersionsForApplication(ctx, app.ID)
	if err != nil {
		// Log error but don't fail the request - just return empty list
		// This maintains backward compatibility
		return response
	}

	// Convert to DTOs
	for _, cv := range currentVersions {
		if cv.Edges.Version == nil || cv.Edges.Deploy == nil {
			continue
		}

		response.CurrentDeployedVersions = append(response.CurrentDeployedVersions, dto.CurrentDeployedVersion{
			Version:    cv.Edges.Version.Version,
			VersionID:  cv.Edges.Version.PublicID,
			DeployID:   cv.Edges.Deploy.PublicID,
			Status:     cv.Edges.Deploy.Status.String(),
			UpdatedAt:  cv.UpdatedAt,
			Dimensions: cv.DimensionCombination,
		})
	}

	// Every published version, ordered once by this application's Ordering
	// Rule. Both the available upgrades and the latest version read from it,
	// so a long version history is loaded and parsed once per request.
	published := s.orderedPublishedVersions(ctx, app)
	response.AvailableUpgrades = calculateAvailableUpgrades(published, currentVersions, func(candidate *ent.Version, cv *ent.ApplicationCurrentVersion) bool {
		return len(deploymentRefusals(app, candidate, cv.Edges.Version, cv.DimensionCombination)) > 0
	})
	response.LatestVersion = latestVersion(published)

	// Get currently executing deploys
	response.CurrentlyExecuting = s.getExecutingDeploys(ctx, app.ID)
	response.LockedTargets = s.lockedTargets(ctx, app.ID)
	response.DeployFreezes = s.deployFreezes(ctx, app.ID)

	return response
}

// orderedPublishedVersions loads the application's non-draft versions and
// orders them by the application's own Ordering Rule: semver for some,
// creation date for others. The versions list endpoint can only order by
// creation date, since semver order cannot be expressed in SQL and sorting one
// page of results would be sorting the wrong set. So every question about
// "newest" is answered here, where every version is in hand.
//
// A load failure yields an empty list rather than an error: the detail
// response is still useful without upgrades, which is how it always behaved.
func (s *applicationService) orderedPublishedVersions(ctx context.Context, app *ent.Application) *logic.OrderedVersions {
	versions, err := s.versionRepo.GetAllByApplicationID(ctx, app.ID, false)
	if err != nil {
		logger.Error("Failed to load versions for application detail", "error", err, "application", app.PublicID)
		versions = nil
	}
	return logic.OrderVersions(versions, orderingRuleOf(app))
}

// orderingRuleOf is app's Ordering Rule: semver exactly when its version type
// is semver, creation order otherwise, with the configured version prefix
// removed before a version is parsed.
func orderingRuleOf(app *ent.Application) logic.OrderingRule {
	scheme := validation.VersionSchemeOf(util.ConvertMapToVersionRequirements(app.VersionRequirements))
	return logic.OrderingRule{Semver: scheme.Semver, Prefix: scheme.Prefix}
}

// latestVersion returns the application's Latest Version, or nil when it has
// no published versions.
func latestVersion(published *logic.OrderedVersions) *dto.LatestVersion {
	latest := published.Latest()
	if latest == nil {
		return nil
	}
	return &dto.LatestVersion{Version: latest.Version, VersionID: latest.PublicID}
}

// calculateAvailableUpgrades finds the Available Upgrades: for each deploy
// target, every published version newer than the one live there that its
// deployment requirements do not refuse. The result is ordered newest first.
func calculateAvailableUpgrades(published *logic.OrderedVersions, currentVersions []*ent.ApplicationCurrentVersion, refused func(candidate *ent.Version, cv *ent.ApplicationCurrentVersion) bool) []dto.AvailableUpgrade {
	result := []dto.AvailableUpgrade{}
	if published.Latest() == nil {
		return result
	}

	// version ID -> deploy targets where that version is an upgrade
	upgradeMap := make(map[int][]map[string]string)
	for _, cv := range currentVersions {
		if cv.Edges.Version == nil {
			continue
		}
		for _, candidate := range published.NewerThan(cv.Edges.Version) {
			if refused(candidate, cv) {
				continue
			}
			upgradeMap[candidate.ID] = append(upgradeMap[candidate.ID], cv.DimensionCombination)
		}
	}

	for _, ver := range published.Versions() {
		if dimCombos, hasUpgrades := upgradeMap[ver.ID]; hasUpgrades {
			result = append(result, dto.AvailableUpgrade{
				Version:               ver.Version,
				VersionID:             ver.PublicID,
				DimensionCombinations: dimCombos,
			})
		}
	}

	return result
}

// lockedTargets lists the deploy targets a rollout has locked. Like the
// executing deploys, a failure to read them leaves the list empty rather
// than failing the detail.
func (s *applicationService) lockedTargets(ctx context.Context, applicationID int) []dto.LockedTarget {
	locked, err := s.deployRepo.LockedTargets(ctx, applicationID)
	if err != nil {
		logger.Error("Failed to load locked deploy targets for application detail", "error", err)
		return nil
	}
	result := make([]dto.LockedTarget, 0, len(locked))
	for _, target := range locked {
		if target.Edges.Rollout == nil {
			continue
		}
		result = append(result, dto.LockedTarget{Targets: target.Targets, RolloutID: target.Edges.Rollout.PublicID})
	}
	return result
}

// deployFreezes lists the application's deploy freezes. As for lockedTargets,
// a failure to read them leaves the list empty; creating a deploy checks them
// itself.
func (s *applicationService) deployFreezes(ctx context.Context, applicationID int) []dto.DeployFreezeListResponseModel {
	freezes, err := s.deployRepo.DeployFreezes(ctx, applicationID)
	if err != nil {
		logger.Error("Failed to load deploy freezes for application detail", "error", err)
		return nil
	}
	return deployFreezeList(freezes)
}

// getExecutingDeploys fetches currently executing (pending or running) deploys for an application
// This uses an efficient indexed query on application_id and status
func (s *applicationService) getExecutingDeploys(ctx context.Context, applicationID int) []dto.CurrentlyExecutingDeploy {
	deploys, err := s.deployRepo.GetExecutingByApplicationID(ctx, applicationID)
	if err != nil {
		// Log error but don't fail - just return empty list
		return []dto.CurrentlyExecutingDeploy{}
	}

	result := make([]dto.CurrentlyExecutingDeploy, 0, len(deploys))
	for _, deploy := range deploys {
		// Skip if version edge not loaded
		if deploy.Edges.Version == nil {
			continue
		}

		ced := dto.CurrentlyExecutingDeploy{
			DeployID:   deploy.PublicID,
			VersionID:  deploy.Edges.Version.PublicID,
			Version:    deploy.Edges.Version.Version,
			Status:     deploy.Status.String(),
			Dimensions: deploy.Targets,
			StartedAt:  deploy.Started,
		}

		// Add current hook and step if available
		if deploy.CurrentHook != "" {
			ced.CurrentHook = deploy.CurrentHook
			ced.CurrentStep = deploy.CurrentStepIndex
		}

		result = append(result, ced)
	}

	return result
}

// Resolve finds an application in the organization by its public ID, or by
// its name when idOrName is not an ID. A name is matched exactly first and
// then ignoring case. Names are only unique within an application group, so a
// name several applications share is a validation error listing them by ID.
// Nothing outside the organization is ever found.
func (s *applicationService) Resolve(ctx context.Context, orgPublicID uuid.UUID, idOrName string) (*ApplicationRef, error) {
	idOrName = strings.TrimSpace(idOrName)
	notFound := apperrors.NewNotFoundError(fmt.Sprintf("application %q not found", idOrName))
	if idOrName == "" {
		return nil, apperrors.NewValidationError("an application ID or name is required")
	}

	org, err := s.orgRepo.GetByPublicID(ctx, orgPublicID)
	if err != nil {
		return nil, notFoundOr(err, notFound)
	}

	if id, err := uuid.Parse(idOrName); err == nil {
		app, err := s.repo.GetByPublicIDWithGroup(ctx, id, org.ID)
		if err != nil {
			return nil, notFoundOr(err, notFound)
		}
		return applicationRef(app), nil
	}

	apps, err := s.repo.GetAllByOrganizationIDWithGroup(ctx, org.ID)
	if err != nil {
		return nil, err
	}
	matches := namedApplications(apps, func(name string) bool { return name == idOrName })
	if len(matches) == 0 {
		matches = namedApplications(apps, func(name string) bool { return strings.EqualFold(name, idOrName) })
	}
	switch len(matches) {
	case 0:
		return nil, notFound
	case 1:
		return matches[0], nil
	}

	candidates := make([]string, len(matches))
	for i, m := range matches {
		candidates[i] = fmt.Sprintf("%s (group %s, id %s)", m.Name, m.ApplicationGroupName, m.ID)
	}
	sort.Strings(candidates)
	return nil, apperrors.NewValidationErrorf("%d applications are named %q; use an ID instead: %s",
		len(matches), idOrName, strings.Join(candidates, "; "))
}

func namedApplications(apps []*ent.Application, match func(string) bool) []*ApplicationRef {
	var refs []*ApplicationRef
	for _, app := range apps {
		if match(app.Name) {
			refs = append(refs, applicationRef(app))
		}
	}
	return refs
}

func applicationRef(app *ent.Application) *ApplicationRef {
	ref := &ApplicationRef{ID: app.PublicID, Name: app.Name}
	if group := app.Edges.Applicationgroup; group != nil {
		ref.ApplicationGroupID = group.PublicID
		ref.ApplicationGroupName = group.Name
	}
	return ref
}

// RequirementsRefusal refuses saving an application's version or deployment
// requirements, with each problem located at the field to fix.
type RequirementsRefusal struct {
	Problems []validation.RequirementProblem
}

func (e *RequirementsRefusal) Error() string {
	messages := make([]string, len(e.Problems))
	for i, p := range e.Problems {
		messages[i] = p.Message
	}
	return strings.Join(messages, "; ")
}

// checkRequirementsSave refuses saving the given version and deployment
// requirements and metadata key settings (nil for one the request leaves
// alone) on
// existing, which is nil for a new application.
//
// Deployment requirements must be evaluable for the version scheme the
// application ends up with. When only the version requirements change, the
// one thing that can break is release-only losing its semver version type.
// The shading key and the linkage key must each name a key the version
// requirements the application ends up with declare.
func checkRequirementsSave(existing *ent.Application, dimGroup *ent.DimensionGroup, versionRequirements *dto.VersionRequirements, deploymentRequirements *dto.DeploymentRequirements, keys repository.MetadataKeySettings) error {
	changesVersionRequirements := versionRequirements != nil
	var dimensions map[string][]string
	if dimGroup != nil && dimGroup.Config != nil {
		config, err := dimensionConfigFor(dimGroup)
		if err != nil {
			return err
		}
		dimensions = config.Dimensions
	}

	var storedDeployment *dto.DeploymentRequirements
	if existing != nil {
		storedDeployment = util.ConvertMapToDeploymentRequirements(existing.DeploymentRequirements)
		if versionRequirements == nil {
			versionRequirements = util.ConvertMapToVersionRequirements(existing.VersionRequirements)
		}
	}
	scheme := validation.VersionSchemeOf(versionRequirements)

	var problems []validation.RequirementProblem
	if deploymentRequirements != nil {
		problems = validation.CheckDeploymentRequirements(deploymentRequirements, scheme, storedDeployment, dimensions)
	} else if versionRequirements != nil {
		problems = validation.CheckVersionTypeChange(storedDeployment, scheme)
	}
	var storedShading, storedLinkage *string
	if existing != nil {
		storedShading, storedLinkage = existing.ShadingKey, existing.LinkageKey
	}
	problems = append(problems, checkMetadataKeySetting(validation.ShadingKey, keys.ShadingKey, storedShading, versionRequirements, changesVersionRequirements)...)
	problems = append(problems, checkMetadataKeySetting(validation.LinkageKey, keys.LinkageKey, storedLinkage, versionRequirements, changesVersionRequirements)...)
	if len(problems) > 0 {
		return &RequirementsRefusal{Problems: problems}
	}
	return nil
}

// checkMetadataKeySetting checks the setting a save leaves on the
// application: requested when the request sets it, stored when it leaves it
// alone but replaces the version requirements it must name a key of.
func checkMetadataKeySetting(setting validation.MetadataKeySetting, requested, stored *string, versionRequirements *dto.VersionRequirements, changesVersionRequirements bool) []validation.RequirementProblem {
	switch {
	case requested != nil:
		return validation.CheckMetadataKeySetting(setting, *requested, versionRequirements, validation.KeySet)
	case changesVersionRequirements && stored != nil:
		return validation.CheckMetadataKeySetting(setting, *stored, versionRequirements, validation.VersionRequirementsChanged)
	}
	return nil
}

// refuseOpenValuesInDeploymentRequirements refuses deployment requirement
// rules that match on an open dimension of the application's dimension group:
// nothing names a specific open value, and a rule that leaves the dimension
// out matches every value on it.
func refuseOpenValuesInDeploymentRequirements(dimGroup *ent.DimensionGroup, requirements *dto.DeploymentRequirements) error {
	config, err := dimensionConfigFor(dimGroup)
	if err != nil {
		return err
	}
	var problems []string
	for i, rule := range requirements.Rules {
		for _, dimension := range config.NamedOpenDimensions(rule.Match.Dimensions) {
			problems = append(problems, fmt.Sprintf("deployment requirement rule %d: %s", i+1, logic.OpenDimensionNamedReason(dimension)))
		}
	}
	if len(problems) > 0 {
		return apperrors.NewValidationError(strings.Join(problems, "; "))
	}
	return nil
}

// CheckDeploymentRequirements judges one version against the application's
// deployment requirements for each deploy target asked about, as a deploy
// to it would be judged.
func (s *applicationService) CheckDeploymentRequirements(ctx context.Context, orgPublicID, appGroupPublicID, appPublicID, versionPublicID uuid.UUID, req dto.DeploymentRequirementsCheckRequestModel) (*dto.DeploymentRequirementsCheckResponseModel, error) {
	org, err := s.orgRepo.GetByPublicID(ctx, orgPublicID)
	if err != nil {
		return nil, err
	}
	appGroup, err := s.appGroupRepo.GetByPublicID(ctx, appGroupPublicID, org.ID)
	if err != nil {
		return nil, err
	}
	app, err := s.repo.GetByPublicID(ctx, appPublicID, appGroup.ID)
	if err != nil {
		return nil, err
	}
	ver, err := s.versionRepo.GetByPublicID(ctx, versionPublicID, app.ID)
	if err != nil {
		return nil, err
	}

	currentVersions, err := s.currentVersionRepo.GetAllCurrentVersionsForApplication(ctx, app.ID)
	if err != nil {
		return nil, fmt.Errorf("failed to load current versions: %w", err)
	}
	response := &dto.DeploymentRequirementsCheckResponseModel{Targets: make([]dto.TargetRequirementsCheck, len(req.Targets))}
	for i, target := range req.Targets {
		response.Targets[i] = dto.TargetRequirementsCheck{
			Targets:  target,
			Refusals: refusalDTOs(deploymentRefusals(app, ver, currentVersionAmong(currentVersions, target), target)),
		}
	}
	return response, nil
}

// currentVersionAmong is the current version of the deploy target target,
// found among an application's current versions already loaded, or nil when
// it has none. See currentVersionOf for one target looked up on its own.
func currentVersionAmong(currentVersions []*ent.ApplicationCurrentVersion, target map[string]string) *ent.Version {
	for _, cv := range currentVersions {
		if maps.Equal(cv.DimensionCombination, target) {
			return cv.Edges.Version
		}
	}
	return nil
}

// refusalDTOs is how the API shows refusals.
func refusalDTOs(refusals []validation.Refusal) []dto.DeploymentRefusal {
	out := make([]dto.DeploymentRefusal, len(refusals))
	for i, r := range refusals {
		out[i] = dto.DeploymentRefusal{
			DeploymentRule:         r.Rule.Name,
			DeploymentRulePosition: r.Rule.Index + 1,
			Requirement:            string(r.Requirement),
			Reason:                 r.Reason,
			Message:                r.Message(),
		}
	}
	return out
}

// deref is s, or "" when it is nil.
// trimmed is s with surrounding whitespace dropped, nil left nil.
func trimmed(s *string) *string {
	if s == nil {
		return nil
	}
	t := strings.TrimSpace(*s)
	return &t
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
