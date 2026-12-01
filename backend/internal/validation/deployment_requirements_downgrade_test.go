package validation

import (
	"launchbay/internal/dto"
	"testing"

	"github.com/stretchr/testify/assert"
)

// deploying is a deploy of version to a deploy target with no current
// version.
func deploying(version string) Deployment {
	return Deployment{Version: VersionFacts{Version: version}}
}

// noDowngradeIn is a rule refusing downgrades on env, with an optional
// compatibility key, named after env.
func noDowngradeIn(env, compatibilityKey string) *dto.DeploymentRequirements {
	req := dto.DeploymentRequirement{Type: dto.DeploymentRequirementNoDowngrade}
	if compatibilityKey != "" {
		req.Config = map[string]interface{}{"compatibility_key": compatibilityKey}
	}
	return &dto.DeploymentRequirements{Rules: []dto.DeploymentRule{{
		Name:         "No downgrades in " + env,
		Match:        dto.DeploymentRuleMatch{Dimensions: map[string][]string{"env": {env}}},
		Requirements: []dto.DeploymentRequirement{req},
	}}}
}

func TestNoDowngradeRefusesADowngradeNamingBothVersions(t *testing.T) {
	d := Deployment{
		Version:   VersionFacts{Version: "1.0.10"},
		Current:   &VersionFacts{Version: "1.0.11"},
		Downgrade: true,
	}

	refusals := EvaluateDeploymentRequirements(noDowngradeIn("prod", ""), VersionScheme{Semver: true}, d, prod)

	assert.Len(t, refusals, 1)
	assert.Equal(t, "Deployment rule 'No downgrades in prod' refuses 1.0.10: a downgrade from 1.0.11, the current version", refusals[0].Message())
}

// hashed is a version whose migrationHash is hash, or which has none when
// hash is nil.
func hashed(version string, hash interface{}) VersionFacts {
	if hash == nil {
		return VersionFacts{Version: version, Metadata: map[string]interface{}{}}
	}
	return VersionFacts{Version: version, Metadata: map[string]interface{}{"migrationHash": hash}}
}

func TestNoDowngrade(t *testing.T) {
	cases := []struct {
		name      string
		key       string
		version   VersionFacts
		current   *VersionFacts
		downgrade bool
		refused   string
	}{
		{"nothing live", "", hashed("1.0.9", nil), nil, false, ""},
		{"an upgrade", "", hashed("1.0.11", nil), &VersionFacts{Version: "1.0.10"}, false, ""},
		{"a redeploy", "", hashed("1.0.10", nil), &VersionFacts{Version: "1.0.10"}, false, ""},
		{"a downgrade without a key", "", hashed("1.0.9", "xyz"), ptr(hashed("1.0.10", "xyz")), true,
			"a downgrade from 1.0.10, the current version"},
		{"the same value", "migrationHash", hashed("1.0.9", "xyz"), ptr(hashed("1.0.10", "xyz")), true, ""},
		{"a pre-release with the same value", "migrationHash", hashed("1.0.11-pre1", "xxx"), ptr(hashed("1.0.11", "xxx")), true, ""},
		{"a different value", "migrationHash", hashed("1.0.10", "xyz"), ptr(hashed("1.0.11", "xxx")), true,
			`a downgrade from 1.0.11, the current version, whose migrationHash differs: "xxx" on 1.0.11, "xyz" on 1.0.10`},
		{"a value of another type", "migrationHash", hashed("1.0.10", "1"), ptr(hashed("1.0.11", 1)), true,
			`a downgrade from 1.0.11, the current version, whose migrationHash differs: 1 on 1.0.11, "1" on 1.0.10`},
		{"no value on the version deployed", "migrationHash", hashed("1.0.10", nil), ptr(hashed("1.0.11", "xxx")), true,
			"a downgrade from 1.0.11, the current version, and 1.0.10 has no migrationHash to compare"},
		{"no value on the current version", "migrationHash", hashed("1.0.10", "xyz"), ptr(hashed("1.0.11", nil)), true,
			"a downgrade from 1.0.11, the current version, and 1.0.11 has no migrationHash to compare"},
		{"no value on either", "migrationHash", hashed("1.0.10", nil), ptr(hashed("1.0.11", nil)), true,
			"a downgrade from 1.0.11, the current version, and 1.0.11 has no migrationHash to compare"},
		{"an upgrade needs no value", "migrationHash", hashed("1.0.12", nil), ptr(hashed("1.0.11", nil)), false, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d := Deployment{Version: c.version, Current: c.current, Downgrade: c.downgrade}

			refusals := EvaluateDeploymentRequirements(noDowngradeIn("prod", c.key), VersionScheme{Semver: true}, d, prod)

			if c.refused == "" {
				assert.Empty(t, refusals)
				return
			}
			assert.Len(t, refusals, 1)
			assert.Equal(t, c.refused, refusals[0].Reason)
		})
	}
}

// ptr is a pointer to a copy of v.
func ptr[T any](v T) *T { return &v }

func TestSavingNoDowngrade(t *testing.T) {
	cases := []struct {
		name    string
		config  map[string]interface{}
		problem string
	}{
		{"without a key", nil, ""},
		{"with a key", map[string]interface{}{"compatibility_key": "migrationHash"}, ""},
		{"with an empty key", map[string]interface{}{"compatibility_key": "  "}, "Deployment rule 'No downgrades in prod': a compatibility key cannot be empty"},
		{"with a key that is not a string", map[string]interface{}{"compatibility_key": 42}, "Deployment rule 'No downgrades in prod': a compatibility key must be a string"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			reqs := noDowngradeIn("prod", "")
			reqs.Rules[0].Requirements[0].Config = c.config

			// Any version type: the application here is not semver.
			problems := CheckDeploymentRequirements(reqs, VersionScheme{}, nil, envDimensions)

			if c.problem == "" {
				assert.Empty(t, problems)
				return
			}
			assert.Len(t, problems, 1)
			assert.Equal(t, "body.deployment_requirements.rules[0].requirements[0].config.compatibility_key", problems[0].Location)
			assert.Equal(t, c.problem, problems[0].Message)
		})
	}
}

func TestAnUnreadableCompatibilityKeyRefusesADowngradeAtDeploy(t *testing.T) {
	reqs := noDowngradeIn("prod", "")
	reqs.Rules[0].Requirements[0].Config = map[string]interface{}{"compatibility_key": 42}
	d := Deployment{Version: hashed("1.0.9", "xyz"), Current: ptr(hashed("1.0.10", "xyz")), Downgrade: true}

	refusals := EvaluateDeploymentRequirements(reqs, VersionScheme{}, d, prod)

	assert.Len(t, refusals, 1)
	assert.Equal(t, "a compatibility key must be a string", refusals[0].Reason)
}
