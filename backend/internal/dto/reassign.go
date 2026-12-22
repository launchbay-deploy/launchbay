package dto

import (
	"time"

	"github.com/google/uuid"
)

// ReassignDimensionGroupRequestModel points an application at a different
// dimension group.
type ReassignDimensionGroupRequestModel struct {
	DimensionGroupID uuid.UUID `json:"dimension_group_id" doc:"The dimension group the application should use"`
}

// ReassignDimensionGroupPreviewResponseModel is what reassigning an
// application to a dimension group would strand. Reassigning changes nothing
// but the pointer, so everything here stays as it is and becomes an invalid
// combination, or a rule or target variable entry that no longer matches
// anything. Secrets do not depend on dimensions, so none are listed.
type ReassignDimensionGroupPreviewResponseModel struct {
	DimensionGroupID uuid.UUID `json:"dimension_group_id" doc:"The dimension group this preview is for"`
	Unchanged        bool      `json:"unchanged" doc:"True when the application already uses this dimension group, so reassigning would do nothing"`

	InvalidDeployCount  int                   `json:"invalid_deploy_count" doc:"How many deploys would be to a deploy target the new group does not permit, and are not already"`
	InvalidCombinations []map[string]string   `json:"invalid_combinations" doc:"The distinct deploy targets those deploys were made against"`
	InvalidLiveVersions []ReassignLiveVersion `json:"invalid_live_versions" doc:"Deploy targets with a live version that would become invalid combinations"`

	DeploymentRules []ReassignStrandedRule           `json:"deployment_rules" doc:"Deployment requirement rules naming a dimension or value the new group does not declare"`
	DeployFreezes   []ReassignStrandedFreeze         `json:"deploy_freezes" doc:"Deploy freezes naming a dimension or value the new group does not declare, which stop freezing what they name there"`
	TargetVariables []ReassignStrandedTargetVariable `json:"target_variables" doc:"Target variable entries naming a dimension or value the new group does not declare"`

	StepSequenceReferences []ReassignStrandedReference `json:"step_sequence_references" doc:"Reads in the step sequence of a dimension the new group does not declare; a deploy is refused until they are changed"`

	BlockingDeploys []ReassignBlockingDeploy `json:"blocking_deploys" doc:"Deploys that have not finished; reassigning is refused while there are any"`
}

// ReassignLiveVersion is a deploy target with a live version that the new
// group would not permit.
type ReassignLiveVersion struct {
	Dimensions map[string]string `json:"dimensions"`
	Version    string            `json:"version"`
}

// ReassignStrandedRule is a deployment requirement rule that names something
// the new group does not declare.
type ReassignStrandedRule struct {
	Index  int    `json:"index" doc:"Position of the rule in the application's deployment requirements"`
	Name   string `json:"name,omitempty"`
	Reason string `json:"reason"`
}

// ReassignStrandedFreeze is a deploy freeze that names something the new
// group does not declare.
type ReassignStrandedFreeze struct {
	ID           uuid.UUID `json:"id"`
	FreezeReason string    `json:"freeze_reason" doc:"The reason the freeze was created with"`
	Reason       string    `json:"reason"`
}

// ReassignStrandedTargetVariable is a target variable entry that names
// something the new group does not declare.
type ReassignStrandedTargetVariable struct {
	Name   string  `json:"name" doc:"The target variable"`
	Entry  int     `json:"entry" doc:"1-based position of the entry in the target variable"`
	Secret *string `json:"secret,omitempty" doc:"The name of the secret a secret entry names. Absent for a literal entry, whose value is not given."`
	Reason string  `json:"reason"`
}

// ReassignStrandedReference is a read of target.<dimension> in the step
// sequence that the new group would leave undefined.
type ReassignStrandedReference struct {
	Reference string `json:"reference" doc:"The template variable read, such as target.provider"`
	Location  string `json:"location" doc:"The step it is read in, and where in the step sequence"`
	Reason    string `json:"reason"`
}

// ReassignBlockingDeploy is a deploy that has not finished.
type ReassignBlockingDeploy struct {
	DeployID   uuid.UUID         `json:"deploy_id"`
	Version    string            `json:"version"`
	Status     string            `json:"status"`
	Dimensions map[string]string `json:"dimensions"`
	StartedAt  time.Time         `json:"started_at"`
}
