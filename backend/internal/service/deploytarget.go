package service

import (
	"context"
	"slices"
	"sort"
	"strings"

	apperrors "launchbay/internal/errors"
	"launchbay/internal/logic"
	"launchbay/internal/repository"

	"github.com/google/uuid"
)

// DeployTargetMatch is what an application's valid combinations say about a
// deploy target given as some or all of its dimension values.
type DeployTargetMatch struct {
	// Dimensions are every dimension the application's dimension group
	// declares, sorted by name.
	Dimensions []string
	// Matches are the valid combinations that agree with every given value,
	// in the order the dimension group declares its values, taking the
	// dimensions by name.
	Matches []map[string]string
	// ValidValues holds, for each dimension, the values that occur in at
	// least one valid combination of the application, whatever was given,
	// in the order the dimension group declares them.
	ValidValues map[string][]string
	// Exact is true when the given values name every dimension and are
	// themselves a valid combination: a full deploy target that can be
	// deployed to. Matches then holds exactly that combination.
	Exact bool
	// Applies are the dimension group's applies rules: where a dimension
	// applies only to some deploy targets. Deploy targets no rule for a
	// dimension matches have no value on it.
	Applies []logic.DimensionRule
	// Types are every dimension's type.
	Types map[string]logic.DimensionType
	// RotationModes are the rotating dimension's rotation mode, when there is one.
	RotationModes map[string]logic.RotationMode
	// Problems say why the given values are not a valid combination, when
	// they are not.
	Problems []logic.DeployTargetProblem

	checker *logic.DeployTargetChecker
	config  logic.DimensionConfig
}

// LeavesOutRotating reports whether target leaves out the rotating dimension
// and a value of it would make target a valid combination: a target a deploy
// can be created for, with the value picked.
func (m *DeployTargetMatch) LeavesOutRotating(target map[string]string) bool {
	return len(logic.RotationSiblings(&m.config, m.checker, target)) > 0
}

// IsValid reports whether target is a valid combination of the application:
// a full deploy target that can be deployed to.
func (m *DeployTargetMatch) IsValid(target map[string]string) bool {
	return m.checker.Check(target).Valid
}

// OpenDimensionsOf returns the open dimensions that apply to a deploy target,
// sorted: a deploy to one of Matches also names a value on each of them.
func (m *DeployTargetMatch) OpenDimensionsOf(target map[string]string) []string {
	return m.checker.OpenDimensionsThatApply(target)
}

// FixedPart is a deploy target's values on everything but the open
// dimensions: the part that is one of the valid combinations.
func (m *DeployTargetMatch) FixedPart(target map[string]string) map[string]string {
	return m.checker.FixedPart(target)
}

// DeployTargetService answers which deploy targets an application can be
// deployed to.
type DeployTargetService interface {
	// MatchDeployTargets returns the application's valid combinations that
	// agree with partial, a deploy target given as any subset of its
	// dimension values. An empty partial matches every valid combination. A
	// dimension the application does not have is a validation error naming
	// the ones it does. An application outside the organization is not found.
	MatchDeployTargets(ctx context.Context, orgPublicID, appPublicID uuid.UUID, partial map[string]string) (*DeployTargetMatch, error)
}

type deployTargetService struct {
	orgRepo repository.OrganizationRepository
	appRepo repository.ApplicationRepository
}

// NewDeployTargetService creates a deploy target service.
func NewDeployTargetService(orgRepo repository.OrganizationRepository, appRepo repository.ApplicationRepository) DeployTargetService {
	return &deployTargetService{orgRepo: orgRepo, appRepo: appRepo}
}

func (s *deployTargetService) MatchDeployTargets(ctx context.Context, orgPublicID, appPublicID uuid.UUID, partial map[string]string) (*DeployTargetMatch, error) {
	notFound := apperrors.NewNotFoundError("application not found")

	org, err := s.orgRepo.GetByPublicID(ctx, orgPublicID)
	if err != nil {
		return nil, notFoundOr(err, notFound)
	}
	app, err := s.appRepo.GetByPublicIDWithGroup(ctx, appPublicID, org.ID)
	if err != nil {
		return nil, notFoundOr(err, notFound)
	}

	config, err := dimensionConfigFor(app.Edges.Dimensiongroup)
	if err != nil {
		return nil, err
	}
	dimensions := config.DimensionNames()

	var unknown []string
	for dimension := range partial {
		if _, ok := config.Dimensions[dimension]; !ok {
			unknown = append(unknown, dimension)
		}
	}
	if len(unknown) > 0 {
		sort.Strings(unknown)
		return nil, apperrors.NewValidationErrorf("unknown dimension %s; this application's dimensions are: %s",
			quoteList(unknown), strings.Join(dimensions, ", "))
	}

	valid := logic.NewDimensionValidatorFromConfig(&config).GetAllValidCombinations()
	// The application's own open values pass whatever their form: values a
	// dimension had before it was made open keep it.
	recorded, err := app.QueryOpenValues().All(ctx)
	if err != nil {
		return nil, err
	}
	grandfathered := make(map[string][]string)
	for _, v := range recorded {
		grandfathered[v.Dimension] = append(grandfathered[v.Dimension], v.Value)
	}
	checker := logic.NewDeployTargetChecker(config).Grandfathering(grandfathered)
	// Valid combinations list fixed values only. A value given on an open
	// dimension narrows them to the ones it applies to.
	var matches []map[string]string
	for _, combination := range logic.MatchCombinations(valid, checker.FixedPart(partial)) {
		if namesOnlyApplyingOpenDimensions(checker, combination, partial) {
			matches = append(matches, combination)
		}
	}
	if matches == nil {
		matches = []map[string]string{}
	}
	// They come in the order the dimension group declares its values, which
	// is the order a rollout usually goes in, and stay in it.
	check := checker.Check(partial)
	typed := config.WithDimensionTypes()

	return &DeployTargetMatch{
		Dimensions:    dimensions,
		Matches:       matches,
		ValidValues:   logic.ValuesInCombinations(valid, config.Dimensions),
		Exact:         check.Valid,
		Applies:       config.AppliesRules(),
		Types:         typed.DimensionTypes,
		RotationModes: typed.RotationModes,
		Problems:      check.Problems,
		checker:       checker,
		config:        config,
	}, nil
}

// namesOnlyApplyingOpenDimensions reports whether every open dimension
// partial gives a value on applies to combination.
func namesOnlyApplyingOpenDimensions(checker *logic.DeployTargetChecker, combination, partial map[string]string) bool {
	applying := checker.OpenDimensionsThatApply(combination)
	for dimension := range checker.OpenPart(partial) {
		if !slices.Contains(applying, dimension) {
			return false
		}
	}
	return true
}

func quoteList(values []string) string {
	quoted := make([]string, len(values))
	for i, v := range values {
		quoted[i] = `"` + v + `"`
	}
	return strings.Join(quoted, ", ")
}
