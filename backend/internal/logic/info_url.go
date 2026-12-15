package logic

import (
	"net/url"
	"strings"
)

// InfoURL is a version's value for the application's Info URL Key
// (backend/CONTEXT.md): a web address with more about the version. Only an
// absolute http or https address with a host counts; anything else, such as
// a javascript: or relative address, a value that is not a string or one that
// does not parse, is "" as if the version had none, so it is never put in a
// link. Surrounding whitespace is dropped.
func InfoURL(metadata map[string]interface{}, infoURLKey string) string {
	if infoURLKey == "" {
		return ""
	}
	raw, isString := metadata[infoURLKey].(string)
	if !isString {
		return ""
	}
	raw = strings.TrimSpace(raw)
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return ""
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "https":
		return raw
	}
	return ""
}
