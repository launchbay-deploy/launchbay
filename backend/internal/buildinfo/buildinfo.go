// Package buildinfo says which version of launchbay this binary is.
//
// CI stamps the version it computed for the commit at link time:
//
//	go build -ldflags "-X launchbay/internal/buildinfo.stamp=1.4.0" ./cmd/api
//
// A plain go build or go run is unstamped and reports Unstamped.
package buildinfo

// Unstamped is the version of a build nobody stamped: local runs, and the
// checked-in OpenAPI document, which must not change from release to release.
const Unstamped = "dev"

// stamp is set by the linker. A var, not a const, because -X can only set
// package-level string variables.
var stamp string

// Version is the installation's version: the operator's override when one is
// configured (API_VERSION), otherwise the build stamp, otherwise Unstamped.
func Version(override string) string {
	if override != "" {
		return override
	}
	if stamp != "" {
		return stamp
	}
	return Unstamped
}
