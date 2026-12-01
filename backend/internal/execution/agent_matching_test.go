package execution

import (
	"launchbay/ent"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestAgentMatchesTargets(t *testing.T) {
	tests := []struct {
		name          string
		agentTargets  map[string][]string
		deployTargets map[string]string
		expected      bool
	}{
		{
			name: "agent not naming a dimension that does not apply to the target",
			agentTargets: map[string][]string{
				"env": {"dev"},
			},
			deployTargets: map[string]string{
				"env": "dev",
			},
			expected: true,
		},
		{
			name: "exact match - single target",
			agentTargets: map[string][]string{
				"region": {"us-west-2"},
			},
			deployTargets: map[string]string{
				"region": "us-west-2",
			},
			expected: true,
		},
		{
			name: "agent supports multiple values",
			agentTargets: map[string][]string{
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
			name: "agent missing dimension - matches all values (wildcard)",
			agentTargets: map[string][]string{
				"region": {"us-west-2"},
			},
			deployTargets: map[string]string{
				"region": "us-west-2",
				"env":    "production",
			},
			expected: true, // Agent matches because it doesn't specify "env" dimension
		},
		{
			name: "agent has key but not the required value",
			agentTargets: map[string][]string{
				"region": {"us-east-1"},
			},
			deployTargets: map[string]string{
				"region": "us-west-2",
			},
			expected: false,
		},
		{
			name: "deploy has no targets - any agent matches",
			agentTargets: map[string][]string{
				"region": {"us-west-2"},
			},
			deployTargets: map[string]string{},
			expected:      true,
		},
		{
			// Unlike logic.MatchesDeployTarget, which refuses this; see AgentMatchesTargets.
			name: "agent names a dimension the deploy target lacks - still matches",
			agentTargets: map[string][]string{
				"env":     {"production"},
				"cluster": {"main"},
			},
			deployTargets: map[string]string{
				"env": "production",
			},
			expected: true,
		},
		{
			name:          "agent has no targets - only matches empty deploy targets",
			agentTargets:  map[string][]string{},
			deployTargets: map[string]string{},
			expected:      true,
		},
		{
			name:         "agent has no targets - matches all deploy targets (wildcard)",
			agentTargets: map[string][]string{},
			deployTargets: map[string]string{
				"region": "us-west-2",
			},
			expected: true, // Agent with no dimensions matches everything
		},
		{
			name:         "nil agent targets treated as empty - matches all",
			agentTargets: nil,
			deployTargets: map[string]string{
				"region": "us-west-2",
			},
			expected: true, // Nil targets means agent matches everything
		},
		{
			name: "complex multi-target scenario",
			agentTargets: map[string][]string{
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
			name: "agent specifies only env - matches any region",
			agentTargets: map[string][]string{
				"env": {"production"},
			},
			deployTargets: map[string]string{
				"env":    "production",
				"region": "us-west-2",
			},
			expected: true, // Agent doesn't specify region, so it matches all regions
		},
		{
			name: "agent specifies only env - does not match different env",
			agentTargets: map[string][]string{
				"env": {"production"},
			},
			deployTargets: map[string]string{
				"env":    "staging",
				"region": "us-west-2",
			},
			expected: false, // Agent requires production but deploy is staging
		},
		{
			name: "partial dimension specification",
			agentTargets: map[string][]string{
				"env": {"production", "staging"},
			},
			deployTargets: map[string]string{
				"env":     "production",
				"region":  "us-west-2",
				"cluster": "main",
			},
			expected: true, // Agent matches env, and doesn't specify region/cluster (wildcard)
		},
		{
			name:          "agent naming one open value takes only that value",
			agentTargets:  map[string][]string{"branch": {"one"}},
			deployTargets: map[string]string{"env": "dev", "branch": "two"},
			expected:      false,
		},
		{
			name:          "a * value matches every value",
			agentTargets:  map[string][]string{"branch": {"*"}},
			deployTargets: map[string]string{"env": "dev", "branch": "two"},
			expected:      true,
		},
		{
			name:          "a glob matches values it fits",
			agentTargets:  map[string][]string{"branch": {"feature-*"}},
			deployTargets: map[string]string{"branch": "feature-login"},
			expected:      true,
		},
		{
			name:          "a glob does not match values it does not fit",
			agentTargets:  map[string][]string{"branch": {"feature-*"}},
			deployTargets: map[string]string{"branch": "fix-login"},
			expected:      false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			agent := &ent.Agent{
				Targets: tt.agentTargets,
			}
			result := AgentMatchesTargets(agent, tt.deployTargets)
			assert.Equal(t, tt.expected, result)
		})
	}
}
