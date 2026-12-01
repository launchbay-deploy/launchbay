package dto

import (
	"time"

	"github.com/google/uuid"
)

// Rollout modes: how a rollout goes through its deploy targets.
const (
	RolloutModeAllAtOnce  = "all_at_once"
	RolloutModeOneAtATime = "one_at_a_time"
)

// What a rollout does when a deploy target's deploy does not succeed.
const (
	RolloutOnFailureStop     = "stop"
	RolloutOnFailureContinue = "continue"
)

// Rollout statuses.
const (
	RolloutStatusRunning   = "running"
	RolloutStatusStopping  = "stopping"
	RolloutStatusStopped   = "stopped"
	RolloutStatusSucceeded = "succeeded"
	RolloutStatusFailed    = "failed"
)

// What has become of one of a rollout's deploy targets.
const (
	// RolloutTargetWaiting: its turn has not come.
	RolloutTargetWaiting = "waiting"
	// RolloutTargetStarted: its deploy was created; the deploy's own status
	// says the rest.
	RolloutTargetStarted = "started"
	// RolloutTargetRefused: its deploy was refused when its turn came.
	RolloutTargetRefused = "refused"
	// RolloutTargetNotReached: the rollout ended before its turn came.
	RolloutTargetNotReached = "not_reached"
)

// CreateRolloutRequestModel is the request to roll one version out to
// several deploy targets.
type CreateRolloutRequestModel struct {
	VersionID uuid.UUID                `json:"version_id" doc:"Version ID to deploy"`
	Targets   []map[string]string      `json:"targets" minItems:"2" doc:"The deploy targets, in the order the rollout takes them. Each names a value for every dimension that applies to it, a rotating dimension included: a rollout never picks a value. The order is not checked against anything; read the dimension group for its declared order. No target twice." example:"[{\"environment\":\"dev\"},{\"environment\":\"prod\"}]"`
	Mode      string                   `json:"mode" enum:"all_at_once,one_at_a_time" doc:"How the rollout goes through its targets. one_at_a_time creates each target's deploy only when the deploy before it has finished. all_at_once creates every deploy straight away, in order, and they run alongside each other."`
	OnFailure string                   `json:"on_failure,omitempty" enum:"stop,continue" doc:"What the rollout does when a target's deploy fails, is cancelled or is refused when its turn comes. stop ends the rollout there, as failed, leaving the later targets alone; it is what one_at_a_time gets when this is left out. continue goes on to the next; it is the only choice for all_at_once, and what that gets when this is left out."`
	Force     *DeployForceRequestModel `json:"force,omitempty" doc:"Force every deploy of the rollout past the deployment requirements that refuse it, on an application that allows forced deploys. Nothing else is set aside. A deploy is marked forced only when a requirement was set aside for it."`
}

// RolloutReferenceResponseModel names the rollout a deploy was made by.
type RolloutReferenceResponseModel struct {
	ID uuid.UUID `json:"id"`
}

// RolloutListResponseModel is a rollout in list views.
type RolloutListResponseModel struct {
	ID           uuid.UUID                           `json:"id"`
	VersionID    uuid.UUID                           `json:"version_id"`
	Version      string                              `json:"version"`
	Mode         string                              `json:"mode" enum:"all_at_once,one_at_a_time" doc:"How the rollout goes through its deploy targets"`
	OnFailure    string                              `json:"on_failure" enum:"stop,continue" doc:"What the rollout does when a deploy target's deploy does not succeed"`
	Status       string                              `json:"status" enum:"running,stopping,stopped,succeeded,failed" doc:"running while it has deploy targets to deal with. stopping once told to stop, while the deploy under way finishes. Then succeeded when every deploy target's deploy succeeded, stopped when it was stopped with deploy targets left, failed otherwise."`
	CreatedAt    time.Time                           `json:"created_at"`
	Finished     *time.Time                          `json:"finished,omitempty"`
	CreatedBy    *DeployCreatedByModel               `json:"created_by,omitempty" doc:"User who created the rollout (null for a rollout created with an API key)"`
	ConnectedApp *ConnectedAppReferenceResponseModel `json:"connected_app,omitempty" doc:"Connected app the user created the rollout through, such as Claude"`
	TargetCount  int                                 `json:"target_count" doc:"How many deploy targets the rollout names"`
	EndedReason  string                              `json:"ended_reason,omitempty" doc:"Why a rollout that did not succeed ended"`
	StoppedBy    string                              `json:"stopped_by,omitempty" doc:"Who told the rollout to stop: the user's username, or the API key's prefix"`
}

// RolloutDetailResponseModel is a rollout with its deploy targets.
type RolloutDetailResponseModel struct {
	ID           uuid.UUID                           `json:"id"`
	VersionID    uuid.UUID                           `json:"version_id"`
	Version      string                              `json:"version"`
	Mode         string                              `json:"mode" enum:"all_at_once,one_at_a_time" doc:"How the rollout goes through its deploy targets"`
	OnFailure    string                              `json:"on_failure" enum:"stop,continue" doc:"What the rollout does when a deploy target's deploy does not succeed"`
	Status       string                              `json:"status" enum:"running,stopping,stopped,succeeded,failed" doc:"running while it has deploy targets to deal with. stopping once told to stop, while the deploy under way finishes. Then succeeded when every deploy target's deploy succeeded, stopped when it was stopped with deploy targets left, failed otherwise."`
	CreatedAt    time.Time                           `json:"created_at"`
	Finished     *time.Time                          `json:"finished,omitempty"`
	CreatedBy    *DeployCreatedByModel               `json:"created_by,omitempty" doc:"User who created the rollout (null for a rollout created with an API key)"`
	ConnectedApp *ConnectedAppReferenceResponseModel `json:"connected_app,omitempty" doc:"Connected app the user created the rollout through, such as Claude"`
	TargetCount  int                                 `json:"target_count" doc:"How many deploy targets the rollout names"`
	EndedReason  string                              `json:"ended_reason,omitempty" doc:"Why a rollout that did not succeed ended"`
	StoppedBy    string                              `json:"stopped_by,omitempty" doc:"Who told the rollout to stop: the user's username, or the API key's prefix"`
	ForceReason  string                              `json:"force_reason,omitempty" doc:"The reason every deploy of the rollout is forced with, when the rollout forces"`
	Targets      []RolloutTargetResponseModel        `json:"targets" doc:"The rollout's deploy targets, in its order, and what has become of each"`
}

// RolloutTargetResponseModel is one of a rollout's deploy targets.
type RolloutTargetResponseModel struct {
	Targets       map[string]string         `json:"targets" doc:"The deploy target"`
	State         string                    `json:"state" enum:"waiting,started,refused,not_reached" doc:"waiting: its turn has not come. started: its deploy was created, and deploy says how that is going. refused: its deploy was refused when its turn came, for refused_reason. not_reached: the rollout ended before its turn."`
	Deploy        *RolloutTargetDeployModel `json:"deploy,omitempty" doc:"The deploy the rollout created for this target"`
	RefusedReason string                    `json:"refused_reason,omitempty"`
}

// RolloutTargetDeployModel is the deploy a rollout created for a deploy target.
type RolloutTargetDeployModel struct {
	ID     uuid.UUID    `json:"id"`
	Status DeployStatus `json:"status" enum:"pending,accepted,running,success,failure,cancelling,cancelled"`
}
