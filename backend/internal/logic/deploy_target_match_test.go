package logic

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestMatchCombinations(t *testing.T) {
	valid := []map[string]string{
		{"env": "prod", "region": "us"},
		{"env": "dev", "region": "eu"},
		{"env": "prod", "region": "eu"},
	}

	assert.Equal(t, valid, MatchCombinations(valid, nil), "no values match everything")
	assert.Equal(t, []map[string]string{valid[0], valid[2]}, MatchCombinations(valid, map[string]string{"env": "prod"}))
	assert.Equal(t, []map[string]string{valid[1]}, MatchCombinations(valid, map[string]string{"env": "dev", "region": "eu"}))
	assert.Empty(t, MatchCombinations(valid, map[string]string{"env": "dev", "region": "us"}))
	assert.NotNil(t, MatchCombinations(nil, nil))

	assert.Equal(t, map[string][]string{"env": {"dev", "prod"}, "region": {"eu", "us"}}, ValuesInCombinations(valid, nil))
	assert.Equal(t, map[string][]string{"env": {"prod", "dev"}, "region": {"us", "eu"}},
		ValuesInCombinations(valid, map[string][]string{"env": {"prod", "staging", "dev"}, "region": {"us", "eu"}}),
		"in the declared order, without the values no combination has")
}

func TestMatchesDeployTarget(t *testing.T) {
	target := map[string]string{"env": "production", "region": "us-west-2", "tier": "premium"}

	tests := []struct {
		name   string
		values map[string][]string
		target map[string]string
		want   bool
	}{
		{"nil values match anything", nil, target, true},
		{"no values match anything", map[string][]string{}, target, true},
		{"no values match a target with no dimensions", map[string][]string{}, map[string]string{}, true},
		{"named dimension with the target's value", map[string][]string{"env": {"production"}}, target, true},
		{"target's value among several", map[string][]string{"env": {"dev", "staging", "production"}}, target, true},
		{"target's value not among them", map[string][]string{"env": {"staging", "dev"}}, target, false},
		{"named dimension with no values", map[string][]string{"env": {}}, target, false},
		{"unnamed dimensions match anything", map[string][]string{"env": {"production", "staging"}, "region": {"us-west-2", "us-east-1"}}, target, true},
		{"every named dimension must match", map[string][]string{"env": {"production"}, "region": {"eu-west-1"}}, target, false},
		{"named dimension the target lacks", map[string][]string{"env": {"production"}, "zone": {"a"}}, target, false},
		{"named dimension against a target with no dimensions", map[string][]string{"env": {"production"}}, map[string]string{}, false},
		// A dimension that does not apply to a target leaves it out, so
		// satellites, target variable entries and deployment requirements that
		// do not name it still match.
		{"a target without a dimension that does not apply", map[string][]string{"env": {"dev"}}, map[string]string{"env": "dev"}, true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, MatchesDeployTarget(tt.values, tt.target))
		})
	}
}

func TestSatelliteMatchesDeployTarget(t *testing.T) {
	target := map[string]string{"environment": "dev", "branch": "feature-login"}
	assert.True(t, SatelliteMatchesDeployTarget(nil, target))
	assert.True(t, SatelliteMatchesDeployTarget(map[string][]string{"environment": {"dev"}}, target))
	assert.True(t, SatelliteMatchesDeployTarget(map[string][]string{"branch": {"*"}}, target))
	assert.True(t, SatelliteMatchesDeployTarget(map[string][]string{"branch": {"other", "feature-*"}}, target))
	assert.False(t, SatelliteMatchesDeployTarget(map[string][]string{"branch": {"other"}}, target))
	// A dimension the satellite names but the target lacks does not match, as
	// for MatchesDeployTarget.
	assert.False(t, SatelliteMatchesDeployTarget(map[string][]string{"region": {"*"}}, target))
}
