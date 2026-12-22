package mcpserver

import (
	"context"

	"launchbay/internal/dto"
	"launchbay/internal/logic"
	"launchbay/internal/service"
	"launchbay/internal/validation"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// maxListedVersions bounds the versions get_application lists.
const maxListedVersions = 20

type getApplicationInput struct {
	Application string `json:"application" jsonschema:"The application: its ID from list_applications, or its exact name"`
}

type versionRef struct {
	Version string `json:"version"`
	ID      string `json:"id"`
}

type listedVersion struct {
	Version   string `json:"version"`
	ID        string `json:"id"`
	CreatedAt string `json:"created_at"`
}

type liveVersion struct {
	Version      string `json:"version"`
	ID           string `json:"id"`
	DeployID     string `json:"deploy_id"`
	DeployStatus string `json:"deploy_status"`
	Since        string `json:"since"`
}

type deployInProgress struct {
	DeployID  string `json:"deploy_id"`
	Version   string `json:"version"`
	Status    string `json:"status"`
	StartedAt string `json:"started_at"`
}

type deployTargetState struct {
	DeployTarget map[string]string `json:"deploy_target"`
	// OpenDimensions is absent when no open dimension applies.
	OpenDimensions []string `json:"open_dimensions,omitempty" jsonschema:"Open dimensions that apply to this deploy target: a deploy to it also gives each of them a value, any value in DNS label form, and each value deployed to is a deploy target of its own"`
	// Live is absent when nothing has been deployed there successfully.
	Live *liveVersion `json:"live,omitempty"`
	// AvailableUpgrade is the newest published version newer than the live
	// one, and AvailableUpgrades how many such versions there are.
	AvailableUpgrade  *versionRef        `json:"available_upgrade,omitempty"`
	AvailableUpgrades int                `json:"available_upgrades,omitempty"`
	InProgress        []deployInProgress `json:"in_progress,omitempty"`
	// LockedByRollout is absent unless a rollout has the deploy target locked.
	LockedByRollout string `json:"locked_by_rollout,omitempty" jsonschema:"The ID of the rollout that has this deploy target locked: it has yet to deploy to it, or is deploying to it now, and until it has finished with it, or has been stopped or ended, create_deploy and create_rollout refuse it. Read the rollout with get_rollout"`
	// FrozenBy is absent unless a deploy freeze covers the deploy target.
	FrozenBy []string `json:"frozen_by,omitempty" jsonschema:"The IDs of the deploy freezes covering this deploy target, listed in deploy_freezes: while there is one, create_deploy and create_rollout refuse it, forced or not"`
}

// appliesRule says where a dimension applies.
type appliesRule struct {
	Dimension string              `json:"dimension"`
	When      map[string][]string `json:"when" jsonschema:"The dimension applies to deploy targets whose values match every entry here; a value may be a glob (*) or negated (!)"`
}

type getApplicationOutput struct {
	Application        applicationSummary `json:"application"`
	OrderingRule       string             `json:"ordering_rule" jsonschema:"How this application decides which version is newer: semver when its version type is semver, creation order otherwise"`
	AllowForcedDeploys bool               `json:"allow_forced_deploys" jsonschema:"Whether create_deploy may force a deploy past the application's deployment requirements, with a reason"`
	ShadingKey         string             `json:"shading_key,omitempty" jsonschema:"The version metadata key the release tree in launchbay shades versions by, one of the keys the version requirements declare; absent for no shading"`
	LinkageKey         string             `json:"linkage_key,omitempty" jsonschema:"The version metadata key whose equal values mark two versions as the same build, which the release tree in launchbay links, one of the keys the version requirements declare; absent for no linkage"`
	InfoURLKey         string             `json:"info_url_key,omitempty" jsonschema:"The version metadata key whose value, an http or https address, has more about a version, such as its pull request or build; absent for none"`
	// The requirements are absent when the application has none.
	VersionRequirements    *dto.VersionRequirements    `json:"version_requirements,omitempty" jsonschema:"What a version must be to be created: its version type and required metadata; see get_guide topic deployment-requirements"`
	DeploymentRequirements *dto.DeploymentRequirements `json:"deployment_requirements,omitempty" jsonschema:"The deployment rules: which versions may be deployed to which deploy targets; see get_guide topic deployment-requirements"`
	DeployFreezes          []deployFreeze              `json:"deploy_freezes,omitempty" jsonschema:"The application's deploy freezes, oldest first: which deploy targets take no deploys for now, and why. They are not part of the settings the etag covers"`
	ETag                   string                      `json:"etag" jsonschema:"The application's settings as now stored (its name, dimension group, requirements, allow_forced_deploys, shading_key, linkage_key and info_url_key), to send as etag with update_application or delete_application"`
	LatestVersion          *versionRef                 `json:"latest_version,omitempty" jsonschema:"The newest published version by the ordering rule"`
	Versions               []listedVersion             `json:"versions" jsonschema:"Published versions, most recently created first, at most 20"`
	VersionCount           int                         `json:"version_count" jsonschema:"How many published versions the application has"`
	DimensionTypes         map[string]string           `json:"dimension_types" jsonschema:"Each dimension's type: fixed, whose values are the ones listed in deploy_targets; rotating, which has listed values too but may be left out of create_deploy's deploy_target for launchbay to pick one (see rotation_modes); or open, which declares no values and takes any value in DNS label form, including one never deployed to (such as a branch name)"`
	// RotationModes is absent when no dimension is rotating.
	RotationModes map[string]string   `json:"rotation_modes,omitempty" jsonschema:"How the rotating dimension picks a value when a deploy leaves it out: cycle takes the value after the one whose last deploy succeeded most recently, wrapping around, so a value whose deploy failed is picked again first; fill takes the first value, in declared order, not already running the version being deployed, and refuses when every value runs it. Either refuses while a deploy to any of its values for that target has not finished"`
	DeployTargets []deployTargetState `json:"deploy_targets" jsonschema:"Every valid combination, with what is live there, followed by each deploy target with a value on an open dimension that has something live or in progress"`
	// Applies is absent when every dimension applies everywhere.
	Applies []appliesRule `json:"applies,omitempty" jsonschema:"Dimensions that apply only to some deploy targets. A deploy target has a value on such a dimension only where one of its rules matches, and no value elsewhere; every other dimension applies to every deploy target"`
	// InvalidCombinations are deploy targets something was deployed to that
	// the dimension group no longer permits.
	InvalidCombinations []map[string]string `json:"invalid_combinations,omitempty" jsonschema:"Deploy targets with deploys that are no longer valid combinations; nothing can be deployed there and they are not part of what is live"`
}

func getApplication(deps Dependencies) mcp.ToolHandlerFor[getApplicationInput, getApplicationOutput] {
	return func(ctx context.Context, req *mcp.CallToolRequest, in getApplicationInput) (*mcp.CallToolResult, getApplicationOutput, error) {
		var out getApplicationOutput
		ctx, principal, err := authorize(ctx, req, service.ScopeRead)
		if err != nil {
			return nil, out, err
		}
		org := principal.OrganizationID

		ref, err := deps.Applications.Resolve(ctx, org, in.Application)
		if err != nil {
			return nil, out, toolError(err)
		}
		app, etag, err := deps.Applications.GetByPublicID(ctx, ref.ID, org, ref.ApplicationGroupID)
		if err != nil {
			return nil, out, toolError(err)
		}
		targets, err := deps.DeployTargets.MatchDeployTargets(ctx, org, ref.ID, nil)
		if err != nil {
			return nil, out, toolError(err)
		}
		versions, err := deps.Versions.GetAllByApplicationPublicIDPaginated(ctx, org, ref.ApplicationGroupID, ref.ID,
			service.VersionQueryParams{Limit: maxListedVersions})
		if err != nil {
			return nil, out, toolError(err)
		}

		out.Application = summarize(ref)
		out.AllowForcedDeploys = app.AllowForcedDeploys
		out.ShadingKey = app.ShadingKey
		out.LinkageKey = app.LinkageKey
		out.InfoURLKey = app.InfoURLKey
		out.VersionRequirements = app.VersionRequirements
		out.DeploymentRequirements = app.DeploymentRequirements
		out.ETag = etag
		out.OrderingRule = "creation order"
		if validation.VersionSchemeOf(app.VersionRequirements).Semver {
			out.OrderingRule = "semver"
		}
		if app.LatestVersion != nil {
			out.LatestVersion = &versionRef{Version: app.LatestVersion.Version, ID: app.LatestVersion.VersionID.String()}
		}
		out.VersionCount = versions.Pagination.Total
		out.Versions = []listedVersion{}
		for _, v := range versions.Data {
			out.Versions = append(out.Versions, listedVersion{Version: v.Version, ID: v.ID.String(), CreatedAt: formatTime(v.CreatedAt)})
		}

		for _, rule := range targets.Applies {
			out.Applies = append(out.Applies, appliesRule{Dimension: rule.Dimension, When: rule.When})
		}
		out.DimensionTypes = make(map[string]string, len(targets.Types))
		for dimension, t := range targets.Types {
			out.DimensionTypes[dimension] = string(t)
		}
		for dimension, mode := range targets.RotationModes {
			if out.RotationModes == nil {
				out.RotationModes = map[string]string{}
			}
			out.RotationModes[dimension] = string(mode)
		}

		// Everything below is keyed by deploy target. A valid combination
		// with open dimensions is not one itself: each value on them is. Those
		// are added, after the valid combinations, when something is live or
		// running there.
		states := make(map[string]*deployTargetState, len(targets.Matches))
		out.DeployTargets = make([]deployTargetState, 0, len(targets.Matches))
		for _, combination := range targets.Matches {
			out.DeployTargets = append(out.DeployTargets, deployTargetState{
				DeployTarget:   combination,
				OpenDimensions: targets.OpenDimensionsOf(combination),
			})
		}
		var used []map[string]string
		for _, cv := range app.CurrentDeployedVersions {
			used = append(used, cv.Dimensions)
		}
		for _, running := range app.CurrentlyExecuting {
			used = append(used, running.Dimensions)
		}
		seen := make(map[string]bool)
		for _, target := range used {
			if !targets.IsValid(target) || len(targets.OpenDimensionsOf(target)) == 0 {
				continue
			}
			if key := logic.CombinationKey(target); !seen[key] {
				seen[key] = true
				out.DeployTargets = append(out.DeployTargets, deployTargetState{DeployTarget: target})
			}
		}
		for i := range out.DeployTargets {
			states[logic.CombinationKey(out.DeployTargets[i].DeployTarget)] = &out.DeployTargets[i]
		}

		for _, cv := range app.CurrentDeployedVersions {
			if !targets.IsValid(cv.Dimensions) {
				out.InvalidCombinations = append(out.InvalidCombinations, cv.Dimensions)
				continue
			}
			state := states[logic.CombinationKey(cv.Dimensions)]
			if state == nil {
				continue
			}
			state.Live = &liveVersion{
				Version:      cv.Version,
				ID:           cv.VersionID.String(),
				DeployID:     cv.DeployID.String(),
				DeployStatus: cv.Status,
				Since:        formatTime(cv.UpdatedAt),
			}
		}
		// Available upgrades come newest first, so the first one seen for a
		// deploy target is its newest.
		for _, upgrade := range app.AvailableUpgrades {
			for _, combination := range upgrade.DimensionCombinations {
				state, valid := states[logic.CombinationKey(combination)]
				if !valid {
					continue
				}
				if state.AvailableUpgrade == nil {
					state.AvailableUpgrade = &versionRef{Version: upgrade.Version, ID: upgrade.VersionID.String()}
				}
				state.AvailableUpgrades++
			}
		}
		for _, running := range app.CurrentlyExecuting {
			if state, valid := states[logic.CombinationKey(running.Dimensions)]; valid {
				state.InProgress = append(state.InProgress, deployInProgress{
					DeployID:  running.DeployID.String(),
					Version:   running.Version,
					Status:    running.Status,
					StartedAt: formatTime(running.StartedAt),
				})
			}
		}
		for _, locked := range app.LockedTargets {
			if state, valid := states[logic.CombinationKey(locked.Targets)]; valid {
				state.LockedByRollout = locked.RolloutID.String()
			}
		}
		for _, freeze := range app.DeployFreezes {
			out.DeployFreezes = append(out.DeployFreezes, deployFreezeOf(freeze))
			for i := range out.DeployTargets {
				if state := &out.DeployTargets[i]; logic.MatchesDeployTarget(freeze.Dimensions, state.DeployTarget) {
					state.FrozenBy = append(state.FrozenBy, freeze.ID.String())
				}
			}
		}
		return nil, out, nil
	}
}

type listDeployTargetsInput struct {
	Application    string            `json:"application" jsonschema:"The application: its ID from list_applications, or its exact name"`
	DeployTarget   map[string]string `json:"deploy_target,omitempty" jsonschema:"Optional dimension values to narrow by, such as {\"environment\": \"prod\"}; only valid combinations with all of them are listed"`
	OnlyOpenValues bool              `json:"only_open_values,omitempty" jsonschema:"List only the open values, leaving deploy_targets empty"`
}

// openDimensionValues is what an open dimension of an application holds.
type openDimensionValues struct {
	AcceptsNewValues bool     `json:"accepts_new_values" jsonschema:"Always true: a deploy may name any value in DNS label form, including one never deployed to"`
	Active           []string `json:"active" jsonschema:"The values deployed to and not retired, sorted"`
}

type listDeployTargetsOutput struct {
	Application   applicationSummary  `json:"application"`
	Dimensions    []string            `json:"dimensions" jsonschema:"The application's dimensions"`
	ValidValues   map[string][]string `json:"valid_values" jsonschema:"For each dimension, the values that occur in at least one valid combination"`
	DeployTargets []map[string]string `json:"deploy_targets" jsonschema:"The valid combinations that have every value in deploy_target, in the order the dimension group declares its values"`
	Count         int                 `json:"count"`
	// OpenValues is absent when the application has no open dimension.
	OpenValues map[string]openDimensionValues `json:"open_values,omitempty" jsonschema:"For each open dimension, the active values: a deploy target that takes the dimension (see get_application) can be deployed to with one of them, or with a new one"`
}

func listDeployTargets(deps Dependencies) mcp.ToolHandlerFor[listDeployTargetsInput, listDeployTargetsOutput] {
	return func(ctx context.Context, req *mcp.CallToolRequest, in listDeployTargetsInput) (*mcp.CallToolResult, listDeployTargetsOutput, error) {
		var out listDeployTargetsOutput
		ctx, principal, err := authorize(ctx, req, service.ScopeRead)
		if err != nil {
			return nil, out, err
		}
		ref, err := deps.Applications.Resolve(ctx, principal.OrganizationID, in.Application)
		if err != nil {
			return nil, out, toolError(err)
		}
		match, err := deps.DeployTargets.MatchDeployTargets(ctx, principal.OrganizationID, ref.ID, in.DeployTarget)
		if err != nil {
			return nil, out, toolError(err)
		}

		out.Application = summarize(ref)
		out.Dimensions = match.Dimensions
		out.ValidValues = match.ValidValues
		out.DeployTargets = match.Matches
		if in.OnlyOpenValues {
			out.DeployTargets = []map[string]string{}
		}
		out.Count = len(out.DeployTargets)

		for dimension, t := range match.Types {
			if t != logic.DimensionTypeOpen {
				continue
			}
			if out.OpenValues == nil {
				out.OpenValues = map[string]openDimensionValues{}
			}
			out.OpenValues[dimension] = openDimensionValues{AcceptsNewValues: true, Active: []string{}}
		}
		if out.OpenValues != nil {
			active, err := deps.OpenValues.List(ctx, principal.OrganizationID, ref.ApplicationGroupID, ref.ID,
				service.OpenValueQuery{Status: dto.OpenValueStatusActive})
			if err != nil {
				return nil, out, toolError(err)
			}
			// Listed by dimension and then value, so each list comes sorted.
			for _, v := range active {
				if values, open := out.OpenValues[v.Dimension]; open {
					values.Active = append(values.Active, v.Value)
					out.OpenValues[v.Dimension] = values
				}
			}
		}
		return nil, out, nil
	}
}
