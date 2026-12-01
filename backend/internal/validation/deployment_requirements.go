package validation

import (
	"encoding/json"
	"fmt"
	"launchbay/internal/dto"
	"launchbay/internal/errors"
	"launchbay/internal/logic"
	"maps"
	"reflect"
	"regexp"
	"slices"
	"strings"

	"github.com/Masterminds/semver/v3"
)

// VersionScheme is what an application says about its version strings that
// deployment requirements read: whether it uses semver as its version type,
// and the version prefix its versions carry.
type VersionScheme struct {
	Semver bool
	Prefix string
}

// VersionSchemeOf reads an application's version scheme from its version
// requirements. An application without a version type is not semver.
func VersionSchemeOf(vr *dto.VersionRequirements) VersionScheme {
	if vr == nil || vr.VersionType == nil || vr.VersionType.Type != "semver" {
		return VersionScheme{}
	}
	scheme := VersionScheme{Semver: true}
	if vr.VersionType.Prefix != nil {
		scheme.Prefix = *vr.VersionType.Prefix
	}
	return scheme
}

// requirementType is how one deployment requirement type is checked when it
// is saved and evaluated when a deploy is created. Both say why, or "".
type requirementType struct {
	// name is what messages call the type.
	name string
	// needsSemver is set for a type that can only be evaluated for an
	// application whose version type is semver.
	needsSemver bool
	// problemField is where in the requirement a save-time problem with its
	// own config is located.
	problemField string
	// check says why the requirement's own config could never be evaluated,
	// whatever the application.
	check func(req dto.DeploymentRequirement) string
	// evaluate says why the requirement refuses the version. It stands on its
	// own: a requirement check would refuse refuses here too.
	evaluate func(req dto.DeploymentRequirement, scheme VersionScheme, d Deployment) string
}

// VersionFacts is what deployment requirements read about one version.
type VersionFacts struct {
	Version  string
	Metadata map[string]interface{}
}

// Deployment is what a deploy is judged on: the version it deploys and the
// deploy target's current version, which it would replace.
type Deployment struct {
	Version VersionFacts
	// Current is the deploy target's current version, nil when it has none.
	Current *VersionFacts
	// Downgrade says Version is older than Current by the application's
	// Ordering Rule.
	Downgrade bool
}

var requirementTypes = map[dto.DeploymentRequirementType]requirementType{
	dto.DeploymentRequirementSemverReleaseOnly: {
		name:         "release-only",
		needsSemver:  true,
		problemField: "type",
		check:        func(dto.DeploymentRequirement) string { return "" },
		evaluate: func(_ dto.DeploymentRequirement, scheme VersionScheme, d Deployment) string {
			return evaluateReleaseOnly(scheme, d.Version.Version)
		},
	},
	dto.DeploymentRequirementVersionPattern: {
		name:         "version pattern",
		problemField: "config.pattern",
		check: func(req dto.DeploymentRequirement) string {
			_, problem := compileVersionPattern(versionPatternOf(req))
			return problem
		},
		evaluate: func(req dto.DeploymentRequirement, _ VersionScheme, d Deployment) string {
			version := d.Version.Version
			pattern := versionPatternOf(req)
			re, problem := compileVersionPattern(pattern)
			if problem != "" {
				return problem
			}
			if !re.MatchString(version) {
				return fmt.Sprintf("does not match version pattern '%s'", pattern)
			}
			return ""
		},
	},
	dto.DeploymentRequirementNoDowngrade: {
		name:         "no downgrade",
		problemField: "config.compatibility_key",
		check: func(req dto.DeploymentRequirement) string {
			_, problem := compatibilityKeyOf(req)
			return problem
		},
		evaluate: func(req dto.DeploymentRequirement, _ VersionScheme, d Deployment) string {
			key, problem := compatibilityKeyOf(req)
			if problem != "" {
				return problem
			}
			return evaluateNoDowngrade(key, d)
		},
	},
}

// compatibilityKeyOf is a no_downgrade requirement's compatibility key, ""
// when its config has none, or why the key it has cannot be used.
func compatibilityKeyOf(req dto.DeploymentRequirement) (key, problem string) {
	raw, ok := req.Config["compatibility_key"]
	if !ok || raw == nil {
		return "", ""
	}
	key, ok = raw.(string)
	if !ok {
		return "", "a compatibility key must be a string"
	}
	if strings.TrimSpace(key) == "" {
		return "", "a compatibility key cannot be empty"
	}
	return key, ""
}

// evaluateNoDowngrade refuses a downgrade, unless key is set and both versions
// have the same value for it. A version without a value cannot be compared,
// and refuses.
func evaluateNoDowngrade(key string, d Deployment) string {
	if !d.Downgrade || d.Current == nil {
		return ""
	}
	downgrade := fmt.Sprintf("a downgrade from %s, the current version", d.Current.Version)
	if key == "" {
		return downgrade
	}
	for _, v := range []*VersionFacts{d.Current, &d.Version} {
		if v.Metadata[key] == nil {
			return fmt.Sprintf("%s, and %s has no %s to compare", downgrade, v.Version, key)
		}
	}
	current, deployed := d.Current.Metadata[key], d.Version.Metadata[key]
	if reflect.DeepEqual(current, deployed) {
		return ""
	}
	return fmt.Sprintf("%s, whose %s differs: %s on %s, %s on %s",
		downgrade, key, metadataValue(current), d.Current.Version, metadataValue(deployed), d.Version.Version)
}

// metadataValue shows a metadata value as JSON, so that "1" and 1 read
// differently.
func metadataValue(v interface{}) string {
	b, err := json.Marshal(v)
	if err != nil {
		return fmt.Sprintf("%v", v)
	}
	return string(b)
}

// versionPatternOf is a version_pattern requirement's pattern, or "" when its
// config has none.
func versionPatternOf(req dto.DeploymentRequirement) string {
	pattern, _ := req.Config["pattern"].(string)
	return pattern
}

// compileVersionPattern compiles a version pattern anchored to the whole
// version string, or says why it cannot.
func compileVersionPattern(pattern string) (*regexp.Regexp, string) {
	if pattern == "" {
		return nil, "a version pattern needs a pattern"
	}
	re, err := regexp.Compile(`^(?:` + pattern + `)$`)
	if err != nil {
		return nil, fmt.Sprintf("the version pattern '%s' does not compile: %v", pattern, err)
	}
	return re, ""
}

// TryVersionPattern says whether version matches pattern as a version_pattern
// requirement would match it, or why the pattern could not be used.
func TryVersionPattern(pattern, version string) (matches bool, problem string) {
	re, problem := compileVersionPattern(pattern)
	if problem != "" {
		return false, problem
	}
	return re.MatchString(version), ""
}

// semverProblem says why a type that needs semver cannot be evaluated for an
// application with scheme, or "".
func (t requirementType) semverProblem(scheme VersionScheme) string {
	if t.needsSemver && !scheme.Semver {
		return t.name + " requires the application's version type to be semver"
	}
	return ""
}

// checkRequirement says why req could never be evaluated for an application
// with scheme, or "" when it can, and which field of the requirement is at
// fault.
func checkRequirement(req dto.DeploymentRequirement, scheme VersionScheme) (reason, field string) {
	t, ok := requirementTypes[req.Type]
	if !ok {
		return unknownType(req.Type), "type"
	}
	if reason := t.semverProblem(scheme); reason != "" {
		return reason, "type"
	}
	return t.check(req), t.problemField
}

// evaluateRequirement says why req refuses version, or "" when it does not.
// A requirement that cannot be evaluated refuses for that reason.
func evaluateRequirement(req dto.DeploymentRequirement, scheme VersionScheme, d Deployment) string {
	t, ok := requirementTypes[req.Type]
	if !ok {
		return unknownType(req.Type)
	}
	if reason := t.semverProblem(scheme); reason != "" {
		return reason
	}
	return t.evaluate(req, scheme, d)
}

func unknownType(t dto.DeploymentRequirementType) string {
	if t == "" {
		return "the requirement cannot be read"
	}
	return fmt.Sprintf("unknown requirement type '%s'", t)
}

// evaluateReleaseOnly refuses anything but a Release Version: once the
// application's prefix is removed, valid semver with no pre-release part.
func evaluateReleaseOnly(scheme VersionScheme, version string) string {
	// Parsed as version creation parses it, which would also strip a "v" the
	// application never configured: a version must start with a digit once
	// its own prefix is gone.
	rest, hadPrefix := strings.CutPrefix(version, scheme.Prefix)
	if !hadPrefix || rest == "" || !isDigit(rest[0]) {
		return "not a release version"
	}
	v, err := semver.NewVersion(rest)
	if err != nil || v.Prerelease() != "" {
		return "not a release version"
	}
	return ""
}

// RuleRef names one deployment rule: by its name, or by its position for an
// unnamed rule saved before names were required.
type RuleRef struct {
	Name  string
	Index int
}

func ruleRefOf(rule dto.DeploymentRule, index int) RuleRef {
	return RuleRef{Name: strings.TrimSpace(rule.Name), Index: index}
}

// Label is how messages name the rule after "Deployment rule": 'Prod
// releases only', or 2 for the second rule when it has no name.
func (r RuleRef) Label() string {
	if r.Name != "" {
		return fmt.Sprintf("'%s'", r.Name)
	}
	return fmt.Sprintf("%d", r.Index+1)
}

// Title is the rule's name on its own: its name, or "Deployment rule 2" for
// the second rule when it has no name.
func (r RuleRef) Title() string {
	if r.Name != "" {
		return r.Name
	}
	return "Deployment rule " + r.Label()
}

// Refusal is one deployment requirement refusing a version for a deploy
// target, either because the version does not meet it or because it cannot
// be evaluated at all.
type Refusal struct {
	Rule        RuleRef
	Requirement dto.DeploymentRequirementType
	Version     string
	Reason      string
}

// Message says which rule refused which version and why.
func (r Refusal) Message() string {
	return fmt.Sprintf("Deployment rule %s refuses %s: %s", r.Rule.Label(), r.Version, r.Reason)
}

// EvaluateDeploymentRequirements judges deployment d for the deploy target
// targets, returning every refusal from every rule that matches the target.
// None means the version may be deployed there.
//
// It fails closed: a requirement it cannot evaluate refuses.
func EvaluateDeploymentRequirements(requirements *dto.DeploymentRequirements, scheme VersionScheme, d Deployment, targets map[string]string) []Refusal {
	if requirements == nil {
		return nil
	}
	var refusals []Refusal
	for i, rule := range requirements.Rules {
		// Values within a dimension are OR'd, dimensions are AND'd
		if !logic.MatchesDeployTarget(rule.Match.Dimensions, targets) {
			continue
		}
		for _, req := range rule.Requirements {
			if reason := evaluateRequirement(req, scheme, d); reason != "" {
				refusals = append(refusals, Refusal{
					Rule:        ruleRefOf(rule, i),
					Requirement: req.Type,
					Version:     d.Version.Version,
					Reason:      reason,
				})
			}
		}
	}
	return refusals
}

// RefusedDeploymentRules names the deployment rules refusals come from, each
// once, in order.
func RefusedDeploymentRules(refusals []Refusal) []string {
	var names []string
	seen := map[RuleRef]bool{}
	for _, r := range refusals {
		if !seen[r.Rule] {
			seen[r.Rule] = true
			names = append(names, r.Rule.Title())
		}
	}
	return names
}

// RefusalError is the error refusing a deploy for refusals, or nil when
// there are none.
func RefusalError(refusals []Refusal) error {
	if len(refusals) == 0 {
		return nil
	}
	messages := make([]string, len(refusals))
	for i, r := range refusals {
		messages[i] = r.Message()
	}
	return errors.NewValidationError(strings.Join(messages, "; "))
}

// RequirementProblem is one reason requirements cannot be saved, located at
// the field to fix in the request body.
type RequirementProblem struct {
	Location string
	Message  string
}

// CheckDeploymentRequirements finds everything that stops requirements being
// saved for an application with the given version scheme and dimensions (its
// dimension group's, each with its values): a rule without a name, one that
// names no deploy target or one the group does not have, an unknown
// requirement type, or one that could never be evaluated for this
// application.
//
// stored are the requirements saved before. An unnamed rule saved before
// names were required may be saved again unchanged; editing it needs a name.
func CheckDeploymentRequirements(requirements *dto.DeploymentRequirements, scheme VersionScheme, stored *dto.DeploymentRequirements, dimensions map[string][]string) []RequirementProblem {
	if requirements == nil {
		return nil
	}
	var problems []RequirementProblem
	for i, rule := range requirements.Rules {
		ref := ruleRefOf(rule, i)
		ruleLocation := fmt.Sprintf("body.deployment_requirements.rules[%d]", i)
		if ref.Name == "" && !isStoredUnchanged(rule, stored) {
			problems = append(problems, RequirementProblem{
				Location: ruleLocation + ".name",
				Message:  fmt.Sprintf("Deployment rule %s: a name is required", ref.Label()),
			})
		}
		// Unlike a missing name, a rule naming no deploy target the group has
		// is refused even unchanged: it applies to every target, or to none.
		for _, reason := range checkRuleTargets(rule.Match.Dimensions, dimensions) {
			problems = append(problems, RequirementProblem{
				Location: ruleLocation + ".match.dimensions",
				Message:  fmt.Sprintf("Deployment rule %s: %s", ref.Label(), reason),
			})
		}
		for j, req := range rule.Requirements {
			if reason, field := checkRequirement(req, scheme); reason != "" {
				problems = append(problems, RequirementProblem{
					Location: fmt.Sprintf("%s.requirements[%d].%s", ruleLocation, j, field),
					Message:  fmt.Sprintf("Deployment rule %s: %s", ref.Label(), reason),
				})
			}
		}
	}
	return problems
}

// CheckVersionTypeChange refuses giving an application the version scheme
// scheme while a stored deployment requirement of a known type could no
// longer be evaluated with it: release-only needs the version type to stay
// semver. A prefix change just takes effect.
func CheckVersionTypeChange(stored *dto.DeploymentRequirements, scheme VersionScheme) []RequirementProblem {
	if stored == nil {
		return nil
	}
	var labels []string
	for i, rule := range stored.Rules {
		for _, req := range rule.Requirements {
			if t, known := requirementTypes[req.Type]; known && t.semverProblem(scheme) != "" {
				labels = append(labels, ruleRefOf(rule, i).Label())
				break
			}
		}
	}
	if len(labels) == 0 {
		return nil
	}
	return []RequirementProblem{{
		Location: "body.version_requirements.version_type",
		Message: fmt.Sprintf("the version type cannot change away from semver while deployment rules %s require release versions",
			strings.Join(labels, ", ")),
	}}
}

// checkRuleTargets says why a rule's match names no deploy target the
// application has: it names none at all, which would apply the rule to every
// target, or a dimension or value the dimension group does not have, which
// would never match. A nil dimensions is an application without a dimension
// group config, whose dimensions are not checked.
func checkRuleTargets(match map[string][]string, dimensions map[string][]string) []string {
	named := false
	for _, values := range match {
		named = named || len(values) > 0
	}
	if !named {
		return []string{"name the deploy targets it applies to, with at least one value of a dimension"}
	}
	if dimensions == nil {
		return nil
	}
	var reasons []string
	names := slices.Sorted(maps.Keys(match))
	for _, dimension := range names {
		declared, ok := dimensions[dimension]
		if !ok {
			reasons = append(reasons, fmt.Sprintf("the dimension group has no dimension %q", dimension))
			continue
		}
		for _, value := range match[dimension] {
			if !slices.Contains(declared, value) {
				reasons = append(reasons, fmt.Sprintf("%q is not a value of dimension %q", value, dimension))
			}
		}
	}
	return reasons
}

// isStoredUnchanged says whether rule is one saved before, sent back exactly
// as stored.
func isStoredUnchanged(rule dto.DeploymentRule, stored *dto.DeploymentRequirements) bool {
	if stored == nil {
		return false
	}
	for _, s := range stored.Rules {
		if reflect.DeepEqual(normalizedRule(s), normalizedRule(rule)) {
			return true
		}
	}
	return false
}

// normalizedRule makes a rule from a request comparable with one read back
// from storage, where empty lists and maps are absent.
func normalizedRule(rule dto.DeploymentRule) dto.DeploymentRule {
	rule.Name = strings.TrimSpace(rule.Name)
	if len(rule.Match.Dimensions) == 0 {
		rule.Match.Dimensions = nil
	}
	if len(rule.Requirements) == 0 {
		rule.Requirements = nil
		return rule
	}
	reqs := make([]dto.DeploymentRequirement, len(rule.Requirements))
	for i, req := range rule.Requirements {
		if len(req.Config) == 0 {
			req.Config = nil
		}
		reqs[i] = req
	}
	rule.Requirements = reqs
	return rule
}
