package dto

import (
	"time"

	"github.com/google/uuid"
)

// DeployStatus represents the status of a deploy
type DeployStatus string

const (
	DeployStatusPending    DeployStatus = "pending"
	DeployStatusAccepted   DeployStatus = "accepted"
	DeployStatusRunning    DeployStatus = "running"
	DeployStatusSuccess    DeployStatus = "success"
	DeployStatusFailure    DeployStatus = "failure"
	DeployStatusCancelling DeployStatus = "cancelling"
	DeployStatusCancelled  DeployStatus = "cancelled"
)

// HookStatus represents the status of a deploy hook
type HookStatus string

const (
	HookStatusPending HookStatus = "pending"
	HookStatusRunning HookStatus = "running"
	HookStatusSuccess HookStatus = "success"
	HookStatusFailure HookStatus = "failure"
	HookStatusSkipped HookStatus = "skipped"
)

// DeployCreatedByModel represents the user who created a deploy
type DeployCreatedByModel struct {
	ID       uuid.UUID `json:"id"`
	Username string    `json:"username"`
	Name     string    `json:"name"`
}

// DeployListResponseModel represents the public-facing deploy data in list views
type DeployListResponseModel struct {
	ID           uuid.UUID                           `json:"id"`
	VersionID    uuid.UUID                           `json:"version_id"`
	Version      string                              `json:"version"`
	Status       DeployStatus                        `json:"status" enum:"pending,accepted,running,success,failure,cancelling,cancelled" doc:"Current status of the deploy"`
	Targets      map[string]string                   `json:"targets"`
	Started      time.Time                           `json:"started"`
	Finished     *time.Time                          `json:"finished,omitempty"`
	CreatedBy    *DeployCreatedByModel               `json:"created_by,omitempty" doc:"User who initiated the deploy (null for API key deploys)"`
	ConnectedApp *ConnectedAppReferenceResponseModel `json:"connected_app,omitempty" doc:"Connected app the user started the deploy through, such as Claude (null for deploys made in the UI, the API or with an API key)"`
	Forced       *DeployForcedModel                  `json:"forced,omitempty" doc:"Set when the deploy was forced past its deployment requirements"`
	Rollout      *RolloutReferenceResponseModel      `json:"rollout,omitempty" doc:"The rollout that made the deploy (null for a deploy made on its own)"`
}

// DeployDetailResponseModel represents the public-facing deploy data in detail views
type DeployDetailResponseModel struct {
	ID        uuid.UUID         `json:"id"`
	VersionID uuid.UUID         `json:"version_id"`
	Version   string            `json:"version"`
	Status    DeployStatus      `json:"status" enum:"pending,accepted,running,success,failure,cancelling,cancelled" doc:"Current status of the deploy"`
	Targets   map[string]string `json:"targets"`
	Variables map[string]any    `json:"variables,omitempty" doc:"The template variables the deploy's steps render with, by namespace: target (dimension values), version (name, metadata, artifacts), deploy (previous_version, deployed_by) and vars (target variables). A deploy created before template variables were namespaced holds the flat variables it was created with. A secret-valued target variable is left out of vars; target_variables shows the secret it was pinned to."`
	// TargetVariables are the application's target variables as resolved for
	// the deploy target when the deploy was created: the values its steps read
	// as {{ vars.NAME }}, or for a secret-valued one the secret it was pinned
	// to. A variable with no value for the target is absent.
	TargetVariables map[string]TargetVariableValueResponseModel `json:"target_variables" doc:"Target variables the deploy runs with, by name, resolved for its deploy target when the deploy was created: a literal value, or for a secret-valued target variable the secret it was pinned to. A target variable with no value for the deploy target is absent."`
	Started         time.Time                                   `json:"started"`
	Finished        *time.Time                                  `json:"finished,omitempty"`
	HookStatuses    map[string]HookStatus                       `json:"hookStatuses,omitempty" doc:"Status of each hook (pre, execute, post, onFailure)"`
	CreatedBy       *DeployCreatedByModel                       `json:"created_by,omitempty" doc:"User who initiated the deploy (null for API key deploys)"`
	ConnectedApp    *ConnectedAppReferenceResponseModel         `json:"connected_app,omitempty" doc:"Connected app the user started the deploy through, such as Claude (null for deploys made in the UI, the API or with an API key)"`
	Forced          *DeployForcedModel                          `json:"forced,omitempty" doc:"Set when the deploy was forced past its deployment requirements"`
	Rollout         *RolloutReferenceResponseModel              `json:"rollout,omitempty" doc:"The rollout that made the deploy (null for a deploy made on its own)"`
	// SecretReferences are the secrets the step sequence referenced, resolved
	// when the deploy was created. Names and where each came from; never a
	// value or a backend key.
	SecretReferences []DeploySecretReferenceResponseModel `json:"secret_references,omitempty" doc:"Secrets referenced by the step sequence and where each resolved from"`
	// Steps are the individual steps of the deploy, in execution order. Empty
	// until the deploy has been initialised and its step sequence expanded.
	Steps []DeployStepResponseModel `json:"steps,omitempty" doc:"The deploy's steps in execution order"`
}

// DeployStepResponseModel is one step of a deploy.
//
// Deliberately without the step's output or its configuration: output can be
// megabytes and is served by the log stream, and the configuration can hold
// rendered secret placeholders. What is here is what a progress view needs -
// what the step is, where it got to, and how long it took.
type DeployStepResponseModel struct {
	ID           uuid.UUID  `json:"id"`
	Hook         string     `json:"hook" enum:"pre,execute,post,onFailure" doc:"Hook this step belongs to"`
	StepIndex    int        `json:"step_index" doc:"Order within the hook"`
	StepName     string     `json:"step_name,omitempty" doc:"Name given to the step in the step sequence"`
	StepType     string     `json:"step_type" doc:"Step type, such as ExecuteGithubActionsV1"`
	Status       string     `json:"status" enum:"pending,running,success,failure,skipped" doc:"Current status of the step"`
	StartedAt    *time.Time `json:"started_at,omitempty"`
	CompletedAt  *time.Time `json:"completed_at,omitempty"`
	ErrorMessage string     `json:"error_message,omitempty" doc:"Why the step failed, when it did"`
}

// DeploySecretReferenceResponseModel is one secret a deploy resolved: the name written
// in the step sequence, the scope whose secret won, and the backend holding it.
type DeploySecretReferenceResponseModel struct {
	Name           string `json:"name"`
	Scope          string `json:"scope" doc:"organization, application_group or application"`
	Backend        string `json:"backend"`
	TargetVariable string `json:"target_variable,omitempty" doc:"The secret-valued target variable the secret was pinned for. Absent for a secret the step sequence references directly as {{ secrets.NAME }}."`
}

// CreateDeployRequestModel represents the request to create a new deploy
type CreateDeployRequestModel struct {
	VersionID uuid.UUID                `json:"version_id" doc:"Version ID to deploy"`
	Targets   map[string]string        `json:"targets" doc:"Deployment target key-value pairs" example:"{\"environment\":\"prod\",\"region\":\"us\"}"`
	Force     *DeployForceRequestModel `json:"force,omitempty" doc:"Force the deploy past every deployment requirement that refuses it, on an application that allows forced deploys. Nothing else is set aside. The deploy is marked forced only when a requirement was set aside."`
}

// DeployForceRequestModel forces a deploy past its deployment requirements
type DeployForceRequestModel struct {
	Reason string `json:"reason" minLength:"1" doc:"Why the deploy is forced; recorded with it" example:"prod is down and 2.1.0-rc1 has the fix"`
}

// DeployForcedModel says a deploy was forced past its deployment
// requirements: who forced it, why, and which deployment rules it broke
type DeployForcedModel struct {
	Reason          string   `json:"reason" doc:"Why the deploy was forced"`
	DeploymentRules []string `json:"deployment_rules" doc:"Names of the deployment rules the deploy broke"`
	ForcedBy        string   `json:"forced_by" doc:"Who forced it: the user's username, or the API key's prefix"`
}

// UpdateDeployRequestModel represents the request to update a deploy
type UpdateDeployRequestModel struct {
	Status   string     `json:"status,omitempty"`
	Finished *time.Time `json:"finished,omitempty"`
}

// ValidationError represents a specific validation error for a target attribute
type ValidationError struct {
	Attribute     string   `json:"attribute" doc:"The attribute that has an error"`
	ProvidedValue string   `json:"provided_value,omitempty" doc:"The value that was provided (if any)"`
	Error         string   `json:"error" doc:"Description of the error"`
	ValidValues   []string `json:"valid_values,omitempty" doc:"List of valid values for this attribute"`
}

// DeployPreflightResponseModel represents the preflight validation response
type DeployPreflightResponseModel struct {
	Valid              bool              `json:"valid" doc:"Whether the targets are valid"`
	Targets            map[string]string `json:"targets" doc:"The targets that were validated"`
	ValidationMessage  string            `json:"validation_message,omitempty" doc:"Message explaining validation result"`
	MatchedCombination map[string]string `json:"matched_combination,omitempty" doc:"The valid combination that was matched, if any"`
	Errors             []ValidationError `json:"errors,omitempty" doc:"List of validation errors (if invalid)"`
	// What the deployment requirements say, and what a force would do about it.
	Refusals           []DeploymentRefusal `json:"refusals,omitempty" doc:"Every deployment requirement refusing the version for the target"`
	AllowForcedDeploys bool                `json:"allow_forced_deploys" doc:"Whether the application allows forcing a deploy past its deployment requirements"`
	WouldBeForced      bool                `json:"would_be_forced,omitempty" doc:"Whether the force in the request would set refusals aside, so the deploy would be marked forced"`
}

// CancelDeployRequestModel represents the request to cancel a deploy
type CancelDeployRequestModel struct {
	Mode string `json:"mode" enum:"soft,hard" doc:"Cancel mode: 'soft' waits for current step to complete, 'hard' immediately cancels all jobs"`
}
