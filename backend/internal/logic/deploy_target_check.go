package logic

import (
	"fmt"
	"slices"
)

// DeployTargetChecker decides whether deploy targets are valid combinations of
// one dimension group. It is the one place that decides: deploy creation,
// preflight, the MCP deploy-target match and invalid-combination detection all
// ask it, so a change to what makes a target valid is made here once.
//
// Listing the valid combinations is a separate question, for the callers that
// show them (see DimensionValidator.GetAllValidCombinations).
type DeployTargetChecker struct {
	// dimensions are the fixed dimensions, with their values.
	dimensions map[string][]string
	// open are the open dimensions.
	open      map[string]bool
	validator *DimensionValidator
	// valid are the valid combinations of fixed values.
	valid    []map[string]string
	validSet CombinationSet
	// grandfathered are open values accepted whatever their form, by
	// dimension: values a dimension had before it was made open.
	grandfathered map[string][]string
}

// DeployTargetCheck is the answer for one deploy target: valid, or why not.
type DeployTargetCheck struct {
	Valid bool
	// Combination is the valid combination the target is, when it is valid.
	Combination map[string]string
	// Problems say why a target is not valid. It can be empty for an invalid
	// target: one that names no dimensions, or any target of a group that
	// permits nothing.
	Problems []DeployTargetProblem
}

// DeployTargetProblem is one reason a deploy target is not valid, about one of
// its dimensions.
type DeployTargetProblem struct {
	Dimension string
	// Value is what the target gave for the dimension, if anything.
	Value  string
	Reason string
	// ValidValues are values that would do instead, when there are any.
	ValidValues []string
}

// Why a deploy target is not valid, as preflight reports it.
const (
	ReasonMissing      = "Missing required attribute"
	ReasonUnknown      = "Unknown attribute - not defined in dimension group"
	ReasonUndeclared   = "Invalid value for attribute"
	ReasonIncompatible = "Value is incompatible with other provided targets"
	// ReasonDoesNotApply is a value on a dimension an applies rule says the
	// target does not have.
	ReasonDoesNotApply = "Dimension does not apply to this deploy target"
	// ReasonAppliesButMissing is a dimension left out that an applies rule
	// says the target has. A dimension without applies rules applies
	// everywhere, and leaving it out is ReasonMissing, as it always was.
	ReasonAppliesButMissing = "Dimension applies to this deploy target and needs a value"
	// ReasonOpenValueFormat is a value on an open dimension that is not in
	// DNS label form.
	ReasonOpenValueFormat = "Value is not a valid open value: " + OpenValueFormat
)

// AboutApplies reports whether the problem is about which dimensions apply to
// the target, rather than about its values.
func (p DeployTargetProblem) AboutApplies() bool {
	return p.Reason == ReasonDoesNotApply || p.Reason == ReasonAppliesButMissing
}

// AboutOpenValue reports whether the problem is an open value's format.
func (p DeployTargetProblem) AboutOpenValue() bool {
	return p.Reason == ReasonOpenValueFormat
}

// Describe says what the problem is in a sentence naming the dimension.
func (p DeployTargetProblem) Describe() string {
	switch p.Reason {
	case ReasonOpenValueFormat:
		return fmt.Sprintf("%s=%s: %s", p.Dimension, p.Value, OpenValueFormat)
	case ReasonDoesNotApply:
		return p.Dimension + " does not apply to this deploy target"
	case ReasonAppliesButMissing:
		return p.Dimension + " applies to this deploy target and needs a value"
	}
	if p.Value == "" {
		return fmt.Sprintf("%s: %s", p.Dimension, p.Reason)
	}
	return fmt.Sprintf("%s=%s: %s", p.Dimension, p.Value, p.Reason)
}

// NewDeployTargetChecker returns the checker for a dimension group's
// configuration.
func NewDeployTargetChecker(config DimensionConfig) *DeployTargetChecker {
	validator := NewDimensionValidatorFromConfig(&config)
	valid := validator.GetAllValidCombinations()
	open := make(map[string]bool)
	for _, dimension := range config.OpenDimensions() {
		open[dimension] = true
	}
	return &DeployTargetChecker{
		dimensions: config.fixedDimensions(),
		open:       open,
		validator:  validator,
		valid:      valid,
		validSet:   NewCombinationSet(valid),
	}
}

// Grandfathering returns a copy of the checker that also accepts values,
// by open dimension, that are not in DNS label form: an application's values
// from before the dimension was made open, which keep their form (see
// "Changing a dimension's type" in the ADR).
func (c *DeployTargetChecker) Grandfathering(values map[string][]string) *DeployTargetChecker {
	copied := *c
	copied.grandfathered = values
	return &copied
}

// PermitsAny reports whether any deploy target at all is valid.
func (c *DeployTargetChecker) PermitsAny() bool {
	return len(c.valid) > 0
}

// Check decides whether target is a valid combination, and if not, why not.
//
// A target is judged on its fixed values and on which open dimensions apply
// to it: any value on an open dimension that applies is valid, as long as it
// is in DNS label form.
func (c *DeployTargetChecker) Check(target map[string]string) DeployTargetCheck {
	fixed, open := c.split(target)
	openProblems := c.openProblems(fixed, open)
	if c.fixedValid(fixed) && len(openProblems) == 0 {
		return DeployTargetCheck{Valid: true, Combination: target}
	}
	return DeployTargetCheck{Problems: append(c.problems(fixed), openProblems...)}
}

// OpenDimensionsThatApply returns the open dimensions that apply to a deploy
// target, judged on its fixed values, sorted.
func (c *DeployTargetChecker) OpenDimensionsThatApply(target map[string]string) []string {
	fixed, _ := c.split(target)
	return c.validator.OpenDimensionsThatApply(c.applyingPart(fixed))
}

// IsOpen reports whether dimension is one of the group's open dimensions.
func (c *DeployTargetChecker) IsOpen(dimension string) bool {
	return c.open[dimension]
}

// FixedPart is the target's values on everything but the open dimensions:
// what a valid combination lists.
func (c *DeployTargetChecker) FixedPart(target map[string]string) map[string]string {
	fixed, _ := c.split(target)
	return fixed
}

// OpenPart is the target's values on the open dimensions.
func (c *DeployTargetChecker) OpenPart(target map[string]string) map[string]string {
	_, open := c.split(target)
	return open
}

// split parts a target into its values on the open dimensions and the rest.
// Dimensions the group does not declare go with the rest, to be reported as
// unknown.
func (c *DeployTargetChecker) split(target map[string]string) (fixed, open map[string]string) {
	fixed = make(map[string]string, len(target))
	open = make(map[string]string)
	for dimension, value := range target {
		if c.open[dimension] {
			open[dimension] = value
		} else {
			fixed[dimension] = value
		}
	}
	return fixed, open
}

// fixedValid reports whether a target's fixed values are a valid
// combination. A group with only open dimensions has one, with no values,
// which a CombinationSet does not hold.
func (c *DeployTargetChecker) fixedValid(fixed map[string]string) bool {
	if len(c.valid) == 1 && len(c.valid[0]) == 0 {
		return len(fixed) == 0
	}
	return c.validSet.Contains(fixed)
}

// openProblems says what is wrong with a target's open values: one on an
// open dimension that does not apply to the target, one left out where the
// dimension applies, and one not in DNS label form. Whether an open
// dimension applies is decided by the target's fixed values.
func (c *DeployTargetChecker) openProblems(fixed, open map[string]string) []DeployTargetProblem {
	applying := c.applyingPart(fixed)
	dimensions := make([]string, 0, len(c.open))
	for dimension := range c.open {
		dimensions = append(dimensions, dimension)
	}
	slices.Sort(dimensions)

	var problems []DeployTargetProblem
	for _, dimension := range dimensions {
		value, provided := open[dimension]
		applies := c.validator.Applies(dimension, applying)
		switch {
		case provided && !applies:
			problems = append(problems, DeployTargetProblem{Dimension: dimension, Value: value, Reason: ReasonDoesNotApply})
		case !provided && applies:
			reason := ReasonMissing
			if c.validator.hasAppliesRules(dimension) {
				reason = ReasonAppliesButMissing
			}
			problems = append(problems, DeployTargetProblem{Dimension: dimension, Reason: reason})
		case provided && ValidateOpenValue(value) != nil && !slices.Contains(c.grandfathered[dimension], value):
			problems = append(problems, DeployTargetProblem{Dimension: dimension, Value: value, Reason: ReasonOpenValueFormat})
		}
	}
	return problems
}

// problems explains why target is not one of the valid combinations: which
// dimensions that apply it leaves out, which it names that the group does not
// declare or that do not apply to it, which values the group does not
// declare, and which declared values the rules do not permit alongside the
// target's other values.
func (c *DeployTargetChecker) problems(target map[string]string) []DeployTargetProblem {
	var problems []DeployTargetProblem

	applying := c.applyingPart(target)

	for dimension, values := range c.dimensions {
		if _, provided := target[dimension]; provided || !c.validator.Applies(dimension, applying) {
			continue
		}
		reason := ReasonMissing
		if c.validator.hasAppliesRules(dimension) {
			reason = ReasonAppliesButMissing
		}
		problems = append(problems, DeployTargetProblem{
			Dimension:   dimension,
			Reason:      reason,
			ValidValues: values,
		})
	}

	for dimension, value := range target {
		if _, exists := c.dimensions[dimension]; !exists {
			problems = append(problems, DeployTargetProblem{
				Dimension: dimension,
				Value:     value,
				Reason:    ReasonUnknown,
			})
		}
	}

	for dimension, value := range target {
		declared, exists := c.dimensions[dimension]
		if !exists {
			continue
		}
		if _, applies := applying[dimension]; !applies {
			problems = append(problems, DeployTargetProblem{
				Dimension: dimension,
				Value:     value,
				Reason:    ReasonDoesNotApply,
			})
			continue
		}
		if !slices.Contains(declared, value) {
			problems = append(problems, DeployTargetProblem{
				Dimension:   dimension,
				Value:       value,
				Reason:      ReasonUndeclared,
				ValidValues: declared,
			})
			continue
		}

		// The value is declared, but the rules may not permit it with the
		// target's other values. What would do instead is every value of
		// this dimension some valid combination pairs with those others.
		compatible := false
		alternatives := make(map[string]bool)
		for _, combination := range c.valid {
			if !agreesExcept(combination, applying, dimension) {
				continue
			}
			if combination[dimension] == value {
				compatible = true
				break
			}
			alternatives[combination[dimension]] = true
		}
		if compatible || len(alternatives) == 0 {
			continue
		}
		validValues := make([]string, 0, len(alternatives))
		for alternative := range alternatives {
			validValues = append(validValues, alternative)
		}
		problems = append(problems, DeployTargetProblem{
			Dimension:   dimension,
			Value:       value,
			Reason:      ReasonIncompatible,
			ValidValues: validValues,
		})
	}

	return problems
}

// applyingPart is the target's values on the dimensions that apply to it:
// the ones a valid combination would have to agree with. Whether a dimension
// applies can hang off another that does not, so values are dropped until
// every one left applies to what is left. Dimensions the group does not
// declare are kept, to be reported as unknown.
func (c *DeployTargetChecker) applyingPart(target map[string]string) map[string]string {
	applying := make(map[string]string, len(target))
	for dimension, value := range target {
		applying[dimension] = value
	}
	for dropped := true; dropped; {
		dropped = false
		for dimension := range applying {
			if _, declared := c.dimensions[dimension]; declared && !c.validator.Applies(dimension, applying) {
				delete(applying, dimension)
				dropped = true
			}
		}
	}
	return applying
}

// agreesExcept reports whether combination has every value target has, on
// every dimension but one.
func agreesExcept(combination, target map[string]string, except string) bool {
	for dimension, value := range target {
		if dimension != except && combination[dimension] != value {
			return false
		}
	}
	return true
}
