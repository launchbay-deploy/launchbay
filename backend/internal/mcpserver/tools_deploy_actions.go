package mcpserver

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"strings"

	"launchbay/internal/dto"
	"launchbay/internal/logic"
	"launchbay/internal/service"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// destructive is the annotation every tool that changes something carries:
// deploying changes what runs where, and saving configuration replaces what
// was there, so a client asks the user before calling them.
var destructive = &mcp.ToolAnnotations{ReadOnlyHint: false, DestructiveHint: ptr(true), IdempotentHint: false, OpenWorldHint: ptr(false)}

// additive is the annotation of a tool that adds something new without
// changing or removing what is there.
var additive = &mcp.ToolAnnotations{ReadOnlyHint: false, DestructiveHint: ptr(false), IdempotentHint: false, OpenWorldHint: ptr(false)}

// maxListedCandidates bounds the deploy targets a create_deploy error lists.
const maxListedCandidates = 20

type createDeployInput struct {
	Application  string                       `json:"application" jsonschema:"The application: its ID from list_applications, or its exact name"`
	Version      string                       `json:"version" jsonschema:"The version to deploy: its version string (such as 1.4.0) or its ID, from get_application"`
	Force        *dto.DeployForceRequestModel `json:"force,omitempty" jsonschema:"Force the deploy past every deployment requirement that refuses the version for this deploy target, with a reason that is recorded. Only on an application that allows forced deploys (get_application says), and only when the user asked for it: nothing else is set aside, and the deploy is marked forced only when a requirement was"`
	DeployTarget map[string]string            `json:"deploy_target" jsonschema:"The deploy target: a value for every dimension that applies to it, such as {\"environment\": \"prod\", \"region\": \"eu\"}; find them with list_deploy_targets. An open dimension (see get_application) takes any value in DNS label form, including one never deployed to, such as {\"environment\": \"dev\", \"branch\": \"feature-login\"}. Leave out a rotating dimension (see get_application) to have launchbay pick its value; the deploy returned names the value picked"`
}

type deployConnectedApp struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type deployActionOutput struct {
	ID           string                 `json:"id"`
	Application  applicationSummary     `json:"application"`
	Version      string                 `json:"version"`
	VersionID    string                 `json:"version_id"`
	Status       string                 `json:"status"`
	DeployTarget map[string]string      `json:"deploy_target"`
	Started      string                 `json:"started"`
	StartedBy    string                 `json:"started_by,omitempty"`
	ConnectedApp *deployConnectedApp    `json:"connected_app,omitempty" jsonschema:"The connected app the deploy was started through"`
	Rollout      string                 `json:"rollout,omitempty" jsonschema:"The ID of the rollout that made the deploy; absent for a deploy made on its own. Read the rollout with get_rollout"`
	Forced       *dto.DeployForcedModel `json:"forced,omitempty" jsonschema:"Set when the deploy was forced past the application's deployment requirements: why, the deployment rules it broke, and who forced it"`
	Summary      string                 `json:"summary" jsonschema:"One line saying what happened and what to do next"`
}

func deployAction(ref *service.ApplicationRef, dep *dto.DeployDetailResponseModel) deployActionOutput {
	out := deployActionOutput{
		ID:           dep.ID.String(),
		Application:  summarize(ref),
		Version:      dep.Version,
		VersionID:    dep.VersionID.String(),
		Status:       string(dep.Status),
		DeployTarget: dep.Targets,
		Started:      formatTime(dep.Started),
		StartedBy:    startedBy(dep.CreatedBy),
		Rollout:      rolloutID(dep.Rollout),
		Forced:       dep.Forced,
	}
	if dep.ConnectedApp != nil {
		out.ConnectedApp = &deployConnectedApp{ID: dep.ConnectedApp.ID.String(), Name: dep.ConnectedApp.Name}
	}
	return out
}

func createDeploy(deps Dependencies) mcp.ToolHandlerFor[createDeployInput, deployActionOutput] {
	return func(ctx context.Context, req *mcp.CallToolRequest, in createDeployInput) (*mcp.CallToolResult, deployActionOutput, error) {
		var out deployActionOutput
		ctx, principal, err := authorize(ctx, req, service.ScopeDeploy)
		if err != nil {
			return nil, out, err
		}
		org := principal.OrganizationID

		ref, err := deps.Applications.Resolve(ctx, org, in.Application)
		if err != nil {
			return nil, out, toolError(err)
		}
		if err := checkDeployTarget(ctx, deps, org, ref, in.DeployTarget); err != nil {
			return nil, out, err
		}
		versionID, err := resolveVersion(ctx, deps, org, ref, in.Version)
		if err != nil {
			return nil, out, err
		}

		// The same service call as POST .../deploys: target validation,
		// deployment requirements and conflicting deploys are all checked
		// there, so a deploy through a grant gets no exemptions.
		dep, err := deps.Deploys.Create(ctx, org, ref.ApplicationGroupID, ref.ID,
			dto.CreateDeployRequestModel{VersionID: versionID, Targets: in.DeployTarget, Force: in.Force},
			service.DeployOrigin{UserID: &principal.UserID, ConnectedAppID: &principal.ConnectedAppID})
		if err != nil {
			return nil, out, toolError(err)
		}

		out = deployAction(ref, dep)
		out.Summary = fmt.Sprintf("Started deploy %s of %s %s to %s; it is %s. Follow it with get_deploy, or stop it with cancel_deploy.",
			out.ID, ref.Name, out.Version, formatTarget(out.DeployTarget), out.Status)
		if out.Forced != nil {
			out.Summary = fmt.Sprintf("Forced past deployment rules %s. ", strings.Join(out.Forced.DeploymentRules, ", ")) + out.Summary
		}
		return nil, out, nil
	}
}

// checkDeployTarget accepts only a full, valid deploy target. Anything else
// is a tool error saying what the target could have been.
func checkDeployTarget(ctx context.Context, deps Dependencies, org uuid.UUID, ref *service.ApplicationRef, target map[string]string) error {
	match, err := deps.DeployTargets.MatchDeployTargets(ctx, org, ref.ID, target)
	if err != nil {
		return toolError(err)
	}
	if match.Exact || (len(match.Dimensions) == 0 && len(target) == 0) {
		return nil
	}
	// Leaving out the rotating dimension is how a deploy asks Launchbay to
	// pick its value; the deploy service picks it, as for POST .../deploys.
	if match.LeavesOutRotating(target) {
		return nil
	}

	// A new open value is refused only for its form, which the valid
	// combinations cannot show.
	for _, problem := range match.Problems {
		if problem.AboutOpenValue() {
			return fmt.Errorf("nothing was deployed: %s", problem.Describe())
		}
	}

	if len(match.Matches) > 0 {
		// Missing are the dimensions the target leaves out that one of the
		// deploy targets it could mean has: a dimension that applies to none
		// of them is not missing.
		missing := make([]string, 0, len(match.Dimensions))
		for _, dimension := range match.Dimensions {
			if _, ok := target[dimension]; ok {
				continue
			}
			for _, combination := range match.Matches {
				_, ok := combination[dimension]
				if ok || slices.Contains(match.OpenDimensionsOf(combination), dimension) {
					missing = append(missing, dimension)
					break
				}
			}
		}
		candidates := make([]string, 0, len(match.Matches))
		for _, combination := range match.Matches[:min(len(match.Matches), maxListedCandidates)] {
			candidates = append(candidates, "{"+formatCandidate(combination, match.OpenDimensionsOf(combination))+"}")
		}
		more := ""
		if len(match.Matches) > maxListedCandidates {
			more = fmt.Sprintf(" and %d more", len(match.Matches)-maxListedCandidates)
		}
		return fmt.Errorf("nothing was deployed: deploy_target must give a value for every dimension of %s that applies to it (missing: %s). "+
			"It matches %d deploy targets; pick one: %s%s",
			ref.Name, strings.Join(missing, ", "), len(match.Matches), strings.Join(candidates, "; "), more)
	}

	return fmt.Errorf("nothing was deployed: {%s} is not a valid combination for %s, so it cannot be deployed to. "+
		"Valid values: %s. Use list_deploy_targets to see the valid combinations",
		formatTarget(target), ref.Name, formatValidValues(match.Dimensions, match.ValidValues, match.Types))
}

// formatCandidate writes a valid combination, with a placeholder for each
// open dimension that applies to it.
func formatCandidate(combination map[string]string, open []string) string {
	shown := make(map[string]string, len(combination)+len(open))
	for dimension, value := range combination {
		shown[dimension] = value
	}
	for _, dimension := range open {
		shown[dimension] = "<any new or existing value>"
	}
	return formatTarget(shown)
}

func formatValidValues(dimensions []string, values map[string][]string, types map[string]logic.DimensionType) string {
	parts := make([]string, len(dimensions))
	for i, dimension := range dimensions {
		if types[dimension] == logic.DimensionTypeOpen {
			parts[i] = dimension + ": any value in DNS label form (open dimension)"
			continue
		}
		parts[i] = dimension + ": " + strings.Join(values[dimension], ", ")
	}
	return strings.Join(parts, "; ")
}

// maxListedVersionsInError bounds the versions an unknown-version error names.
const maxListedVersionsInError = 10

// resolveVersion finds one of the application's versions by ID or by its
// version string.
func resolveVersion(ctx context.Context, deps Dependencies, org uuid.UUID, ref *service.ApplicationRef, version string) (uuid.UUID, error) {
	version = strings.TrimSpace(version)
	if version == "" {
		return uuid.Nil, fmt.Errorf("version is required: a version string or ID of %s, from get_application", ref.Name)
	}
	// Drafts included: the REST API deploys any version of the application.
	versions, err := deps.Versions.GetAllByApplicationPublicID(ctx, org, ref.ApplicationGroupID, ref.ID, true)
	if err != nil {
		return uuid.Nil, toolError(err)
	}
	id, isID := uuid.Parse(version)
	for _, v := range versions {
		if (isID == nil && v.ID == id) || v.Version == version {
			return v.ID, nil
		}
	}

	if len(versions) == 0 {
		return uuid.Nil, fmt.Errorf("version %q not found: %s has no versions", version, ref.Name)
	}
	sort.SliceStable(versions, func(i, j int) bool { return versions[i].CreatedAt.After(versions[j].CreatedAt) })
	names := make([]string, 0, maxListedVersionsInError)
	for _, v := range versions[:min(len(versions), maxListedVersionsInError)] {
		names = append(names, v.Version)
	}
	return uuid.Nil, fmt.Errorf("version %q not found in %s; its most recent versions are: %s", version, ref.Name, strings.Join(names, ", "))
}

type cancelDeployInput struct {
	DeployID string `json:"deploy_id" jsonschema:"The deploy's ID, from list_deploys, get_application or create_deploy"`
	Mode     string `json:"mode,omitempty" jsonschema:"soft (the default) lets the running step finish and then stops; hard stops every step at once"`
}

func cancelDeploy(deps Dependencies) mcp.ToolHandlerFor[cancelDeployInput, deployActionOutput] {
	return func(ctx context.Context, req *mcp.CallToolRequest, in cancelDeployInput) (*mcp.CallToolResult, deployActionOutput, error) {
		var out deployActionOutput
		ctx, principal, err := authorize(ctx, req, service.ScopeDeploy)
		if err != nil {
			return nil, out, err
		}
		org := principal.OrganizationID

		mode := strings.TrimSpace(in.Mode)
		if mode == "" {
			mode = "soft"
		}
		if mode != "soft" && mode != "hard" {
			return nil, out, fmt.Errorf("mode must be soft or hard, not %q", in.Mode)
		}

		id, err := uuid.Parse(strings.TrimSpace(in.DeployID))
		if err != nil {
			return nil, out, fmt.Errorf("deploy_id must be a deploy's ID, such as one from list_deploys; %q is not one", in.DeployID)
		}
		ref, err := deps.Deploys.Locate(ctx, org, id)
		if err != nil {
			return nil, out, toolError(err)
		}
		// The same service call as POST .../deploys/{id}/cancel.
		dep, err := deps.Deploys.Cancel(ctx, id, org, ref.ApplicationGroupID, ref.ID, mode)
		if err != nil {
			return nil, out, toolError(err)
		}

		out = deployAction(ref, dep)
		if dep.Status == dto.DeployStatusCancelling {
			out.Summary = fmt.Sprintf("Cancelling deploy %s of %s %s to %s: it stops once the running step finishes. Check with get_deploy.",
				out.ID, ref.Name, out.Version, formatTarget(out.DeployTarget))
		} else {
			out.Summary = fmt.Sprintf("Deploy %s of %s %s to %s is %s.", out.ID, ref.Name, out.Version, formatTarget(out.DeployTarget), out.Status)
		}
		return nil, out, nil
	}
}
