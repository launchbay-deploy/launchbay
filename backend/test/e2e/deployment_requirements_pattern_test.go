package e2e

import (
	"net/http"
	"testing"

	"launchbay/internal/dto"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func versionPatternIn(env string, pattern any) map[string]any {
	return map[string]any{"rules": []any{map[string]any{
		"name":         "Dated releases",
		"match":        map[string]any{"dimensions": map[string]any{"env": []string{env}}},
		"requirements": []any{map[string]any{"type": "version_pattern", "config": map[string]any{"pattern": pattern}}},
	}}}
}

func TestVersionPatternDeploymentRequirement(t *testing.T) {
	f := setupRequirementsFixture(t)
	// No version type at all: a version pattern is allowed on any application.
	app := f.mustCreateApp(t, nil, versionPatternIn("prod", `\d{4}\.\d{2}\.\d{2}-release`))

	for version, status := range map[string]int{
		"2026.10.16-release":        http.StatusCreated,
		"2026.10.16-nightly":        http.StatusBadRequest,
		"2026.10.16-release-hotfix": http.StatusBadRequest, // anchored at the end
		"build-2026.10.16-release":  http.StatusBadRequest, // anchored at the start
	} {
		t.Run(version, func(t *testing.T) {
			f.setStoredDeploymentRequirements(t, app.ID, versionPatternIn("prod", `\d{4}\.\d{2}\.\d{2}-release`))
			w := f.deploy(t, app.ID, f.addVersion(t, app.ID, version), "prod")
			assert.Equal(t, status, w.Code, w.Body.String())
			if status == http.StatusBadRequest {
				assert.Equal(t, `Deployment rule 'Dated releases' refuses `+version+`: does not match version pattern '\d{4}\.\d{2}\.\d{2}-release'`, readProblem(t, w).Detail)
			}
		})
	}

	t.Run("on a semver application too", func(t *testing.T) {
		semverApp := f.mustCreateApp(t, semverType("v"), versionPatternIn("prod", `v\d+\.\d+\.\d+`))
		assert.Equal(t, http.StatusCreated, f.deploy(t, semverApp.ID, f.addVersion(t, semverApp.ID, "v1.2.3"), "prod").Code)
		assert.Equal(t, http.StatusBadRequest, f.deploy(t, semverApp.ID, f.addVersion(t, semverApp.ID, "v1.2.4-rc1"), "prod").Code)
	})

	t.Run("other targets are not affected", func(t *testing.T) {
		assert.Equal(t, http.StatusCreated, f.deploy(t, app.ID, f.addVersion(t, app.ID, "nightly-7"), "dev").Code)
	})
}

func TestInvalidVersionPattern(t *testing.T) {
	f := setupRequirementsFixture(t)

	for name, pattern := range map[string]any{"does not compile": `(\d+`, "missing": nil, "empty": ""} {
		t.Run(name+" is refused on save", func(t *testing.T) {
			w := f.createApp(t, nil, versionPatternIn("prod", pattern))

			require.Equal(t, http.StatusUnprocessableEntity, w.Code, w.Body.String())
			p := readProblem(t, w)
			require.Len(t, p.Errors, 1)
			assert.Equal(t, "body.deployment_requirements.rules[0].requirements[0].config.pattern", p.Errors[0].Location)
		})
	}

	t.Run("stored before validation, it refuses the deploy", func(t *testing.T) {
		app := f.mustCreateApp(t, nil, nil)
		f.setStoredDeploymentRequirements(t, app.ID, versionPatternIn("prod", `(\d+`))

		w := f.deploy(t, app.ID, f.addVersion(t, app.ID, "1.0.0"), "prod")
		require.Equal(t, http.StatusBadRequest, w.Code, w.Body.String())
		assert.Contains(t, readProblem(t, w).Detail, "does not compile")
	})
}

func TestTryVersionPattern(t *testing.T) {
	f := setupRequirementsFixture(t)
	try := func(pattern, version string) dto.TryVersionPatternResponseModel {
		var out dto.TryVersionPatternResponseModel
		f.decode(t, f.do(t, http.MethodPost, f.orgPath()+"/deployment-requirements/try-version-pattern",
			map[string]any{"pattern": pattern, "version": version}), http.StatusOK, &out)
		return out
	}

	assert.Equal(t, dto.TryVersionPatternResponseModel{Valid: true, Matches: true}, try(`\d+\.\d+\.\d+`, "1.2.3"))
	assert.Equal(t, dto.TryVersionPatternResponseModel{Valid: true, Matches: false}, try(`\d+\.\d+\.\d+`, "1.2.3-rc1"))
	got := try(`(\d+`, "1.2.3")
	assert.False(t, got.Valid)
	assert.Contains(t, got.Problem, "does not compile")
}
