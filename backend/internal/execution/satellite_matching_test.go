package execution

import (
	"launchbay/ent"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestSatelliteMatchesTargets(t *testing.T) {
	tests := []struct {
		name             string
		satelliteTargets map[string][]string
		deployTargets    map[string]string
		expected         bool
	}{
		{
			name: "satellite not naming a dimension that does not apply to the target",
			satelliteTargets: map[string][]string{
				"env": {"dev"},
			},
			deployTargets: map[string]string{
				"env": "dev",
			},
			expected: true,
		},
		{
			name: "exact match - single target",
			satelliteTargets: map[string][]string{
				"region": {"us-west-2"},
			},
			deployTargets: map[string]string{
				"region": "us-west-2",
			},
			expected: true,
		},
		{
			name: "satellite supports multiple values",
			satelliteTargets: map[string][]string{
				"region": {"us-west-2", "us-east-1"},
				"env":    {"production", "staging"},
			},
			deployTargets: map[string]string{
				"region": "us-west-2",
				"env":    "production",
			},
			expected: true,
		},
		{
			name: "satellite missing dimension - matches all values (wildcard)",
			satelliteTargets: map[string][]string{
				"region": {"us-west-2"},
			},
			deployTargets: map[string]string{
				"region": "us-west-2",
				"env":    "production",
			},
			expected: true, // Satellite matches because it doesn't specify "env" dimension
		},
		{
			name: "satellite has key but not the required value",
			satelliteTargets: map[string][]string{
				"region": {"us-east-1"},
			},
			deployTargets: map[string]string{
				"region": "us-west-2",
			},
			expected: false,
		},
		{
			name: "deploy has no targets - any satellite matches",
			satelliteTargets: map[string][]string{
				"region": {"us-west-2"},
			},
			deployTargets: map[string]string{},
			expected:      true,
		},
		{
			// Unlike logic.MatchesDeployTarget, which refuses this; see SatelliteMatchesTargets.
			name: "satellite names a dimension the deploy target lacks - still matches",
			satelliteTargets: map[string][]string{
				"env":     {"production"},
				"cluster": {"main"},
			},
			deployTargets: map[string]string{
				"env": "production",
			},
			expected: true,
		},
		{
			name:             "satellite has no targets - only matches empty deploy targets",
			satelliteTargets: map[string][]string{},
			deployTargets:    map[string]string{},
			expected:         true,
		},
		{
			name:             "satellite has no targets - matches all deploy targets (wildcard)",
			satelliteTargets: map[string][]string{},
			deployTargets: map[string]string{
				"region": "us-west-2",
			},
			expected: true, // Satellite with no dimensions matches everything
		},
		{
			name:             "nil satellite targets treated as empty - matches all",
			satelliteTargets: nil,
			deployTargets: map[string]string{
				"region": "us-west-2",
			},
			expected: true, // Nil targets means satellite matches everything
		},
		{
			name: "complex multi-target scenario",
			satelliteTargets: map[string][]string{
				"region":  {"us-west-2", "us-east-1", "eu-west-1"},
				"env":     {"production", "staging"},
				"cluster": {"main", "backup"},
			},
			deployTargets: map[string]string{
				"region":  "eu-west-1",
				"env":     "staging",
				"cluster": "backup",
			},
			expected: true,
		},
		{
			name: "satellite specifies only env - matches any region",
			satelliteTargets: map[string][]string{
				"env": {"production"},
			},
			deployTargets: map[string]string{
				"env":    "production",
				"region": "us-west-2",
			},
			expected: true, // Satellite doesn't specify region, so it matches all regions
		},
		{
			name: "satellite specifies only env - does not match different env",
			satelliteTargets: map[string][]string{
				"env": {"production"},
			},
			deployTargets: map[string]string{
				"env":    "staging",
				"region": "us-west-2",
			},
			expected: false, // Satellite requires production but deploy is staging
		},
		{
			name: "partial dimension specification",
			satelliteTargets: map[string][]string{
				"env": {"production", "staging"},
			},
			deployTargets: map[string]string{
				"env":     "production",
				"region":  "us-west-2",
				"cluster": "main",
			},
			expected: true, // Satellite matches env, and doesn't specify region/cluster (wildcard)
		},
		{
			name:             "satellite naming one open value takes only that value",
			satelliteTargets: map[string][]string{"branch": {"one"}},
			deployTargets:    map[string]string{"env": "dev", "branch": "two"},
			expected:         false,
		},
		{
			name:             "a * value matches every value",
			satelliteTargets: map[string][]string{"branch": {"*"}},
			deployTargets:    map[string]string{"env": "dev", "branch": "two"},
			expected:         true,
		},
		{
			name:             "a glob matches values it fits",
			satelliteTargets: map[string][]string{"branch": {"feature-*"}},
			deployTargets:    map[string]string{"branch": "feature-login"},
			expected:         true,
		},
		{
			name:             "a glob does not match values it does not fit",
			satelliteTargets: map[string][]string{"branch": {"feature-*"}},
			deployTargets:    map[string]string{"branch": "fix-login"},
			expected:         false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			satellite := &ent.Satellite{
				Targets: tt.satelliteTargets,
			}
			result := SatelliteMatchesTargets(satellite, tt.deployTargets)
			assert.Equal(t, tt.expected, result)
		})
	}
}
