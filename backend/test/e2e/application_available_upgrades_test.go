package e2e

import (
	"bytes"
	"context"
	"encoding/json"
	"launchbay/internal/dto"
	"launchbay/internal/logic"
	"launchbay/internal/repository"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestApplicationAvailableUpgradesSemver(t *testing.T) {
	// We need direct DB access for this test
	client, cleanup := SetupTestDB(t)
	defer cleanup()

	router := setupApplicationRouterWithClient(t, client)
	ctx := context.Background()

	// Create test organization and user for authentication
	createdOrg := CreateTestOrganization(t, client)
	CreateTestUser(t, client, createdOrg)

	// Create dimension group
	var createdDimGroup dto.DimensionGroupDetailResponseModel
	dimGroupReqBody := dto.CreateDimensionGroupRequestModel{
		Name: "test-dimensions-semver",
		Config: &logic.DimensionConfig{
			Dimensions: map[string][]string{
				"env":    {"dev", "prod"},
				"region": {"us", "eu"},
			},
		},
	}
	dimGroupBody, _ := json.Marshal(dimGroupReqBody)
	dimGroupReq := httptest.NewRequest(http.MethodPost, "/api/v1/organizations/"+createdOrg.PublicID.String()+"/dimension-groups", bytes.NewBuffer(dimGroupBody))
	dimGroupReq.Header.Set("Content-Type", "application/json")
	dimGroupW := httptest.NewRecorder()
	router.ServeHTTP(dimGroupW, dimGroupReq)
	require.Equal(t, http.StatusCreated, dimGroupW.Code)
	_ = json.Unmarshal(dimGroupW.Body.Bytes(), &createdDimGroup)

	// Create application group
	var createdAppGroup dto.ApplicationGroupDetailResponseModel
	appGroupReqBody := dto.CreateApplicationGroupRequestModel{
		Name: "test-app-group-semver",
	}
	appGroupBody, _ := json.Marshal(appGroupReqBody)
	appGroupReq := httptest.NewRequest(http.MethodPost, "/api/v1/organizations/"+createdOrg.PublicID.String()+"/application-groups", bytes.NewBuffer(appGroupBody))
	appGroupReq.Header.Set("Content-Type", "application/json")
	appGroupW := httptest.NewRecorder()
	router.ServeHTTP(appGroupW, appGroupReq)
	require.Equal(t, http.StatusCreated, appGroupW.Code)
	_ = json.Unmarshal(appGroupW.Body.Bytes(), &createdAppGroup)

	// Create application with semverVersioning=true (default)
	var createdApp dto.ApplicationDetailResponseModel
	appReqBody := dto.CreateApplicationRequestModel{
		Name:             "test-app-semver",
		DimensionGroupID: createdDimGroup.ID,
	}
	appBody, _ := json.Marshal(appReqBody)
	appReq := httptest.NewRequest(http.MethodPost, "/api/v1/organizations/"+createdOrg.PublicID.String()+"/application-groups/"+createdAppGroup.ID.String()+"/applications", bytes.NewBuffer(appBody))
	appReq.Header.Set("Content-Type", "application/json")
	appW := httptest.NewRecorder()
	router.ServeHTTP(appW, appReq)
	require.Equal(t, http.StatusCreated, appW.Code)
	_ = json.Unmarshal(appW.Body.Bytes(), &createdApp)

	// Verify semverVersioning is true by default
	assert.True(t, createdApp.SemverVersioning, "semverVersioning should default to true")

	// We need to get internal IDs to create versions directly in DB
	// Get them via the existing repos in the test setup
	orgRepo := repository.NewOrganizationRepository(client)
	appGroupRepo := repository.NewApplicationGroupRepository(client)
	appRepo := repository.NewApplicationRepository(client)

	org, _ := orgRepo.GetByPublicID(ctx, createdOrg.PublicID)
	appGroup, _ := appGroupRepo.GetByPublicID(ctx, createdAppGroup.ID, org.ID)
	app, _ := appRepo.GetByPublicID(ctx, createdApp.ID, appGroup.ID)

	// Create versions: 1.0.0, 1.0.1, 1.1.0, 2.0.0 (created in non-semver order to test semver comparison)
	version100, _ := client.Version.Create().
		SetPublicID(uuid.New()).
		SetVersion("1.0.0").
		SetApplicationID(app.ID).
		Save(ctx)

	time.Sleep(10 * time.Millisecond) // Ensure different creation times

	version110, _ := client.Version.Create().
		SetPublicID(uuid.New()).
		SetVersion("1.1.0").
		SetApplicationID(app.ID).
		Save(ctx)

	time.Sleep(10 * time.Millisecond)

	version101, _ := client.Version.Create().
		SetPublicID(uuid.New()).
		SetVersion("1.0.1").
		SetApplicationID(app.ID).
		Save(ctx)

	time.Sleep(10 * time.Millisecond)

	version200, _ := client.Version.Create().
		SetPublicID(uuid.New()).
		SetVersion("2.0.0").
		SetApplicationID(app.ID).
		Save(ctx)

	// Create deploy for 1.0.0 in env=prod, region=us
	deploy100Prod, _ := client.Deploy.Create().
		SetPublicID(uuid.New()).
		SetStatus("success").
		SetTargets(map[string]string{"env": "prod", "region": "us"}).
		SetVariables(map[string]any{"env": "prod", "region": "us"}).
		SetVersionID(version100.ID).
		SetApplicationID(app.ID).
		Save(ctx)

	// Create deploy for 1.0.0 in env=dev, region=eu
	deploy100Dev, _ := client.Deploy.Create().
		SetPublicID(uuid.New()).
		SetStatus("success").
		SetTargets(map[string]string{"env": "dev", "region": "eu"}).
		SetVariables(map[string]any{"env": "dev", "region": "eu"}).
		SetVersionID(version100.ID).
		SetApplicationID(app.ID).
		Save(ctx)

	// Set current versions
	currentVersionRepo := repository.NewApplicationCurrentVersionRepository(client)
	_, _ = currentVersionRepo.UpsertCurrentVersion(ctx, app.ID, map[string]string{"env": "prod", "region": "us"}, version100.ID, deploy100Prod.ID)
	_, _ = currentVersionRepo.UpsertCurrentVersion(ctx, app.ID, map[string]string{"env": "dev", "region": "eu"}, version100.ID, deploy100Dev.ID)

	// Get application and verify available upgrades
	getReq := httptest.NewRequest(http.MethodGet, "/api/v1/organizations/"+createdOrg.PublicID.String()+"/application-groups/"+createdAppGroup.ID.String()+"/applications/"+createdApp.ID.String(), nil)
	getW := httptest.NewRecorder()
	router.ServeHTTP(getW, getReq)
	require.Equal(t, http.StatusOK, getW.Code)

	var fetchedApp dto.ApplicationDetailResponseModel
	err := json.Unmarshal(getW.Body.Bytes(), &fetchedApp)
	require.NoError(t, err)

	// Verify current deployed versions
	assert.Len(t, fetchedApp.CurrentDeployedVersions, 2)

	// Verify available upgrades (should be sorted by semver, newest first: 2.0.0, 1.1.0, 1.0.1)
	assert.Len(t, fetchedApp.AvailableUpgrades, 3, "Should have 3 available upgrades")

	// Check that versions are in correct semver order (newest first)
	assert.Equal(t, "2.0.0", fetchedApp.AvailableUpgrades[0].Version)
	assert.Equal(t, version200.PublicID, fetchedApp.AvailableUpgrades[0].VersionID)
	assert.Len(t, fetchedApp.AvailableUpgrades[0].DimensionCombinations, 2)

	assert.Equal(t, "1.1.0", fetchedApp.AvailableUpgrades[1].Version)
	assert.Equal(t, version110.PublicID, fetchedApp.AvailableUpgrades[1].VersionID)
	assert.Len(t, fetchedApp.AvailableUpgrades[1].DimensionCombinations, 2)

	assert.Equal(t, "1.0.1", fetchedApp.AvailableUpgrades[2].Version)
	assert.Equal(t, version101.PublicID, fetchedApp.AvailableUpgrades[2].VersionID)
	assert.Len(t, fetchedApp.AvailableUpgrades[2].DimensionCombinations, 2)

	// Verify dimension combinations are present for each upgrade
	for _, upgrade := range fetchedApp.AvailableUpgrades {
		foundProdUS := false
		foundDevEU := false
		for _, dims := range upgrade.DimensionCombinations {
			if dims["env"] == "prod" && dims["region"] == "us" {
				foundProdUS = true
			}
			if dims["env"] == "dev" && dims["region"] == "eu" {
				foundDevEU = true
			}
		}
		assert.True(t, foundProdUS, "Should find prod/us dimension combination for version "+upgrade.Version)
		assert.True(t, foundDevEU, "Should find dev/eu dimension combination for version "+upgrade.Version)
	}
}
