package mcpserver

import (
	"context"
	"fmt"
	"strings"

	"launchbay/internal/dto"
	"launchbay/internal/service"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type createRolloutInput struct {
	Application   string                       `json:"application" jsonschema:"The application: its ID from list_applications, or its exact name"`
	Version       string                       `json:"version" jsonschema:"The version to roll out: its version string (such as 1.4.0) or its ID, from get_application"`
	DeployTargets []map[string]string          `json:"deploy_targets" jsonschema:"The deploy targets, at least two, in the order the rollout takes them. Each gives a value for every dimension that applies to it, a rotating dimension included: a rollout never picks a value. launchbay follows the order as given and checks it against nothing, so put them in the order the user asked for, or the order get_dimension_group declares the values in (such as dev before prod)"`
	Mode          string                       `json:"mode" jsonschema:"How the rollout goes through its deploy targets. one_at_a_time creates each deploy target's deploy only when the deploy before it has finished, so a version that breaks an early target never reaches a later one; prefer it unless the user asks for everything at once. all_at_once creates every deploy straight away, in order, and they run alongside each other"`
	OnFailure     string                       `json:"on_failure,omitempty" jsonschema:"What the rollout does when a deploy target's deploy fails, is cancelled or is refused when its turn comes. stop ends the rollout there, as failed, and leaves the later deploy targets alone; it is what one_at_a_time gets when this is left out. continue goes on to the next; it is the only choice for all_at_once, and what that gets when this is left out"`
	Force         *dto.DeployForceRequestModel `json:"force,omitempty" jsonschema:"Force every deploy of the rollout past the deployment requirements that refuse the version for its deploy target, with a reason that is recorded. Only on an application that allows forced deploys (get_application says), and only when the user asked for it"`
}

type rolloutTargetOutput struct {
	DeployTarget  map[string]string `json:"deploy_target"`
	State         string            `json:"state" jsonschema:"waiting: its turn has not come. started: its deploy was created; deploy_status says how that is going. refused: its deploy was refused when its turn came, for refused_reason. not_reached: the rollout ended before its turn"`
	DeployID      string            `json:"deploy_id,omitempty" jsonschema:"The deploy the rollout created for this deploy target; read it with get_deploy"`
	DeployStatus  string            `json:"deploy_status,omitempty"`
	RefusedReason string            `json:"refused_reason,omitempty"`
}

type rolloutOutput struct {
	ID            string                `json:"id"`
	Application   applicationSummary    `json:"application"`
	Version       string                `json:"version"`
	VersionID     string                `json:"version_id"`
	Mode          string                `json:"mode"`
	OnFailure     string                `json:"on_failure"`
	Status        string                `json:"status" jsonschema:"running while it has deploy targets to deal with. stopping once told to stop, while the deploy under way finishes. Then succeeded when every deploy target's deploy succeeded, stopped when it was stopped with deploy targets left, failed otherwise"`
	Created       string                `json:"created"`
	Finished      string                `json:"finished,omitempty"`
	StartedBy     string                `json:"started_by,omitempty"`
	ConnectedApp  *deployConnectedApp   `json:"connected_app,omitempty" jsonschema:"The connected app the rollout was created through"`
	EndedReason   string                `json:"ended_reason,omitempty" jsonschema:"Why a rollout that did not succeed ended"`
	StoppedBy     string                `json:"stopped_by,omitempty" jsonschema:"Who told the rollout to stop"`
	ForceReason   string                `json:"force_reason,omitempty"`
	TargetCount   int                   `json:"target_count"`
	DeployTargets []rolloutTargetOutput `json:"deploy_targets,omitempty" jsonschema:"The rollout's deploy targets, in its order, and what has become of each. Left out of list_rollouts; get_rollout has them"`
	Summary       string                `json:"summary,omitempty" jsonschema:"One line saying what happened and what to do next"`
}

func rolloutListOutput(ref *service.ApplicationRef, r dto.RolloutListResponseModel) rolloutOutput {
	out := rolloutOutput{
		ID:          r.ID.String(),
		Application: summarize(ref),
		Version:     r.Version,
		VersionID:   r.VersionID.String(),
		Mode:        r.Mode,
		OnFailure:   r.OnFailure,
		Status:      r.Status,
		Created:     formatTime(r.CreatedAt),
		Finished:    formatTimePtr(r.Finished),
		StartedBy:   startedBy(r.CreatedBy),
		EndedReason: r.EndedReason,
		StoppedBy:   r.StoppedBy,
		TargetCount: r.TargetCount,
	}
	if r.ConnectedApp != nil {
		out.ConnectedApp = &deployConnectedApp{ID: r.ConnectedApp.ID.String(), Name: r.ConnectedApp.Name}
	}
	return out
}

func rolloutDetailOutput(ref *service.ApplicationRef, r *dto.RolloutDetailResponseModel) rolloutOutput {
	out := rolloutListOutput(ref, dto.RolloutListResponseModel{
		ID: r.ID, VersionID: r.VersionID, Version: r.Version, Mode: r.Mode, OnFailure: r.OnFailure, Status: r.Status,
		CreatedAt: r.CreatedAt, Finished: r.Finished, CreatedBy: r.CreatedBy, ConnectedApp: r.ConnectedApp,
		TargetCount: r.TargetCount, EndedReason: r.EndedReason, StoppedBy: r.StoppedBy,
	})
	out.ForceReason = r.ForceReason
	out.DeployTargets = make([]rolloutTargetOutput, len(r.Targets))
	for i, target := range r.Targets {
		out.DeployTargets[i] = rolloutTargetOutput{
			DeployTarget:  target.Targets,
			State:         target.State,
			RefusedReason: target.RefusedReason,
		}
		if target.Deploy != nil {
			out.DeployTargets[i].DeployID = target.Deploy.ID.String()
			out.DeployTargets[i].DeployStatus = string(target.Deploy.Status)
		}
	}
	return out
}

func createRollout(deps Dependencies) mcp.ToolHandlerFor[createRolloutInput, rolloutOutput] {
	return func(ctx context.Context, req *mcp.CallToolRequest, in createRolloutInput) (*mcp.CallToolResult, rolloutOutput, error) {
		var out rolloutOutput
		ctx, principal, err := authorize(ctx, req, service.ScopeDeploy)
		if err != nil {
			return nil, out, err
		}
		org := principal.OrganizationID

		ref, err := deps.Applications.Resolve(ctx, org, in.Application)
		if err != nil {
			return nil, out, toolError(err)
		}
		versionID, err := resolveVersion(ctx, deps, org, ref, in.Version)
		if err != nil {
			return nil, out, err
		}

		// The same service call as POST .../rollouts: every deploy target is
		// checked there as creating its deploy would check it, so a rollout
		// through a grant gets no exemptions.
		created, err := deps.Rollouts.Create(ctx, org, ref.ApplicationGroupID, ref.ID,
			dto.CreateRolloutRequestModel{VersionID: versionID, Targets: in.DeployTargets, Mode: in.Mode, OnFailure: in.OnFailure, Force: in.Force},
			service.DeployOrigin{UserID: &principal.UserID, ConnectedAppID: &principal.ConnectedAppID})
		if err != nil {
			return nil, out, toolError(err)
		}

		out = rolloutDetailOutput(ref, created)
		targets := make([]string, len(out.DeployTargets))
		for i, target := range out.DeployTargets {
			targets[i] = formatTarget(target.DeployTarget)
		}
		out.Summary = fmt.Sprintf("Started rollout %s of %s %s to %d deploy targets, %s, in this order: %s. It is %s. Follow it with get_rollout, and each deploy with get_deploy.",
			out.ID, ref.Name, out.Version, len(targets), strings.ReplaceAll(out.Mode, "_", " "), strings.Join(targets, "; "), out.Status)
		if out.Mode == dto.RolloutModeOneAtATime {
			out.Summary += " Stop it with stop_rollout."
		}
		return nil, out, nil
	}
}

type getRolloutInput struct {
	Application string `json:"application" jsonschema:"The application the rollout is of: its ID from list_applications, or its exact name"`
	RolloutID   string `json:"rollout_id" jsonschema:"The rollout's ID, from create_rollout or list_rollouts"`
}

func getRollout(deps Dependencies) mcp.ToolHandlerFor[getRolloutInput, rolloutOutput] {
	return func(ctx context.Context, req *mcp.CallToolRequest, in getRolloutInput) (*mcp.CallToolResult, rolloutOutput, error) {
		var out rolloutOutput
		ctx, principal, err := authorize(ctx, req, service.ScopeRead)
		if err != nil {
			return nil, out, err
		}
		org := principal.OrganizationID

		ref, err := deps.Applications.Resolve(ctx, org, in.Application)
		if err != nil {
			return nil, out, toolError(err)
		}
		id, err := uuid.Parse(strings.TrimSpace(in.RolloutID))
		if err != nil {
			return nil, out, fmt.Errorf("rollout_id %q is not a rollout ID; find one with list_rollouts", in.RolloutID)
		}
		found, err := deps.Rollouts.GetByPublicID(ctx, id, org, ref.ApplicationGroupID, ref.ID)
		if err != nil {
			return nil, out, toolError(err)
		}
		return nil, rolloutDetailOutput(ref, found), nil
	}
}

func stopRollout(deps Dependencies) mcp.ToolHandlerFor[getRolloutInput, rolloutOutput] {
	return func(ctx context.Context, req *mcp.CallToolRequest, in getRolloutInput) (*mcp.CallToolResult, rolloutOutput, error) {
		var out rolloutOutput
		ctx, principal, err := authorize(ctx, req, service.ScopeDeploy)
		if err != nil {
			return nil, out, err
		}
		org := principal.OrganizationID

		ref, err := deps.Applications.Resolve(ctx, org, in.Application)
		if err != nil {
			return nil, out, toolError(err)
		}
		id, err := uuid.Parse(strings.TrimSpace(in.RolloutID))
		if err != nil {
			return nil, out, fmt.Errorf("rollout_id %q is not a rollout ID; find one with list_rollouts", in.RolloutID)
		}
		// The same service call as POST .../rollouts/{rollout_id}/stop.
		stopped, err := deps.Rollouts.Stop(ctx, id, org, ref.ApplicationGroupID, ref.ID, principal.Username)
		if err != nil {
			return nil, out, toolError(err)
		}

		out = rolloutDetailOutput(ref, stopped)
		switch out.Status {
		case dto.RolloutStatusStopping:
			out.Summary = fmt.Sprintf("Rollout %s is stopping: it starts no more deploys, and ends when the deploy under way has finished. That deploy was not cancelled; cancel_deploy does that.", out.ID)
		default:
			out.Summary = fmt.Sprintf("Rollout %s had no deploy under way and has ended as %s.", out.ID, out.Status)
		}
		return nil, out, nil
	}
}

type listRolloutsInput struct {
	Application string `json:"application" jsonschema:"The application: its ID from list_applications, or its exact name"`
	Limit       int    `json:"limit,omitempty" jsonschema:"How many rollouts to return (default 20, max 100)"`
	Offset      int    `json:"offset,omitempty" jsonschema:"How many rollouts to skip, for the next page"`
}

type listRolloutsOutput struct {
	Rollouts   []rolloutOutput `json:"rollouts"`
	Total      int             `json:"total" jsonschema:"How many rollouts the application has"`
	HasMore    bool            `json:"has_more"`
	NextOffset int             `json:"next_offset,omitempty"`
}

func listRollouts(deps Dependencies) mcp.ToolHandlerFor[listRolloutsInput, listRolloutsOutput] {
	return func(ctx context.Context, req *mcp.CallToolRequest, in listRolloutsInput) (*mcp.CallToolResult, listRolloutsOutput, error) {
		out := listRolloutsOutput{Rollouts: []rolloutOutput{}}
		ctx, principal, err := authorize(ctx, req, service.ScopeRead)
		if err != nil {
			return nil, out, err
		}
		org := principal.OrganizationID

		ref, err := deps.Applications.Resolve(ctx, org, in.Application)
		if err != nil {
			return nil, out, toolError(err)
		}
		limit := in.Limit
		if limit <= 0 {
			limit = service.DefaultDeploySearchLimit
		}
		limit = min(limit, service.MaxDeploySearchLimit)
		offset := max(in.Offset, 0)

		page, err := deps.Rollouts.List(ctx, org, ref.ApplicationGroupID, ref.ID, limit, offset)
		if err != nil {
			return nil, out, toolError(err)
		}
		for _, r := range page.Data {
			out.Rollouts = append(out.Rollouts, rolloutListOutput(ref, r))
		}
		out.Total = page.Pagination.Total
		if offset+len(page.Data) < out.Total {
			out.HasMore = true
			out.NextOffset = offset + len(page.Data)
		}
		return nil, out, nil
	}
}
