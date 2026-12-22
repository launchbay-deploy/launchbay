package dto

import (
	"time"

	"github.com/google/uuid"
)

// ApplicationListResponseModel represents the public-facing application data in list views
type ApplicationListResponseModel struct {
	ETag             string    `json:"etag" doc:"The ETag of the application's settings, as GET on it returns in its ETag header without the quotes; send it as If-Match to update or delete it"`
	ID               uuid.UUID `json:"id"`
	Name             string    `json:"name"`
	DimensionGroupID uuid.UUID `json:"dimension_group_id"`
}

// CurrentDeployedVersion represents a currently deployed version for a specific dimension combination
type CurrentDeployedVersion struct {
	Version    string            `json:"version" doc:"Version string (e.g., '1.0.0')"`
	VersionID  uuid.UUID         `json:"version_id" doc:"Version ID"`
	DeployID   uuid.UUID         `json:"deploy_id" doc:"Deploy ID that made this version current"`
	Status     string            `json:"status" doc:"Deploy status"`
	UpdatedAt  time.Time         `json:"updated_at" doc:"When this version became current"`
	Dimensions map[string]string `json:"dimensions" doc:"Dimension values (e.g., {'env': 'prod', 'region': 'us'})"`
}

// LatestVersion is an application's newest version.
//
// Which version that is depends on whether the application compares versions
// by semver or by when they were created, so it cannot be read off a list
// ordered by creation date. The API answers it rather than leaving every
// client to guess.
type LatestVersion struct {
	Version   string    `json:"version"`
	VersionID uuid.UUID `json:"version_id"`
}

// AvailableUpgrade represents a newer version available for specific dimension combinations
type AvailableUpgrade struct {
	Version               string              `json:"version" doc:"Version string (e.g., '1.0.1')"`
	VersionID             uuid.UUID           `json:"version_id" doc:"Version ID"`
	DimensionCombinations []map[string]string `json:"dimension_combinations" doc:"Dimension combinations where this version can be deployed"`
}

// LockedTarget is a deploy target a rollout has locked: the rollout has yet
// to deploy to it or is deploying to it now, and nothing else can deploy to
// it until that rollout has finished with it, or has stopped or ended.
type LockedTarget struct {
	Targets   map[string]string `json:"targets" doc:"The deploy target"`
	RolloutID uuid.UUID         `json:"rollout_id" doc:"The rollout that has it locked"`
}

// CurrentlyExecutingDeploy represents a deploy that is currently running
type CurrentlyExecutingDeploy struct {
	DeployID    uuid.UUID         `json:"deploy_id" doc:"Deploy ID"`
	VersionID   uuid.UUID         `json:"version_id" doc:"Version ID being deployed"`
	Version     string            `json:"version" doc:"Version string (e.g., '1.0.1')"`
	Status      string            `json:"status" doc:"Deploy status (pending, running)"`
	Dimensions  map[string]string `json:"dimensions" doc:"Target dimension values"`
	CurrentHook string            `json:"current_hook,omitempty" doc:"Currently executing hook (pre, execute, post)"`
	CurrentStep int               `json:"current_step,omitempty" doc:"Current step index within the hook"`
	StartedAt   time.Time         `json:"started_at" doc:"When the deploy started"`
}

// ApplicationDetailResponseModel represents the public-facing application data in detail views
type ApplicationDetailResponseModel struct {
	ID                      uuid.UUID                       `json:"id"`
	Name                    string                          `json:"name"`
	DimensionGroupID        uuid.UUID                       `json:"dimension_group_id"`
	VersionRequirements     *VersionRequirements            `json:"version_requirements,omitempty" doc:"Requirements for version creation (version type and metadata requirements). A semver version type also makes the application order its versions by semver; without one they are ordered by creation."`
	DeploymentRequirements  *DeploymentRequirements         `json:"deployment_requirements,omitempty" doc:"Requirements for deploying versions to dimension combinations"`
	AllowForcedDeploys      bool                            `json:"allow_forced_deploys" doc:"Whether a deploy may be forced past the deployment requirements, with a reason"`
	ShadingKey              string                          `json:"shading_key,omitempty" doc:"The version metadata key the release tree shades versions by, one of the keys the version requirements declare; absent for no shading"`
	LinkageKey              string                          `json:"linkage_key,omitempty" doc:"The version metadata key whose equal values mark two versions as the same build, which the release tree links: one of the keys the version requirements declare; absent for no linkage"`
	InfoURLKey              string                          `json:"info_url_key,omitempty" doc:"The version metadata key whose value, an http or https address, has more about a version, such as its pull request or build; absent for none"`
	StepSequenceDefinition  map[string]interface{}          `json:"step_sequence_definition,omitempty"`
	CurrentDeployedVersions []CurrentDeployedVersion        `json:"current_deployed_versions,omitempty" doc:"Currently deployed versions for each dimension combination"`
	AvailableUpgrades       []AvailableUpgrade              `json:"available_upgrades,omitempty" doc:"Newer versions available for deployment to specific dimension combinations"`
	LatestVersion           *LatestVersion                  `json:"latest_version,omitempty" doc:"The application's newest version, by its own ordering rule"`
	CurrentlyExecuting      []CurrentlyExecutingDeploy      `json:"currently_executing,omitempty" doc:"Deployments currently in progress (pending or running)"`
	LockedTargets           []LockedTarget                  `json:"locked_targets,omitempty" doc:"Deploy targets a rollout has locked: it has yet to deploy to them, or is deploying to them now, and until it has finished with them, or has been stopped or ended, nothing else can"`
	DeployFreezes           []DeployFreezeListResponseModel `json:"deploy_freezes,omitempty" doc:"The application's deploy freezes, oldest first. Nothing can be deployed to a deploy target one of them covers, forced or not, until it is lifted"`
}

// CreateApplicationRequestModel represents the request to create a new application
type CreateApplicationRequestModel struct {
	Name                   string                  `json:"name" minLength:"1" doc:"Application name, unique within its application group ignoring case. Leading and trailing whitespace is removed." example:"my-api"`
	DimensionGroupID       uuid.UUID               `json:"dimension_group_id" doc:"Dimension Group ID"`
	VersionRequirements    *VersionRequirements    `json:"version_requirements,omitempty" doc:"Requirements for version creation (version type and metadata requirements)"`
	DeploymentRequirements *DeploymentRequirements `json:"deployment_requirements,omitempty" doc:"Requirements for deploying versions to dimension combinations"`
	AllowForcedDeploys     *bool                   `json:"allow_forced_deploys,omitempty" doc:"Whether a deploy may be forced past the deployment requirements, with a reason. Off by default; omit to keep the current setting."`
	ShadingKey             *string                 `json:"shading_key,omitempty" doc:"The version metadata key the release tree shades versions by: one of the keys version_requirements declares, optional ones included. Omit or send an empty string for no shading." example:"db"`
	LinkageKey             *string                 `json:"linkage_key,omitempty" doc:"The version metadata key whose equal values mark two versions as the same build, such as the commit they were built from, which the release tree links: one of the keys version_requirements declares, optional ones included. Omit or send an empty string for no linkage." example:"git_commit"`
	InfoURLKey             *string                 `json:"info_url_key,omitempty" doc:"The version metadata key whose value, an http or https address, has more about a version, such as its pull request or build. Free text: it need not be a key the version requirements declare. Omit or send an empty string for none." example:"pr_url"`
}

// UpdateApplicationRequestModel represents the request to update an application
type UpdateApplicationRequestModel struct {
	Name                   *string                 `json:"name,omitempty" doc:"New name, unique within the application group ignoring case. Leading and trailing whitespace is removed; an empty name is rejected. Omit to keep the current name."`
	VersionRequirements    *VersionRequirements    `json:"version_requirements,omitempty" doc:"Requirements for version creation (version type and metadata requirements)"`
	DeploymentRequirements *DeploymentRequirements `json:"deployment_requirements,omitempty" doc:"Requirements for deploying versions to dimension combinations"`
	AllowForcedDeploys     *bool                   `json:"allow_forced_deploys,omitempty" doc:"Whether a deploy may be forced past the deployment requirements, with a reason. Off by default; omit to keep the current setting."`
	ShadingKey             *string                 `json:"shading_key,omitempty" doc:"The version metadata key the release tree shades versions by: one of the keys the version requirements declare, optional ones included. An empty string turns shading off; omit to keep the current setting. Version requirements that stop declaring the shading key are refused unless this changes it in the same request." example:"db"`
	LinkageKey             *string                 `json:"linkage_key,omitempty" doc:"The version metadata key whose equal values mark two versions as the same build, such as the commit they were built from, which the release tree links: one of the keys the version requirements declare, optional ones included. An empty string turns linkage off; omit to keep the current setting. Version requirements that stop declaring the linkage key are refused unless this changes it in the same request." example:"git_commit"`
	InfoURLKey             *string                 `json:"info_url_key,omitempty" doc:"The version metadata key whose value, an http or https address, has more about a version, such as its pull request or build. Free text: it need not be a key the version requirements declare. An empty string turns it off; omit to keep the current setting." example:"pr_url"`
}

// StepSequenceDefinition represents the complete step sequence structure
type StepSequenceDefinition struct {
	Type string           `json:"type" doc:"Type identifier, must be 'StepSequence/v1'" example:"StepSequence/v1"`
	Name string           `json:"name" doc:"Name of the step sequence" example:"my-deployment"`
	Spec StepSequenceSpec `json:"spec" doc:"Specification of the step sequence"`
}

// StepSequenceSpec represents the spec section of a step sequence
type StepSequenceSpec struct {
	Deploy   *DeployOperation   `json:"deploy,omitempty" doc:"Deploy operation specification"`
	Undeploy *UndeployOperation `json:"undeploy,omitempty" doc:"Undeploy operation specification"`
}

// DeployOperation represents the deploy operation
type DeployOperation struct {
	Inputs    []DeployInput       `json:"inputs,omitempty" doc:"Input parameters for the deploy operation"`
	Artifacts []ArtifactReference `json:"artifacts,omitempty" doc:"Artifacts to make available during deploy"`
	Hooks     DeployHooks         `json:"hooks,omitempty" doc:"Hooks for different deploy phases"`
}

// UndeployOperation represents the undeploy operation
type UndeployOperation struct {
	Hooks UndeployHooks `json:"hooks,omitempty" doc:"Hooks for different undeploy phases"`
}

// DeployInput represents an input parameter for deploy operations
type DeployInput struct {
	Name     string      `json:"name" doc:"Input parameter name"`
	Type     string      `json:"type" doc:"Input type: string, bool, or number" enum:"string,bool,number"`
	Default  interface{} `json:"default,omitempty" doc:"Default value for the input"`
	Prompt   bool        `json:"prompt,omitempty" doc:"If true, can be set on the deploy itself"`
	Required bool        `json:"required,omitempty" doc:"If true, the value is required"`
}

// ArtifactReference represents a reference to an artifact that should be available during deploy
type ArtifactReference struct {
	Name string `json:"name" doc:"Artifact name" example:"my-app.jar"`
}

// DeployHooks represents hooks for deploy phases
type DeployHooks struct {
	Pre       *Hook `json:"pre,omitempty" doc:"Pre-deploy hook"`
	Execute   *Hook `json:"execute,omitempty" doc:"Execute hook"`
	Post      *Hook `json:"post,omitempty" doc:"Post-deploy hook"`
	OnFailure *Hook `json:"onFailure,omitempty" doc:"On-failure hook"`
}

// UndeployHooks represents hooks for undeploy phases
type UndeployHooks struct {
	Execute *Hook `json:"execute,omitempty" doc:"Execute hook"`
}

// Hook represents a collection of steps
type Hook struct {
	Steps []Step `json:"steps" doc:"Steps to execute in this hook"`
}

// Step represents a single step in a hook
type Step struct {
	Name string                 `json:"name" doc:"Step name"`
	Type string                 `json:"type" doc:"Step type identifier (e.g., 'stdlib.log', 'stdlib.wait')"`
	If   string                 `json:"if,omitempty" doc:"Optional condition to run the step"`
	Spec map[string]interface{} `json:"spec" doc:"Step-specific specification"`
}

// UpdateStepSequenceDefinitionRequestModel represents the request to update the step sequence definition
type UpdateStepSequenceDefinitionRequestModel struct {
	StepSequenceDefinition map[string]interface{} `json:"step_sequence_definition" doc:"Step sequence definition"`
}

// StepSequenceDefinitionDetailResponseModel is an application's step sequence
// on its own, as read before changing it.
type StepSequenceDefinitionDetailResponseModel struct {
	StepSequenceDefinition map[string]interface{} `json:"step_sequence_definition" doc:"Step sequence definition, null when the application has none yet"`
}
