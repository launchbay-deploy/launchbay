package service

import (
	"context"
	"fmt"

	"launchbay/ent"
	"launchbay/internal/dto"
	apperrors "launchbay/internal/errors"
	"launchbay/internal/logchunk"
	"launchbay/internal/repository"

	"github.com/google/uuid"
)

const (
	// DefaultDeployLogTail is how many of the last lines a read returns when
	// the caller does not say.
	DefaultDeployLogTail = 1000
	// MaxDeployLogTail is the most lines a single read returns.
	MaxDeployLogTail = 10000
)

// DeployLogQuery narrows a read of a deploy's log.
type DeployLogQuery struct {
	// StepID limits the read to one step's lines. Nil reads every line,
	// including those that belong to the deploy itself.
	StepID *uuid.UUID
	// Tail is how many of the last lines to return. Zero means the default;
	// anything above the maximum is capped.
	Tail int
}

// DeployLogService reads a deploy's log, whether the deploy is finished or
// still running. It is the one place log reading lives, for the REST API and
// for anything else that reads logs as a caller.
type DeployLogService interface {
	GetLogs(ctx context.Context, orgPublicID, appGroupPublicID, appPublicID, deployPublicID uuid.UUID, query DeployLogQuery) (*dto.DeployLogDetailResponseModel, error)
}

type deployLogService struct {
	orgRepo       repository.OrganizationRepository
	appGroupRepo  repository.ApplicationGroupRepository
	appRepo       repository.ApplicationRepository
	deployRepo    repository.DeployRepository
	deployLogRepo repository.DeployLogRepository
}

// NewDeployLogService creates a deploy log service
func NewDeployLogService(
	orgRepo repository.OrganizationRepository,
	appGroupRepo repository.ApplicationGroupRepository,
	appRepo repository.ApplicationRepository,
	deployRepo repository.DeployRepository,
	deployLogRepo repository.DeployLogRepository,
) DeployLogService {
	return &deployLogService{
		orgRepo:       orgRepo,
		appGroupRepo:  appGroupRepo,
		appRepo:       appRepo,
		deployRepo:    deployRepo,
		deployLogRepo: deployLogRepo,
	}
}

// GetLogs returns the deploy's log lines in the order they were written:
// the compacted chunks, then whatever is still buffered.
func (s *deployLogService) GetLogs(ctx context.Context, orgPublicID, appGroupPublicID, appPublicID, deployPublicID uuid.UUID, query DeployLogQuery) (*dto.DeployLogDetailResponseModel, error) {
	deploy, err := s.findDeploy(ctx, orgPublicID, appGroupPublicID, appPublicID, deployPublicID)
	if err != nil {
		return nil, err
	}

	stepPublicIDs := make(map[int]uuid.UUID, len(deploy.Edges.Steps))
	var onlyStep *int
	for _, step := range deploy.Edges.Steps {
		stepPublicIDs[step.ID] = step.PublicID
		if query.StepID != nil && step.PublicID == *query.StepID {
			onlyStep = &step.ID
		}
	}
	if query.StepID != nil && onlyStep == nil {
		return nil, apperrors.NewNotFoundError("step not found")
	}

	stored, err := s.deployLogRepo.ReadAll(ctx, deploy.ID)
	if err != nil {
		return nil, fmt.Errorf("read deploy log: %w", err)
	}

	var lines []logchunk.Line
	for _, chunk := range stored.Chunks {
		lines = append(lines, logchunk.Parse(chunk.LogData, chunk.StepRuns)...)
	}
	// Buffered lines go through the same format as a chunk, so a line reads
	// the same before and after it is compacted.
	var buffered logchunk.Builder
	for _, line := range stored.Buffered {
		buffered.Add(logchunk.Entry{Time: line.CreatedAt, StepID: line.DeployStepID, Line: line.Line})
	}
	lines = append(lines, logchunk.Parse(buffered.Text(), buffered.Runs())...)

	if onlyStep != nil {
		filtered := lines[:0]
		for _, line := range lines {
			if line.StepID != nil && *line.StepID == *onlyStep {
				filtered = append(filtered, line)
			}
		}
		lines = filtered
	}

	tail := query.Tail
	if tail <= 0 {
		tail = DefaultDeployLogTail
	}
	tail = min(tail, MaxDeployLogTail)

	response := &dto.DeployLogDetailResponseModel{}
	if len(lines) > tail {
		lines = lines[len(lines)-tail:]
		response.Truncated = true
	}

	response.Lines = make([]dto.DeployLogLineResponseModel, len(lines))
	for i, line := range lines {
		out := dto.DeployLogLineResponseModel{Timestamp: line.Time, Line: line.Text}
		if line.StepID != nil {
			// A step that no longer exists leaves its lines with the deploy.
			if publicID, ok := stepPublicIDs[*line.StepID]; ok {
				out.StepID = &publicID
			}
		}
		response.Lines[i] = out
	}
	return response, nil
}

// findDeploy resolves the deploy through its organization, application group
// and application, so a deploy outside the caller's path is not found.
func (s *deployLogService) findDeploy(ctx context.Context, orgPublicID, appGroupPublicID, appPublicID, deployPublicID uuid.UUID) (*ent.Deploy, error) {
	notFound := apperrors.NewNotFoundError("deploy not found")

	org, err := s.orgRepo.GetByPublicID(ctx, orgPublicID)
	if err != nil {
		return nil, notFoundOr(err, notFound)
	}
	appGroup, err := s.appGroupRepo.GetByPublicID(ctx, appGroupPublicID, org.ID)
	if err != nil {
		return nil, notFoundOr(err, notFound)
	}
	app, err := s.appRepo.GetByPublicID(ctx, appPublicID, appGroup.ID)
	if err != nil {
		return nil, notFoundOr(err, notFound)
	}
	deploy, err := s.deployRepo.GetByPublicID(ctx, deployPublicID, app.ID)
	if err != nil {
		return nil, notFoundOr(err, notFound)
	}
	return deploy, nil
}

func notFoundOr(err error, notFound error) error {
	if ent.IsNotFound(err) {
		return notFound
	}
	return err
}
