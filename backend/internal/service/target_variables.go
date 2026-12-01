package service

import (
	"context"
	"fmt"
	"launchbay/ent"
	"launchbay/internal/dto"
	apperrors "launchbay/internal/errors"
	"launchbay/internal/logic"
	"launchbay/internal/precondition"
	"launchbay/internal/repository"
	"launchbay/internal/targetvar"
	"launchbay/internal/templatevar"
	"strings"

	"github.com/google/uuid"
)

// TargetVariablesService reads and replaces an application's target
// variables, as one document. See Target Variable in backend/CONTEXT.md.
type TargetVariablesService interface {
	// Get and Replace return the target variables with their ETag
	// (repository.TargetVariablesETag). Replace refuses with
	// precondition.ErrStale unless ifMatch names the stored ones, and checks
	// everything and keeps nothing when dryRun is set.
	Get(ctx context.Context, orgPublicID, appGroupPublicID, appPublicID uuid.UUID) (*dto.TargetVariablesResponseModel, string, error)
	Replace(ctx context.Context, orgPublicID, appGroupPublicID, appPublicID uuid.UUID, req dto.ReplaceTargetVariablesRequestModel, ifMatch string, dryRun bool) (*dto.TargetVariablesResponseModel, string, error)
	Preview(ctx context.Context, orgPublicID, appGroupPublicID, appPublicID uuid.UUID, req dto.ReplaceTargetVariablesRequestModel) (*dto.TargetVariablesPreviewResponseModel, error)
}

// SecretRules is what saving target variables needs from secrets.
type SecretRules interface {
	// VisibleSecrets is every secret an application can see: every secret a
	// scope on its walk (application, application group, organization)
	// holds. A secret entry naming a name none of them holds is refused when
	// saved. A secret can still be deleted after that, since a delete only
	// warns; a deploy that would pin it is then refused, and the preview
	// marks the cell.
	VisibleSecrets(ctx context.Context, orgID, groupID, applicationID int) (*VisibleSecrets, error)

	// StepSequenceProblemsIntroduced is every problem the application's saved
	// step sequence would have under the rules on where a secret may be
	// referenced with the proposed target variables, and does not have with
	// its saved ones: a target
	// variable turning literal under a kind: secret input, or naming secrets
	// in a condition, an input default or a worker-run step. Saving is
	// refused then, so the rules cannot be bypassed by editing a target
	// variable after the step sequence.
	StepSequenceProblemsIntroduced(ctx context.Context, orgPublicID, appGroupPublicID, applicationPublicID uuid.UUID, proposed []targetvar.TargetVariable) ([]string, error)
}

type targetVariablesService struct {
	orgRepo      repository.OrganizationRepository
	appGroupRepo repository.ApplicationGroupRepository
	appRepo      repository.ApplicationRepository
	secrets      SecretRules
}

// NewTargetVariablesService creates a TargetVariablesService. secrets may be
// nil on a server without secrets, where a secret entry is refused.
func NewTargetVariablesService(
	orgRepo repository.OrganizationRepository,
	appGroupRepo repository.ApplicationGroupRepository,
	appRepo repository.ApplicationRepository,
	secrets SecretRules,
) TargetVariablesService {
	return &targetVariablesService{orgRepo: orgRepo, appGroupRepo: appGroupRepo, appRepo: appRepo, secrets: secrets}
}

func (s *targetVariablesService) application(ctx context.Context, orgPublicID, appGroupPublicID, appPublicID uuid.UUID) (*ent.Application, *ent.ApplicationGroup, error) {
	org, err := s.orgRepo.GetByPublicID(ctx, orgPublicID)
	if err != nil {
		return nil, nil, notFoundOr(err, apperrors.NewNotFoundError("organization not found"))
	}
	appGroup, err := s.appGroupRepo.GetByPublicID(ctx, appGroupPublicID, org.ID)
	if err != nil {
		return nil, nil, notFoundOr(err, apperrors.NewNotFoundError("application group not found"))
	}
	app, err := s.appRepo.GetByPublicID(ctx, appPublicID, appGroup.ID)
	if err != nil {
		return nil, nil, notFoundOr(err, apperrors.NewNotFoundError("application not found"))
	}
	return app, appGroup, nil
}

// problems is everything that stops variables from being saved for app, apart
// from ties and the step sequence: the document's own problems (see
// logic.TargetVariablesProblems), and in secretProblems each secret entry
// naming a secret no scope visible from app holds. visible is what app can
// see, nil when no entry names a secret.
func (s *targetVariablesService) problems(ctx context.Context, app *ent.Application, appGroup *ent.ApplicationGroup, variables []targetvar.TargetVariable, dimensionConfig logic.DimensionConfig) (problems, secretProblems []string, visible *VisibleSecrets, err error) {
	problems = logic.TargetVariablesProblems(variables, dimensionConfig)
	if !anySecretEntry(variables) {
		return problems, nil, nil, nil
	}
	if s.secrets == nil {
		return append(problems, "target variables name secrets, but secrets are not configured on this server"), nil, nil, nil
	}
	visible, err = s.secrets.VisibleSecrets(ctx, appGroup.OrganizationID, appGroup.ID, app.ID)
	if err != nil {
		return nil, nil, nil, err
	}
	return problems, logic.TargetVariableSecretProblems(variables, visible.Holds), visible, nil
}

// brokenStepSequence is every way saving variables would make the
// application's saved step sequence break a rule on where a secret may be
// referenced that it does not break today, each naming the step. It is only asked of a document with no other
// problem: the rules read a target variable's kind, which a document mixing
// kinds does not have.
func (s *targetVariablesService) brokenStepSequence(ctx context.Context, orgPublicID, appGroupPublicID, appPublicID uuid.UUID, app *ent.Application, variables []targetvar.TargetVariable) ([]string, error) {
	if s.secrets == nil {
		return nil, nil
	}
	introduced, err := s.secrets.StepSequenceProblemsIntroduced(ctx, orgPublicID, appGroupPublicID, appPublicID, variables)
	if err != nil {
		return nil, err
	}
	broken := make([]string, len(introduced))
	for i, problem := range introduced {
		broken[i] = "the step sequence would break: " + problem
	}
	return broken, nil
}

func anySecretEntry(variables []targetvar.TargetVariable) bool {
	for _, variable := range variables {
		for _, entry := range variable.Entries {
			if entry.IsSecret() {
				return true
			}
		}
	}
	return false
}

// Get returns the application's target variables. One that has none reads as
// an empty set.
func (s *targetVariablesService) Get(ctx context.Context, orgPublicID, appGroupPublicID, appPublicID uuid.UUID) (*dto.TargetVariablesResponseModel, string, error) {
	app, _, err := s.application(ctx, orgPublicID, appGroupPublicID, appPublicID)
	if err != nil {
		return nil, "", err
	}
	return targetVariablesResponse(app.TargetVariables), repository.TargetVariablesETag(app), nil
}

// Replace replaces all of the application's target variables. Anything that
// could not work is refused as a whole, naming every problem: a name that
// cannot be a variable name or is used twice, a priority outside 0-99, an
// entry naming a dimension or value the application's dimension group does not
// declare, entries that tie with different values on one of the group's
// valid combinations, or a change that would make the saved step sequence
// break a rule on where a secret may be referenced (see SecretRules). Entries
// stranded later by editing the group or reassigning the application are not
// this check's business: they are left as they are.
func (s *targetVariablesService) Replace(ctx context.Context, orgPublicID, appGroupPublicID, appPublicID uuid.UUID, req dto.ReplaceTargetVariablesRequestModel, ifMatch string, dryRun bool) (*dto.TargetVariablesResponseModel, string, error) {
	app, appGroup, err := s.application(ctx, orgPublicID, appGroupPublicID, appPublicID)
	if err != nil {
		return nil, "", err
	}
	// The checks below read the application as it is now. A caller who read
	// an older document is told so first, not refused over problems with a
	// version they never saw; the save checks If-Match again under the
	// application's lock.
	if !precondition.Matches(ifMatch, repository.TargetVariablesETag(app)) {
		return nil, "", precondition.ErrStale
	}
	dimensionConfig, err := dimensionConfigFor(app.Edges.Dimensiongroup)
	if err != nil {
		return nil, "", err
	}

	validCombinations, err := validCombinationsFor(app.Edges.Dimensiongroup)
	if err != nil {
		return nil, "", err
	}

	variables, problems := targetVariablesFromRequest(req)
	more, secretProblems, _, err := s.problems(ctx, app, appGroup, variables, dimensionConfig)
	if err != nil {
		return nil, "", err
	}
	problems = append(problems, more...)
	problems = append(problems, secretProblems...)
	problems = append(problems, logic.TargetVariableTieProblems(variables, validCombinations)...)
	if len(problems) == 0 {
		broken, err := s.brokenStepSequence(ctx, orgPublicID, appGroupPublicID, appPublicID, app, variables)
		if err != nil {
			return nil, "", err
		}
		problems = append(problems, broken...)
	}
	if len(problems) > 0 {
		return nil, "", apperrors.NewValidationErrorf("the target variables were not saved: %s", strings.Join(problems, "; "))
	}

	saved, err := s.appRepo.ReplaceTargetVariables(ctx, app.ID, variables, ifMatch, dryRun)
	if err != nil {
		return nil, "", err
	}
	return targetVariablesResponse(saved.TargetVariables), repository.TargetVariablesETag(saved), nil
}

// Preview resolves a target variables document that has not been saved for
// every valid combination of the application's dimension group, changing
// nothing. A document that would not save is no error here: its problems are
// the ones Replace would give, and the table is left out when the document
// has problems of its own other than ties and secrets no visible scope holds,
// which are shown on the cells they are on. Resolving uses
// logic.ApplicableEntry, as a deploy does, and a secret entry's secret is
// found by the walk a deploy pins it with, so the two cannot disagree.
func (s *targetVariablesService) Preview(ctx context.Context, orgPublicID, appGroupPublicID, appPublicID uuid.UUID, req dto.ReplaceTargetVariablesRequestModel) (*dto.TargetVariablesPreviewResponseModel, error) {
	app, appGroup, err := s.application(ctx, orgPublicID, appGroupPublicID, appPublicID)
	if err != nil {
		return nil, err
	}
	dimensionConfig, err := dimensionConfigFor(app.Edges.Dimensiongroup)
	if err != nil {
		return nil, err
	}
	validCombinations, err := validCombinationsFor(app.Edges.Dimensiongroup)
	if err != nil {
		return nil, err
	}

	variables, problems := targetVariablesFromRequest(req)
	more, secretProblems, visible, err := s.problems(ctx, app, appGroup, variables, dimensionConfig)
	if err != nil {
		return nil, err
	}
	problems = append(problems, more...)
	// Open dimensions have no values to show, and no entry names one, so
	// every value on one resolves alike: they are left out.
	dimensions := make([]string, 0, len(dimensionConfig.Dimensions))
	for _, dimension := range dimensionConfig.DimensionNames() {
		if !dimensionConfig.IsOpen(dimension) {
			dimensions = append(dimensions, dimension)
		}
	}
	names := make([]string, len(variables))
	for i, variable := range variables {
		names[i] = variable.Name
	}
	// Which of them the saved step sequence reads, found the way a deploy
	// finds it, so a gap can be told apart from a gap that refuses a deploy.
	readBySteps, undeclaredReads := logic.TargetVariableReads(variables, templatevar.RequiredTargetVariables(app.StepSequenceDefinition))
	preview := &dto.TargetVariablesPreviewResponseModel{
		Problems:        problems,
		Dimensions:      dimensions,
		Variables:       names,
		Rows:            []dto.TargetVariablesPreviewRow{},
		ReadBySteps:     readBySteps,
		UndeclaredReads: undeclaredReads,
	}
	if len(preview.Problems) > 0 {
		return preview, nil
	}
	// A secret no visible scope holds is only a problem on its entry's
	// cells, which show it unresolved, like a tie.
	preview.Problems = append(preview.Problems, secretProblems...)
	preview.Problems = append(preview.Problems, logic.TargetVariableTieProblems(variables, validCombinations)...)
	if len(preview.Problems) == 0 {
		broken, err := s.brokenStepSequence(ctx, orgPublicID, appGroupPublicID, appPublicID, app, variables)
		if err != nil {
			return nil, err
		}
		preview.Problems = append(preview.Problems, broken...)
	}
	if preview.Problems == nil {
		preview.Problems = []string{}
	}

	for _, row := range logic.TargetVariablesTable(variables, validCombinations) {
		values := make([]string, len(dimensions))
		for i, dimension := range dimensions {
			values[i] = row.Target[dimension]
		}
		cells := make([]dto.TargetVariablesPreviewCell, len(row.Cells))
		for i, cell := range row.Cells {
			switch {
			case cell.Tied != nil:
				cells[i].TiedEntries = make([]int, len(cell.Tied))
				for j, position := range cell.Tied {
					cells[i].TiedEntries[j] = position + 1
				}
			case cell.Entry >= 0:
				entry := variables[i].Entries[cell.Entry]
				position := cell.Entry + 1
				cells[i].Entry = &position
				if !entry.IsSecret() {
					value := entry.Value
					cells[i].Value = &value
					break
				}
				// The secret a deploy here would pin, by the same walk; never
				// its value or placeholder. The entry was checked when it was
				// saved, but the secret may have been deleted since.
				if secret := visible.WouldPin(entry.Secret); secret != nil {
					cells[i].Secret = &dto.TargetVariableSecretResponseModel{Name: secret.Name, Scope: string(secret.Scope), Backend: secret.Backend}
				} else {
					name := entry.Secret
					cells[i].UnpinnableSecret = &name
				}
			}
		}
		preview.Rows = append(preview.Rows, dto.TargetVariablesPreviewRow{Dimensions: values, Cells: cells})
	}
	return preview, nil
}

// targetVariablesFromRequest is the request as it is stored, with an entry
// that gives no priority given the default. problems names each entry that
// gives both a value and a secret, or neither: the stored shape cannot say
// which was meant, so the document cannot be saved.
func targetVariablesFromRequest(req dto.ReplaceTargetVariablesRequestModel) (variables []targetvar.TargetVariable, problems []string) {
	variables = make([]targetvar.TargetVariable, 0, len(req.Variables))
	for _, variable := range req.Variables {
		entries := make([]targetvar.Entry, 0, len(variable.Entries))
		for i, entry := range variable.Entries {
			priority := targetvar.DefaultPriority
			if entry.Priority != nil {
				priority = *entry.Priority
			}
			stored := targetvar.Entry{Dimensions: entry.Dimensions, Priority: priority}
			switch {
			case entry.Value != nil && entry.Secret != nil:
				problems = append(problems, fmt.Sprintf(
					"target variable %q, entry %d: gives both a value and a secret; give one", variable.Name, i+1))
			case entry.Value == nil && entry.Secret == nil:
				problems = append(problems, fmt.Sprintf(
					"target variable %q, entry %d: gives neither a value nor a secret; give one", variable.Name, i+1))
			case entry.Secret != nil && *entry.Secret == "":
				problems = append(problems, fmt.Sprintf(
					"target variable %q, entry %d: the secret's name is empty", variable.Name, i+1))
			case entry.Secret != nil:
				stored.Secret = *entry.Secret
			default:
				stored.Value = *entry.Value
			}
			entries = append(entries, stored)
		}
		variables = append(variables, targetvar.TargetVariable{Name: variable.Name, Entries: entries})
	}
	return variables, problems
}

func targetVariablesResponse(variables []targetvar.TargetVariable) *dto.TargetVariablesResponseModel {
	response := &dto.TargetVariablesResponseModel{Variables: make([]dto.TargetVariableResponseModel, 0, len(variables))}
	for _, variable := range variables {
		entries := make([]dto.TargetVariableEntryResponseModel, 0, len(variable.Entries))
		for _, entry := range variable.Entries {
			dimensions := entry.Dimensions
			if dimensions == nil {
				dimensions = map[string][]string{}
			}
			response := dto.TargetVariableEntryResponseModel{Dimensions: dimensions, Priority: entry.Priority}
			if entry.IsSecret() {
				secret := entry.Secret
				response.Secret = &secret
			} else {
				value := entry.Value
				response.Value = &value
			}
			entries = append(entries, response)
		}
		response.Variables = append(response.Variables, dto.TargetVariableResponseModel{Name: variable.Name, Entries: entries})
	}
	return response
}
