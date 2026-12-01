package validation

import (
	"launchbay/internal/dto"
	"testing"

	"github.com/stretchr/testify/assert"
)

func prodReleasesOnly() *dto.DeploymentRequirements {
	return &dto.DeploymentRequirements{Rules: []dto.DeploymentRule{{
		Name:         "Prod releases only",
		Match:        dto.DeploymentRuleMatch{Dimensions: map[string][]string{"env": {"prod"}}},
		Requirements: []dto.DeploymentRequirement{{Type: dto.DeploymentRequirementSemverReleaseOnly}},
	}}}
}

var prod = map[string]string{"env": "prod"}

// envDimensions is the dimension group the rules in these tests are saved on.
var envDimensions = map[string][]string{"env": {"dev", "staging", "prod"}}

func TestReleaseOnlyRefusesAPreReleaseNamingRuleAndVersion(t *testing.T) {
	refusals := EvaluateDeploymentRequirements(prodReleasesOnly(), VersionScheme{Semver: true}, deploying("2.1.0-rc1"), prod)

	assert.Len(t, refusals, 1)
	assert.Equal(t, "Deployment rule 'Prod releases only' refuses 2.1.0-rc1: not a release version", refusals[0].Message())
}

func TestReleaseOnly(t *testing.T) {
	cases := []struct {
		name    string
		scheme  VersionScheme
		version string
		refused string
	}{
		{"release", VersionScheme{Semver: true}, "1.4.0", ""},
		{"build metadata is a release", VersionScheme{Semver: true}, "1.4.0+build.7", ""},
		{"pre-release", VersionScheme{Semver: true}, "1.4.0-rc1", "not a release version"},
		{"configured prefix is removed", VersionScheme{Semver: true, Prefix: "v"}, "v1.4.0", ""},
		{"pre-release behind configured prefix", VersionScheme{Semver: true, Prefix: "v"}, "v1.4.0-rc1", "not a release version"},
		{"other prefix is not stripped", VersionScheme{Semver: true, Prefix: "release-"}, "v1.4.0", "not a release version"},
		{"v is not stripped when not configured", VersionScheme{Semver: true}, "v1.4.0", "not a release version"},
		{"not semver at all", VersionScheme{Semver: true}, "nightly", "not a release version"},
		{"application is not semver", VersionScheme{}, "1.4.0", "release-only requires the application's version type to be semver"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			refusals := EvaluateDeploymentRequirements(prodReleasesOnly(), c.scheme, deploying(c.version), prod)
			if c.refused == "" {
				assert.Empty(t, refusals)
				return
			}
			assert.Len(t, refusals, 1)
			assert.Equal(t, c.refused, refusals[0].Reason)
		})
	}
}

func TestUnknownRequirementTypeRefuses(t *testing.T) {
	reqs := prodReleasesOnly()
	reqs.Rules[0].Requirements = []dto.DeploymentRequirement{{Type: "semver_minimum_version"}}

	refusals := EvaluateDeploymentRequirements(reqs, VersionScheme{Semver: true}, deploying("1.0.0"), prod)

	assert.Len(t, refusals, 1)
	assert.Equal(t, "Deployment rule 'Prod releases only' refuses 1.0.0: unknown requirement type 'semver_minimum_version'", refusals[0].Message())
}

func TestRuleNotMatchingTheTargetDoesNotApply(t *testing.T) {
	refusals := EvaluateDeploymentRequirements(prodReleasesOnly(), VersionScheme{Semver: true}, deploying("1.0.0-rc1"), map[string]string{"env": "dev"})

	assert.Empty(t, refusals)
}

func TestUnnamedLegacyRuleIsNamedByPosition(t *testing.T) {
	reqs := prodReleasesOnly()
	reqs.Rules = append([]dto.DeploymentRule{{Match: dto.DeploymentRuleMatch{Dimensions: map[string][]string{"env": {"dev"}}}}}, reqs.Rules...)
	reqs.Rules[1].Name = ""

	refusals := EvaluateDeploymentRequirements(reqs, VersionScheme{Semver: true}, deploying("1.0.0-rc1"), prod)

	assert.Len(t, refusals, 1)
	assert.Equal(t, "Deployment rule 2 refuses 1.0.0-rc1: not a release version", refusals[0].Message())
}

func TestSavingANewRuleWithoutANameIsRefused(t *testing.T) {
	reqs := prodReleasesOnly()
	reqs.Rules[0].Name = "  "

	problems := CheckDeploymentRequirements(reqs, VersionScheme{Semver: true}, nil, envDimensions)

	assert.Equal(t, []RequirementProblem{{
		Location: "body.deployment_requirements.rules[0].name",
		Message:  "Deployment rule 1: a name is required",
	}}, problems)
}

func TestSavingAnUnchangedUnnamedRuleIsAllowed(t *testing.T) {
	stored := prodReleasesOnly()
	stored.Rules[0].Name = ""
	saved := prodReleasesOnly()
	saved.Rules[0].Name = ""

	assert.Empty(t, CheckDeploymentRequirements(saved, VersionScheme{Semver: true}, stored, envDimensions))
}

func TestSavingAnEditedUnnamedRuleNeedsAName(t *testing.T) {
	stored := prodReleasesOnly()
	stored.Rules[0].Name = ""
	saved := prodReleasesOnly()
	saved.Rules[0].Name = ""
	saved.Rules[0].Match.Dimensions["env"] = []string{"prod", "staging"}

	problems := CheckDeploymentRequirements(saved, VersionScheme{Semver: true}, stored, envDimensions)

	assert.Len(t, problems, 1)
	assert.Equal(t, "body.deployment_requirements.rules[0].name", problems[0].Location)
}

func TestSavingAnUnknownRequirementTypeIsRefused(t *testing.T) {
	reqs := prodReleasesOnly()
	reqs.Rules[0].Requirements = append(reqs.Rules[0].Requirements, dto.DeploymentRequirement{Type: "require_approval"})

	problems := CheckDeploymentRequirements(reqs, VersionScheme{Semver: true}, nil, envDimensions)

	assert.Equal(t, []RequirementProblem{{
		Location: "body.deployment_requirements.rules[0].requirements[1].type",
		Message:  "Deployment rule 'Prod releases only': unknown requirement type 'require_approval'",
	}}, problems)
}

func TestSavingReleaseOnlyOnANonSemverApplicationIsRefused(t *testing.T) {
	problems := CheckDeploymentRequirements(prodReleasesOnly(), VersionScheme{}, nil, envDimensions)

	assert.Equal(t, []RequirementProblem{{
		Location: "body.deployment_requirements.rules[0].requirements[0].type",
		Message:  "Deployment rule 'Prod releases only': release-only requires the application's version type to be semver",
	}}, problems)
}

func TestChangingTheVersionTypeAwayFromSemverNamesTheReleaseOnlyRules(t *testing.T) {
	stored := prodReleasesOnly()
	stored.Rules = append(stored.Rules, dto.DeploymentRule{Name: "Staging anything"},
		dto.DeploymentRule{Requirements: []dto.DeploymentRequirement{{Type: dto.DeploymentRequirementSemverReleaseOnly}}})

	assert.Equal(t, []RequirementProblem{{
		Location: "body.version_requirements.version_type",
		Message:  "the version type cannot change away from semver while deployment rules 'Prod releases only', 3 require release versions",
	}}, CheckVersionTypeChange(stored, VersionScheme{}))
	assert.Empty(t, CheckVersionTypeChange(stored, VersionScheme{Semver: true, Prefix: "release-"}))
}

func patternIn(env, pattern string) *dto.DeploymentRequirements {
	return &dto.DeploymentRequirements{Rules: []dto.DeploymentRule{{
		Name:  "Dated releases",
		Match: dto.DeploymentRuleMatch{Dimensions: map[string][]string{"env": {env}}},
		Requirements: []dto.DeploymentRequirement{{
			Type:   dto.DeploymentRequirementVersionPattern,
			Config: map[string]interface{}{"pattern": pattern},
		}},
	}}}
}

func TestVersionPattern(t *testing.T) {
	cases := []struct {
		name    string
		pattern string
		version string
		matches bool
	}{
		{"full match", `\d{4}\.\d{2}\.\d{2}-release`, "2026.10.16-release", true},
		{"no match", `\d{4}\.\d{2}\.\d{2}-release`, "2026.10.16-nightly", false},
		{"anchored at the end", `\d+\.\d+\.\d+`, "1.0.0-rc1", false},
		{"anchored at the start", `\d+\.\d+\.\d+`, "v1.0.0", false},
		{"alternation is anchored as a whole", `1\.0\.0|2\.0\.0`, "2.0.0-rc1", false},
		{"prefix is part of the version", `v\d+\.\d+\.\d+`, "v1.0.0", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			// Any version type: the application here is not semver.
			refusals := EvaluateDeploymentRequirements(patternIn("prod", c.pattern), VersionScheme{}, deploying(c.version), prod)
			if c.matches {
				assert.Empty(t, refusals)
				return
			}
			assert.Len(t, refusals, 1)
		})
	}
}

func TestVersionPatternRefusalNamesRulePatternAndVersion(t *testing.T) {
	refusals := EvaluateDeploymentRequirements(patternIn("prod", `\d+\.\d+\.\d+`), VersionScheme{}, deploying("nightly-42"), prod)

	assert.Len(t, refusals, 1)
	assert.Equal(t, `Deployment rule 'Dated releases' refuses nightly-42: does not match version pattern '\d+\.\d+\.\d+'`, refusals[0].Message())
}

func TestInvalidVersionPatternRefusesOnSaveAndAtDeploy(t *testing.T) {
	for name, config := range map[string]map[string]interface{}{
		"does not compile": {"pattern": `(\d+`},
		"missing":          nil,
		"empty":            {"pattern": ""},
		"not a string":     {"pattern": 42},
	} {
		t.Run(name, func(t *testing.T) {
			reqs := patternIn("prod", "")
			reqs.Rules[0].Requirements[0].Config = config

			problems := CheckDeploymentRequirements(reqs, VersionScheme{}, nil, envDimensions)
			assert.Len(t, problems, 1)
			assert.Equal(t, "body.deployment_requirements.rules[0].requirements[0].config.pattern", problems[0].Location)

			assert.Len(t, EvaluateDeploymentRequirements(reqs, VersionScheme{}, deploying("1.0.0"), prod), 1)
		})
	}
}

func TestTryVersionPattern(t *testing.T) {
	matches, problem := TryVersionPattern(`\d+\.\d+\.\d+`, "1.2.3")
	assert.True(t, matches)
	assert.Empty(t, problem)

	matches, problem = TryVersionPattern(`\d+\.\d+\.\d+`, "1.2.3-rc1")
	assert.False(t, matches)
	assert.Empty(t, problem)

	_, problem = TryVersionPattern(`(\d+`, "1.2.3")
	assert.Contains(t, problem, "does not compile")
}

func TestVersionPatternDoesNotDependOnTheVersionType(t *testing.T) {
	assert.Empty(t, CheckVersionTypeChange(patternIn("prod", `\d+`), VersionScheme{}))
	assert.Empty(t, CheckVersionTypeChange(patternIn("prod", `(`), VersionScheme{}))
}

func TestSavingARuleThatNamesNoDeployTargetIsRefused(t *testing.T) {
	for name, dimensions := range map[string]map[string][]string{
		"no dimension":             nil,
		"a dimension of no values": {"env": {}},
	} {
		t.Run(name, func(t *testing.T) {
			reqs := prodReleasesOnly()
			reqs.Rules[0].Match.Dimensions = dimensions

			problems := CheckDeploymentRequirements(reqs, VersionScheme{Semver: true}, nil, envDimensions)

			assert.Equal(t, []RequirementProblem{{
				Location: "body.deployment_requirements.rules[0].match.dimensions",
				Message:  "Deployment rule 'Prod releases only': name the deploy targets it applies to, with at least one value of a dimension",
			}}, problems)
		})
	}
}

func TestSavingARuleNamingAnUnknownDimensionOrValueIsRefused(t *testing.T) {
	reqs := prodReleasesOnly()
	reqs.Rules[0].Match.Dimensions = map[string][]string{"env": {"prod", "qa"}, "region": {"eu"}}

	problems := CheckDeploymentRequirements(reqs, VersionScheme{Semver: true}, nil, envDimensions)

	assert.ElementsMatch(t, []RequirementProblem{
		{
			Location: "body.deployment_requirements.rules[0].match.dimensions",
			Message:  `Deployment rule 'Prod releases only': "qa" is not a value of dimension "env"`,
		},
		{
			Location: "body.deployment_requirements.rules[0].match.dimensions",
			Message:  `Deployment rule 'Prod releases only': the dimension group has no dimension "region"`,
		},
	}, problems)
}

// A rule that names no deploy target applies to every one, so it is refused
// however it came to be stored, even sent back exactly as it was.
func TestSavingAStoredRuleThatNamesNoDeployTargetAgainUnchangedIsRefused(t *testing.T) {
	stored := prodReleasesOnly()
	stored.Rules[0].Match.Dimensions = nil
	saved := prodReleasesOnly()
	saved.Rules[0].Match.Dimensions = map[string][]string{}

	problems := CheckDeploymentRequirements(saved, VersionScheme{Semver: true}, stored, envDimensions)

	assert.Equal(t, []RequirementProblem{{
		Location: "body.deployment_requirements.rules[0].match.dimensions",
		Message:  "Deployment rule 'Prod releases only': name the deploy targets it applies to, with at least one value of a dimension",
	}}, problems)
}
