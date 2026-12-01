package execution

import (
	"launchbay/ent"
	"launchbay/internal/logic"
	"launchbay/internal/satellitemsg"
)

// SatelliteMatchesTargets checks if a satellite can handle a deploy with the given targets.
// Returns true if the satellite's targets include all of the deploy's required targets.
//
// Deploy targets are map[string]string (e.g., {"region": "us-west-2", "env": "production"})
// Satellite targets are map[string][]string (e.g., {"region": ["us-west-2", "us-east-1"], "env": ["production", "staging"]})
//
// Matching rules:
//   - If a satellite specifies values for a dimension, the deploy's value must match one of them;
//     a value may be a glob (see logic.MatchesGlob), so ["*"] matches every value
//   - If a satellite does NOT specify a dimension, it matches ALL values for that dimension
//     (e.g., a satellite with only {"env": ["production"]} will match any region)
//   - If a satellite specifies a dimension the deploy target lacks, that dimension is
//     ignored and the satellite still matches
//
// The last rule is where this differs from logic.SatelliteMatchesDeployTarget, which the
// deploy service and deploy worker use to pick a satellite when a deploy is
// assigned, and which refuses a satellite naming a dimension the deploy target
// lacks. It is kept as it is on purpose: this matcher decides which satellites may
// run a deploy's steps, so switching it to the shared rule would change which
// satellites run them (for example a satellite whose targets name dimensions from
// several applications' dimension groups). Whether the two should agree is a
// separate decision, not something to settle by unifying them silently.
func SatelliteMatchesTargets(satellite *ent.Satellite, deployTargets map[string]string) bool {
	satelliteTargets := satellite.Targets
	if satelliteTargets == nil {
		satelliteTargets = make(map[string][]string)
	}

	// For each required target in the deploy
	for key, requiredValue := range deployTargets {
		// If satellite doesn't specify this dimension, it matches all values (wildcard)
		satelliteValues, hasKey := satelliteTargets[key]
		if !hasKey {
			continue // Satellite matches this dimension
		}

		// If satellite specifies this dimension, the required value must be in the satellite's list
		found := false
		for _, satelliteValue := range satelliteValues {
			if logic.MatchesGlob(satelliteValue, requiredValue) {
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

// SatelliteHasCapability checks if a satellite has the capability to execute a specific job type.
// Returns true if the satellite's capabilities list includes the required job type.
// If the satellite has no capabilities configured, it is assumed to support all job types (for backward compatibility).
func SatelliteHasCapability(satellite *ent.Satellite, jobType satellitemsg.JobType) bool {
	capabilities := satellite.Capabilities
	if capabilities == nil || len(capabilities) == 0 {
		// No capabilities configured - assume satellite supports all job types (backward compatibility)
		return true
	}

	// Check if the job type is in the satellite's capabilities
	jobTypeStr := string(jobType)
	for _, capability := range capabilities {
		if capability == jobTypeStr {
			return true
		}
	}

	return false
}
