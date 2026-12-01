package logic

import (
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
)

// ValidateRules refuses rules that cannot mean anything. For now that is
// applies rules: each must name one declared dimension, and a condition only
// on other declared dimensions; and any rule that names an open dimension's
// values, in its when or its then. Restrict and forbid rules are otherwise not
// checked here, so groups saved before this check existed can still be saved.
func (c *DimensionConfig) ValidateRules() error {
	if c == nil {
		return nil
	}
	var problems []error
	for i, rule := range c.Rules {
		if err := c.validateRule(rule); err != nil {
			problems = append(problems, fmt.Errorf("rule %d: %w", i+1, err))
		}
	}
	if len(problems) == 0 {
		if cycle := c.appliesCycle(); cycle != nil {
			problems = append(problems, fmt.Errorf("applies rules for %s depend on each other, so whether they apply cannot be decided", strings.Join(cycle, ", ")))
		}
	}
	return errors.Join(problems...)
}

// appliesCycle returns the dimensions of a cycle among applies rules, where
// whether one dimension applies depends, through the others, on itself; or
// nil when there is none. Such rules admit a target both with and without
// the dimensions involved.
func (c *DimensionConfig) appliesCycle() []string {
	dependsOn := map[string][]string{}
	for _, rule := range c.AppliesRules() {
		for dimension := range rule.When {
			dependsOn[rule.Dimension] = append(dependsOn[rule.Dimension], dimension)
		}
	}

	const (
		unvisited = iota
		visiting
		done
	)
	state := map[string]int{}
	var path []string
	var visit func(dimension string) []string
	visit = func(dimension string) []string {
		switch state[dimension] {
		case visiting:
			start := slices.Index(path, dimension)
			cycle := slices.Clone(path[start:])
			sort.Strings(cycle)
			return cycle
		case done:
			return nil
		}
		state[dimension] = visiting
		path = append(path, dimension)
		next := slices.Clone(dependsOn[dimension])
		sort.Strings(next)
		for _, dependency := range next {
			if cycle := visit(dependency); cycle != nil {
				return cycle
			}
		}
		path = path[:len(path)-1]
		state[dimension] = done
		return nil
	}

	dimensions := make([]string, 0, len(dependsOn))
	for dimension := range dependsOn {
		dimensions = append(dimensions, dimension)
	}
	sort.Strings(dimensions)
	for _, dimension := range dimensions {
		if cycle := visit(dimension); cycle != nil {
			return cycle
		}
	}
	return nil
}

func (c *DimensionConfig) validateRule(rule DimensionRule) error {
	if err := c.refuseOpenDimensionInRule(rule); err != nil {
		return err
	}
	if rule.RuleType != RuleTypeApplies {
		if rule.Dimension != "" {
			return fmt.Errorf("only an applies rule names a dimension; a %s rule says what it constrains in then", rule.RuleType)
		}
		return nil
	}

	if rule.Dimension == "" {
		return errors.New("an applies rule must name the dimension it is about")
	}
	if _, ok := c.Dimensions[rule.Dimension]; !ok {
		return fmt.Errorf("applies rule is about dimension %q, which does not exist", rule.Dimension)
	}
	if len(rule.Then) > 0 {
		return errors.New("an applies rule has no then; it applies its dimension where its when matches")
	}
	if len(rule.When) == 0 {
		return fmt.Errorf("the applies rule for %q needs a when saying where it applies", rule.Dimension)
	}
	conditions := make([]string, 0, len(rule.When))
	for dimension := range rule.When {
		conditions = append(conditions, dimension)
	}
	sort.Strings(conditions)
	for _, dimension := range conditions {
		if dimension == rule.Dimension {
			return fmt.Errorf("the applies rule for %q cannot depend on %q itself", rule.Dimension, dimension)
		}
		if _, ok := c.Dimensions[dimension]; !ok {
			return fmt.Errorf("the applies rule for %q has a condition on dimension %q, which does not exist", rule.Dimension, dimension)
		}
	}
	return nil
}

// refuseOpenDimensionInRule refuses a rule whose when or then names an open
// dimension. Nothing names a specific open value, and a rule conditioned on
// one would also make which fixed values are valid depend on a value no one
// declared. An applies rule may still be about an open dimension: that says
// where it applies, not which of its values.
func (c *DimensionConfig) refuseOpenDimensionInRule(rule DimensionRule) error {
	named := make(map[string][]string, len(rule.When)+len(rule.Then))
	for dimension, values := range rule.When {
		named[dimension] = values
	}
	for dimension, values := range rule.Then {
		named[dimension] = values
	}
	if open := c.NamedOpenDimensions(named); len(open) > 0 {
		return errors.New(OpenDimensionNamedReason(open[0]))
	}
	return nil
}
