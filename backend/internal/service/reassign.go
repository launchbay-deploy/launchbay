package service

import (
	"context"
	"fmt"
	"launchbay/ent"
	"launchbay/internal/dto"
	apperrors "launchbay/internal/errors"
	"launchbay/internal/logic"
	"launchbay/internal/repository"
	"launchbay/internal/templatevar"
	"launchbay/internal/util"
	"strings"

	"github.com/google/uuid"
)

// DimensionGroupReassignService reassigns an application's dimension group and
// previews what doing so would strand. See Reassign in backend/CONTEXT.md.
type DimensionGroupReassignService interface {
	Preview(ctx context.Context, orgPublicID, appGroupPublicID, appPublicID, dimGroupPublicID uuid.UUID) (*dto.ReassignDimensionGroupPreviewResponseModel, error)
	// Reassign changes the application, so ifMatch must name its settings
	// (see ApplicationService); it returns the application and the new ETag
	// of its settings. A dry run checks everything and changes nothing.
	Reassign(ctx context.Context, orgPublicID, appGroupPublicID, appPublicID uuid.UUID, req dto.ReassignDimensionGroupRequestModel, ifMatch string, dryRun bool) (*dto.ApplicationDetailResponseModel, string, error)
}

type dimensionGroupReassignService struct {
	orgRepo            repository.OrganizationRepository
	appGroupRepo       repository.ApplicationGroupRepository
	appRepo            repository.ApplicationRepository
	dimGroupRepo       repository.DimensionGroupRepository
	deployRepo         repository.DeployRepository
	currentVersionRepo repository.ApplicationCurrentVersionRepository
	applications       ApplicationService
}

// NewDimensionGroupReassignService creates a DimensionGroupReassignService.
func NewDimensionGroupReassignService(
	orgRepo repository.OrganizationRepository,
	appGroupRepo repository.ApplicationGroupRepository,
	appRepo repository.ApplicationRepository,
	dimGroupRepo repository.DimensionGroupRepository,
	deployRepo repository.DeployRepository,
	currentVersionRepo repository.ApplicationCurrentVersionRepository,
	applications ApplicationService,
) DimensionGroupReassignService {
	return &dimensionGroupReassignService{
		orgRepo:            orgRepo,
		appGroupRepo:       appGroupRepo,
		appRepo:            appRepo,
		dimGroupRepo:       dimGroupRepo,
		deployRepo:         deployRepo,
		currentVersionRepo: currentVersionRepo,
		applications:       applications,
	}
}

// reassignSubject is the application being reassigned and the group it would
// move to, resolved within one organization.
type reassignSubject struct {
	org      *ent.Organization
	appGroup *ent.ApplicationGroup
	app      *ent.Application
	current  *ent.DimensionGroup
	target   *ent.DimensionGroup
}

func (s *dimensionGroupReassignService) resolve(ctx context.Context, orgPublicID, appGroupPublicID, appPublicID, dimGroupPublicID uuid.UUID) (*reassignSubject, error) {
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
	// Looked up within the organization, so a group from another one is
	// simply not found.
	target, err := s.dimGroupRepo.GetByPublicID(ctx, dimGroupPublicID, org.ID)
	if err != nil {
		return nil, notFoundOr(err, apperrors.NewNotFoundError("dimension group not found"))
	}
	return &reassignSubject{org: org, appGroup: appGroup, app: app, current: app.Edges.Dimensiongroup, target: target}, nil
}

// Preview reports what reassigning the application to the dimension group
// would strand, and whether a deploy that has not finished would block it.
func (s *dimensionGroupReassignService) Preview(ctx context.Context, orgPublicID, appGroupPublicID, appPublicID, dimGroupPublicID uuid.UUID) (*dto.ReassignDimensionGroupPreviewResponseModel, error) {
	subject, err := s.resolve(ctx, orgPublicID, appGroupPublicID, appPublicID, dimGroupPublicID)
	if err != nil {
		return nil, err
	}

	preview := &dto.ReassignDimensionGroupPreviewResponseModel{
		DimensionGroupID:    subject.target.PublicID,
		Unchanged:           subject.target.ID == subject.app.DimensionGroupID,
		InvalidCombinations: []map[string]string{},
		InvalidLiveVersions: []dto.ReassignLiveVersion{},
		DeploymentRules:     []dto.ReassignStrandedRule{},
		DeployFreezes:       []dto.ReassignStrandedFreeze{},
		TargetVariables:     []dto.ReassignStrandedTargetVariable{},

		StepSequenceReferences: []dto.ReassignStrandedReference{},
	}

	live, err := s.deployRepo.GetLiveByApplicationID(ctx, subject.app.ID)
	if err != nil {
		return nil, err
	}
	preview.BlockingDeploys = blockingDeploys(live)

	if preview.Unchanged {
		return preview, nil
	}

	currentChecker, err := deployTargetCheckerFor(subject.current)
	if err != nil {
		return nil, err
	}
	targetChecker, err := deployTargetCheckerFor(subject.target)
	if err != nil {
		return nil, err
	}
	// A target counts only if the reassign is what makes it invalid. One the
	// current group already does not permit is invalid either way.
	becomesInvalid := func(combination map[string]string) bool {
		single := []map[string]string{combination}
		return len(logic.InvalidCombinations(targetChecker, single)) == 1 &&
			len(logic.InvalidCombinations(currentChecker, single)) == 0
	}

	targets, err := s.deployRepo.GetTargetsByApplicationID(ctx, subject.app.ID)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	for _, combination := range targets {
		if !becomesInvalid(combination) {
			continue
		}
		preview.InvalidDeployCount++
		if key := logic.CombinationKey(combination); !seen[key] {
			seen[key] = true
			preview.InvalidCombinations = append(preview.InvalidCombinations, combination)
		}
	}

	currentVersions, err := s.currentVersionRepo.GetAllCurrentVersionsForApplication(ctx, subject.app.ID)
	if err != nil {
		return nil, err
	}
	for _, cv := range currentVersions {
		if cv.Edges.Version == nil || !becomesInvalid(cv.DimensionCombination) {
			continue
		}
		preview.InvalidLiveVersions = append(preview.InvalidLiveVersions, dto.ReassignLiveVersion{
			Dimensions: cv.DimensionCombination,
			Version:    cv.Edges.Version.Version,
		})
	}

	currentConfig, err := dimensionConfigFor(subject.current)
	if err != nil {
		return nil, err
	}
	targetConfig, err := dimensionConfigFor(subject.target)
	if err != nil {
		return nil, err
	}
	requirements := util.ConvertMapToDeploymentRequirements(subject.app.DeploymentRequirements)
	preview.DeploymentRules = strandedRules(requirements, currentConfig.Dimensions, targetConfig.Dimensions)
	freezes, err := s.deployRepo.DeployFreezes(ctx, subject.app.ID)
	if err != nil {
		return nil, err
	}
	for _, freeze := range freezes {
		if reason := logic.UndeclaredReason(logic.NewlyUndeclared(freeze.Dimensions, currentConfig.Dimensions, targetConfig.Dimensions)); reason != "" {
			preview.DeployFreezes = append(preview.DeployFreezes, dto.ReassignStrandedFreeze{
				ID: freeze.PublicID, FreezeReason: freeze.Reason, Reason: reason,
			})
		}
	}
	for _, entry := range logic.StrandedTargetVariableEntries(subject.app.TargetVariables, currentConfig.Dimensions, targetConfig.Dimensions) {
		stranded := dto.ReassignStrandedTargetVariable{Name: entry.Name, Entry: entry.Entry, Reason: entry.Reason}
		if entry.Secret != "" {
			secret := entry.Secret
			stranded.Secret = &secret
		}
		preview.TargetVariables = append(preview.TargetVariables, stranded)
	}
	preview.StepSequenceReferences = strandedReferences(subject.app.StepSequenceDefinition, currentConfig.Dimensions, targetConfig.Dimensions)

	return preview, nil
}

// Reassign points the application at the dimension group. It changes nothing
// else, and is refused while the application has a deploy that has not
// finished.
func (s *dimensionGroupReassignService) Reassign(ctx context.Context, orgPublicID, appGroupPublicID, appPublicID uuid.UUID, req dto.ReassignDimensionGroupRequestModel, ifMatch string, dryRun bool) (*dto.ApplicationDetailResponseModel, string, error) {
	subject, err := s.resolve(ctx, orgPublicID, appGroupPublicID, appPublicID, req.DimensionGroupID)
	if err != nil {
		return nil, "", err
	}

	app, live, err := s.appRepo.ReassignDimensionGroup(ctx, appPublicID, subject.appGroup.ID, subject.target.ID, ifMatch, dryRun)
	if locked, ok := repository.IsTargetLockedError(err); ok {
		return nil, "", apperrors.NewConflictError(fmt.Sprintf(
			"cannot reassign the dimension group while rollout %s has deploy targets it has not reached, such as (%s); stop the rollout, or wait for it to end",
			locked.RolloutID, describeTarget(locked.Targets)))
	}
	if err != nil {
		return nil, "", err
	}
	if len(live) > 0 {
		return nil, "", apperrors.NewConflictError(liveDeploysMessage("reassign the dimension group", live))
	}

	detail, etag := s.applications.Describe(ctx, app)
	return detail, etag, nil
}

func blockingDeploys(live []*ent.Deploy) []dto.ReassignBlockingDeploy {
	result := make([]dto.ReassignBlockingDeploy, 0, len(live))
	for _, dep := range live {
		blocking := dto.ReassignBlockingDeploy{
			DeployID:   dep.PublicID,
			Status:     dep.Status.String(),
			Dimensions: dep.Targets,
			StartedAt:  dep.Started,
		}
		if dep.Edges.Version != nil {
			blocking.Version = dep.Edges.Version.Version
		}
		result = append(result, blocking)
	}
	return result
}

// liveDeploysMessage refuses doing something to an application while the
// live deploys have not finished, naming them.
func liveDeploysMessage(doing string, live []*ent.Deploy) string {
	ids := make([]string, len(live))
	for i, dep := range live {
		ids[i] = fmt.Sprintf("%s (%s)", dep.PublicID, dep.Status)
	}
	return fmt.Sprintf("cannot %s while %d deploy(s) have not finished: %s",
		doing, len(live), strings.Join(ids, ", "))
}

// strandedReferences is every read of target.<dimension> in the step
// sequence that the target dimensions leave undefined and the current ones do
// not. Such a read is left as it is, and refuses a deploy until it is changed
// (see templatevar.DeployContext.Undefined); refusing the reassign instead
// would leave no order to make the change in, since the step sequence cannot
// be saved reading a dimension its current group does not declare.
func strandedReferences(definition map[string]interface{}, current, target map[string][]string) []dto.ReassignStrandedReference {
	undefinedUnder := func(dimensions map[string][]string) []templatevar.Undefined {
		return templatevar.SaveUndefined(definition, templatevar.Provided{Dimensions: dimensions})
	}
	undefinedNow := map[string]bool{}
	for _, undefined := range undefinedUnder(current) {
		undefinedNow[undefined.Problem().Key] = true
	}
	stranded := []dto.ReassignStrandedReference{}
	for _, undefined := range undefinedUnder(target) {
		if undefinedNow[undefined.Problem().Key] {
			continue
		}
		stranded = append(stranded, dto.ReassignStrandedReference{
			Reference: undefined.Reference,
			Location:  undefined.Location,
			Reason:    undefined.Reason,
		})
	}
	return stranded
}

// strandedRules returns the deployment rules that would match on a dimension,
// or a value of one, that the target dimensions do not declare and the current
// ones do. Such a rule is left as it is: a rule that matches nothing does
// nothing.
func strandedRules(requirements *dto.DeploymentRequirements, current, target map[string][]string) []dto.ReassignStrandedRule {
	stranded := []dto.ReassignStrandedRule{}
	if requirements == nil {
		return stranded
	}

	for i, rule := range requirements.Rules {
		if reason := logic.UndeclaredReason(logic.NewlyUndeclared(rule.Match.Dimensions, current, target)); reason != "" {
			stranded = append(stranded, dto.ReassignStrandedRule{
				Index:  i,
				Name:   rule.Name,
				Reason: reason,
			})
		}
	}
	return stranded
}
