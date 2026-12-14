package validation

import (
	"fmt"
	"launchbay/internal/dto"
)

// ShadingKeyChange says which side of an application's settings a save
// changes, and so which one a Shading Key problem is blamed on.
type ShadingKeyChange int

const (
	// ShadingKeySet is a save that sets the shading key itself.
	ShadingKeySet ShadingKeyChange = iota
	// VersionRequirementsChanged is a save that replaces the version
	// requirements and leaves the shading key as it is.
	VersionRequirementsChanged
)

// CheckShadingKey refuses an application's Shading Key unless it names one
// of the version metadata keys its version requirements declare, optional
// ones included. An empty key, no shading, is always accepted.
//
// The key is kept naming a declared key rather than cleared behind the
// user's back: version requirements that stop declaring it are refused
// unless the same save changes the shading key too, as the version type
// cannot leave semver while a deployment rule needs it.
func CheckShadingKey(shadingKey string, vr *dto.VersionRequirements, change ShadingKeyChange) []RequirementProblem {
	if shadingKey == "" || declaresMetadataKey(vr, shadingKey) {
		return nil
	}
	if change == VersionRequirementsChanged {
		return []RequirementProblem{{
			Location: "body.version_requirements.version_metadata_requirements",
			Message:  fmt.Sprintf("the version metadata key '%s' cannot be removed while it is the shading key; change the shading key in the same request", shadingKey),
		}}
	}
	return []RequirementProblem{{
		Location: "body.shading_key",
		Message:  fmt.Sprintf("the shading key '%s' is not one of the version metadata keys the version requirements declare", shadingKey),
	}}
}

func declaresMetadataKey(vr *dto.VersionRequirements, key string) bool {
	if vr == nil {
		return false
	}
	for _, req := range vr.VersionMetadataRequirements {
		if req.Key == key {
			return true
		}
	}
	return false
}
