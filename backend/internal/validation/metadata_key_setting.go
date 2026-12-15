package validation

import (
	"fmt"
	"launchbay/internal/dto"
)

// MetadataKeySetting is an application setting whose value names one of the
// version metadata keys the application's version requirements declare, such
// as its Shading Key or its Linkage Key.
type MetadataKeySetting struct {
	// Name is how messages name the setting, such as "shading key".
	Name string
	// Field is the request body field that sets it, such as "shading_key".
	Field string
}

var (
	// ShadingKey is the application's Shading Key.
	ShadingKey = MetadataKeySetting{Name: "shading key", Field: "shading_key"}
	// LinkageKey is the application's Linkage Key.
	LinkageKey = MetadataKeySetting{Name: "linkage key", Field: "linkage_key"}
)

// MetadataKeyChange says which side of an application's settings a save
// changes, and so which one a problem with a metadata key setting is blamed
// on.
type MetadataKeyChange int

const (
	// KeySet is a save that sets the metadata key setting itself.
	KeySet MetadataKeyChange = iota
	// VersionRequirementsChanged is a save that replaces the version
	// requirements and leaves the setting as it is.
	VersionRequirementsChanged
)

// CheckMetadataKeySetting refuses key as the value of setting unless it names
// one of the version metadata keys vr declares, optional ones included. An
// empty key, the setting turned off, is always accepted.
//
// The key is kept naming a declared key rather than cleared behind the
// user's back: version requirements that stop declaring it are refused
// unless the same save changes the setting too, as the version type cannot
// leave semver while a deployment rule needs it.
func CheckMetadataKeySetting(setting MetadataKeySetting, key string, vr *dto.VersionRequirements, change MetadataKeyChange) []RequirementProblem {
	if key == "" || declaresMetadataKey(vr, key) {
		return nil
	}
	if change == VersionRequirementsChanged {
		return []RequirementProblem{{
			Location: "body.version_requirements.version_metadata_requirements",
			Message:  fmt.Sprintf("the version metadata key '%s' cannot be removed while it is the %s; change the %s in the same request", key, setting.Name, setting.Name),
		}}
	}
	return []RequirementProblem{{
		Location: "body." + setting.Field,
		Message:  fmt.Sprintf("the %s '%s' is not one of the version metadata keys the version requirements declare", setting.Name, key),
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
