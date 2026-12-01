package dto

import (
	"time"

	"github.com/google/uuid"
)

// SecretListResponseModel represents a secret in list views.
//
// There is deliberately no value field here or on the detail model, and no
// endpoint that returns one: a secret is write-only through Launchbay. See
// adr/secrets/satellite-side-resolution.md.
type SecretListResponseModel struct {
	ID          uuid.UUID `json:"id"`
	Name        string    `json:"name" doc:"Reference name used as {{ secrets.NAME }} in a step sequence"`
	Description string    `json:"description"`
	Backend     string    `json:"backend" doc:"Name of the backend holding the value"`
	BackendKey  string    `json:"backend_key" doc:"The secret path: where the value lives inside that backend, in that backend type's own syntax. Never the value."`
	Managed     bool      `json:"managed" doc:"True when Launchbay wrote the value, false when an existing path was registered"`
	Verified    bool      `json:"verified" doc:"False when the backend could not confirm the path holds something, so the registration was taken on trust"`
	CreatedBy   string    `json:"created_by"`
	UpdatedBy   string    `json:"updated_by"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// SecretDetailResponseModel represents a secret in detail views.
type SecretDetailResponseModel struct {
	ID          uuid.UUID `json:"id"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	Backend     string    `json:"backend"`
	BackendKey  string    `json:"backend_key"`
	Managed     bool      `json:"managed"`
	Verified    bool      `json:"verified" doc:"False when the backend could not confirm the path holds something, so the registration was taken on trust"`
	CreatedBy   string    `json:"created_by"`
	UpdatedBy   string    `json:"updated_by"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// CreateSecretRequestModel represents the request to create a secret.
//
// Exactly one of value and backend_key is given. A value means Launchbay
// writes it into the backend under a key it derives (create); a backend_key
// means the value already exists there and Launchbay only records a pointer
// to it (register).
type CreateSecretRequestModel struct {
	Name        string `json:"name" minLength:"1" maxLength:"128" doc:"Uppercase letters, digits and underscores, starting with a letter" example:"DB_PASSWORD"`
	Description string `json:"description,omitempty" doc:"What the secret is for. Never put the value here."`
	Backend     string `json:"backend,omitempty" doc:"Which backend holds the value. Defaults to the built-in database backend."`
	Value       string `json:"value,omitempty" doc:"The secret value, to be stored by Launchbay. Only for a backend that accepts writes. Never returned by any endpoint."`
	BackendKey  string `json:"backend_key,omitempty" doc:"An existing secret path in the backend to point at, instead of supplying a value."`
	// Binding is only still here to refuse it with a message saying what
	// replaced it.
	//
	// A binding that applies to every target (empty, or "*" for every
	// dimension it names) is accepted and ignored, so a client that still
	// sends the old default keeps working. Anything narrower is refused rather
	// than dropped: silently widening a prod-only secret to every target is
	// the one outcome worse than an error.
	Binding map[string][]string `json:"binding,omitempty" deprecated:"true" doc:"Removed. Secrets no longer have a dimension binding; choose a secret per deploy target with a target variable's secret entries instead. Omit this field. A binding that applies to every target (empty, or [\"*\"] for each dimension it names) is ignored; any other is refused."`
}

// SecretBackendResponseModel describes one backend an organization may use.
type SecretBackendResponseModel struct {
	Name        string `json:"name"`
	Type        string `json:"type"`
	Centralized bool   `json:"centralized" doc:"True when Launchbay itself can reach the backend. A decentralized backend is read only by the satellite running the deploy."`
	Writable    bool   `json:"writable" doc:"True when this kind of backend accepts values written by Launchbay."`
	Verifiable  bool   `json:"verifiable" doc:"True when Launchbay can confirm a path holds something before accepting a registration."`
	CanCreate   bool   `json:"can_create" doc:"True when a secret may be created here by supplying a value."`
	CanVerify   bool   `json:"can_verify" doc:"True when registering a path here checks that it holds something."`
	// OwnedByOrganization separates a backend this organization declared, which
	// it may delete, from one the operator configured for the installation,
	// which it may only use.
	OwnedByOrganization bool   `json:"owned_by_organization" doc:"True when this organization declared the backend itself, rather than the operator configuring it for the whole installation."`
	ID                  string `json:"id,omitempty" doc:"Identifies the backend for deletion. Present only for a backend this organization owns."`
	Description         string `json:"description,omitempty" doc:"What this store is for, as the organization described it. Empty for a backend the operator configured."`
	// UnusableReason marks a backend the organization stored that the registry
	// cannot offer, most often because its name has since been taken by an
	// installation backend. It is listed anyway, so it can be deleted.
	UnusableReason string `json:"unusable_reason,omitempty" doc:"Why this backend cannot currently be used. Empty when it can. Secrets recorded as living in it will not resolve until it is fixed or deleted."`
	// SatelliteSettings are the variables for *this* backend, with its own prefix
	// already applied, so a listing needs no knowledge of how a name becomes a
	// prefix.
	SatelliteSettings []SatelliteSettingResponseModel `json:"satellite_settings" doc:"The environment variables a satellite must be equipped with for this backend, fully named. Empty when the type needs none."`
}

// SecretBackendTypeResponseModel is one type an organization may declare a
// backend with, and what a satellite must be equipped with to reach one.
type SecretBackendTypeResponseModel struct {
	Type string `json:"type" doc:"The backend type, as a secret's backend records it"`
	// SatelliteSettings is empty for a type that needs none, which is a different
	// thing from a type whose settings are unknown: a Kubernetes Secret
	// backend is read from the cluster the satellite already runs in.
	SatelliteSettings []SatelliteSettingResponseModel `json:"satellite_settings" doc:"The environment variables a satellite reads to reach a backend of this type. Empty when it needs none."`
}

// SatelliteSettingResponseModel is one environment variable a satellite reads.
//
// Name is fully resolved wherever the backend is known, which is everywhere a
// backend itself is listed. The one exception is the backend-types endpoint,
// which describes a type rather than a backend and so has no name to build on:
// there the prefix is the literal "{prefix}", for a create form to substitute
// as the name is typed. Everything else about the variable is the same either
// way.
type SatelliteSettingResponseModel struct {
	Name     string `json:"name" doc:"The variable a satellite reads. On the backend-types endpoint the prefix is the placeholder {prefix}, because no backend is named yet." example:"SATELLITE_TEAM_VAULT_VAULT_ADDR"`
	Required bool   `json:"required" doc:"True when the satellite cannot reach the backend without it"`
	// Not "default": the client generator treats that as a reserved word and
	// renames it, which would put a generated artifact into hand-written code.
	DefaultValue string `json:"default_value,omitempty" doc:"What an unset optional setting falls back to"`
	Description  string `json:"description" doc:"What to put in it"`
}

// CreateOrganizationBackendRequestModel declares a backend for one
// organization. It is a name and a type: every organization-level backend is
// decentralized, so Launchbay holds no connection details for it.
type CreateOrganizationBackendRequestModel struct {
	// The pattern is secretref.ValidateBackendName's, stated here so the
	// generated clients refuse the same names the server does.
	Name        string `json:"name" minLength:"1" maxLength:"64" pattern:"^[A-Za-z][A-Za-z0-9_-]*$" doc:"How secrets refer to this backend. It also names the settings a satellite reads for it, so it must start with a letter and hold only letters, digits, hyphens and underscores." example:"team-vault"`
	Type        string `json:"type" minLength:"1" doc:"The backend type, which chooses the resolver a satellite uses." example:"vault"`
	Description string `json:"description,omitempty" doc:"What this store is for."`
}

// EffectiveSecretResponseModel is one name an application resolves, where it
// comes from, what it shadows and where the application uses it. Never a
// value, never a secret path.
type EffectiveSecretResponseModel struct {
	Name                  string                        `json:"name"`
	ID                    uuid.UUID                     `json:"id" doc:"The secret the name resolves to"`
	Scope                 string                        `json:"scope" doc:"Which scope this name resolves from: organization, application_group or application"`
	Backend               string                        `json:"backend" doc:"Name of the backend holding the value"`
	Shadows               []ShadowedSecretResponseModel `json:"shadows" doc:"The secrets of the same name at wider scopes that this one hides from the application, narrowest first"`
	Paths                 []string                      `json:"paths" doc:"Where in this application's step sequence the name is referenced directly, as {{ secrets.NAME }}"`
	TargetVariableEntries []SecretEntryUseResponseModel `json:"target_variable_entries" doc:"This application's target variable entries naming the secret"`
}

// ShadowedSecretResponseModel is a secret at a wider scope that a narrower
// one of the same name hides from an application.
type ShadowedSecretResponseModel struct {
	ID      uuid.UUID `json:"id"`
	Scope   string    `json:"scope" doc:"organization or application_group"`
	Backend string    `json:"backend" doc:"Name of the backend holding the value"`
}

// SecretEntryUseResponseModel is one secret entry of a target variable: the
// target variable, the entry's position among its entries, and the deploy
// targets it applies to.
type SecretEntryUseResponseModel struct {
	TargetVariable string              `json:"target_variable"`
	Entry          int                 `json:"entry" doc:"Index of the entry among the target variable's entries"`
	Dimensions     map[string][]string `json:"dimensions" doc:"The dimension values the entry applies to; empty for the default entry"`
}

// UpdateSecretRequestModel represents the request to update a secret. Every
// field is optional; an omitted field is left as it is.
type UpdateSecretRequestModel struct {
	Description *string `json:"description,omitempty"`
	Value       *string `json:"value,omitempty" doc:"Replaces the stored value. Omit to leave it unchanged."`
	// See CreateSecretRequestModel.Binding.
	Binding map[string][]string `json:"binding,omitempty" deprecated:"true" doc:"Removed. Secrets no longer have a dimension binding; choose a secret per deploy target with a target variable's secret entries instead. Omit this field. A binding that applies to every target (empty, or [\"*\"] for each dimension it names) is ignored; any other is refused."`
	// The wire name stays backend_key while the concept is called a secret
	// path everywhere a person reads it; renaming the field is its own change.
	BackendKey *string `json:"backend_key,omitempty" doc:"Repoints the secret at a different path in its backend, in that backend type's own syntax. Only for a registered secret: a path Launchbay derives and owns cannot be moved. Omit to leave it unchanged."`
}

// PullJobSecretsRequestModel is what a satellite sends to fetch the values behind
// the placeholder tokens in one of its jobs. The job token is the credential:
// it was issued for exactly this job and is refused once the job has ended.
type PullJobSecretsRequestModel struct {
	JobToken uuid.UUID `json:"job_token" doc:"The token carried in the job message"`
	Tokens   []string  `json:"tokens" minItems:"1" doc:"Placeholder tokens to fetch values for; each must belong to this job"`
}

// PullJobSecretsResponseModel carries values to the satellite. This is the one
// response in the API that contains secret values, and it is never logged.
type PullJobSecretsResponseModel struct {
	Values map[string]string `json:"values" doc:"Placeholder token to value"`
}

// SecretReferencedByResponseModel is one application that uses a secret:
// through its target variables' secret entries, directly in its step
// sequence, or both. It is where the secret is used.
//
// Only applications the secret resolves for are listed: one that sees a
// narrower secret of the same name uses that one instead. It is a warning,
// not a veto: deleting a secret always succeeds, and this is what a user gets
// to look at first.
type SecretReferencedByResponseModel struct {
	ApplicationID         uuid.UUID                     `json:"application_id"`
	ApplicationName       string                        `json:"application_name"`
	ApplicationGroupID    uuid.UUID                     `json:"application_group_id"`
	ApplicationGroupName  string                        `json:"application_group_name"`
	Paths                 []string                      `json:"paths" doc:"Where in the step sequence the name is referenced directly, as {{ secrets.NAME }}"`
	TargetVariableEntries []SecretEntryUseResponseModel `json:"target_variable_entries" doc:"The application's target variable entries naming the secret"`
}
