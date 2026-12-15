package logic

import (
	"encoding/json"
	"fmt"
)

// MetadataValue is a version's value for a version metadata key an
// application names in a setting, such as its Shading Key or Linkage Key, as
// the release tree compares and labels it: a string as it is, any other value
// as JSON. ok is false when the setting names no key or the version has no
// value for it, or an empty one: the version is left unshaded and unlinked.
func MetadataValue(metadata map[string]interface{}, key string) (value string, ok bool) {
	if key == "" {
		return "", false
	}
	raw, found := metadata[key]
	if !found || raw == nil {
		return "", false
	}
	if s, isString := raw.(string); isString {
		return s, s != ""
	}
	b, err := json.Marshal(raw)
	if err != nil {
		return fmt.Sprintf("%v", raw), true
	}
	return string(b), true
}
