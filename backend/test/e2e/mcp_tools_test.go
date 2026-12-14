package e2e

import (
	"context"
	"encoding/json"
	"fmt"
	"launchbay/ent"
	deployent "launchbay/ent/deploy"
	deploystepent "launchbay/ent/deploystep"
	"launchbay/internal/deploy_logger"
	"launchbay/internal/repository"
	"launchbay/internal/secretref"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The read tools, called the way Claude calls them: the go-sdk MCP client
// over HTTP with a grant's access token, against deploys seeded in the
// database.

// shop is alpha's application with a real deploy history:
//
//	dimensions  environment: dev, prod   region: eu, us
//	rule        environment=dev only in region eu
//	valid       dev/eu, prod/eu, prod/us
//
// Versions 1.0.0, 1.1.0, 2.0.0 (semver). Live: 1.0.0 on prod/eu, 1.1.0 on
// dev/eu, and 1.0.0 on staging/eu, which the dimension group no longer
// permits. 2.0.0 failed on prod/us and is running on dev/eu.
type shopFixture struct {
	app                               *ent.Application
	v100, v110, v200                  *ent.Version
	prodEU, devEU, prodUSFailed       *ent.Deploy
	stagingEU, devEURunning, otherApp *ent.Deploy
	build, migrate, notify            *ent.DeployStep
	betaDeploy                        *ent.Deploy
	alphaDefaultApp, betaDefaultApp   *ent.Application
}

func seedShop(t *testing.T, f *mcpFixture) *shopFixture {
	t.Helper()
	ctx := context.Background()
	c := f.client
	now := time.Now().UTC().Truncate(time.Second)

	dims, err := c.DimensionGroup.Create().
		SetPublicID(uuid.New()).
		SetName("shop-dims").
		SetOrganizationID(f.alpha.org.ID).
		SetConfig(map[string]interface{}{
			"dimensions": map[string]interface{}{
				"environment": []string{"dev", "prod"},
				"region":      []string{"eu", "us"},
			},
			"rules": []interface{}{map[string]interface{}{
				"when":      map[string]interface{}{"environment": []string{"dev"}},
				"then":      map[string]interface{}{"region": []string{"eu"}},
				"rule_type": "restrict",
			}},
		}).
		Save(ctx)
	require.NoError(t, err)

	app, err := c.Application.Create().
		SetPublicID(uuid.New()).
		SetName("shop").
		SetApplicationgroupID(f.alpha.appGroup.ID).
		SetDimensiongroupID(dims.ID).
		SetStepSequenceDefinition(testStepSequence()).
		SetVersionRequirements(semverType("")).
		Save(ctx)
	require.NoError(t, err)

	s := &shopFixture{app: app}
	version := func(v string, age time.Duration) *ent.Version {
		ver, err := c.Version.Create().SetPublicID(uuid.New()).SetVersion(v).SetApplicationID(app.ID).
			SetCreatedAt(now.Add(-age)).Save(ctx)
		require.NoError(t, err)
		return ver
	}
	s.v100 = version("1.0.0", 10*time.Hour)
	s.v110 = version("1.1.0", 9*time.Hour)
	s.v200 = version("2.0.0", 8*time.Hour)

	deploy := func(app *ent.Application, ver *ent.Version, status string, target map[string]string, age time.Duration) *ent.Deploy {
		create := c.Deploy.Create().
			SetApplication(app).
			SetVersion(ver).
			SetStatus(deployent.Status(status)).
			SetTargets(target).
			SetStarted(now.Add(-age)).
			SetCreatedByUserID(f.alpha.user.ID)
		if status != "running" {
			create.SetFinished(now.Add(-age + time.Minute))
		}
		d, err := create.Save(ctx)
		require.NoError(t, err)
		return d
	}
	live := func(d *ent.Deploy, ver *ent.Version) {
		_, err := c.ApplicationCurrentVersion.Create().
			SetApplicationID(app.ID).
			SetDimensionCombination(d.Targets).
			SetCurrentVersionID(ver.ID).
			SetCurrentDeployID(d.ID).
			Save(ctx)
		require.NoError(t, err)
	}

	s.stagingEU = deploy(app, s.v100, "success", map[string]string{"environment": "staging", "region": "eu"}, 5*time.Hour)
	live(s.stagingEU, s.v100)
	s.prodEU = deploy(app, s.v100, "success", map[string]string{"environment": "prod", "region": "eu"}, 4*time.Hour)
	live(s.prodEU, s.v100)
	s.devEU = deploy(app, s.v110, "success", map[string]string{"environment": "dev", "region": "eu"}, 3*time.Hour)
	live(s.devEU, s.v110)
	s.prodUSFailed = deploy(app, s.v200, "failure", map[string]string{"environment": "prod", "region": "us"}, 2*time.Hour)
	// The target variable values the deploy was created with, as a deploy
	// keeps them in its variables: an empty string is a value, and a
	// secret-valued one is kept as the placeholder of the secret it was
	// pinned to.
	s.prodUSFailed, err = s.prodUSFailed.Update().
		SetVariables(map[string]any{"vars": map[string]any{
			"DB_HOST": "db.prod-us", "BANNER": "", "DB_CREDS": "__LB_SECRET_0123456789abcdef__",
		}}).
		SetSecretReferences([]secretref.DeployReference{{
			Name: "DB_CREDS_2", SecretID: uuid.New(), Scope: "application", Backend: "database",
			Token: "__LB_SECRET_0123456789abcdef__", TargetVariable: "DB_CREDS",
		}}).
		Save(ctx)
	require.NoError(t, err)
	s.devEURunning = deploy(app, s.v200, "running", map[string]string{"environment": "dev", "region": "eu"}, time.Hour)

	var err2 error
	s.alphaDefaultApp, err2 = c.Version.QueryApplication(f.alpha.version).Only(ctx)
	require.NoError(t, err2)
	s.otherApp = deploy(s.alphaDefaultApp, f.alpha.version, "success", map[string]string{"environment": "dev"}, 6*time.Hour)

	s.betaDefaultApp, err2 = c.Version.QueryApplication(f.beta.version).Only(ctx)
	require.NoError(t, err2)
	s.betaDeploy, err2 = c.Deploy.Create().
		SetApplication(s.betaDefaultApp).
		SetVersion(f.beta.version).
		SetStatus(deployent.StatusFailure).
		SetTargets(map[string]string{"environment": "dev"}).
		Save(ctx)
	require.NoError(t, err2)

	step := func(hook string, index int, name, status, errMsg string) *ent.DeployStep {
		st, err := c.DeployStep.Create().
			SetDeployID(s.prodUSFailed.ID).
			SetHookName(hook).
			SetStepIndex(index).
			SetStepName(name).
			SetStepType("stdlib.shell").
			SetStepConfig(map[string]interface{}{}).
			SetStatus(deploystepent.Status(status)).
			SetErrorMessage(errMsg).
			Save(ctx)
		require.NoError(t, err)
		return st
	}
	// Created out of run order: the tools must put them back in it.
	s.notify = step("onFailure", 0, "notify", "success", "")
	s.migrate = step("execute", 1, "migrate", "failure", "migration 42 failed: column exists")
	s.build = step("execute", 0, "build", "success", "")

	write := func(st *ent.DeployStep, lines ...string) {
		logger := deploy_logger.NewDeployLogger(s.prodUSFailed.ID, s.prodUSFailed.PublicID,
			repository.NewDeployRepository(c), repository.NewDeployLogRepository(c), repository.NewLogLineRepository(c), nil)
		if st != nil {
			logger.SetStep(st.ID)
		}
		require.NoError(t, logger.WriteLines(ctx, lines))
		require.NoError(t, logger.Flush(ctx))
	}
	write(nil, "deploy starting")
	write(s.build, "build 1", "build 2")
	write(s.migrate, "migrate 1", "migrate 2", "migrate 3", "ERROR migration 42 failed")
	write(s.notify, "notified")

	return s
}

// callTool calls a tool and returns its result, tool errors included.
func callTool(t *testing.T, session *mcp.ClientSession, name string, args map[string]any) *mcp.CallToolResult {
	t.Helper()
	res, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
	require.NoError(t, err, "a tool error is a result, not a protocol error")
	return res
}

// callToolOK calls a tool that must succeed and decodes its structured output.
func callToolOK[T any](t *testing.T, session *mcp.ClientSession, name string, args map[string]any) T {
	t.Helper()
	res := callTool(t, session, name, args)
	require.False(t, res.IsError, "%s failed: %s", name, toolText(res))
	raw, err := json.Marshal(res.StructuredContent)
	require.NoError(t, err)
	var out T
	require.NoError(t, json.Unmarshal(raw, &out))
	return out
}

// callToolErr calls a tool that must fail and returns its error text.
func callToolErr(t *testing.T, session *mcp.ClientSession, name string, args map[string]any) string {
	t.Helper()
	res := callTool(t, session, name, args)
	require.True(t, res.IsError, "%s should fail, got %s", name, toolText(res))
	return toolText(res)
}

func toolText(res *mcp.CallToolResult) string {
	var parts []string
	for _, c := range res.Content {
		if text, ok := c.(*mcp.TextContent); ok {
			parts = append(parts, text.Text)
		}
	}
	return strings.Join(parts, "\n")
}

func (f *mcpFixture) readSession(t *testing.T, tn *tenant) *mcp.ClientSession {
	t.Helper()
	session, err := f.mcpSession(t, f.connect(t, tn, f.register(t, "Claude")))
	require.NoError(t, err)
	return session
}

type toolVersion struct {
	Version string `json:"version"`
	ID      string `json:"id"`
}

type toolApplication struct {
	Application struct {
		ID               string `json:"id"`
		Name             string `json:"name"`
		ApplicationGroup string `json:"application_group"`
	} `json:"application"`
	OrderingRule  string        `json:"ordering_rule"`
	LatestVersion *toolVersion  `json:"latest_version"`
	Versions      []toolVersion `json:"versions"`
	VersionCount  int           `json:"version_count"`
	DeployTargets []struct {
		DeployTarget map[string]string `json:"deploy_target"`
		Live         *struct {
			Version  string `json:"version"`
			DeployID string `json:"deploy_id"`
		} `json:"live"`
		AvailableUpgrade  *toolVersion `json:"available_upgrade"`
		AvailableUpgrades int          `json:"available_upgrades"`
		InProgress        []struct {
			DeployID string `json:"deploy_id"`
			Version  string `json:"version"`
		} `json:"in_progress"`
	} `json:"deploy_targets"`
	InvalidCombinations []map[string]string `json:"invalid_combinations"`
}

type toolDeployTargets struct {
	Dimensions    []string            `json:"dimensions"`
	ValidValues   map[string][]string `json:"valid_values"`
	DeployTargets []map[string]string `json:"deploy_targets"`
	Count         int                 `json:"count"`
}

type toolDeploys struct {
	Deploys []struct {
		ID           string            `json:"id"`
		Application  string            `json:"application"`
		Version      string            `json:"version"`
		Status       string            `json:"status"`
		DeployTarget map[string]string `json:"deploy_target"`
		Started      string            `json:"started"`
		StartedBy    string            `json:"started_by"`
	} `json:"deploys"`
	Count      int  `json:"count"`
	Limit      int  `json:"limit"`
	HasMore    bool `json:"has_more"`
	NextOffset int  `json:"next_offset"`
}

func (d toolDeploys) ids() []string {
	ids := make([]string, len(d.Deploys))
	for i, dep := range d.Deploys {
		ids[i] = dep.ID
	}
	return ids
}

func ids(deploys ...*ent.Deploy) []string {
	out := make([]string, len(deploys))
	for i, d := range deploys {
		out[i] = d.PublicID.String()
	}
	return out
}

type toolStep struct {
	ID     string `json:"id"`
	Hook   string `json:"hook"`
	Index  int    `json:"index"`
	Name   string `json:"name"`
	Status string `json:"status"`
	Error  string `json:"error"`
}

type toolDeploy struct {
	ID              string                        `json:"id"`
	Status          string                        `json:"status"`
	Version         string                        `json:"version"`
	Target          map[string]string             `json:"deploy_target"`
	StartedBy       string                        `json:"started_by"`
	ConnectedApp    string                        `json:"connected_app"`
	Steps           []toolStep                    `json:"steps"`
	FailingStep     *toolStep                     `json:"failing_step"`
	Summary         string                        `json:"summary"`
	TargetVariables map[string]toolTargetVariable `json:"target_variables"`
	Application     struct {
		Name string `json:"name"`
	} `json:"application"`
}

type toolTargetVariable struct {
	Value  *string `json:"value"`
	Secret *struct {
		Name    string `json:"name"`
		Scope   string `json:"scope"`
		Backend string `json:"backend"`
	} `json:"secret"`
}

type toolLogs struct {
	Step      string `json:"step"`
	StepID    string `json:"step_id"`
	Lines     int    `json:"lines"`
	Truncated bool   `json:"truncated"`
	Log       string `json:"log"`
}

func (l toolLogs) texts() []string {
	var out []string
	for _, line := range strings.Split(strings.TrimSuffix(l.Log, "\n"), "\n") {
		// "<time> [step] text" or "<time> text"
		_, rest, _ := strings.Cut(line, " ")
		out = append(out, rest)
	}
	return out
}

var readTools = []string{"list_applications", "get_application", "get_version", "list_deploy_targets", "list_deploys", "get_deploy", "get_deploy_logs", "get_skill", "get_guide"}

func TestMCP_ReadToolsAreListedReadOnly(t *testing.T) {
	f := setupMCP(t, true)
	session := f.readSession(t, f.alpha)

	tools, err := session.ListTools(context.Background(), nil)
	require.NoError(t, err)
	byName := map[string]*mcp.Tool{}
	for _, tool := range tools.Tools {
		byName[tool.Name] = tool
	}
	for _, name := range readTools {
		tool := byName[name]
		require.NotNil(t, tool, "%s is listed", name)
		require.NotNil(t, tool.Annotations, name)
		assert.True(t, tool.Annotations.ReadOnlyHint, "%s is read-only", name)
		assert.Greater(t, len(tool.Description), 80, "%s has a description a model can choose by", name)
		assert.NotNil(t, tool.InputSchema, name)
	}
}

func TestMCP_GetApplication(t *testing.T) {
	f := setupMCP(t, true)
	shop := seedShop(t, f)
	session := f.readSession(t, f.alpha)

	byName := callToolOK[toolApplication](t, session, "get_application", map[string]any{"application": "shop"})
	byID := callToolOK[toolApplication](t, session, "get_application", map[string]any{"application": shop.app.PublicID.String()})
	assert.Equal(t, byName, byID, "an application is the same by name and by ID")

	a := byName
	assert.Equal(t, shop.app.PublicID.String(), a.Application.ID)
	assert.Equal(t, "group-alpha", a.Application.ApplicationGroup)
	assert.Equal(t, "semver", a.OrderingRule)
	require.NotNil(t, a.LatestVersion)
	assert.Equal(t, "2.0.0", a.LatestVersion.Version)
	assert.Equal(t, 3, a.VersionCount)
	assert.Equal(t, []string{"2.0.0", "1.1.0", "1.0.0"}, []string{a.Versions[0].Version, a.Versions[1].Version, a.Versions[2].Version})

	// Only valid combinations are deploy targets; staging/eu is not live
	// anywhere the tool reports it.
	targets := map[string]int{}
	for i, dt := range a.DeployTargets {
		targets[dt.DeployTarget["environment"]+"/"+dt.DeployTarget["region"]] = i
	}
	assert.Len(t, targets, 3)
	require.Contains(t, targets, "prod/eu")
	require.Contains(t, targets, "dev/eu")
	require.Contains(t, targets, "prod/us")
	assert.NotContains(t, targets, "staging/eu")
	assert.Equal(t, []map[string]string{{"environment": "staging", "region": "eu"}}, a.InvalidCombinations)

	prodEU := a.DeployTargets[targets["prod/eu"]]
	require.NotNil(t, prodEU.Live)
	assert.Equal(t, "1.0.0", prodEU.Live.Version)
	assert.Equal(t, shop.prodEU.PublicID.String(), prodEU.Live.DeployID)
	require.NotNil(t, prodEU.AvailableUpgrade)
	assert.Equal(t, "2.0.0", prodEU.AvailableUpgrade.Version, "the newest upgrade is named")
	assert.Equal(t, 2, prodEU.AvailableUpgrades)

	devEU := a.DeployTargets[targets["dev/eu"]]
	require.NotNil(t, devEU.Live)
	assert.Equal(t, "1.1.0", devEU.Live.Version)
	require.NotNil(t, devEU.AvailableUpgrade)
	assert.Equal(t, "2.0.0", devEU.AvailableUpgrade.Version)
	assert.Equal(t, 1, devEU.AvailableUpgrades)
	require.Len(t, devEU.InProgress, 1)
	assert.Equal(t, shop.devEURunning.PublicID.String(), devEU.InProgress[0].DeployID)

	prodUS := a.DeployTargets[targets["prod/us"]]
	assert.Nil(t, prodUS.Live, "a failed deploy is not live")
	assert.Nil(t, prodUS.AvailableUpgrade)

	t.Run("an unknown application is not found", func(t *testing.T) {
		assert.Contains(t, callToolErr(t, session, "get_application", map[string]any{"application": "nope"}), "not found")
		assert.Contains(t, callToolErr(t, session, "get_application", map[string]any{"application": uuid.NewString()}), "not found")
	})
	t.Run("names match ignoring case", func(t *testing.T) {
		assert.Equal(t, a, callToolOK[toolApplication](t, session, "get_application", map[string]any{"application": "SHOP"}))
	})
}

func TestMCP_ListDeployTargets(t *testing.T) {
	f := setupMCP(t, true)
	seedShop(t, f)
	session := f.readSession(t, f.alpha)

	all := callToolOK[toolDeployTargets](t, session, "list_deploy_targets", map[string]any{"application": "shop"})
	assert.Equal(t, []string{"environment", "region"}, all.Dimensions)
	assert.Equal(t, []map[string]string{
		{"environment": "dev", "region": "eu"},
		{"environment": "prod", "region": "eu"},
		{"environment": "prod", "region": "us"},
	}, all.DeployTargets, "only valid combinations, never dev/us")
	assert.Equal(t, 3, all.Count)
	assert.Equal(t, map[string][]string{"environment": {"dev", "prod"}, "region": {"eu", "us"}}, all.ValidValues)

	prod := callToolOK[toolDeployTargets](t, session, "list_deploy_targets",
		map[string]any{"application": "shop", "deploy_target": map[string]string{"environment": "prod"}})
	assert.Equal(t, []map[string]string{
		{"environment": "prod", "region": "eu"},
		{"environment": "prod", "region": "us"},
	}, prod.DeployTargets)

	none := callToolOK[toolDeployTargets](t, session, "list_deploy_targets",
		map[string]any{"application": "shop", "deploy_target": map[string]string{"environment": "dev", "region": "us"}})
	assert.Empty(t, none.DeployTargets, "dev/us is not a valid combination")
	assert.Equal(t, 0, none.Count)

	msg := callToolErr(t, session, "list_deploy_targets",
		map[string]any{"application": "shop", "deploy_target": map[string]string{"tier": "gold"}})
	assert.Contains(t, msg, `"tier"`)
	assert.Contains(t, msg, "environment, region")
}

func TestMCP_ListDeploys(t *testing.T) {
	f := setupMCP(t, true)
	s := seedShop(t, f)
	session := f.readSession(t, f.alpha)
	list := func(args map[string]any) toolDeploys {
		t.Helper()
		return callToolOK[toolDeploys](t, session, "list_deploys", args)
	}

	t.Run("everything in the organization, newest first", func(t *testing.T) {
		got := list(map[string]any{})
		assert.Equal(t, ids(s.devEURunning, s.prodUSFailed, s.devEU, s.prodEU, s.stagingEU, s.otherApp), got.ids(),
			"beta's deploy is not listed")
		assert.False(t, got.HasMore)
		assert.Equal(t, 20, got.Limit)
		first := got.Deploys[0]
		assert.Equal(t, "shop", first.Application)
		assert.Equal(t, "2.0.0", first.Version)
		assert.Equal(t, "running", first.Status)
		assert.Equal(t, "User alpha (user-alpha)", first.StartedBy)
	})

	t.Run("by application", func(t *testing.T) {
		assert.Equal(t, ids(s.otherApp), list(map[string]any{"application": "app-alpha"}).ids())
		assert.Equal(t, ids(s.devEURunning, s.prodUSFailed, s.devEU, s.prodEU, s.stagingEU),
			list(map[string]any{"application": s.app.PublicID.String()}).ids())
	})

	t.Run("by partial deploy target", func(t *testing.T) {
		assert.Equal(t, ids(s.devEURunning, s.devEU, s.prodEU, s.stagingEU),
			list(map[string]any{"deploy_target": map[string]string{"region": "eu"}}).ids())
		assert.Equal(t, ids(s.devEURunning, s.devEU, s.otherApp),
			list(map[string]any{"deploy_target": map[string]string{"environment": "dev"}}).ids())
	})

	t.Run("by full deploy target", func(t *testing.T) {
		assert.Equal(t, ids(s.prodUSFailed),
			list(map[string]any{"deploy_target": map[string]string{"environment": "prod", "region": "us"}}).ids())
	})

	t.Run("by status", func(t *testing.T) {
		assert.Equal(t, ids(s.prodUSFailed), list(map[string]any{"status": []string{"failure"}}).ids())
		assert.Equal(t, ids(s.devEURunning, s.prodUSFailed), list(map[string]any{"status": []string{"running", "failure"}}).ids())
	})

	t.Run("by time range", func(t *testing.T) {
		after := s.devEU.Started.UTC().Format(time.RFC3339)
		before := s.devEURunning.Started.UTC().Format(time.RFC3339)
		assert.Equal(t, ids(s.devEURunning, s.prodUSFailed, s.devEU), list(map[string]any{"started_after": after}).ids(), "after is inclusive")
		assert.Equal(t, ids(s.prodUSFailed, s.devEU), list(map[string]any{"started_after": after, "started_before": before}).ids(), "before is exclusive")
		tomorrow := time.Now().UTC().AddDate(0, 0, 1).Format("2006-01-02")
		assert.Empty(t, list(map[string]any{"started_after": tomorrow}).ids(), "a date is accepted")
	})

	t.Run("filters combine", func(t *testing.T) {
		got := list(map[string]any{
			"application":   "shop",
			"deploy_target": map[string]string{"region": "eu"},
			"status":        []string{"success"},
			"started_after": s.prodEU.Started.UTC().Format(time.RFC3339),
		})
		assert.Equal(t, ids(s.devEU, s.prodEU), got.ids())
	})

	t.Run("pages are bounded", func(t *testing.T) {
		page := list(map[string]any{"limit": 2})
		assert.Equal(t, ids(s.devEURunning, s.prodUSFailed), page.ids())
		assert.True(t, page.HasMore)
		assert.Equal(t, 2, page.NextOffset)

		next := list(map[string]any{"limit": 2, "offset": page.NextOffset})
		assert.Equal(t, ids(s.devEU, s.prodEU), next.ids())

		last := list(map[string]any{"limit": 2, "offset": 4})
		assert.Equal(t, ids(s.stagingEU, s.otherApp), last.ids())
		assert.False(t, last.HasMore)

		assert.Equal(t, 100, list(map[string]any{"limit": 5000}).Limit, "the page size is capped")
	})

	t.Run("bad filters are tool errors", func(t *testing.T) {
		assert.Contains(t, callToolErr(t, session, "list_deploys", map[string]any{"status": []string{"exploded"}}), "failure")
		assert.Contains(t, callToolErr(t, session, "list_deploys", map[string]any{"started_after": "last tuesday"}), "RFC 3339")
		assert.Contains(t, callToolErr(t, session, "list_deploys", map[string]any{"application": "nope"}), "not found")
	})
}

func TestMCP_GetDeploy(t *testing.T) {
	f := setupMCP(t, true)
	s := seedShop(t, f)
	session := f.readSession(t, f.alpha)

	d := callToolOK[toolDeploy](t, session, "get_deploy", map[string]any{"deploy_id": s.prodUSFailed.PublicID.String()})
	assert.Equal(t, "failure", d.Status)
	assert.Equal(t, "shop", d.Application.Name)
	assert.Equal(t, "2.0.0", d.Version)
	assert.Equal(t, map[string]string{"environment": "prod", "region": "us"}, d.Target)
	assert.Equal(t, "User alpha (user-alpha)", d.StartedBy)

	var order []string
	for _, st := range d.Steps {
		order = append(order, st.Hook+"/"+st.Name+"/"+st.Status)
	}
	assert.Equal(t, []string{"execute/build/success", "execute/migrate/failure", "onFailure/notify/success"}, order,
		"steps come in the order they run")

	require.NotNil(t, d.FailingStep)
	assert.Equal(t, s.migrate.PublicID.String(), d.FailingStep.ID)
	assert.Equal(t, "migrate", d.FailingStep.Name)
	assert.Equal(t, "migration 42 failed: column exists", d.FailingStep.Error)
	assert.Contains(t, d.Summary, `"migrate"`)
	assert.Contains(t, d.Summary, "migration 42 failed")
	require.Len(t, d.TargetVariables, 3)
	assert.Equal(t, ptr("db.prod-us"), d.TargetVariables["DB_HOST"].Value, "the target variable values the deploy was created with")
	assert.Equal(t, ptr(""), d.TargetVariables["BANNER"].Value, "an empty string kept as one")
	creds := d.TargetVariables["DB_CREDS"]
	assert.Nil(t, creds.Value, "a secret-valued target variable has no value to show")
	require.NotNil(t, creds.Secret)
	assert.Equal(t, "DB_CREDS_2", creds.Secret.Name, "it shows the secret it was pinned to")
	assert.Equal(t, "application", creds.Secret.Scope)
	assert.Equal(t, "database", creds.Secret.Backend)
	assert.NotContains(t, toolText(callTool(t, session, "get_deploy", map[string]any{"deploy_id": s.prodUSFailed.PublicID.String()})),
		"__LB_SECRET_", "never the placeholder")

	ok := callToolOK[toolDeploy](t, session, "get_deploy", map[string]any{"deploy_id": s.prodEU.PublicID.String()})
	assert.Equal(t, "success", ok.Status)
	assert.Nil(t, ok.FailingStep)
	assert.Empty(t, ok.Steps)
	assert.NotNil(t, ok.TargetVariables, "a deploy without target variables gives an empty map, not null")
	assert.Empty(t, ok.TargetVariables)

	assert.Contains(t, callToolErr(t, session, "get_deploy", map[string]any{"deploy_id": uuid.NewString()}), "not found")
	assert.Contains(t, callToolErr(t, session, "get_deploy", map[string]any{"deploy_id": "yesterday's"}), "deploy_id")
}

func TestMCP_GetDeployLogs(t *testing.T) {
	f := setupMCP(t, true)
	s := seedShop(t, f)
	session := f.readSession(t, f.alpha)
	deployID := s.prodUSFailed.PublicID.String()
	logs := func(args map[string]any) toolLogs {
		t.Helper()
		args["deploy_id"] = deployID
		return callToolOK[toolLogs](t, session, "get_deploy_logs", args)
	}

	t.Run("the whole deploy, with each line's step", func(t *testing.T) {
		all := logs(map[string]any{})
		assert.Equal(t, []string{
			"deploy starting",
			"[build] build 1", "[build] build 2",
			"[migrate] migrate 1", "[migrate] migrate 2", "[migrate] migrate 3", "[migrate] ERROR migration 42 failed",
			"[notify] notified",
		}, all.texts())
		assert.Equal(t, 8, all.Lines)
		assert.False(t, all.Truncated)
		assert.Empty(t, all.Step)
	})

	t.Run("the deploy's tail", func(t *testing.T) {
		tail := logs(map[string]any{"tail": 2})
		assert.Equal(t, []string{"[migrate] ERROR migration 42 failed", "[notify] notified"}, tail.texts())
		assert.True(t, tail.Truncated)
	})

	t.Run("one step by name, and its tail", func(t *testing.T) {
		step := logs(map[string]any{"step": "migrate"})
		assert.Equal(t, []string{"migrate 1", "migrate 2", "migrate 3", "ERROR migration 42 failed"}, step.texts())
		assert.Equal(t, "migrate", step.Step)
		assert.Equal(t, s.migrate.PublicID.String(), step.StepID)

		tail := logs(map[string]any{"step": "migrate", "tail": 1})
		assert.Equal(t, []string{"ERROR migration 42 failed"}, tail.texts())
		assert.True(t, tail.Truncated)
	})

	t.Run("one step by ID", func(t *testing.T) {
		assert.Equal(t, []string{"build 1", "build 2"}, logs(map[string]any{"step": s.build.PublicID.String()}).texts())
	})

	t.Run("an unknown step is a tool error naming the steps", func(t *testing.T) {
		msg := callToolErr(t, session, "get_deploy_logs", map[string]any{"deploy_id": deployID, "step": "deploy-it"})
		assert.Contains(t, msg, "build, migrate, notify")
		assert.Contains(t, callToolErr(t, session, "get_deploy_logs",
			map[string]any{"deploy_id": deployID, "step": uuid.NewString()}), "not found")
	})
}

// Every tool, called with a grant in beta, finds nothing of alpha's.
func TestMCP_ReadToolsOrgIsolation(t *testing.T) {
	f := setupMCP(t, true)
	s := seedShop(t, f)
	beta := f.readSession(t, f.beta)
	alpha := f.readSession(t, f.alpha)
	failed := s.prodUSFailed.PublicID.String()

	for _, tc := range []struct {
		tool string
		args map[string]any
	}{
		{"get_application", map[string]any{"application": s.app.PublicID.String()}},
		{"get_application", map[string]any{"application": "shop"}},
		{"get_version", map[string]any{"application": s.app.PublicID.String(), "version": s.v100.PublicID.String()}},
		{"get_version", map[string]any{"application": "shop", "version": "1.0.0"}},
		{"list_deploy_targets", map[string]any{"application": s.app.PublicID.String()}},
		{"list_deploy_targets", map[string]any{"application": "shop"}},
		{"list_deploys", map[string]any{"application": s.app.PublicID.String()}},
		{"list_deploys", map[string]any{"application": "app-alpha"}},
		{"get_deploy", map[string]any{"deploy_id": failed}},
		{"get_deploy_logs", map[string]any{"deploy_id": failed}},
		{"get_deploy_logs", map[string]any{"deploy_id": failed, "step": s.migrate.PublicID.String()}},
	} {
		msg := callToolErr(t, beta, tc.tool, tc.args)
		assert.Contains(t, msg, "not found", "%s %v", tc.tool, tc.args)
		assert.NotContains(t, msg, "migrat", "%s leaks nothing of alpha's", tc.tool)
	}

	// Beta's own deploys are all beta sees, and alpha cannot see beta's.
	assert.Equal(t, ids(s.betaDeploy), callToolOK[toolDeploys](t, beta, "list_deploys", map[string]any{}).ids())
	assert.Equal(t, ids(s.betaDeploy), callToolOK[toolDeploys](t, beta, "list_deploys",
		map[string]any{"deploy_target": map[string]string{"environment": "dev"}}).ids())
	assert.Contains(t, callToolErr(t, alpha, "get_deploy", map[string]any{"deploy_id": s.betaDeploy.PublicID.String()}), "not found")
	assert.Contains(t, callToolErr(t, alpha, "get_application", map[string]any{"application": s.betaDefaultApp.PublicID.String()}), "not found")
	assert.Contains(t, callToolErr(t, alpha, "get_application", map[string]any{"application": "app-beta"}), "not found")
}

// A rollout goes in the order its caller gives, and the order usually wanted
// is the one the dimension group declares: dev, staging, prod. Listed
// alphabetically, prod comes before staging.
func TestMCP_ListDeployTargetsInTheDeclaredOrder(t *testing.T) {
	f := setupMCP(t, true)
	ctx := context.Background()

	dims, err := f.client.DimensionGroup.Create().
		SetPublicID(uuid.New()).
		SetName("pipeline-dims").
		SetOrganizationID(f.alpha.org.ID).
		SetConfig(map[string]interface{}{
			"dimensions": map[string]interface{}{
				"environment": []string{"dev", "staging", "prod"},
				"region":      []string{"us", "eu"},
			},
			"rules": []interface{}{map[string]interface{}{
				"when":      map[string]interface{}{"environment": []string{"dev"}},
				"then":      map[string]interface{}{"region": []string{"eu"}},
				"rule_type": "restrict",
			}},
		}).
		Save(ctx)
	require.NoError(t, err)
	_, err = f.client.Application.Create().
		SetPublicID(uuid.New()).
		SetName("pipeline").
		SetApplicationgroupID(f.alpha.appGroup.ID).
		SetDimensiongroupID(dims.ID).
		Save(ctx)
	require.NoError(t, err)

	session := f.readSession(t, f.alpha)
	all := callToolOK[toolDeployTargets](t, session, "list_deploy_targets", map[string]any{"application": "pipeline"})
	assert.Equal(t, []map[string]string{
		{"environment": "dev", "region": "eu"},
		{"environment": "staging", "region": "us"},
		{"environment": "staging", "region": "eu"},
		{"environment": "prod", "region": "us"},
		{"environment": "prod", "region": "eu"},
	}, all.DeployTargets)
	assert.Equal(t, map[string][]string{"environment": {"dev", "staging", "prod"}, "region": {"us", "eu"}}, all.ValidValues)

	eu := callToolOK[toolDeployTargets](t, session, "list_deploy_targets",
		map[string]any{"application": "pipeline", "deploy_target": map[string]string{"region": "eu"}})
	assert.Equal(t, []map[string]string{
		{"environment": "dev", "region": "eu"},
		{"environment": "staging", "region": "eu"},
		{"environment": "prod", "region": "eu"},
	}, eu.DeployTargets)
}

type toolVersionDetail struct {
	Application struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	} `json:"application"`
	ID        string         `json:"id"`
	Version   string         `json:"version"`
	Draft     bool           `json:"draft"`
	CreatedAt string         `json:"created_at"`
	Metadata  map[string]any `json:"metadata"`
}

func TestMCP_GetVersion(t *testing.T) {
	f := setupMCP(t, true)
	shop := seedShop(t, f)
	ctx := context.Background()
	_, err := shop.v200.Update().SetMetadata(map[string]any{"git_sha": "abc123", "build": float64(42)}).Save(ctx)
	require.NoError(t, err)
	session := f.readSession(t, f.alpha)

	v := callToolOK[toolVersionDetail](t, session, "get_version",
		map[string]any{"application": "shop", "version": shop.v200.PublicID.String()})
	assert.Equal(t, shop.app.PublicID.String(), v.Application.ID)
	assert.Equal(t, shop.v200.PublicID.String(), v.ID)
	assert.Equal(t, "2.0.0", v.Version)
	assert.False(t, v.Draft)
	assert.Equal(t, shop.v200.CreatedAt.UTC().Format(time.RFC3339), v.CreatedAt)
	assert.Equal(t, map[string]any{"git_sha": "abc123", "build": float64(42)}, v.Metadata)

	t.Run("by version string, as by ID", func(t *testing.T) {
		assert.Equal(t, v, callToolOK[toolVersionDetail](t, session, "get_version",
			map[string]any{"application": shop.app.PublicID.String(), "version": "2.0.0"}))
	})
	t.Run("a draft is read, and says it is one", func(t *testing.T) {
		draft, err := f.client.Version.Create().SetPublicID(uuid.New()).SetVersion("3.0.0-rc1").SetDraft(true).
			SetApplicationID(shop.app.ID).Save(ctx)
		require.NoError(t, err)
		d := callToolOK[toolVersionDetail](t, session, "get_version", map[string]any{"application": "shop", "version": "3.0.0-rc1"})
		assert.Equal(t, draft.PublicID.String(), d.ID)
		assert.True(t, d.Draft)
		assert.Equal(t, map[string]any{}, d.Metadata, "no metadata is an empty object")
	})
	t.Run("an unknown version is not found, and the recent ones are named", func(t *testing.T) {
		msg := callToolErr(t, session, "get_version", map[string]any{"application": "shop", "version": "9.9.9"})
		assert.Contains(t, msg, `version "9.9.9" not found in shop`)
		assert.Contains(t, msg, "2.0.0, 1.1.0, 1.0.0", "newest first")
		assert.Contains(t, callToolErr(t, session, "get_version", map[string]any{"application": "shop", "version": uuid.NewString()}), "not found")
	})
	t.Run("surrounding spaces are ignored", func(t *testing.T) {
		assert.Equal(t, v, callToolOK[toolVersionDetail](t, session, "get_version", map[string]any{"application": "shop", "version": " 2.0.0 "}))
	})
	t.Run("an empty version is refused", func(t *testing.T) {
		assert.Contains(t, callToolErr(t, session, "get_version", map[string]any{"application": "shop", "version": "  "}), "version is required")
	})
	t.Run("another application's version is not found", func(t *testing.T) {
		other := f.alpha.version.PublicID.String()
		assert.Contains(t, callToolErr(t, session, "get_version", map[string]any{"application": "shop", "version": other}), "not found")
	})
}

// get_application lists the 20 newest published versions and counts them all,
// drafts left out of both.
func TestMCP_GetApplicationListsTheNewestVersions(t *testing.T) {
	f := setupMCP(t, true)
	shop := seedShop(t, f)
	ctx := context.Background()
	newest := time.Now().UTC().Truncate(time.Second)
	// 22 more, newer than the seeded three, a minute apart: 25 published.
	for i := range 22 {
		_, err := f.client.Version.Create().SetPublicID(uuid.New()).SetVersion(fmt.Sprintf("3.%d.0", i)).
			SetApplicationID(shop.app.ID).SetCreatedAt(newest.Add(time.Duration(i) * time.Minute)).Save(ctx)
		require.NoError(t, err)
	}
	_, err := f.client.Version.Create().SetPublicID(uuid.New()).SetVersion("4.0.0-rc1").SetDraft(true).
		SetApplicationID(shop.app.ID).SetCreatedAt(newest.Add(time.Hour)).Save(ctx)
	require.NoError(t, err)
	session := f.readSession(t, f.alpha)

	a := callToolOK[toolApplication](t, session, "get_application", map[string]any{"application": "shop"})
	assert.Equal(t, 25, a.VersionCount)
	require.Len(t, a.Versions, 20)
	assert.Equal(t, "3.21.0", a.Versions[0].Version, "newest first, the draft left out")
	assert.Equal(t, "3.2.0", a.Versions[19].Version)
}
