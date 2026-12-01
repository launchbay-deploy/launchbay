package mcpserver

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"launchbay/internal/dto"
	"launchbay/internal/service"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	// defaultLogTail and maxLogTail bound get_deploy_logs, well below what
	// the log service itself allows: a model reads every line it is given.
	defaultLogTail = 200
	maxLogTail     = 1000
)

type listDeploysInput struct {
	Application   string            `json:"application,omitempty" jsonschema:"Only this application's deploys: its ID from list_applications, or its exact name"`
	DeployTarget  map[string]string `json:"deploy_target,omitempty" jsonschema:"Only deploys whose deploy target has all of these dimension values, such as {\"environment\": \"prod\"}; give some or all dimensions"`
	Status        []string          `json:"status,omitempty" jsonschema:"Only deploys in one of these statuses: pending, accepted, running, success, failure, cancelling, cancelled"`
	StartedAfter  string            `json:"started_after,omitempty" jsonschema:"Only deploys started at or after this time, RFC 3339 (2026-09-01T12:00:00Z) or a date (2026-09-01)"`
	StartedBefore string            `json:"started_before,omitempty" jsonschema:"Only deploys started before this time, RFC 3339 or a date"`
	Limit         int               `json:"limit,omitempty" jsonschema:"How many deploys to return; default 20, at most 100"`
	Offset        int               `json:"offset,omitempty" jsonschema:"How many of the newest matching deploys to skip, for the next page"`
}

type deploySummary struct {
	ID            string                 `json:"id"`
	Application   string                 `json:"application"`
	ApplicationID string                 `json:"application_id"`
	Version       string                 `json:"version"`
	Status        string                 `json:"status"`
	DeployTarget  map[string]string      `json:"deploy_target"`
	Started       string                 `json:"started"`
	Finished      string                 `json:"finished,omitempty"`
	StartedBy     string                 `json:"started_by,omitempty"`
	ConnectedApp  string                 `json:"connected_app,omitempty" jsonschema:"The connected app the user started it through, such as Claude, if any"`
	Rollout       string                 `json:"rollout,omitempty" jsonschema:"The ID of the rollout that made the deploy; absent for a deploy made on its own. Read the rollout with get_rollout"`
	Forced        *dto.DeployForcedModel `json:"forced,omitempty" jsonschema:"Set when the deploy was forced past the application's deployment requirements: why, the deployment rules it broke, and who forced it"`
}

type listDeploysOutput struct {
	Deploys    []deploySummary `json:"deploys" jsonschema:"Matching deploys, newest first"`
	Count      int             `json:"count"`
	Limit      int             `json:"limit"`
	HasMore    bool            `json:"has_more" jsonschema:"Whether more matching deploys follow"`
	NextOffset int             `json:"next_offset,omitempty" jsonschema:"The offset for the next page, when has_more"`
}

func listDeploys(deps Dependencies) mcp.ToolHandlerFor[listDeploysInput, listDeploysOutput] {
	return func(ctx context.Context, req *mcp.CallToolRequest, in listDeploysInput) (*mcp.CallToolResult, listDeploysOutput, error) {
		var out listDeploysOutput
		ctx, principal, err := authorize(ctx, req, service.ScopeRead)
		if err != nil {
			return nil, out, err
		}
		org := principal.OrganizationID

		search := service.DeploySearch{
			Target:   in.DeployTarget,
			Statuses: in.Status,
			Limit:    in.Limit,
			Offset:   in.Offset,
		}
		if strings.TrimSpace(in.Application) != "" {
			ref, err := deps.Applications.Resolve(ctx, org, in.Application)
			if err != nil {
				return nil, out, toolError(err)
			}
			search.ApplicationID = &ref.ID
		}
		if search.StartedAfter, err = parseTime("started_after", in.StartedAfter); err != nil {
			return nil, out, err
		}
		if search.StartedBefore, err = parseTime("started_before", in.StartedBefore); err != nil {
			return nil, out, err
		}

		result, err := deps.Deploys.Search(ctx, org, search)
		if err != nil {
			return nil, out, toolError(err)
		}

		out.Deploys = make([]deploySummary, len(result.Deploys))
		for i, d := range result.Deploys {
			out.Deploys[i] = deploySummary{
				ID:            d.ID.String(),
				Application:   d.Application.Name,
				ApplicationID: d.Application.ID.String(),
				Version:       d.Version,
				Status:        string(d.Status),
				DeployTarget:  d.Targets,
				Started:       formatTime(d.Started),
				Finished:      formatTimePtr(d.Finished),
				StartedBy:     startedBy(d.CreatedBy),
				ConnectedApp:  connectedAppName(d.ConnectedApp),
				Rollout:       rolloutID(d.Rollout),
				Forced:        d.Forced,
			}
		}
		out.Count = len(out.Deploys)
		out.Limit = result.Limit
		out.HasMore = result.HasMore
		if result.HasMore {
			out.NextOffset = in.Offset + len(out.Deploys)
		}
		return nil, out, nil
	}
}

// parseTime reads a time filter: RFC 3339, or a date meaning its start in UTC.
func parseTime(field, value string) (*time.Time, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil, nil
	}
	for _, layout := range []string{time.RFC3339, "2006-01-02"} {
		if t, err := time.Parse(layout, value); err == nil {
			return &t, nil
		}
	}
	return nil, fmt.Errorf("%s must be an RFC 3339 time such as 2026-09-01T12:00:00Z or a date such as 2026-09-01, not %q", field, value)
}

func startedBy(user *dto.DeployCreatedByModel) string {
	if user == nil {
		return ""
	}
	if user.Name != "" && user.Name != user.Username {
		return fmt.Sprintf("%s (%s)", user.Name, user.Username)
	}
	return user.Username
}

func connectedAppName(app *dto.ConnectedAppReferenceResponseModel) string {
	if app == nil {
		return ""
	}
	return app.Name
}

// rolloutID is the ID of the rollout that made a deploy, or nothing for a
// deploy made on its own.
func rolloutID(rollout *dto.RolloutReferenceResponseModel) string {
	if rollout == nil {
		return ""
	}
	return rollout.ID.String()
}

type getDeployInput struct {
	DeployID string `json:"deploy_id" jsonschema:"The deploy's ID, from list_deploys or get_application"`
}

type deployStep struct {
	ID        string `json:"id"`
	Hook      string `json:"hook" jsonschema:"The hook the step runs in: pre, execute, post or onFailure"`
	Index     int    `json:"index"`
	Name      string `json:"name,omitempty"`
	Type      string `json:"type"`
	Status    string `json:"status"`
	Started   string `json:"started,omitempty"`
	Completed string `json:"completed,omitempty"`
	Error     string `json:"error,omitempty"`
}

// targetVariableValue is what one target variable gave a deploy: a literal
// value, or for a secret-valued target variable the secret it was pinned to.
// Never a secret's value or its placeholder.
type targetVariableValue struct {
	Value  *string               `json:"value,omitempty" jsonschema:"The literal value; an empty string is a value. Absent for a secret-valued target variable"`
	Secret *targetVariableSecret `json:"secret,omitempty" jsonschema:"The secret a secret-valued target variable was pinned to. Absent for a literal value"`
}

type targetVariableSecret struct {
	Name    string `json:"name"`
	Scope   string `json:"scope" jsonschema:"Where the secret was found: organization, application_group or application"`
	Backend string `json:"backend" jsonschema:"The backend holding the secret"`
}

type getDeployOutput struct {
	ID              string                         `json:"id"`
	Application     applicationSummary             `json:"application"`
	Version         string                         `json:"version"`
	VersionID       string                         `json:"version_id"`
	Status          string                         `json:"status"`
	DeployTarget    map[string]string              `json:"deploy_target"`
	TargetVariables map[string]targetVariableValue `json:"target_variables" jsonschema:"The target variables the deploy ran with, by name, as resolved for its deploy target when it was created; a target variable with no value for the deploy target is absent"`
	Started         string                         `json:"started"`
	Finished        string                         `json:"finished,omitempty"`
	StartedBy       string                         `json:"started_by,omitempty"`
	ConnectedApp    string                         `json:"connected_app,omitempty" jsonschema:"The connected app the user started it through, such as Claude, if any"`
	Rollout         string                         `json:"rollout,omitempty" jsonschema:"The ID of the rollout that made the deploy; absent for a deploy made on its own. Read the rollout with get_rollout"`
	Forced          *dto.DeployForcedModel         `json:"forced,omitempty" jsonschema:"Set when the deploy was forced past the application's deployment requirements: why, the deployment rules it broke, and who forced it"`
	Steps           []deployStep                   `json:"steps" jsonschema:"Every step in the order they run"`
	FailingStep     *deployStep                    `json:"failing_step,omitempty" jsonschema:"The first step that failed, with its error"`
	Summary         string                         `json:"summary" jsonschema:"One line saying how the deploy went"`
}

func getDeploy(deps Dependencies) mcp.ToolHandlerFor[getDeployInput, getDeployOutput] {
	return func(ctx context.Context, req *mcp.CallToolRequest, in getDeployInput) (*mcp.CallToolResult, getDeployOutput, error) {
		var out getDeployOutput
		ctx, principal, err := authorize(ctx, req, service.ScopeRead)
		if err != nil {
			return nil, out, err
		}
		ref, dep, err := findDeploy(ctx, deps, principal.OrganizationID, in.DeployID)
		if err != nil {
			return nil, out, err
		}

		out = getDeployOutput{
			ID:              dep.ID.String(),
			Application:     summarize(ref),
			Version:         dep.Version,
			VersionID:       dep.VersionID.String(),
			Status:          string(dep.Status),
			DeployTarget:    dep.Targets,
			TargetVariables: toTargetVariableValues(dep.TargetVariables),
			Started:         formatTime(dep.Started),
			Finished:        formatTimePtr(dep.Finished),
			StartedBy:       startedBy(dep.CreatedBy),
			ConnectedApp:    connectedAppName(dep.ConnectedApp),
			Rollout:         rolloutID(dep.Rollout),
			Forced:          dep.Forced,
			Steps:           make([]deployStep, len(dep.Steps)),
		}
		for i, s := range dep.Steps {
			out.Steps[i] = deployStep{
				ID:        s.ID.String(),
				Hook:      s.Hook,
				Index:     s.StepIndex,
				Name:      s.StepName,
				Type:      s.StepType,
				Status:    s.Status,
				Started:   formatTimePtr(s.StartedAt),
				Completed: formatTimePtr(s.CompletedAt),
				Error:     s.ErrorMessage,
			}
			if out.FailingStep == nil && s.Status == "failure" {
				failing := out.Steps[i]
				out.FailingStep = &failing
			}
		}
		out.Summary = deploySummaryLine(out)
		return nil, out, nil
	}
}

func deploySummaryLine(d getDeployOutput) string {
	what := fmt.Sprintf("Deploy of %s %s to %s", d.Application.Name, d.Version, formatTarget(d.DeployTarget))
	switch {
	case d.FailingStep != nil:
		step := d.FailingStep.Name
		if step == "" {
			step = fmt.Sprintf("%s step %d", d.FailingStep.Hook, d.FailingStep.Index)
		}
		line := fmt.Sprintf("%s is %s: step %q (%s) failed", what, d.Status, step, d.FailingStep.Hook)
		if d.FailingStep.Error != "" {
			line += ": " + d.FailingStep.Error
		}
		return line
	case d.Status == "failure":
		return what + " failed without a failing step; read get_deploy_logs for the whole deploy"
	default:
		return fmt.Sprintf("%s is %s", what, d.Status)
	}
}

// formatTarget writes a deploy target as dimension=value pairs in dimension
// order.
func formatTarget(target map[string]string) string {
	dimensions := make([]string, 0, len(target))
	for dimension := range target {
		dimensions = append(dimensions, dimension)
	}
	sort.Strings(dimensions)
	pairs := make([]string, len(dimensions))
	for i, dimension := range dimensions {
		pairs[i] = dimension + "=" + target[dimension]
	}
	return strings.Join(pairs, ", ")
}

// findDeploy finds a deploy in the organization, with its steps.
func findDeploy(ctx context.Context, deps Dependencies, org uuid.UUID, deployID string) (*service.ApplicationRef, *dto.DeployDetailResponseModel, error) {
	id, err := uuid.Parse(strings.TrimSpace(deployID))
	if err != nil {
		return nil, nil, fmt.Errorf("deploy_id must be a deploy's ID, such as one from list_deploys; %q is not one", deployID)
	}
	ref, err := deps.Deploys.Locate(ctx, org, id)
	if err != nil {
		return nil, nil, toolError(err)
	}
	dep, err := deps.Deploys.GetByPublicID(ctx, id, org, ref.ApplicationGroupID, ref.ID)
	if err != nil {
		return nil, nil, toolError(err)
	}
	return ref, dep, nil
}

type getDeployLogsInput struct {
	DeployID string `json:"deploy_id" jsonschema:"The deploy's ID, from list_deploys or get_application"`
	Step     string `json:"step,omitempty" jsonschema:"Only this step's lines: the step's ID or name, from get_deploy; leave out for the whole deploy"`
	Tail     int    `json:"tail,omitempty" jsonschema:"How many of the last lines to return; default 200, at most 1000"`
}

type getDeployLogsOutput struct {
	DeployID  string `json:"deploy_id"`
	Step      string `json:"step,omitempty" jsonschema:"The step read, when one was asked for"`
	StepID    string `json:"step_id,omitempty"`
	Lines     int    `json:"lines" jsonschema:"How many lines log holds"`
	Truncated bool   `json:"truncated" jsonschema:"Whether earlier lines were left out"`
	Log       string `json:"log" jsonschema:"The lines, oldest first, one per line"`
}

func getDeployLogs(deps Dependencies) mcp.ToolHandlerFor[getDeployLogsInput, getDeployLogsOutput] {
	return func(ctx context.Context, req *mcp.CallToolRequest, in getDeployLogsInput) (*mcp.CallToolResult, getDeployLogsOutput, error) {
		var out getDeployLogsOutput
		ctx, principal, err := authorize(ctx, req, service.ScopeRead)
		if err != nil {
			return nil, out, err
		}
		org := principal.OrganizationID
		ref, dep, err := findDeploy(ctx, deps, org, in.DeployID)
		if err != nil {
			return nil, out, err
		}

		stepNames := make(map[uuid.UUID]string, len(dep.Steps))
		for _, s := range dep.Steps {
			stepNames[s.ID] = stepLabel(s)
		}

		query := service.DeployLogQuery{Tail: in.Tail}
		if query.Tail <= 0 {
			query.Tail = defaultLogTail
		}
		query.Tail = min(query.Tail, maxLogTail)
		if strings.TrimSpace(in.Step) != "" {
			step, err := findStep(dep.Steps, in.Step)
			if err != nil {
				return nil, out, err
			}
			query.StepID = &step.ID
			out.Step = stepLabel(*step)
			out.StepID = step.ID.String()
		}

		logs, err := deps.DeployLogs.GetLogs(ctx, org, ref.ApplicationGroupID, ref.ID, dep.ID, query)
		if err != nil {
			return nil, out, toolError(err)
		}

		var b strings.Builder
		for _, line := range logs.Lines {
			b.WriteString(formatTime(line.Timestamp))
			if query.StepID == nil && line.StepID != nil {
				b.WriteString(" [")
				b.WriteString(stepNames[*line.StepID])
				b.WriteString("]")
			}
			b.WriteString(" ")
			b.WriteString(line.Line)
			b.WriteString("\n")
		}
		out.DeployID = dep.ID.String()
		out.Lines = len(logs.Lines)
		out.Truncated = logs.Truncated
		out.Log = b.String()
		return nil, out, nil
	}
}

// stepLabel is how a step is named in a log: its name, or its hook and index
// when it has none.
func stepLabel(s dto.DeployStepResponseModel) string {
	if s.StepName != "" {
		return s.StepName
	}
	return fmt.Sprintf("%s#%d", s.Hook, s.StepIndex)
}

// findStep finds one of a deploy's steps by ID or by name. A name several
// steps share is an error listing their IDs.
func findStep(steps []dto.DeployStepResponseModel, idOrName string) (*dto.DeployStepResponseModel, error) {
	idOrName = strings.TrimSpace(idOrName)
	if id, err := uuid.Parse(idOrName); err == nil {
		for i := range steps {
			if steps[i].ID == id {
				return &steps[i], nil
			}
		}
		return nil, fmt.Errorf("step %s not found in this deploy", idOrName)
	}

	var matches []*dto.DeployStepResponseModel
	for i := range steps {
		if steps[i].StepName == idOrName || stepLabel(steps[i]) == idOrName {
			matches = append(matches, &steps[i])
		}
	}
	switch len(matches) {
	case 0:
		names := make([]string, len(steps))
		for i, s := range steps {
			names[i] = stepLabel(s)
		}
		if len(names) == 0 {
			return nil, errors.New("this deploy has no steps; leave out step to read the whole deploy's log")
		}
		return nil, fmt.Errorf("no step named %q in this deploy; its steps are: %s", idOrName, strings.Join(names, ", "))
	case 1:
		return matches[0], nil
	}
	ids := make([]string, len(matches))
	for i, m := range matches {
		ids[i] = fmt.Sprintf("%s (%s hook, id %s)", idOrName, m.Hook, m.ID)
	}
	return nil, fmt.Errorf("%d steps are named %q; use a step ID instead: %s", len(matches), idOrName, strings.Join(ids, "; "))
}

func toTargetVariableValues(values map[string]dto.TargetVariableValueResponseModel) map[string]targetVariableValue {
	out := make(map[string]targetVariableValue, len(values))
	for name, value := range values {
		shown := targetVariableValue{Value: value.Value}
		if value.Secret != nil {
			shown.Secret = &targetVariableSecret{Name: value.Secret.Name, Scope: value.Secret.Scope, Backend: value.Secret.Backend}
		}
		out[name] = shown
	}
	return out
}
