package execution

import (
	"launchbay/ent"
	"launchbay/internal/agentmsg"
	"launchbay/internal/logic"
)

// AgentMatchesTargets checks if an agent can handle a deploy with the given targets.
// Returns true if the agent's targets include all of the deploy's required targets.
//
// Deploy targets are map[string]string (e.g., {"region": "us-west-2", "env": "production"})
// Agent targets are map[string][]string (e.g., {"region": ["us-west-2", "us-east-1"], "env": ["production", "staging"]})
//
// Matching rules:
//   - If an agent specifies values for a dimension, the deploy's value must match one of them;
//     a value may be a glob (see logic.MatchesGlob), so ["*"] matches every value
//   - If an agent does NOT specify a dimension, it matches ALL values for that dimension
//     (e.g., an agent with only {"env": ["production"]} will match any region)
//   - If an agent specifies a dimension the deploy target lacks, that dimension is
//     ignored and the agent still matches
//
// The last rule is where this differs from logic.AgentMatchesDeployTarget, which the
// deploy service and deploy worker use to pick an agent when a deploy is
// assigned, and which refuses an agent naming a dimension the deploy target
// lacks. It is kept as it is on purpose: this matcher decides which agents may
// run a deploy's steps, so switching it to the shared rule would change which
// agents run them (for example an agent whose targets name dimensions from
// several applications' dimension groups). Whether the two should agree is a
// separate decision, not something to settle by unifying them silently.
func AgentMatchesTargets(agent *ent.Agent, deployTargets map[string]string) bool {
	agentTargets := agent.Targets
	if agentTargets == nil {
		agentTargets = make(map[string][]string)
	}

	// For each required target in the deploy
	for key, requiredValue := range deployTargets {
		// If agent doesn't specify this dimension, it matches all values (wildcard)
		agentValues, hasKey := agentTargets[key]
		if !hasKey {
			continue // Agent matches this dimension
		}

		// If agent specifies this dimension, the required value must be in the agent's list
		found := false
		for _, agentValue := range agentValues {
			if logic.MatchesGlob(agentValue, requiredValue) {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}

	return true
}

// AgentHasCapability checks if an agent has the capability to execute a specific job type.
// Returns true if the agent's capabilities list includes the required job type.
// If the agent has no capabilities configured, it is assumed to support all job types (for backward compatibility).
func AgentHasCapability(agent *ent.Agent, jobType agentmsg.JobType) bool {
	capabilities := agent.Capabilities
	if capabilities == nil || len(capabilities) == 0 {
		// No capabilities configured - assume agent supports all job types (backward compatibility)
		return true
	}

	// Check if the job type is in the agent's capabilities
	jobTypeStr := string(jobType)
	for _, capability := range capabilities {
		if capability == jobTypeStr {
			return true
		}
	}

	return false
}
