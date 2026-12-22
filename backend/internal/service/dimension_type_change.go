package service

import (
	"fmt"
	"slices"
	"strings"

	"launchbay/ent"
	"launchbay/internal/logic"
	"launchbay/internal/repository"
	"launchbay/internal/util"
)

// Changing an existing dimension between fixed and open. See "Changing a
// dimension's type" in adr/dimension-types/dimension-types.md.
//
// Satellites are not blockers: a satellite may name open values, and is matched
// against them at deploy time like any other, so one naming a branch stays
// valid when branch becomes open.

// TypeChangeBlocker is one thing standing in the way of a type change.
type TypeChangeBlocker struct {
	// Location says where it is, such as "applications.web.target_variables.server[1]".
	Location string
	Message  string
}

// TypeChangeRefusal refuses a dimension group save that changes a
// dimension's type, listing everything in the way.
type TypeChangeRefusal struct {
	Message  string
	Blockers []TypeChangeBlocker
}

func (e *TypeChangeRefusal) Error() string {
	messages := make([]string, len(e.Blockers))
	for i, b := range e.Blockers {
		messages[i] = b.Message
	}
	return e.Message + ": " + strings.Join(messages, "; ")
}

// openingBlockers returns what names a value of each dimension being made
// open: the new config's rules, and the target variable entries, deploy
// freezes and deployment requirement rules of the applications on the group.
// Each would be refused on its next save once the dimension is open.
func openingBlockers(config *logic.DimensionConfig, apps []*ent.Application, opened []string) []TypeChangeBlocker {
	var blockers []TypeChangeBlocker
	names := func(named map[string][]string) []string {
		var hits []string
		for _, dimension := range config.NamedOpenDimensions(named) {
			if slices.Contains(opened, dimension) {
				hits = append(hits, fmt.Sprintf("%q", dimension))
			}
		}
		return hits
	}

	for _, dimension := range opened {
		for _, i := range logic.RulesNamingValuesOf(config.Rules, dimension) {
			blockers = append(blockers, TypeChangeBlocker{
				Location: fmt.Sprintf("config.rules[%d]", i),
				Message:  fmt.Sprintf("rule %d names values of %q", i+1, dimension),
			})
		}
	}

	for _, app := range apps {
		for _, variable := range app.TargetVariables {
			for i, entry := range variable.Entries {
				if hits := names(entry.Dimensions); len(hits) > 0 {
					blockers = append(blockers, TypeChangeBlocker{
						Location: fmt.Sprintf("applications.%s.target_variables.%s[%d]", app.Name, variable.Name, i+1),
						Message: fmt.Sprintf("%s: target variable %q entry %d names values of %s",
							app.Name, variable.Name, i+1, strings.Join(hits, ", ")),
					})
				}
			}
		}
		for _, freeze := range app.Edges.DeployFreezes {
			if hits := names(freeze.Dimensions); len(hits) > 0 {
				blockers = append(blockers, TypeChangeBlocker{
					Location: fmt.Sprintf("applications.%s.deploy_freezes.%s", app.Name, freeze.PublicID),
					Message:  fmt.Sprintf("%s: deploy freeze %q names values of %s", app.Name, freeze.Reason, strings.Join(hits, ", ")),
				})
			}
		}
		requirements := util.ConvertMapToDeploymentRequirements(app.DeploymentRequirements)
		if requirements == nil {
			continue
		}
		for i, rule := range requirements.Rules {
			if hits := names(rule.Match.Dimensions); len(hits) > 0 {
				label := fmt.Sprintf("deployment requirement rule %d", i+1)
				if rule.Name != "" {
					label += fmt.Sprintf(" (%q)", rule.Name)
				}
				blockers = append(blockers, TypeChangeBlocker{
					Location: fmt.Sprintf("applications.%s.deployment_requirements.rules[%d]", app.Name, i),
					Message:  fmt.Sprintf("%s: %s names values of %s", app.Name, label, strings.Join(hits, ", ")),
				})
			}
		}
	}
	return blockers
}

func openingRefusal(opened []string, blockers []TypeChangeBlocker) *TypeChangeRefusal {
	return &TypeChangeRefusal{
		Message: fmt.Sprintf("%s cannot be made open while something names one of its values; change or remove each of these first",
			quotedList(opened)),
		Blockers: blockers,
	}
}

func fixingRefusal(fixed []string, active *repository.ActiveOpenValuesError) *TypeChangeRefusal {
	refusal := &TypeChangeRefusal{
		Message: fmt.Sprintf("%s cannot stop being open while an application has an active open value on it; retire each of these first",
			quotedList(fixed)),
	}
	for _, v := range active.Values {
		refusal.Blockers = append(refusal.Blockers, TypeChangeBlocker{
			Location: fmt.Sprintf("applications.%s.open_values.%s.%s", v.Application, v.Dimension, v.Value),
			Message:  fmt.Sprintf("%s: %s=%s is an active open value", v.Application, v.Dimension, v.Value),
		})
	}
	return refusal
}

func quotedList(values []string) string {
	quoted := make([]string, len(values))
	for i, v := range values {
		quoted[i] = fmt.Sprintf("%q", v)
	}
	return strings.Join(quoted, ", ")
}
