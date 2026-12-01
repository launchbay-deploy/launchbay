package util

import "launchbay/internal/dto"

// ConvertVersionRequirementsToMap converts a VersionRequirements struct to a map for storage
func ConvertVersionRequirementsToMap(vr *dto.VersionRequirements) map[string]interface{} {
	if vr == nil {
		return nil
	}

	result := make(map[string]interface{})

	// Convert VersionType
	if vr.VersionType != nil {
		vt := make(map[string]interface{})
		vt["type"] = vr.VersionType.Type
		if vr.VersionType.Prefix != nil {
			vt["prefix"] = *vr.VersionType.Prefix
		}
		result["version_type"] = vt
	}

	// Convert VersionMetadataRequirements
	if vr.VersionMetadataRequirements != nil && len(vr.VersionMetadataRequirements) > 0 {
		reqs := make([]map[string]interface{}, len(vr.VersionMetadataRequirements))
		for i, req := range vr.VersionMetadataRequirements {
			r := make(map[string]interface{})
			r["key"] = req.Key
			if req.Type != nil {
				r["type"] = *req.Type
			}
			if req.Optional != nil {
				r["optional"] = *req.Optional
			}
			reqs[i] = r
		}
		result["version_metadata_requirements"] = reqs
	}

	// Convert ArtifactRequirements
	if vr.ArtifactRequirements != nil && len(vr.ArtifactRequirements) > 0 {
		reqs := make([]map[string]interface{}, len(vr.ArtifactRequirements))
		for i, req := range vr.ArtifactRequirements {
			r := make(map[string]interface{})
			r["name"] = req.Name
			if req.Optional != nil {
				r["optional"] = *req.Optional
			}
			reqs[i] = r
		}
		result["artifact_requirements"] = reqs
	}

	return result
}

// ConvertMapToVersionRequirements converts a map from storage to a VersionRequirements struct
func ConvertMapToVersionRequirements(data map[string]interface{}) *dto.VersionRequirements {
	if data == nil || len(data) == 0 {
		return nil
	}

	vr := &dto.VersionRequirements{}

	// Convert VersionType
	if vtData, ok := data["version_type"].(map[string]interface{}); ok {
		vt := &dto.VersionType{}
		if typeVal, ok := vtData["type"].(string); ok {
			vt.Type = typeVal
		}
		if prefixVal, ok := vtData["prefix"].(string); ok {
			vt.Prefix = &prefixVal
		}
		vr.VersionType = vt
	}

	// Convert VersionMetadataRequirements
	if reqsData, ok := data["version_metadata_requirements"].([]interface{}); ok {
		reqs := make([]dto.VersionMetadataRequirement, len(reqsData))
		for i, reqData := range reqsData {
			if reqMap, ok := reqData.(map[string]interface{}); ok {
				req := dto.VersionMetadataRequirement{}
				if key, ok := reqMap["key"].(string); ok {
					req.Key = key
				}
				if typeVal, ok := reqMap["type"].(string); ok {
					req.Type = &typeVal
				}
				if optVal, ok := reqMap["optional"].(bool); ok {
					req.Optional = &optVal
				}
				reqs[i] = req
			}
		}
		vr.VersionMetadataRequirements = reqs
	}

	// Convert ArtifactRequirements
	if reqsData, ok := data["artifact_requirements"].([]interface{}); ok {
		reqs := make([]dto.ArtifactRequirement, len(reqsData))
		for i, reqData := range reqsData {
			if reqMap, ok := reqData.(map[string]interface{}); ok {
				req := dto.ArtifactRequirement{}
				if name, ok := reqMap["name"].(string); ok {
					req.Name = name
				}
				if optVal, ok := reqMap["optional"].(bool); ok {
					req.Optional = &optVal
				}
				reqs[i] = req
			}
		}
		vr.ArtifactRequirements = reqs
	}

	return vr
}
