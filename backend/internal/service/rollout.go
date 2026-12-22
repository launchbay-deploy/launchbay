package service

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"launchbay/ent"
	"launchbay/ent/deploy"
	"launchbay/ent/rollout"
	"launchbay/internal/dto"
	apperrors "launchbay/internal/errors"
	"launchbay/internal/logger"
	"launchbay/internal/logic"
	"launchbay/internal/repository"

	"github.com/google/uuid"
)

// RolloutService defines the interface for rollout business logic.
//
// A rollout takes one version of one application to several deploy targets.
// See "Rollout" in the backend glossary and adr/rollouts/rollouts.md.
type RolloutService interface {
	// Create starts a rollout, refusing it whole when any of its deploy
	// targets would be refused. Whatever deploys are due at once are created
	// before it returns.
	Create(ctx context.Context, orgPublicID, appGroupPublicID, appPublicID uuid.UUID, req dto.CreateRolloutRequestModel, origin DeployOrigin) (*dto.RolloutDetailResponseModel, error)
	GetByPublicID(ctx context.Context, publicID, orgPublicID, appGroupPublicID, appPublicID uuid.UUID) (*dto.RolloutDetailResponseModel, error)
	List(ctx context.Context, orgPublicID, appGroupPublicID, appPublicID uuid.UUID, limit, offset int) (dto.PaginatedResponse[dto.RolloutListResponseModel], error)
	// Stop tells a one-at-a-time rollout to create no more deploys. The deploy
	// under way is left to finish. by is who asked, as it is shown.
	Stop(ctx context.Context, publicID, orgPublicID, appGroupPublicID, appPublicID uuid.UUID, by string) (*dto.RolloutDetailResponseModel, error)
	// Advance moves one rollout on as far as it can go now: it creates the
	// deploys that are due and ends the rollout once it has nothing left to
	// do. Calling it when nothing has changed does nothing.
	Advance(ctx context.Context, publicID uuid.UUID) error
	// AdvanceAll advances every rollout that has not ended. The worker calls
	// it on a schedule, which is what makes a rollout survive a restart: a
	// rollout's progress is all in the database.
	AdvanceAll(ctx context.Context) error
}

type rolloutService struct {
	repo         repository.RolloutRepository
	orgRepo      repository.OrganizationRepository
	appGroupRepo repository.ApplicationGroupRepository
	appRepo      repository.ApplicationRepository
	versionRepo  repository.VersionRepository
	userRepo     repository.UserRepository
	deploys      DeployService
}

// NewRolloutService builds the rollout service. deploys is what creates a
// rollout's deploys: the same service, with the same checks, as a deploy made
// on its own.
func NewRolloutService(
	repo repository.RolloutRepository,
	orgRepo repository.OrganizationRepository,
	appGroupRepo repository.ApplicationGroupRepository,
	appRepo repository.ApplicationRepository,
	versionRepo repository.VersionRepository,
	userRepo repository.UserRepository,
	deploys DeployService,
) RolloutService {
	return &rolloutService{
		repo:         repo,
		orgRepo:      orgRepo,
		appGroupRepo: appGroupRepo,
		appRepo:      appRepo,
		versionRepo:  versionRepo,
		userRepo:     userRepo,
		deploys:      deploys,
	}
}

func (s *rolloutService) application(ctx context.Context, orgPublicID, appGroupPublicID, appPublicID uuid.UUID) (*ent.Organization, *ent.Application, error) {
	org, err := s.orgRepo.GetByPublicID(ctx, orgPublicID)
	if err != nil {
		return nil, nil, err
	}
	appGroup, err := s.appGroupRepo.GetByPublicID(ctx, appGroupPublicID, org.ID)
	if err != nil {
		return nil, nil, err
	}
	app, err := s.appRepo.GetByPublicID(ctx, appPublicID, appGroup.ID)
	if err != nil {
		return nil, nil, err
	}
	return org, app, nil
}

func (s *rolloutService) Create(ctx context.Context, orgPublicID, appGroupPublicID, appPublicID uuid.UUID, req dto.CreateRolloutRequestModel, origin DeployOrigin) (*dto.RolloutDetailResponseModel, error) {
	org, app, err := s.application(ctx, orgPublicID, appGroupPublicID, appPublicID)
	if err != nil {
		return nil, err
	}
	ver, err := s.versionRepo.GetByPublicID(ctx, req.VersionID, app.ID)
	if err != nil {
		return nil, err
	}

	mode, onFailure, err := rolloutModeOf(req)
	if err != nil {
		return nil, err
	}
	if err := checkRolloutTargets(req.Targets); err != nil {
		return nil, err
	}
	if err := checkForce(app, req.Force); err != nil {
		return nil, err
	}

	// A rollout that could not start is refused whole, before anything is
	// deployed: every deploy target is put through what creating its deploy
	// would put it through. Each deploy is still judged again at its turn.
	var refused []string
	for _, target := range req.Targets {
		err := s.deploys.CheckForRollout(ctx, orgPublicID, appGroupPublicID, appPublicID,
			dto.CreateDeployRequestModel{VersionID: req.VersionID, Targets: target, Force: req.Force}, origin)
		if err != nil {
			refused = append(refused, fmt.Sprintf("%s: %s", describeTarget(target), err.Error()))
		}
	}
	if len(refused) > 0 {
		return nil, apperrors.NewValidationErrorf("cannot start the rollout, and nothing was deployed: %s", strings.Join(refused, "; "))
	}

	record := repository.NewRollout{
		OrganizationID: org.ID,
		ApplicationID:  app.ID,
		VersionID:      ver.ID,
		Mode:           mode,
		OnFailure:      onFailure,
		Targets:        req.Targets,
		ConnectedAppID: origin.ConnectedAppID,
		APIKeyPrefix:   origin.APIKeyPrefix,
	}
	if req.Force != nil {
		reason := strings.TrimSpace(req.Force.Reason)
		record.ForceReason = &reason
	}
	if origin.UserID != nil {
		user, err := s.userRepo.GetByPublicIDOnly(ctx, *origin.UserID)
		if err != nil {
			return nil, err
		}
		record.CreatedByUserID = &user.ID
	}

	// The checks above were made without the application's lock. Recording
	// the rollout makes the ones that matter again under it: a deploy, a
	// rollout or a deploy freeze that got to one of the deploy targets in
	// between.
	created, err := s.repo.Create(ctx, record)
	if locked, ok := repository.IsTargetLockedError(err); ok {
		return nil, apperrors.NewValidationError("cannot start the rollout, and nothing was deployed: " + targetLockedMessage(locked))
	}
	if frozen, ok := repository.IsTargetFrozenError(err); ok {
		return nil, apperrors.NewValidationError("cannot start the rollout, and nothing was deployed: " + targetFrozenMessage(frozen))
	}
	var busy *repository.TargetBusyError
	if errors.As(err, &busy) {
		return nil, apperrors.NewValidationErrorf("cannot start the rollout, and nothing was deployed: another deploy to (%s) is already in progress", describeTarget(busy.Targets))
	}
	if err != nil {
		return nil, err
	}

	// The deploys due straight away are created before the request returns.
	// Should that fail part way, the rollout is recorded and the worker
	// carries it on.
	if err := s.Advance(ctx, created.PublicID); err != nil {
		logger.Error("Failed to advance a rollout after creating it", "rollout_id", created.PublicID, "error", err)
	}

	return s.GetByPublicID(ctx, created.PublicID, orgPublicID, appGroupPublicID, appPublicID)
}

// rolloutModeOf reads a request's mode and what it does on failure.
func rolloutModeOf(req dto.CreateRolloutRequestModel) (rollout.Mode, rollout.OnFailure, error) {
	switch req.Mode {
	case dto.RolloutModeAllAtOnce:
		// Nothing waits on anything in an all-at-once rollout, so there is
		// nothing for a failure to stop.
		if req.OnFailure != "" && req.OnFailure != dto.RolloutOnFailureContinue {
			return "", "", apperrors.NewValidationErrorf("an all_at_once rollout can only continue on failure, not %q", req.OnFailure)
		}
		return rollout.ModeAllAtOnce, rollout.OnFailureContinue, nil
	case dto.RolloutModeOneAtATime:
		switch req.OnFailure {
		case "", dto.RolloutOnFailureStop:
			return rollout.ModeOneAtATime, rollout.OnFailureStop, nil
		case dto.RolloutOnFailureContinue:
			return rollout.ModeOneAtATime, rollout.OnFailureContinue, nil
		}
		return "", "", apperrors.NewValidationErrorf("unknown on_failure %q: a rollout stops or continues", req.OnFailure)
	}
	return "", "", apperrors.NewValidationErrorf("unknown rollout mode %q", req.Mode)
}

// checkRolloutTargets refuses a list of deploy targets a rollout cannot be
// made of. Their order is the caller's and is not checked.
func checkRolloutTargets(targets []map[string]string) error {
	if len(targets) < 2 {
		return apperrors.NewValidationError("a rollout names at least two deploy targets; deploy to one with a deploy")
	}
	seen := make(map[string]bool, len(targets))
	for _, target := range targets {
		key := logic.CombinationKey(target)
		if seen[key] {
			return apperrors.NewValidationErrorf("the deploy target %s is named twice", describeTarget(target))
		}
		seen[key] = true
	}
	return nil
}

// describeTarget writes a deploy target as it is named in messages.
func describeTarget(target map[string]string) string {
	dimensions := make([]string, 0, len(target))
	for dimension := range target {
		dimensions = append(dimensions, dimension)
	}
	sort.Strings(dimensions)
	pairs := make([]string, len(dimensions))
	for i, dimension := range dimensions {
		pairs[i] = dimension + "=" + target[dimension]
	}
	return strings.Join(pairs, ", ")
}

func (s *rolloutService) GetByPublicID(ctx context.Context, publicID, orgPublicID, appGroupPublicID, appPublicID uuid.UUID) (*dto.RolloutDetailResponseModel, error) {
	_, app, err := s.application(ctx, orgPublicID, appGroupPublicID, appPublicID)
	if err != nil {
		return nil, err
	}
	found, err := s.repo.GetByPublicID(ctx, publicID, app.ID)
	if err != nil {
		return nil, err
	}
	detail := rolloutDetail(found)
	return &detail, nil
}

func (s *rolloutService) List(ctx context.Context, orgPublicID, appGroupPublicID, appPublicID uuid.UUID, limit, offset int) (dto.PaginatedResponse[dto.RolloutListResponseModel], error) {
	_, app, err := s.application(ctx, orgPublicID, appGroupPublicID, appPublicID)
	if err != nil {
		return dto.PaginatedResponse[dto.RolloutListResponseModel]{}, err
	}
	rollouts, total, err := s.repo.ListByApplicationID(ctx, app.ID, limit, offset)
	if err != nil {
		return dto.PaginatedResponse[dto.RolloutListResponseModel]{}, err
	}
	items := make([]dto.RolloutListResponseModel, len(rollouts))
	for i, r := range rollouts {
		items[i] = rolloutListItem(r)
	}
	return dto.NewPaginatedResponse(items, total, limit, offset), nil
}

// RolloutAdvanceInterval is how often the worker looks at the rollouts that
// have not ended. It bounds how long a rollout waits, after a deploy ends,
// before its next deploy is created or it is marked ended.
const RolloutAdvanceInterval = 2 * time.Second

// RunRolloutAdvancer advances every unfinished rollout each interval, until
// ctx is done. Several may run at once, in one process or many: a rollout is
// moved on under its row lock.
func RunRolloutAdvancer(ctx context.Context, rollouts RolloutService, every time.Duration) {
	ticker := time.NewTicker(every)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			// AdvanceAll logs what it could not move on; the next tick tries
			// again.
			_ = rollouts.AdvanceAll(ctx)
		}
	}
}

func (s *rolloutService) AdvanceAll(ctx context.Context) error {
	ids, err := s.repo.UnfinishedPublicIDs(ctx)
	if err != nil {
		return err
	}
	var failed []error
	for _, id := range ids {
		// One rollout that cannot be moved on does not hold up the rest.
		if err := s.Advance(ctx, id); err != nil && !ent.IsNotFound(err) {
			logger.Error("Failed to advance a rollout", "rollout_id", id, "error", err)
			failed = append(failed, fmt.Errorf("rollout %s: %w", id, err))
		}
	}
	return errors.Join(failed...)
}

func (s *rolloutService) Stop(ctx context.Context, publicID, orgPublicID, appGroupPublicID, appPublicID uuid.UUID, by string) (*dto.RolloutDetailResponseModel, error) {
	_, app, err := s.application(ctx, orgPublicID, appGroupPublicID, appPublicID)
	if err != nil {
		return nil, err
	}
	if _, err := s.repo.GetByPublicID(ctx, publicID, app.ID); err != nil {
		return nil, err
	}

	err = s.repo.WithLocked(ctx, publicID, func(locked *repository.LockedRollout) error {
		r := locked.Rollout
		if r.Mode == rollout.ModeAllAtOnce {
			return apperrors.NewValidationError("an all_at_once rollout cannot be stopped: every deploy it makes was created when it was; cancel the deploys instead")
		}
		switch r.Status {
		case rollout.StatusRunning:
			return locked.Stop(ctx, by)
		case rollout.StatusStopping:
			return apperrors.NewValidationError("the rollout is already stopping: it ends when the deploy under way has finished")
		default:
			return apperrors.NewValidationErrorf("the rollout has already ended, as %s", r.Status)
		}
	})
	if err != nil {
		return nil, err
	}

	// With no deploy under way there is nothing to wait for, and the rollout
	// ends here rather than at the worker's next look.
	if err := s.Advance(ctx, publicID); err != nil {
		logger.Error("Failed to advance a rollout after stopping it", "rollout_id", publicID, "error", err)
	}
	return s.GetByPublicID(ctx, publicID, orgPublicID, appGroupPublicID, appPublicID)
}

// Advance goes through the rollout's deploy targets in order and does what
// each one's turn calls for. Everything it decides, it decides from what is
// recorded, so it can be called at any time, by anyone, any number of times.
func (s *rolloutService) Advance(ctx context.Context, publicID uuid.UUID) error {
	return s.repo.WithLocked(ctx, publicID, func(locked *repository.LockedRollout) error {
		r := locked.Rollout
		if r.Status != rollout.StatusRunning && r.Status != rollout.StatusStopping {
			return nil
		}
		targets, err := locked.Targets(ctx)
		if err != nil {
			return err
		}

		oneAtATime := r.Mode == rollout.ModeOneAtATime
		// What did not succeed, in order, for a rollout that carries on.
		var unsuccessful []string
		underWay := false
		for _, target := range targets {
			outcome, detail := rolloutTargetOutcome(target)

			if outcome == targetWaiting {
				if r.Status == rollout.StatusStopping {
					return locked.End(ctx, rollout.StatusStopped,
						fmt.Sprintf("stopped by %s before %s", r.StoppedBy, describeTarget(target.Targets)))
				}
				refusal, err := s.startTarget(ctx, r, target)
				if err != nil {
					return err
				}
				if refusal == "" {
					outcome = targetUnderWay
				} else {
					if err := locked.Refuse(ctx, target.ID, refusal); err != nil {
						return err
					}
					outcome, detail = targetUnsuccessful, describeTarget(target.Targets)+" was refused: "+refusal
				}
			}

			// Finished with: its deploy has ended, however it ended. Nothing
			// else was allowed onto the target until now.
			if (outcome == targetSucceeded || outcome == targetUnsuccessful) && target.LockKey != nil {
				if err := locked.Release(ctx, target.ID); err != nil {
					return err
				}
			}

			switch outcome {
			case targetUnderWay:
				// The next deploy target's turn comes when this deploy has
				// finished, and the worker will be back to see.
				if oneAtATime {
					return nil
				}
				underWay = true
			case targetUnsuccessful:
				if r.OnFailure == rollout.OnFailureStop {
					return locked.End(ctx, rollout.StatusFailed, detail)
				}
				unsuccessful = append(unsuccessful, detail)
			}
		}

		if underWay {
			return nil
		}
		// Every deploy target has been dealt with. A rollout told to stop
		// that had nothing left to start ends as its deploys did.
		if len(unsuccessful) > 0 {
			return locked.End(ctx, rollout.StatusFailed, strings.Join(unsuccessful, "; "))
		}
		return locked.End(ctx, rollout.StatusSucceeded, "")
	})
}

// What has become of one of a rollout's deploy targets, as far as moving the
// rollout on is concerned.
type rolloutTargetOutcomeKind int

const (
	// targetWaiting: the rollout has not had its go at it.
	targetWaiting rolloutTargetOutcomeKind = iota
	// targetUnderWay: its deploy has not finished.
	targetUnderWay
	targetSucceeded
	// targetUnsuccessful: its deploy was refused, failed or was cancelled.
	targetUnsuccessful
)

// rolloutTargetOutcome says what has become of a deploy target, and for one
// that did not succeed, what happened, as the rollout's ended reason puts it.
func rolloutTargetOutcome(target *ent.RolloutTarget) (rolloutTargetOutcomeKind, string) {
	name := describeTarget(target.Targets)
	switch {
	case target.RefusedReason != "":
		return targetUnsuccessful, name + " was refused: " + target.RefusedReason
	case !target.Started:
		return targetWaiting, ""
	case target.Edges.Deploy == nil:
		// Its deploy has been deleted since. A deploy that succeeded is what
		// is live on its target and cannot be deleted on its own, so this was
		// one that did not, and deleting the record does not turn the rollout
		// into one that succeeded.
		return targetUnsuccessful, name + " has no deploy any more"
	case deployUnfinished(target.Edges.Deploy.Status):
		return targetUnderWay, ""
	case target.Edges.Deploy.Status == deploy.StatusSuccess:
		return targetSucceeded, ""
	default:
		return targetUnsuccessful, fmt.Sprintf("the deploy to %s ended as %s", name, target.Edges.Deploy.Status)
	}
}

// startTarget creates the deploy for one of a rollout's deploy targets, as
// whoever created the rollout. A refusal comes back as its reason; an error
// is something that may pass, and leaves the target for the next attempt.
func (s *rolloutService) startTarget(ctx context.Context, r *ent.Rollout, target *ent.RolloutTarget) (refusal string, err error) {
	app := r.Edges.Application
	if app == nil || app.Edges.Applicationgroup == nil || app.Edges.Applicationgroup.Edges.Organization == nil {
		return "", fmt.Errorf("rollout %s: its application was not loaded", r.PublicID)
	}
	if r.Edges.Version == nil {
		return "the version the rollout deploys has been deleted", nil
	}

	origin := DeployOrigin{APIKeyPrefix: r.APIKeyPrefix}
	if r.CreatedByKind == rollout.CreatedByKindUser {
		// A deploy is made by whoever created the rollout. With that user
		// gone there is nobody to make it as.
		if r.Edges.CreatedBy == nil {
			return "the user who created the rollout no longer exists", nil
		}
		origin.UserID = &r.Edges.CreatedBy.PublicID
		if r.Edges.ConnectedApp != nil {
			origin.ConnectedAppID = &r.Edges.ConnectedApp.PublicID
		}
	}

	req := dto.CreateDeployRequestModel{VersionID: r.Edges.Version.PublicID, Targets: target.Targets}
	if r.ForceReason != nil {
		req.Force = &dto.DeployForceRequestModel{Reason: *r.ForceReason}
	}

	group := app.Edges.Applicationgroup
	_, err = s.deploys.CreateForRollout(ctx, group.Edges.Organization.PublicID, group.PublicID, app.PublicID, req, origin, target.ID)
	switch {
	case err == nil, errors.Is(err, repository.ErrRolloutTargetStarted):
		return "", nil
	case IsDeployRefusal(err):
		// The target is taken, a deployment requirement was added, a target
		// variable has no value. It is recorded as the reason and not tried
		// again.
		return err.Error(), nil
	default:
		// The database or a secret backend did not answer, or this lost a
		// deadlock. Nothing is recorded, and the next look tries again.
		return "", err
	}
}

func deployUnfinished(status deploy.Status) bool {
	for _, live := range repository.LiveDeployStatuses {
		if status == live {
			return true
		}
	}
	return false
}

func rolloutListItem(r *ent.Rollout) dto.RolloutListResponseModel {
	item := dto.RolloutListResponseModel{
		ID:          r.PublicID,
		Mode:        r.Mode.String(),
		OnFailure:   r.OnFailure.String(),
		Status:      r.Status.String(),
		CreatedAt:   r.CreatedAt,
		Finished:    r.Finished,
		TargetCount: len(r.Edges.Targets),
		EndedReason: r.EndedReason,
		StoppedBy:   r.StoppedBy,
	}
	if r.Edges.Version != nil {
		item.VersionID = r.Edges.Version.PublicID
		item.Version = r.Edges.Version.Version
	}
	if r.Edges.CreatedBy != nil {
		item.CreatedBy = &dto.DeployCreatedByModel{
			ID:       r.Edges.CreatedBy.PublicID,
			Username: r.Edges.CreatedBy.Username,
			Name:     r.Edges.CreatedBy.Name,
		}
	}
	if r.Edges.ConnectedApp != nil {
		ref := connectedAppReference(r.Edges.ConnectedApp)
		item.ConnectedApp = &ref
	}
	return item
}

func rolloutDetail(r *ent.Rollout) dto.RolloutDetailResponseModel {
	item := rolloutListItem(r)
	detail := dto.RolloutDetailResponseModel{
		ID:           item.ID,
		VersionID:    item.VersionID,
		Version:      item.Version,
		Mode:         item.Mode,
		OnFailure:    item.OnFailure,
		Status:       item.Status,
		CreatedAt:    item.CreatedAt,
		Finished:     item.Finished,
		CreatedBy:    item.CreatedBy,
		ConnectedApp: item.ConnectedApp,
		TargetCount:  item.TargetCount,
		EndedReason:  item.EndedReason,
		StoppedBy:    item.StoppedBy,
		Targets:      make([]dto.RolloutTargetResponseModel, len(r.Edges.Targets)),
	}
	if r.ForceReason != nil {
		detail.ForceReason = *r.ForceReason
	}
	ended := r.Finished != nil
	for i, target := range r.Edges.Targets {
		detail.Targets[i] = rolloutTarget(target, ended)
	}
	return detail
}

func rolloutTarget(target *ent.RolloutTarget, rolloutEnded bool) dto.RolloutTargetResponseModel {
	out := dto.RolloutTargetResponseModel{Targets: target.Targets, RefusedReason: target.RefusedReason}
	switch {
	case target.Started:
		out.State = dto.RolloutTargetStarted
		if dep := target.Edges.Deploy; dep != nil {
			out.Deploy = &dto.RolloutTargetDeployModel{ID: dep.PublicID, Status: dto.DeployStatus(dep.Status.String())}
		}
	case target.RefusedReason != "":
		out.State = dto.RolloutTargetRefused
	case rolloutEnded:
		out.State = dto.RolloutTargetNotReached
	default:
		out.State = dto.RolloutTargetWaiting
	}
	return out
}
