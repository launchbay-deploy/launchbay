package mcpserver

import (
	"context"
	"sort"
	"strings"
	"time"

	"launchbay/internal/service"
	"launchbay/internal/skill"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// readOnly is the annotation every read tool carries: it changes nothing, so
// a client can call it without asking, and it only looks at launchbay.
var readOnly = &mcp.ToolAnnotations{ReadOnlyHint: true, IdempotentHint: true, OpenWorldHint: ptr(false)}

func registerTools(server *mcp.Server, deps Dependencies) {
	mcp.AddTool(server, &mcp.Tool{
		Name:        "list_applications",
		Title:       "List applications",
		Description: "List every application in the user's launchbay organization, with its ID and the application group it belongs to. Use the IDs with other launchbay tools.",
		Annotations: readOnly,
	}, listApplications(deps))

	mcp.AddTool(server, &mcp.Tool{
		Name:  "get_application",
		Title: "Get an application: what is live where",
		Description: "Show one application: its latest version, its recent published versions, and for every deploy target " +
			"(a valid combination of dimension values, such as environment=prod, region=eu) the version live there, " +
			"any available upgrade (a newer published version not yet deployed there), any deploy in progress and any deploy freeze refusing deploys there. " +
			"Use it to answer \"what version of X is on prod?\" or \"what is waiting to go out?\". " +
			"Deploy targets the application's dimension group no longer permits (invalid combinations) are not part of what is live; they are only listed by name.",
		Annotations: readOnly,
	}, getApplication(deps))

	mcp.AddTool(server, &mcp.Tool{
		Name:  "get_version",
		Title: "Get a version and its metadata",
		Description: "Show one version of an application: its ID, version string, whether it is a draft, when it was created, " +
			"and its metadata (such as a git SHA or build number). Name the version by its ID or its exact version string, " +
			"so any version can be read, not only the recent ones get_application lists. " +
			"Use it to answer \"which commit is 1.4.2?\" or to check a version's metadata before deploying it.",
		Annotations: readOnly,
	}, getVersion(deps))

	mcp.AddTool(server, &mcp.Tool{
		Name:  "list_deploy_targets",
		Title: "List an application's deploy targets",
		Description: "List the deploy targets an application can be deployed to: its valid combinations, each a map of dimension to value " +
			"(for example {\"environment\": \"prod\", \"region\": \"eu\"}), with the dimensions and the values each can take. " +
			"Give some dimension values in deploy_target (such as {\"environment\": \"prod\"}) to list only the valid combinations that have them. " +
			"open_values lists, for each open dimension (such as a branch), the values it has been deployed to that are still active; an open dimension also accepts new values. " +
			"Set only_open_values to list just those, which answers \"which branches exist?\". " +
			"Deploy targets and each dimension's values come in the order the dimension group declares its values (such as dev, staging, prod), not alphabetically: " +
			"it is the order to give create_rollout unless the user gives another. " +
			"Use it to find the exact dimension values of a deploy target before filtering deploys or deploying.",
		Annotations: readOnly,
	}, listDeployTargets(deps))

	mcp.AddTool(server, &mcp.Tool{
		Name:  "list_deploys",
		Title: "List deploys",
		Description: "List deploys in the user's organization, newest first, optionally filtered by application, deploy target " +
			"(all or some of its dimension values), status and time range. Each deploy comes with its ID, application, version, " +
			"status, deploy target, start and finish times and who started it. Returns at most `limit` deploys (default 20, max 100); " +
			"when has_more is true, call again with offset set to next_offset. Use get_deploy for one deploy's steps and failure.",
		Annotations: readOnly,
	}, listDeploys(deps))

	mcp.AddTool(server, &mcp.Tool{
		Name:  "get_deploy",
		Title: "Get a deploy and its steps",
		Description: "Show one deploy: its status, application, version, deploy target, who started it and when, and every step " +
			"in the order they run with its status. For a failed deploy, failing_step names the step that failed and its error. " +
			"Use it to explain why a deploy failed, then get_deploy_logs for that step's output.",
		Annotations: readOnly,
	}, getDeploy(deps))

	mcp.AddTool(server, &mcp.Tool{
		Name:  "get_deploy_logs",
		Title: "Read a deploy's log",
		Description: "Read the last lines of a deploy's log, for the whole deploy or for one step (by step ID or name, from get_deploy). " +
			"Returns the last `tail` lines (default 200, max 1000), oldest first, each prefixed with its time and, for the whole deploy, its step. " +
			"Works for finished deploys and for running ones (their output so far). Secret values are masked in the log.",
		Annotations: readOnly,
	}, getDeployLogs(deps))

	mcp.AddTool(server, &mcp.Tool{
		Name:  "get_skill",
		Title: "Get the launchbay skill",
		Description: "Return the files of the launchbay skill, which helps you draft launchbay configuration such as step sequences, " +
			"each with its path relative to the skill's directory, and the installation's version, which SKILL.md's frontmatter records. " +
			"Use it when the user asks to install or update the launchbay skill. Write every file exactly as returned, at its path: " +
			"in Claude Code, under ~/.claude/skills/launchbay/ (or .claude/skills/launchbay/ in a project, if the user prefers); " +
			"in Claude Desktop or claude.ai, zip a folder named launchbay holding the files (launchbay/SKILL.md at the zip's root) " +
			"and give the user the zip to upload as a skill in their settings. Launchbay serves no download; the files are only in this response.",
		Annotations: readOnly,
	}, getSkill(deps))

	mcp.AddTool(server, &mcp.Tool{
		Name:  "get_guide",
		Title: "Read a launchbay guide",
		Description: "Return one of launchbay's reference guides, as Markdown, and the installation's current version. " +
			"Read the guide before writing or changing the configuration it covers, rather than relying on memory: it describes this installation. " +
			"The topics are: " + strings.Join(skill.Topics(), ", ") + ". " +
			"If the launchbay skill is installed and the version differs from the one in its SKILL.md, tell the user to reinstall it with get_skill.",
		Annotations: readOnly,
	}, getGuide(deps))

	mcp.AddTool(server, &mcp.Tool{
		Name:  "get_step_sequence",
		Title: "Read an application's step sequence",
		Description: "Return an application's step sequence, the StepSequence/v1 document that says what its deploys run, " +
			"and its etag. Read it before changing it, and send the etag with save_step_sequence.",
		Annotations: readOnly,
	}, getStepSequence(deps))

	mcp.AddTool(server, &mcp.Tool{
		Name:  "save_step_sequence",
		Title: "Save an application's step sequence",
		Description: "Save an application's step sequence, as the user, exactly as its Step sequence page in launchbay does. Needs the configure scope. " +
			"This replaces the application's whole step sequence: every deploy of it from then on runs the new one. " +
			"etag must be the one get_step_sequence returned; the save is refused when the step sequence has changed since, so read it again and reapply the change. " +
			"Set dry_run to check the document, the secret rules and the etag without saving. " +
			"Nothing is saved when it fails, and the error says why.",
		Annotations: destructive,
	}, saveStepSequence(deps))

	mcp.AddTool(server, &mcp.Tool{
		Name:  "create_application",
		Title: "Create an application",
		Description: "Create an application in an application group, as the user, exactly as the Applications page in launchbay does. Needs the configure scope. " +
			"Its deploy targets are the valid combinations of the dimension group it is given. Version requirements, deployment requirements, allow_forced_deploys, shading_key, linkage_key and info_url_key are optional; " +
			"read get_guide topic deployment-requirements before writing requirements. A name the application group already has, ignoring case, is refused. " +
			"Set dry_run to check it without creating it. It starts with an example step sequence, one step that waits a second; replace it with save_step_sequence.",
		Annotations: additive,
	}, createApplication(deps))

	mcp.AddTool(server, &mcp.Tool{
		Name:  "update_application",
		Title: "Change an application's settings",
		Description: "Change an application's name, version requirements, deployment requirements (its deployment rules), allow_forced_deploys, shading_key, linkage_key or info_url_key, as the user, exactly as its Settings page in launchbay does. Needs the configure scope. " +
			"Each one given replaces the stored one whole, and those left out are kept: to change one deployment rule, send every deployment rule, starting from what get_application returns. " +
			"Requirements decide which versions every deploy from then on may take where. " +
			"etag must be the one get_application returned; the update is refused when the application has changed since. " +
			"Set dry_run to check it without saving. Nothing is saved when it fails, and the error says why.",
		Annotations: destructive,
	}, updateApplication(deps))

	mcp.AddTool(server, &mcp.Tool{
		Name:  "delete_application",
		Title: "Delete an application",
		Description: "Delete an application, as the user, exactly as the Applications page in launchbay does. Needs the configure scope. It cannot be undone: " +
			"its settings, step sequence and target variables, its versions and their artifacts, its deploy history and its secrets, with their stored values, are all deleted with it. " +
			"Refused while a deploy of it has not finished. " +
			"etag must be the one get_application returned; the delete is refused when the application has changed since. " +
			"Set dry_run to check it without deleting anything.",
		Annotations: destructive,
	}, deleteApplication(deps))

	mcp.AddTool(server, &mcp.Tool{
		Name:  "create_deploy_freeze",
		Title: "Freeze deploys to some deploy targets",
		Description: "Refuse every deploy of an application to some of its deploy targets until the freeze is lifted, as the user, exactly as its Settings page in launchbay does. Needs the configure scope. " +
			"Use it when the user wants no deploys somewhere for a while, such as prod over a holiday. dimensions says which deploy targets, and reason is shown to whoever is refused. " +
			"A forced deploy is refused too. Deploys already created are left alone; a rollout under way has its deploy to a frozen deploy target refused when its turn comes. " +
			"A freeze is not edited: lift it and create another. get_application lists an application's deploy freezes.",
		Annotations: destructive,
	}, createDeployFreeze(deps))

	mcp.AddTool(server, &mcp.Tool{
		Name:  "lift_deploy_freeze",
		Title: "Lift a deploy freeze",
		Description: "Delete one of an application's deploy freezes, as the user, exactly as its Settings page in launchbay does, so the deploy targets it covered can be deployed to again. Needs the configure scope. " +
			"Someone froze them on purpose, for the reason the freeze gives: lift it only when the user asks for that, never to get a refused deploy through.",
		Annotations: destructive,
	}, liftDeployFreeze(deps))

	mcp.AddTool(server, &mcp.Tool{
		Name:  "list_dimension_groups",
		Title: "List dimension groups",
		Description: "List the dimension groups in the user's organization: each one's ID, name, description and etag. " +
			"An application is on one dimension group, whose valid combinations are its deploy targets.",
		Annotations: readOnly,
	}, listDimensionGroups(deps))

	mcp.AddTool(server, &mcp.Tool{
		Name:  "get_dimension_group",
		Title: "Read a dimension group",
		Description: "Return one dimension group: its config (dimensions, their types and values, and its rules) and its etag. " +
			"Read it before changing it, and send the etag with update_dimension_group or delete_dimension_group.",
		Annotations: readOnly,
	}, getDimensionGroup(deps))

	mcp.AddTool(server, &mcp.Tool{
		Name:  "create_dimension_group",
		Title: "Create a dimension group",
		Description: "Create a dimension group, as the user, exactly as the Dimensions page in launchbay does. Needs the configure scope. " +
			"No application is on it until one is created on it or reassigned to it. Read get_guide topic dimension-groups first. " +
			"Set dry_run to check it without creating it.",
		Annotations: additive,
	}, createDimensionGroup(deps))

	mcp.AddTool(server, &mcp.Tool{
		Name:  "update_dimension_group",
		Title: "Edit a dimension group",
		Description: "Change a dimension group's name, description or config, as the user, exactly as its page in launchbay does. Needs the configure scope. " +
			"This changes the deploy targets of every application on the group: a deploy target it no longer permits becomes an invalid combination, " +
			"whose deploys and live versions stay but can no longer be deployed to. Changing a dimension's type is refused while something stands in its way, and the error lists what. " +
			"etag must be the one list_dimension_groups or get_dimension_group returned; the edit is refused when the group has changed since. " +
			"Set dry_run to check it without saving.",
		Annotations: destructive,
	}, updateDimensionGroup(deps))

	mcp.AddTool(server, &mcp.Tool{
		Name:  "delete_dimension_group",
		Title: "Delete a dimension group",
		Description: "Delete a dimension group, as the user, exactly as the Dimensions page in launchbay does. Needs the configure scope. " +
			"One that applications are on is refused, naming them: reassign them first, which can leave deploy targets as invalid combinations. " +
			"etag must be the one list_dimension_groups or get_dimension_group returned. Set dry_run to check it without deleting anything.",
		Annotations: destructive,
	}, deleteDimensionGroup(deps))

	mcp.AddTool(server, &mcp.Tool{
		Name:  "preview_reassign_dimension_group",
		Title: "Preview reassigning an application's dimension group",
		Description: "Report what putting an application on another dimension group would strand, as its Settings page in launchbay shows before reassigning: " +
			"deploy targets that would become invalid combinations and the live versions on them, deployment rules, deploy freezes, target variable entries and step sequence reads " +
			"that name something the new group does not declare, and deploys that have not finished, which block it. Changes nothing.",
		Annotations: readOnly,
	}, previewReassignDimensionGroup(deps))

	mcp.AddTool(server, &mcp.Tool{
		Name:  "reassign_dimension_group",
		Title: "Reassign an application's dimension group",
		Description: "Put an application on another dimension group, as the user, exactly as its Settings page in launchbay does. Needs the configure scope. " +
			"Only the pointer changes: deploy targets the new group does not permit become invalid combinations, and deployment rules, deploy freezes, target variables and step sequence reads " +
			"naming what it does not declare stop matching; preview_reassign_dimension_group lists all of it. Refused while a deploy of the application has not finished, or a rollout has one of its deploy targets locked. " +
			"It changes the application, so etag must be the one get_application returned; it is refused when the application has changed since. " +
			"Set dry_run to check it without changing anything.",
		Annotations: destructive,
	}, reassignDimensionGroup(deps))

	mcp.AddTool(server, &mcp.Tool{
		Name:  "get_target_variables",
		Title: "Read an application's target variables",
		Description: "Return an application's target variables, which steps read as {{ vars.NAME }}: each one's entries, an entry giving a literal value or naming a secret " +
			"for the deploy targets it applies to, and their etag. A secret's value never appears. Read them before changing them, and send the etag with save_target_variables.",
		Annotations: readOnly,
	}, getTargetVariables(deps))

	mcp.AddTool(server, &mcp.Tool{
		Name:  "preview_target_variables",
		Title: "Preview target variables",
		Description: "Resolve a target variables document that has not been saved, exactly as the Variables page in launchbay previews it: what each variable gives every valid combination, " +
			"and the problems a save would refuse. Saves nothing.",
		Annotations: readOnly,
	}, previewTargetVariables(deps))

	mcp.AddTool(server, &mcp.Tool{
		Name:  "save_target_variables",
		Title: "Save an application's target variables",
		Description: "Save an application's target variables, as the user, exactly as its Variables page in launchbay does. Needs the configure scope. " +
			"This replaces the whole document: a variable left out is removed, and every deploy from then on reads the new values. " +
			"A secret entry names a secret the application can see; secrets themselves cannot be created or set here, and their values never appear. " +
			"etag must be the one get_target_variables returned; the save is refused when they have changed since. Set dry_run to check it without saving.",
		Annotations: destructive,
	}, saveTargetVariables(deps))

	mcp.AddTool(server, &mcp.Tool{
		Name:  "list_step_types",
		Title: "List step types",
		Description: "List the step types registered in the user's organization: each version of each, with its ID, name, version, how it runs and its etag. " +
			"A step in a step sequence names a step type by name and runs its highest version. The stdlib step types (stdlib.*) are built in and not listed.",
		Annotations: readOnly,
	}, listStepTypes(deps))

	mcp.AddTool(server, &mcp.Tool{
		Name:  "get_step_type",
		Title: "Read a step type",
		Description: "Return one registered step type: its inputDefinition (the inputs a step passes it) and spec (the container or pod it runs), and its etag. " +
			"Read it before changing it, and send the etag with update_step_type or delete_step_type.",
		Annotations: readOnly,
	}, getStepType(deps))

	mcp.AddTool(server, &mcp.Tool{
		Name:  "register_step_type",
		Title: "Register a step type",
		Description: "Register a new step type, or a new version of one, as the user, exactly as the Step Types page in launchbay does. Needs the configure scope. " +
			"A name and version that exist are refused. Step sequences naming the step type run its highest version, and today a second version of a name " +
			"makes every step sequence using that name fail to save or deploy (see get_guide topic step-types): change a step type with update_step_type instead. " +
			"Set dry_run to check it without registering it. Read get_guide topic step-types first.",
		Annotations: additive,
	}, registerStepType(deps))

	mcp.AddTool(server, &mcp.Tool{
		Name:  "update_step_type",
		Title: "Edit a step type in place",
		Description: "Replace one step type version's inputDefinition and spec, as the user, exactly as its page in launchbay does. Needs the configure scope. " +
			"This changes the version in place. Steps run the highest version of a name, so when this is the highest, every step sequence that uses the name runs the new definition from then on. " +
			"etag must be the one list_step_types or get_step_type returned; the edit is refused when the step type has changed since. " +
			"Set dry_run to check it without saving. Nothing is saved when it fails, and the error says why.",
		Annotations: destructive,
	}, updateStepType(deps))

	mcp.AddTool(server, &mcp.Tool{
		Name:  "delete_step_type",
		Title: "Delete a step type",
		Description: "Delete one step type version, as the user, exactly as the Step Types page in launchbay does. Needs the configure scope. " +
			"Steps run the highest version of a name, so deleting the highest changes every step sequence that uses the name: from then on each runs the next highest version, and its step fails if none is left. " +
			"etag must be the one list_step_types or get_step_type returned; the delete is refused when the step type has changed since. " +
			"Set dry_run to check it without deleting anything.",
		Annotations: destructive,
	}, deleteStepType(deps))

	mcp.AddTool(server, &mcp.Tool{
		Name:  "create_deploy",
		Title: "Deploy a version",
		Description: "Start a deploy of one of an application's versions to one deploy target, as the user. Needs the deploy scope. " +
			"deploy_target must give a value for every dimension that applies to it and be a valid combination (find them with list_deploy_targets), " +
			"except a rotating dimension, which may be left out for launchbay to pick the next value: the returned deploy_target says which; " +
			"a partial target fails and lists the deploy targets it could mean, and an invalid combination fails with the valid values. " +
			"The application's deployment requirements apply exactly as in the launchbay UI, and a deploy already in progress to the same target blocks a new one. " +
			"So does a rollout that has the target locked (locked_by_rollout in get_application): the error names the rollout, and the target is free again once the rollout has finished with it or has been stopped. " +
			"Nothing is deployed when it fails. Returns the new deploy; follow it with get_deploy. " +
			"For one version on several deploy targets, use create_rollout rather than calling this once per target.",
		Annotations: destructive,
	}, createDeploy(deps))

	mcp.AddTool(server, &mcp.Tool{
		Name:  "create_rollout",
		Title: "Roll a version out to several deploy targets",
		Description: "Start a rollout: one of an application's versions, to several of its deploy targets, in the order given, as the user. Needs the deploy scope. " +
			"Use it instead of several create_deploy calls when the user wants a version on more than one deploy target; use create_deploy for one. " +
			"mode says how: one_at_a_time finishes each deploy before starting the next and, unless on_failure is continue, ends at the first that does not succeed; all_at_once starts them all. " +
			"Every deploy target must be full and valid, exactly as for create_deploy, except that a rotating dimension's value must be named too. " +
			"The rollout is refused whole, and nothing is deployed, when any of its deploy targets would be refused a deploy now: " +
			"an invalid combination, a deployment requirement that refuses the version there, or a deploy already in progress there. The error names each target and why. " +
			"Each deploy is an ordinary deploy that names the rollout. Returns the rollout; follow it with get_rollout. Read the rollouts guide (get_guide) first.",
		Annotations: destructive,
	}, createRollout(deps))

	mcp.AddTool(server, &mcp.Tool{
		Name:  "get_rollout",
		Title: "Get a rollout and its deploy targets",
		Description: "Show one rollout of an application: its version, mode, status, who started it, and every deploy target in the rollout's order " +
			"with what has become of it: waiting, started (with its deploy's ID and status), refused (with the reason) or not reached. " +
			"For a rollout that did not succeed, ended_reason says why. Use get_deploy on a deploy_id for that deploy's steps and failure.",
		Annotations: readOnly,
	}, getRollout(deps))

	mcp.AddTool(server, &mcp.Tool{
		Name:  "stop_rollout",
		Title: "Stop a rollout",
		Description: "Tell a one_at_a_time rollout to start no more deploys, as the user. Needs the deploy scope. " +
			"The deploy under way is not cancelled: it runs to its end, the rollout is stopping until then, and the deploy targets after it are never deployed to by this rollout. " +
			"A stopped rollout does not resume; what it left is a new rollout. To end the deploy under way as well, use cancel_deploy on it. " +
			"Refused for an all_at_once rollout, which created every deploy when it was created, and for a rollout that has ended.",
		Annotations: destructive,
	}, stopRollout(deps))

	mcp.AddTool(server, &mcp.Tool{
		Name:  "list_rollouts",
		Title: "List an application's rollouts",
		Description: "List an application's rollouts, newest first, each with its ID, version, mode, status, how many deploy targets it names, " +
			"when it was created and finished and who started it. Returns at most `limit` rollouts (default 20, max 100); " +
			"when has_more is true, call again with offset set to next_offset. Use get_rollout for one rollout's deploy targets.",
		Annotations: readOnly,
	}, listRollouts(deps))

	mcp.AddTool(server, &mcp.Tool{
		Name:  "cancel_deploy",
		Title: "Cancel a deploy",
		Description: "Cancel a pending or running deploy in the user's organization. Needs the deploy scope. " +
			"By default (mode soft) the running step finishes and the deploy then stops, as cancelling; mode hard stops every step at once. " +
			"A deploy that has already finished cannot be cancelled.",
		Annotations: destructive,
	}, cancelDeploy(deps))

	mcp.AddTool(server, &mcp.Tool{
		Name:  "retire_open_value",
		Title: "Retire an open value",
		Description: "Retire one active value of an open dimension of an application, such as a branch that was merged. Needs the deploy scope. " +
			"The value loses its current version on every deploy target carrying it; its deploys stay in the history, and nothing runs against the infrastructure. " +
			"Deploying to it again makes it active. Refused while a deploy to the value has not finished, or a rollout has a deploy target with the value locked. " +
			"Find the active values with list_deploy_targets.",
		Annotations: destructive,
	}, retireOpenValue(deps))
}

type listApplicationsInput struct{}

// applicationSummary is one application as a model reads it. IDs are strings
// here: the schema the SDK infers for a uuid.UUID is a byte array.
type applicationSummary struct {
	ID                 string `json:"id"`
	Name               string `json:"name"`
	ApplicationGroup   string `json:"application_group"`
	ApplicationGroupID string `json:"application_group_id"`
}

func summarize(ref *service.ApplicationRef) applicationSummary {
	return applicationSummary{
		ID:                 ref.ID.String(),
		Name:               ref.Name,
		ApplicationGroup:   ref.ApplicationGroupName,
		ApplicationGroupID: ref.ApplicationGroupID.String(),
	}
}

type listApplicationsOutput struct {
	Applications []applicationSummary `json:"applications"`
}

func listApplications(deps Dependencies) mcp.ToolHandlerFor[listApplicationsInput, listApplicationsOutput] {
	return func(ctx context.Context, req *mcp.CallToolRequest, _ listApplicationsInput) (*mcp.CallToolResult, listApplicationsOutput, error) {
		out := listApplicationsOutput{Applications: []applicationSummary{}}
		ctx, principal, err := authorize(ctx, req, service.ScopeRead)
		if err != nil {
			return nil, out, err
		}

		groups, err := deps.ApplicationGroup.GetAllByOrganizationPublicID(ctx, principal.OrganizationID)
		if err != nil {
			return nil, out, toolError(err)
		}
		for _, g := range groups {
			apps, err := deps.Applications.GetAllByApplicationGroupPublicID(ctx, principal.OrganizationID, g.ID)
			if err != nil {
				return nil, out, toolError(err)
			}
			for _, a := range apps {
				out.Applications = append(out.Applications, applicationSummary{
					ID:                 a.ID.String(),
					Name:               a.Name,
					ApplicationGroup:   g.Name,
					ApplicationGroupID: g.ID.String(),
				})
			}
		}
		sort.Slice(out.Applications, func(i, j int) bool {
			return out.Applications[i].Name < out.Applications[j].Name
		})
		return nil, out, nil
	}
}

// formatTime is how every tool writes a time.
func formatTime(t time.Time) string {
	return t.UTC().Format(time.RFC3339)
}

func formatTimePtr(t *time.Time) string {
	if t == nil || t.IsZero() {
		return ""
	}
	return formatTime(*t)
}

func ptr[T any](v T) *T { return &v }
