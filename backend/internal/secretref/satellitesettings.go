package secretref

import "strings"

// The settings a satellite has to be equipped with to reach a backend, per
// backend type.
//
// This is the one description of them. The satellite's environment parser builds
// itself from these entries, and so does everything the control plane prints,
// so the variable names a user is told to set cannot drift from the ones an
// satellite actually reads. It is the same reason SatelliteEnvName exists rather than
// the names being spelled out twice.
//
// It is deliberately not exhaustive. It is what is worth telling someone about
// when they declare a backend: the settings without which it will not work,
// plus the few worth knowing they can override.

// Defaults a satellite falls back to when an optional setting is unset. They are
// here rather than beside the code that applies them so that what is printed
// and what is used are the same string.
const (
	// DefaultVaultAuthMount is where Vault's Kubernetes auth method is mounted
	// unless told otherwise.
	DefaultVaultAuthMount = "kubernetes"
	// DefaultServiceAccountTokenPath is where Kubernetes projects a pod's
	// service account token.
	DefaultServiceAccountTokenPath = "/var/run/secrets/kubernetes.io/serviceaccount/token" //nolint:gosec // a path, not a credential
)

// SatelliteSetting is one environment variable a satellite reads.
type SatelliteSetting struct {
	// Suffix is the part after the backend's prefix and its type, so "ADDR"
	// becomes SATELLITE_TEAM_VAULT_VAULT_ADDR for a backend named "team-vault".
	Suffix string
	// Required marks a setting without which the satellite cannot reach the
	// backend at all.
	Required bool
	// Default is what an unset optional setting falls back to. Empty when
	// there is none, which for a required setting is always.
	Default string
	// Description is one line, for a person deciding what to put in it.
	Description string
}

// satelliteSettings is the catalogue. A type absent from it needs nothing: a
// Kubernetes Secret backend is read by a satellite from the cluster it is already
// running in, with no settings of its own.
var satelliteSettings = map[string][]SatelliteSetting{
	VaultBackendType: {
		{
			Suffix:      "ADDR",
			Required:    true,
			Description: "The Vault server, scheme and host",
		},
		{
			Suffix:      "ROLE",
			Required:    true,
			Description: "The Vault role the satellite logs in as",
		},
		{
			Suffix:      "AUTH_MOUNT",
			Default:     DefaultVaultAuthMount,
			Description: "Where Vault mounts the Kubernetes auth method",
		},
		{
			Suffix:      "TOKEN_PATH",
			Default:     DefaultServiceAccountTokenPath,
			Description: "The service account token file to log in with",
		},
	},
}

// SatelliteSettingsFor is what a satellite needs for one backend type, in the order a
// form should show them: required first, as declared. An unknown type and a
// type that needs nothing are the same answer, because to a caller they are:
// there is nothing to set.
func SatelliteSettingsFor(backendType string) []SatelliteSetting {
	return satelliteSettings[backendType]
}

// SatelliteEnvPrefixPlaceholder stands in for a backend's prefix in a name built
// before the backend exists, which is what a create form has to show. It is
// part of the published contract: a client substitutes it.
const SatelliteEnvPrefixPlaceholder = "{prefix}"

// satelliteEnvPrefix is the first segment of every variable a satellite reads, here
// rather than in the satellite so that what is printed and what is parsed cannot
// be two different strings.
const satelliteEnvPrefix = "SATELLITE_"

// SatelliteEnvName is the variable one setting is read from.
//
// The backend's own prefix comes first and the type second, so every setting
// for one backend sorts together in an environment listing, and two backends
// of the same type never collide. See BackendEnvPrefix for why the prefix is
// what names may not share.
func SatelliteEnvName(prefix, backendType, suffix string) string {
	return satelliteEnvPrefix + prefix + SatelliteEnvTypeSegment(backendType) + suffix
}

// SatelliteEnvParse is the reverse: the backend prefix and setting suffix a
// variable names, for one backend type, or ok false when it names neither.
//
// The type segment is found from the right, so a backend actually called
// "vault" still works: its address is SATELLITE_VAULT_VAULT_ADDR.
func SatelliteEnvParse(name, backendType string) (prefix, suffix string, ok bool) {
	if !strings.HasPrefix(name, satelliteEnvPrefix) {
		return "", "", false
	}
	rest := strings.TrimPrefix(name, satelliteEnvPrefix)

	segment := SatelliteEnvTypeSegment(backendType)
	at := strings.LastIndex(rest, segment)
	if at <= 0 {
		return "", "", false
	}
	return rest[:at], rest[at+len(segment):], true
}

// SatelliteSettingFor is one setting of one type, and whether the type has it. A
// variable naming a suffix no type declares is not one of ours.
func SatelliteSettingFor(backendType, suffix string) (SatelliteSetting, bool) {
	for _, setting := range SatelliteSettingsFor(backendType) {
		if setting.Suffix == suffix {
			return setting, true
		}
	}
	return SatelliteSetting{}, false
}

// SatelliteEnvTemplate is SatelliteEnvName with the prefix left as a placeholder, for
// a form showing what a backend would need before it has a name to build on.
func SatelliteEnvTemplate(backendType, suffix string) string {
	return SatelliteEnvName(SatelliteEnvPrefixPlaceholder, backendType, suffix)
}

// SatelliteEnvTypeSegment is the "_VAULT_" in SATELLITE_TEAM_VAULT_VAULT_ADDR: what
// tells a backend's prefix from a setting's suffix.
func SatelliteEnvTypeSegment(backendType string) string {
	return "_" + strings.ToUpper(backendType) + "_"
}
