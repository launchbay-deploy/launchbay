package e2e

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"launchbay/ent"
	"launchbay/ent/application"
	"launchbay/internal/dto"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// requirementsFixture is an organization with an "env" dimension group
// (dev, staging, prod) and an application group, for saving applications
// with deployment requirements and deploying their versions.
type requirementsFixture struct {
	router     http.Handler
	client     *ent.Client
	org        *ent.Organization
	dimGroupID uuid.UUID
	appGroupID uuid.UUID
}

func setupRequirementsFixture(t *testing.T) *requirementsFixture {
	t.Helper()
	router, client, cleanup := setupDeploymentRequirementsRouter(t)
	t.Cleanup(cleanup)
	org := CreateTestOrganization(t, client)
	CreateTestUser(t, client, org)
	f := &requirementsFixture{router: router, client: client, org: org}

	var dimGroup dto.DimensionGroupDetailResponseModel
	f.decode(t, f.do(t, http.MethodPost, f.orgPath()+"/dimension-groups", map[string]any{
		"name":        "envs",
		"description": "",
		"config":      map[string]any{"dimensions": map[string]any{"env": []string{"dev", "staging", "prod"}}, "rules": []any{}},
	}), http.StatusCreated, &dimGroup)
	f.dimGroupID = dimGroup.ID

	var appGroup dto.ApplicationGroupDetailResponseModel
	f.decode(t, f.do(t, http.MethodPost, f.orgPath()+"/application-groups", map[string]any{"name": "apps"}), http.StatusCreated, &appGroup)
	f.appGroupID = appGroup.ID
	return f
}

func (f *requirementsFixture) orgPath() string {
	return "/api/v1/organizations/" + f.org.PublicID.String()
}

func (f *requirementsFixture) appsPath() string {
	return fmt.Sprintf("%s/application-groups/%s/applications", f.orgPath(), f.appGroupID)
}

func (f *requirementsFixture) do(t *testing.T, method, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	encoded, err := json.Marshal(body)
	require.NoError(t, err)
	req := httptest.NewRequest(method, path, bytes.NewBuffer(encoded))
	req.Header.Set("Content-Type", "application/json")
	if ifMatch := currentIfMatch(t, f.router, method, path); ifMatch != "" {
		req.Header.Set("If-Match", ifMatch)
	}
	w := httptest.NewRecorder()
	f.router.ServeHTTP(w, req)
	return w
}

func (f *requirementsFixture) decode(t *testing.T, w *httptest.ResponseRecorder, status int, into any) {
	t.Helper()
	require.Equal(t, status, w.Code, w.Body.String())
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), into))
}

// createApp saves an application with the given version and deployment
// requirements, either of which may be nil.
func (f *requirementsFixture) createApp(t *testing.T, versionRequirements, deploymentRequirements any) *httptest.ResponseRecorder {
	t.Helper()
	body := map[string]any{"name": "app-" + uuid.NewString()[:8], "dimension_group_id": f.dimGroupID}
	if versionRequirements != nil {
		body["version_requirements"] = versionRequirements
	}
	if deploymentRequirements != nil {
		body["deployment_requirements"] = deploymentRequirements
	}
	return f.do(t, http.MethodPost, f.appsPath(), body)
}

func (f *requirementsFixture) mustCreateApp(t *testing.T, versionRequirements, deploymentRequirements any) dto.ApplicationDetailResponseModel {
	t.Helper()
	var app dto.ApplicationDetailResponseModel
	f.decode(t, f.createApp(t, versionRequirements, deploymentRequirements), http.StatusCreated, &app)
	return app
}

func (f *requirementsFixture) updateApp(t *testing.T, appID uuid.UUID, body any) *httptest.ResponseRecorder {
	t.Helper()
	return f.do(t, http.MethodPut, f.appsPath()+"/"+appID.String(), body)
}

// addVersion stores a version directly, so that the test can give an
// application a version its version requirements would refuse today.
func (f *requirementsFixture) addVersion(t *testing.T, appID uuid.UUID, version string) uuid.UUID {
	t.Helper()
	return f.addVersionWithMetadata(t, appID, version, map[string]interface{}{})
}

// addVersionWithMetadata stores a version with metadata, as addVersion does.
func (f *requirementsFixture) addVersionWithMetadata(t *testing.T, appID uuid.UUID, version string, metadata map[string]interface{}) uuid.UUID {
	t.Helper()
	ctx := context.Background()
	app, err := f.client.Application.Query().Where(application.PublicID(appID)).Only(ctx)
	require.NoError(t, err)
	v, err := f.client.Version.Create().
		SetPublicID(uuid.New()).
		SetVersion(version).
		SetApplicationID(app.ID).
		SetMetadata(metadata).
		Save(ctx)
	require.NoError(t, err)
	return v.PublicID
}

// setStoredDeploymentRequirements writes requirements straight to the
// database, as data saved before save-time validation existed.
//
// It also clears every deploy, so that one a test let through cannot make the
// next deploy conflict.
func (f *requirementsFixture) setStoredDeploymentRequirements(t *testing.T, appID uuid.UUID, requirements map[string]any) {
	t.Helper()
	ctx := context.Background()
	f.client.Deploy.Delete().ExecX(ctx)
	_, err := f.client.Application.Update().Where(application.PublicID(appID)).SetDeploymentRequirements(requirements).Save(ctx)
	require.NoError(t, err)
}

func (f *requirementsFixture) deploy(t *testing.T, appID, versionID uuid.UUID, env string) *httptest.ResponseRecorder {
	t.Helper()
	return f.do(t, http.MethodPost, f.appsPath()+"/"+appID.String()+"/deploys", map[string]any{
		"version_id": versionID,
		"targets":    map[string]string{"env": env},
	})
}

func (f *requirementsFixture) preflight(t *testing.T, appID, versionID uuid.UUID, env string) dto.DeployPreflightResponseModel {
	t.Helper()
	var response struct {
		Preflight dto.DeployPreflightResponseModel `json:"preflight"`
	}
	f.decode(t, f.do(t, http.MethodPost, f.appsPath()+"/"+appID.String()+"/deploys?preflight=true", map[string]any{
		"version_id": versionID,
		"targets":    map[string]string{"env": env},
	}), http.StatusOK, &response)
	return response.Preflight
}

type problem struct {
	Detail string `json:"detail"`
	Errors []struct {
		Message  string `json:"message"`
		Location string `json:"location"`
	} `json:"errors"`
}

func readProblem(t *testing.T, w *httptest.ResponseRecorder) problem {
	t.Helper()
	var p problem
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &p), w.Body.String())
	return p
}

func semverType(prefix string) map[string]any {
	vt := map[string]any{"type": "semver"}
	if prefix != "" {
		vt["prefix"] = prefix
	}
	return map[string]any{"version_type": vt}
}

func releaseOnlyIn(env, name string) map[string]any {
	rule := map[string]any{
		"match":        map[string]any{"dimensions": map[string]any{"env": []string{env}}},
		"requirements": []any{map[string]any{"type": "semver_release_only"}},
	}
	if name != "" {
		rule["name"] = name
	}
	return map[string]any{"rules": []any{rule}}
}

func TestDeploymentRequirementRefusalNamesRuleRequirementAndVersion(t *testing.T) {
	f := setupRequirementsFixture(t)
	app := f.mustCreateApp(t, semverType(""), releaseOnlyIn("prod", "Prod releases only"))
	rc := f.addVersion(t, app.ID, "2.1.0-rc1")

	w := f.deploy(t, app.ID, rc, "prod")

	require.Equal(t, http.StatusBadRequest, w.Code, w.Body.String())
	assert.Equal(t, "Deployment rule 'Prod releases only' refuses 2.1.0-rc1: not a release version", readProblem(t, w).Detail)

	preflight := f.preflight(t, app.ID, rc, "prod")
	assert.False(t, preflight.Valid)
	assert.Equal(t, "Deployment rule 'Prod releases only' refuses 2.1.0-rc1: not a release version", preflight.ValidationMessage)
}

func TestReleaseOnlyUsesTheApplicationsPrefix(t *testing.T) {
	f := setupRequirementsFixture(t)
	app := f.mustCreateApp(t, semverType("v"), releaseOnlyIn("prod", "Prod releases only"))

	for version, status := range map[string]int{
		"v1.4.0":         http.StatusCreated,
		"v1.4.1+build.7": http.StatusCreated,
		"v1.5.0-rc1":     http.StatusBadRequest,
		"V1.5.0":         http.StatusBadRequest,
		"1.5.0":          http.StatusBadRequest,
	} {
		t.Run(version, func(t *testing.T) {
			f.client.Deploy.Delete().ExecX(context.Background())
			w := f.deploy(t, app.ID, f.addVersion(t, app.ID, version), "prod")
			assert.Equal(t, status, w.Code, w.Body.String())
		})
	}
}

func TestRequirementThatCannotBeEvaluatedRefusesTheDeploy(t *testing.T) {
	f := setupRequirementsFixture(t)
	app := f.mustCreateApp(t, semverType(""), nil)
	release := f.addVersion(t, app.ID, "1.0.0")

	t.Run("unknown type", func(t *testing.T) {
		f.setStoredDeploymentRequirements(t, app.ID, map[string]any{"rules": []any{map[string]any{
			"name":         "Future",
			"match":        map[string]any{"dimensions": map[string]any{"env": []any{"prod"}}},
			"requirements": []any{map[string]any{"type": "require_approval"}},
		}}})

		w := f.deploy(t, app.ID, release, "prod")
		require.Equal(t, http.StatusBadRequest, w.Code, w.Body.String())
		assert.Equal(t, "Deployment rule 'Future' refuses 1.0.0: unknown requirement type 'require_approval'", readProblem(t, w).Detail)
		assert.False(t, f.preflight(t, app.ID, release, "prod").Valid)
	})

	t.Run("unparsable requirement", func(t *testing.T) {
		f.setStoredDeploymentRequirements(t, app.ID, map[string]any{"rules": []any{map[string]any{
			"name":         "Garbled",
			"match":        map[string]any{"dimensions": map[string]any{"env": []any{"prod"}}},
			"requirements": []any{"semver_release_only"},
		}}})

		assert.Equal(t, http.StatusBadRequest, f.deploy(t, app.ID, release, "prod").Code)
	})

	t.Run("unparsable rule", func(t *testing.T) {
		f.setStoredDeploymentRequirements(t, app.ID, map[string]any{"rules": []any{"prod releases only"}})

		assert.Equal(t, http.StatusBadRequest, f.deploy(t, app.ID, release, "prod").Code)
		assert.False(t, f.preflight(t, app.ID, release, "dev").Valid)
	})

	t.Run("unparsable rule list", func(t *testing.T) {
		f.setStoredDeploymentRequirements(t, app.ID, map[string]any{"rules": "prod releases only"})

		assert.Equal(t, http.StatusBadRequest, f.deploy(t, app.ID, release, "prod").Code)
	})

	t.Run("release-only on an application that is not semver", func(t *testing.T) {
		nonSemver := f.mustCreateApp(t, nil, nil)
		f.setStoredDeploymentRequirements(t, nonSemver.ID, releaseOnlyIn("prod", "Prod releases only"))

		w := f.deploy(t, nonSemver.ID, f.addVersion(t, nonSemver.ID, "1.0.0"), "prod")
		require.Equal(t, http.StatusBadRequest, w.Code, w.Body.String())
		assert.Contains(t, readProblem(t, w).Detail, "release-only requires the application's version type to be semver")
	})
}

func TestSavingDeploymentRequirementsIsValidated(t *testing.T) {
	f := setupRequirementsFixture(t)

	t.Run("release-only on an application that is not semver", func(t *testing.T) {
		w := f.createApp(t, nil, releaseOnlyIn("prod", "Prod releases only"))

		require.Equal(t, http.StatusUnprocessableEntity, w.Code, w.Body.String())
		p := readProblem(t, w)
		require.Len(t, p.Errors, 1)
		assert.Equal(t, "body.deployment_requirements.rules[0].requirements[0].type", p.Errors[0].Location)
		assert.Contains(t, p.Errors[0].Message, "Deployment rule 'Prod releases only'")
	})

	t.Run("unknown type", func(t *testing.T) {
		w := f.createApp(t, semverType(""), map[string]any{"rules": []any{map[string]any{
			"name":         "Future",
			"match":        map[string]any{"dimensions": map[string]any{"env": []string{"prod"}}},
			"requirements": []any{map[string]any{"type": "require_approval"}},
		}}})

		assert.Equal(t, http.StatusUnprocessableEntity, w.Code, w.Body.String())
	})

	for name, dimensions := range map[string]map[string]any{
		"no deploy target":     {},
		"an unknown value":     {"env": []string{"qa"}},
		"an unknown dimension": {"region": []string{"eu"}},
	} {
		t.Run("a rule naming "+name+" is refused", func(t *testing.T) {
			w := f.createApp(t, semverType(""), map[string]any{"rules": []any{map[string]any{
				"name":         "Prod releases only",
				"match":        map[string]any{"dimensions": dimensions},
				"requirements": []any{map[string]any{"type": "semver_release_only"}},
			}}})

			require.Equal(t, http.StatusUnprocessableEntity, w.Code, w.Body.String())
			p := readProblem(t, w)
			require.Len(t, p.Errors, 1)
			assert.Equal(t, "body.deployment_requirements.rules[0].match.dimensions", p.Errors[0].Location)
		})
	}

	t.Run("name is required on create", func(t *testing.T) {
		w := f.createApp(t, semverType(""), releaseOnlyIn("prod", ""))

		require.Equal(t, http.StatusUnprocessableEntity, w.Code, w.Body.String())
		p := readProblem(t, w)
		require.Len(t, p.Errors, 1)
		assert.Equal(t, "body.deployment_requirements.rules[0].name", p.Errors[0].Location)
	})

	t.Run("name is required on edit", func(t *testing.T) {
		app := f.mustCreateApp(t, semverType(""), releaseOnlyIn("prod", "Prod releases only"))

		w := f.updateApp(t, app.ID, map[string]any{"deployment_requirements": releaseOnlyIn("staging", "")})

		assert.Equal(t, http.StatusUnprocessableEntity, w.Code, w.Body.String())
	})

	t.Run("an unnamed rule saved before names were required can be saved again unchanged", func(t *testing.T) {
		app := f.mustCreateApp(t, semverType(""), nil)
		f.setStoredDeploymentRequirements(t, app.ID, releaseOnlyIn("prod", ""))

		w := f.updateApp(t, app.ID, map[string]any{"name": "renamed-" + uuid.NewString()[:8], "deployment_requirements": releaseOnlyIn("prod", "")})
		assert.Equal(t, http.StatusOK, w.Code, w.Body.String())

		// And it keeps evaluating.
		assert.Equal(t, http.StatusBadRequest, f.deploy(t, app.ID, f.addVersion(t, app.ID, "1.0.0-rc1"), "prod").Code)
	})

	// The request the settings page sent on the preview for a rule stored
	// before deploy targets were checked, which came back unchanged and saved
	// (less allow_forced_deploys, which this API does not have yet).
	t.Run("a stored rule with no deploy target is refused when sent back unchanged", func(t *testing.T) {
		app := f.mustCreateApp(t, semverType(""), nil)
		yas := map[string]any{"rules": []any{map[string]any{
			"match":        map[string]any{"dimensions": map[string]any{}},
			"name":         "yas",
			"requirements": []any{map[string]any{"type": "semver_release_only"}},
		}}}
		f.setStoredDeploymentRequirements(t, app.ID, yas)

		w := f.updateApp(t, app.ID, map[string]any{
			"deployment_requirements": yas,
			"name":                    app.Name,
			"version_requirements":    map[string]any{"version_type": map[string]any{"type": "semver"}},
		})

		require.Equal(t, http.StatusUnprocessableEntity, w.Code, w.Body.String())
		p := readProblem(t, w)
		require.Len(t, p.Errors, 1)
		assert.Equal(t, "body.deployment_requirements.rules[0].match.dimensions", p.Errors[0].Location)
		assert.Contains(t, p.Errors[0].Message, "Deployment rule 'yas'")
	})

	t.Run("release-only is allowed when the same request makes the application semver", func(t *testing.T) {
		app := f.mustCreateApp(t, nil, nil)

		w := f.updateApp(t, app.ID, map[string]any{
			"version_requirements":    semverType(""),
			"deployment_requirements": releaseOnlyIn("prod", "Prod releases only"),
		})

		assert.Equal(t, http.StatusOK, w.Code, w.Body.String())
	})
}

func TestChangingVersionTypeAwayFromSemverIsRefusedWhileReleaseOnlyDependsOnIt(t *testing.T) {
	f := setupRequirementsFixture(t)
	app := f.mustCreateApp(t, semverType("v"), releaseOnlyIn("prod", "Prod releases only"))

	w := f.updateApp(t, app.ID, map[string]any{"version_requirements": map[string]any{}})

	require.Equal(t, http.StatusUnprocessableEntity, w.Code, w.Body.String())
	p := readProblem(t, w)
	require.Len(t, p.Errors, 1)
	assert.Equal(t, "body.version_requirements.version_type", p.Errors[0].Location)
	assert.Contains(t, p.Errors[0].Message, "'Prod releases only'")

	t.Run("a prefix change just takes effect", func(t *testing.T) {
		w := f.updateApp(t, app.ID, map[string]any{"version_requirements": semverType("release-")})
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())

		assert.Equal(t, http.StatusCreated, f.deploy(t, app.ID, f.addVersion(t, app.ID, "release-2.0.0"), "prod").Code)
	})

	t.Run("removing the rule in the same request allows it", func(t *testing.T) {
		w := f.updateApp(t, app.ID, map[string]any{
			"version_requirements":    map[string]any{},
			"deployment_requirements": map[string]any{"rules": []any{}},
		})
		assert.Equal(t, http.StatusOK, w.Code, w.Body.String())
	})
}
