package dto

// DeploymentRequirements defines requirements enforced before deploying to dimension combinations
type DeploymentRequirements struct {
	Rules []DeploymentRule `json:"rules,omitempty" doc:"List of deployment rules"`
}

// DeploymentRule defines a rule that applies to specific dimension combinations
type DeploymentRule struct {
	Name         string                  `json:"name,omitempty" doc:"Name for this rule, which refusals name it by. Required when a rule is created or edited; an unnamed rule saved before that may be saved again unchanged."`
	Match        DeploymentRuleMatch     `json:"match" doc:"Conditions for when this rule applies"`
	Requirements []DeploymentRequirement `json:"requirements" doc:"Requirements that must be satisfied"`
}

// DeploymentRuleMatch defines conditions for when a rule applies
type DeploymentRuleMatch struct {
	// Dimensions to match - values within a key are OR'd, keys are AND'd
	// Example: {"env": ["prod", "staging"], "region": ["us"]}
	//   matches (env=prod OR env=staging) AND region=us
	Dimensions map[string][]string `json:"dimensions" doc:"Dimension values to match (values within a key are OR'd, keys are AND'd)"`
}

// DeploymentRequirement defines a specific requirement to enforce
type DeploymentRequirement struct {
	Type   DeploymentRequirementType `json:"type" doc:"Requirement type. semver_release_only needs the application's version type to be semver; version_pattern needs config.pattern; no_downgrade takes an optional config.compatibility_key." enum:"semver_release_only,version_pattern,no_downgrade"`
	Config map[string]interface{}    `json:"config,omitempty" doc:"Type-specific configuration. version_pattern: {\"pattern\": \"<Go RE2 regular expression>\"}, matched against the whole version string, prefix included, as if wrapped in ^(?:...)$. no_downgrade: {\"compatibility_key\": \"<version metadata key>\"}, allowing a downgrade when both versions have the same value for that key"`
}

// DeploymentRequirementType represents the type of deployment requirement
type DeploymentRequirementType string

const (
	// DeploymentRequirementSemverReleaseOnly requires version to be a release (no pre-release suffix)
	DeploymentRequirementSemverReleaseOnly DeploymentRequirementType = "semver_release_only"
	// DeploymentRequirementVersionPattern requires the whole version string to match a regular expression
	DeploymentRequirementVersionPattern DeploymentRequirementType = "version_pattern"
	// DeploymentRequirementNoDowngrade refuses a version older than the
	// deploy target's current version, unless an optional compatibility key
	// has the same value on both
	DeploymentRequirementNoDowngrade DeploymentRequirementType = "no_downgrade"
)

// TryVersionPatternRequestModel asks whether a version matches a version
// pattern, before the pattern is saved in a deployment requirement
type TryVersionPatternRequestModel struct {
	Pattern string `json:"pattern" doc:"Version pattern, Go RE2 syntax, implicitly anchored to the whole version string" example:"\\d+\\.\\d+\\.\\d+"`
	Version string `json:"version" doc:"Version string to try, prefix included" example:"1.4.0"`
}

// TryVersionPatternResponseModel says whether the version matches, judged
// exactly as a version_pattern deployment requirement judges it
type TryVersionPatternResponseModel struct {
	Valid   bool   `json:"valid" doc:"Whether the pattern can be used at all"`
	Matches bool   `json:"matches" doc:"Whether the version matches the pattern"`
	Problem string `json:"problem,omitempty" doc:"Why the pattern cannot be used, when it is not valid"`
}

// DeploymentRefusal is one deployment requirement refusing a version for a
// deploy target
type DeploymentRefusal struct {
	DeploymentRule         string `json:"deployment_rule" doc:"Name of the deployment rule that refuses; empty for an unnamed rule saved before names were required"`
	DeploymentRulePosition int    `json:"deployment_rule_position" doc:"Position of the deployment rule among the application's rules, from 1"`
	Requirement            string `json:"requirement" doc:"Type of the requirement that refuses"`
	Reason                 string `json:"reason" doc:"Why it refuses, e.g. 'not a release version', or why it cannot be evaluated"`
	Message                string `json:"message" doc:"The whole refusal, naming the rule, the version and the reason"`
}

// DeploymentRequirementsCheckRequestModel asks which deploy targets an
// application's deployment requirements refuse one version for
type DeploymentRequirementsCheckRequestModel struct {
	Targets []map[string]string `json:"targets" doc:"Deploy targets to check, each a value per dimension"`
}

// TargetRequirementsCheck is what the deployment requirements say about one
// deploy target
type TargetRequirementsCheck struct {
	Targets  map[string]string   `json:"targets" doc:"The deploy target, a value per dimension, as asked about"`
	Refusals []DeploymentRefusal `json:"refusals" doc:"Every requirement refusing the version here; empty when it may be deployed"`
}

// DeploymentRequirementsCheckResponseModel answers per deploy target, in the
// order asked
type DeploymentRequirementsCheckResponseModel struct {
	Targets []TargetRequirementsCheck `json:"targets"`
}
