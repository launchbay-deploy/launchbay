package logic

import (
	"encoding/json"
	"fmt"
)

// ShadingValue is a version's value for the application's Shading Key, as the
// release tree shades and labels it: a string as it is, any other value as
// JSON. ok is false when there is no shading key or the version has no value
// for it, or an empty one, and the version is left unshaded.
func ShadingValue(metadata map[string]interface{}, shadingKey string) (value string, ok bool) {
	if shadingKey == "" {
		return "", false
	}
	raw, found := metadata[shadingKey]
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
