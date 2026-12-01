package util

import "launchbay/internal/dto"

// ConvertDeploymentRequirementsToMap converts a DeploymentRequirements struct to a map for storage
func ConvertDeploymentRequirementsToMap(dr *dto.DeploymentRequirements) map[string]interface{} {
	if dr == nil {
		return nil
	}

	result := make(map[string]interface{})

	// Convert Rules
	if dr.Rules != nil && len(dr.Rules) > 0 {
		rules := make([]map[string]interface{}, len(dr.Rules))
		for i, rule := range dr.Rules {
			r := make(map[string]interface{})

			if rule.Name != "" {
				r["name"] = rule.Name
			}

			// Convert Match
			match := make(map[string]interface{})
			if rule.Match.Dimensions != nil {
				match["dimensions"] = rule.Match.Dimensions
			}
			r["match"] = match

			// Convert Requirements
			if rule.Requirements != nil && len(rule.Requirements) > 0 {
				reqs := make([]map[string]interface{}, len(rule.Requirements))
				for j, req := range rule.Requirements {
					reqMap := make(map[string]interface{})
					reqMap["type"] = string(req.Type)
					if req.Config != nil {
						reqMap["config"] = req.Config
					}
					reqs[j] = reqMap
				}
				r["requirements"] = reqs
			}

			rules[i] = r
		}
		result["rules"] = rules
	}

	return result
}

// ConvertMapToDeploymentRequirements converts a map from storage to a DeploymentRequirements struct
func ConvertMapToDeploymentRequirements(data map[string]interface{}) *dto.DeploymentRequirements {
	if data == nil || len(data) == 0 {
		return nil
	}

	dr := &dto.DeploymentRequirements{}

	// Convert Rules. Anything that cannot be read becomes an unreadable
	// rule, which applies to every deploy target and refuses: deployment
	// requirements fail closed.
	rawRules, present := data["rules"]
	rulesData, ok := rawRules.([]interface{})
	if present && rawRules != nil && !ok {
		dr.Rules = []dto.DeploymentRule{unreadableDeploymentRule()}
		return dr
	}
	if ok {
		rules := make([]dto.DeploymentRule, len(rulesData))
		for i, ruleData := range rulesData {
			rules[i] = unreadableDeploymentRule()
			if ruleMap, ok := ruleData.(map[string]interface{}); ok {
				rule := dto.DeploymentRule{}

				if name, ok := ruleMap["name"].(string); ok {
					rule.Name = name
				}

				// Convert Match
				if matchData, ok := ruleMap["match"].(map[string]interface{}); ok {
					if dimsData, ok := matchData["dimensions"].(map[string]interface{}); ok {
						dims := make(map[string][]string)
						for key, val := range dimsData {
							if valSlice, ok := val.([]interface{}); ok {
								strSlice := make([]string, len(valSlice))
								for j, v := range valSlice {
									if str, ok := v.(string); ok {
										strSlice[j] = str
									}
								}
								dims[key] = strSlice
							}
						}
						rule.Match.Dimensions = dims
					}
				}

				// Convert Requirements
				if reqsData, ok := ruleMap["requirements"].([]interface{}); ok {
					reqs := make([]dto.DeploymentRequirement, len(reqsData))
					for j, reqData := range reqsData {
						if reqMap, ok := reqData.(map[string]interface{}); ok {
							req := dto.DeploymentRequirement{}
							if typeVal, ok := reqMap["type"].(string); ok {
								req.Type = dto.DeploymentRequirementType(typeVal)
							}
							if configVal, ok := reqMap["config"].(map[string]interface{}); ok {
								req.Config = configVal
							}
							reqs[j] = req
						}
					}
					rule.Requirements = reqs
				}

				rules[i] = rule
			}
		}
		dr.Rules = rules
	}

	return dr
}

// unreadableDeploymentRule stands in for a stored rule that cannot be read:
// it matches every deploy target and holds one requirement of no type, which
// refuses.
func unreadableDeploymentRule() dto.DeploymentRule {
	return dto.DeploymentRule{Requirements: []dto.DeploymentRequirement{{}}}
}
