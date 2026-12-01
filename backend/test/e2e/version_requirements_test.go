package e2e

import (
	"bytes"
	"encoding/json"
	"fmt"
	"launchbay/internal/dto"
	"launchbay/internal/logic"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestVersionRequirements(t *testing.T) {
	router, client, cleanup := setupVersionRouter(t)
	defer cleanup()

	// Create test organization and user for authentication
	createdOrg := CreateTestOrganization(t, client)
	CreateTestUser(t, client, createdOrg)
	orgID := createdOrg.PublicID.String()

	// Create dimension group
	var createdDimGroup dto.DimensionGroupDetailResponseModel
	dimGroupReqBody := dto.CreateDimensionGroupRequestModel{
		Name: "test-dimensions",
		Config: &logic.DimensionConfig{
			Dimensions: map[string][]string{
				"env":    {"dev", "prod"},
				"region": {"us", "eu"},
			},
		},
	}
	dimGroupBody, err := json.Marshal(dimGroupReqBody)
	require.NoError(t, err)

	dimGroupReq := httptest.NewRequest(http.MethodPost, "/api/v1/organizations/"+orgID+"/dimension-groups", bytes.NewBuffer(dimGroupBody))
	dimGroupReq.Header.Set("Content-Type", "application/json")
	dimGroupW := httptest.NewRecorder()
	router.ServeHTTP(dimGroupW, dimGroupReq)
	require.Equal(t, http.StatusCreated, dimGroupW.Code)
	require.NoError(t, json.NewDecoder(dimGroupW.Body).Decode(&createdDimGroup))
	dimGroupID := createdDimGroup.ID

	// Create application group
	var createdAppGroup dto.ApplicationGroupDetailResponseModel
	appGroupReqBody := dto.CreateApplicationGroupRequestModel{
		Name: "test-app-group",
	}
	appGroupBody, err := json.Marshal(appGroupReqBody)
	require.NoError(t, err)

	appGroupReq := httptest.NewRequest(http.MethodPost, "/api/v1/organizations/"+orgID+"/application-groups", bytes.NewBuffer(appGroupBody))
	appGroupReq.Header.Set("Content-Type", "application/json")
	appGroupW := httptest.NewRecorder()
	router.ServeHTTP(appGroupW, appGroupReq)
	require.Equal(t, http.StatusCreated, appGroupW.Code)
	require.NoError(t, json.NewDecoder(appGroupW.Body).Decode(&createdAppGroup))
	appGroupID := createdAppGroup.ID

	t.Run("Semver with prefix requirement", func(t *testing.T) {
		// Create application with version requirements
		prefix := "v"
		appReqBody := dto.CreateApplicationRequestModel{
			Name:             "test-app-semver",
			DimensionGroupID: dimGroupID,
			VersionRequirements: &dto.VersionRequirements{
				VersionType: &dto.VersionType{
					Type:   "semver",
					Prefix: &prefix,
				},
			},
		}
		appBody, err := json.Marshal(appReqBody)
		require.NoError(t, err)

		appReq := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/v1/organizations/%s/application-groups/%s/applications", orgID, appGroupID), bytes.NewBuffer(appBody))
		appReq.Header.Set("Content-Type", "application/json")
		appW := httptest.NewRecorder()
		router.ServeHTTP(appW, appReq)
		require.Equal(t, http.StatusCreated, appW.Code)

		var createdApp dto.ApplicationDetailResponseModel
		require.NoError(t, json.NewDecoder(appW.Body).Decode(&createdApp))
		appID := createdApp.ID

		// Verify version requirements are returned
		require.NotNil(t, createdApp.VersionRequirements)
		assert.NotNil(t, createdApp.VersionRequirements.VersionType)
		assert.Equal(t, "semver", createdApp.VersionRequirements.VersionType.Type)
		assert.Equal(t, "v", *createdApp.VersionRequirements.VersionType.Prefix)

		// Test: Try to create version without prefix (should fail)
		versionReqBody := dto.CreateVersionRequestModel{
			Version: "1.0.0",
		}
		versionBody, _ := json.Marshal(versionReqBody)
		versionReq := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/v1/organizations/%s/application-groups/%s/applications/%s/versions", orgID, appGroupID, appID), bytes.NewBuffer(versionBody))
		versionReq.Header.Set("Content-Type", "application/json")
		versionW := httptest.NewRecorder()
		router.ServeHTTP(versionW, versionReq)
		assert.Equal(t, http.StatusUnprocessableEntity, versionW.Code)

		// Test: Try to create version with invalid semver (should fail)
		versionReqBody = dto.CreateVersionRequestModel{
			Version: "vNotAVersion",
		}
		versionBody, _ = json.Marshal(versionReqBody)
		versionReq = httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/v1/organizations/%s/application-groups/%s/applications/%s/versions", orgID, appGroupID, appID), bytes.NewBuffer(versionBody))
		versionReq.Header.Set("Content-Type", "application/json")
		versionW = httptest.NewRecorder()
		router.ServeHTTP(versionW, versionReq)
		assert.Equal(t, http.StatusUnprocessableEntity, versionW.Code)

		// Test: Try to create version with prefix but invalid semver after prefix (should fail)
		versionReqBody = dto.CreateVersionRequestModel{
			Version: "vInvalidVersion",
		}
		versionBody, _ = json.Marshal(versionReqBody)
		versionReq = httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/v1/organizations/%s/application-groups/%s/applications/%s/versions", orgID, appGroupID, appID), bytes.NewBuffer(versionBody))
		versionReq.Header.Set("Content-Type", "application/json")
		versionW = httptest.NewRecorder()
		router.ServeHTTP(versionW, versionReq)
		assert.Equal(t, http.StatusUnprocessableEntity, versionW.Code)

		// Test: Create version with valid semver and prefix (should succeed)
		versionReqBody = dto.CreateVersionRequestModel{
			Version: "v1.0.0",
		}
		versionBody, _ = json.Marshal(versionReqBody)
		versionReq = httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/v1/organizations/%s/application-groups/%s/applications/%s/versions", orgID, appGroupID, appID), bytes.NewBuffer(versionBody))
		versionReq.Header.Set("Content-Type", "application/json")
		versionW = httptest.NewRecorder()
		router.ServeHTTP(versionW, versionReq)
		assert.Equal(t, http.StatusCreated, versionW.Code)

		// Test: Create prerelease version with prefix (should succeed)
		versionReqBody = dto.CreateVersionRequestModel{
			Version: "v2.0.0-beta.1",
		}
		versionBody, _ = json.Marshal(versionReqBody)
		versionReq = httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/v1/organizations/%s/application-groups/%s/applications/%s/versions", orgID, appGroupID, appID), bytes.NewBuffer(versionBody))
		versionReq.Header.Set("Content-Type", "application/json")
		versionW = httptest.NewRecorder()
		router.ServeHTTP(versionW, versionReq)
		assert.Equal(t, http.StatusCreated, versionW.Code)
	})

	t.Run("Metadata requirements", func(t *testing.T) {
		// Create application with metadata requirements
		typeString := "string"
		optionalFalse := false
		optionalTrue := true
		appReqBody := dto.CreateApplicationRequestModel{
			Name:             "test-app-metadata",
			DimensionGroupID: dimGroupID,
			VersionRequirements: &dto.VersionRequirements{
				VersionMetadataRequirements: []dto.VersionMetadataRequirement{
					{
						Key:      "git_commit",
						Type:     &typeString,
						Optional: &optionalFalse,
					},
					{
						Key:      "build_number",
						Type:     &typeString,
						Optional: &optionalTrue,
					},
				},
			},
		}
		appBody, err := json.Marshal(appReqBody)
		require.NoError(t, err)

		appReq := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/v1/organizations/%s/application-groups/%s/applications", orgID, appGroupID), bytes.NewBuffer(appBody))
		appReq.Header.Set("Content-Type", "application/json")
		appW := httptest.NewRecorder()
		router.ServeHTTP(appW, appReq)
		require.Equal(t, http.StatusCreated, appW.Code)

		var createdApp dto.ApplicationDetailResponseModel
		require.NoError(t, json.NewDecoder(appW.Body).Decode(&createdApp))
		appID := createdApp.ID

		// Test: Try to create version without required metadata (should fail)
		versionReqBody := dto.CreateVersionRequestModel{
			Version: "1.0.0",
			Metadata: map[string]interface{}{
				"build_number": "123",
			},
		}
		versionBody, _ := json.Marshal(versionReqBody)
		versionReq := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/v1/organizations/%s/application-groups/%s/applications/%s/versions", orgID, appGroupID, appID), bytes.NewBuffer(versionBody))
		versionReq.Header.Set("Content-Type", "application/json")
		versionW := httptest.NewRecorder()
		router.ServeHTTP(versionW, versionReq)
		assert.Equal(t, http.StatusUnprocessableEntity, versionW.Code)

		// Test: Try to create version with wrong type for metadata (should fail)
		versionReqBody = dto.CreateVersionRequestModel{
			Version: "1.0.0",
			Metadata: map[string]interface{}{
				"git_commit": 12345, // Should be string, not number
			},
		}
		versionBody, _ = json.Marshal(versionReqBody)
		versionReq = httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/v1/organizations/%s/application-groups/%s/applications/%s/versions", orgID, appGroupID, appID), bytes.NewBuffer(versionBody))
		versionReq.Header.Set("Content-Type", "application/json")
		versionW = httptest.NewRecorder()
		router.ServeHTTP(versionW, versionReq)
		assert.Equal(t, http.StatusUnprocessableEntity, versionW.Code)

		// Test: Create version with required metadata only (should succeed)
		versionReqBody = dto.CreateVersionRequestModel{
			Version: "1.0.0",
			Metadata: map[string]interface{}{
				"git_commit": "abc123",
			},
		}
		versionBody, _ = json.Marshal(versionReqBody)
		versionReq = httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/v1/organizations/%s/application-groups/%s/applications/%s/versions", orgID, appGroupID, appID), bytes.NewBuffer(versionBody))
		versionReq.Header.Set("Content-Type", "application/json")
		versionW = httptest.NewRecorder()
		router.ServeHTTP(versionW, versionReq)
		assert.Equal(t, http.StatusCreated, versionW.Code)

		// Test: Create version with all metadata (should succeed)
		versionReqBody = dto.CreateVersionRequestModel{
			Version: "1.0.1",
			Metadata: map[string]interface{}{
				"git_commit":   "def456",
				"build_number": "456",
			},
		}
		versionBody, _ = json.Marshal(versionReqBody)
		versionReq = httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/v1/organizations/%s/application-groups/%s/applications/%s/versions", orgID, appGroupID, appID), bytes.NewBuffer(versionBody))
		versionReq.Header.Set("Content-Type", "application/json")
		versionW = httptest.NewRecorder()
		router.ServeHTTP(versionW, versionReq)
		assert.Equal(t, http.StatusCreated, versionW.Code)
	})

	t.Run("Combined requirements", func(t *testing.T) {
		// Create application with both version type and metadata requirements
		prefix := "v"
		typeString := "string"
		optionalFalse := false
		appReqBody := dto.CreateApplicationRequestModel{
			Name:             "test-app-combined",
			DimensionGroupID: dimGroupID,
			VersionRequirements: &dto.VersionRequirements{
				VersionType: &dto.VersionType{
					Type:   "semver",
					Prefix: &prefix,
				},
				VersionMetadataRequirements: []dto.VersionMetadataRequirement{
					{
						Key:      "git_commit",
						Type:     &typeString,
						Optional: &optionalFalse,
					},
				},
			},
		}
		appBody, err := json.Marshal(appReqBody)
		require.NoError(t, err)

		appReq := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/v1/organizations/%s/application-groups/%s/applications", orgID, appGroupID), bytes.NewBuffer(appBody))
		appReq.Header.Set("Content-Type", "application/json")
		appW := httptest.NewRecorder()
		router.ServeHTTP(appW, appReq)
		require.Equal(t, http.StatusCreated, appW.Code)

		var createdApp dto.ApplicationDetailResponseModel
		require.NoError(t, json.NewDecoder(appW.Body).Decode(&createdApp))
		appID := createdApp.ID

		// Test: Try to create version that violates both requirements (should fail)
		versionReqBody := dto.CreateVersionRequestModel{
			Version: "1.0.0", // Missing prefix
		}
		versionBody, _ := json.Marshal(versionReqBody)
		versionReq := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/v1/organizations/%s/application-groups/%s/applications/%s/versions", orgID, appGroupID, appID), bytes.NewBuffer(versionBody))
		versionReq.Header.Set("Content-Type", "application/json")
		versionW := httptest.NewRecorder()
		router.ServeHTTP(versionW, versionReq)
		assert.Equal(t, http.StatusUnprocessableEntity, versionW.Code)

		// Test: Create version that meets all requirements (should succeed)
		versionReqBody = dto.CreateVersionRequestModel{
			Version: "v1.0.0",
			Metadata: map[string]interface{}{
				"git_commit": "abc123",
			},
		}
		versionBody, _ = json.Marshal(versionReqBody)
		versionReq = httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/v1/organizations/%s/application-groups/%s/applications/%s/versions", orgID, appGroupID, appID), bytes.NewBuffer(versionBody))
		versionReq.Header.Set("Content-Type", "application/json")
		versionW = httptest.NewRecorder()
		router.ServeHTTP(versionW, versionReq)
		assert.Equal(t, http.StatusCreated, versionW.Code)
	})

	t.Run("Semver without prefix requirement", func(t *testing.T) {
		// Create application with semver requirement but NO prefix
		appReqBody := dto.CreateApplicationRequestModel{
			Name:             "test-app-semver-no-prefix",
			DimensionGroupID: dimGroupID,
			VersionRequirements: &dto.VersionRequirements{
				VersionType: &dto.VersionType{
					Type: "semver",
					// No prefix specified
				},
			},
		}
		appBody, err := json.Marshal(appReqBody)
		require.NoError(t, err)

		appReq := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/v1/organizations/%s/application-groups/%s/applications", orgID, appGroupID), bytes.NewBuffer(appBody))
		appReq.Header.Set("Content-Type", "application/json")
		appW := httptest.NewRecorder()
		router.ServeHTTP(appW, appReq)
		require.Equal(t, http.StatusCreated, appW.Code)

		var createdApp dto.ApplicationDetailResponseModel
		require.NoError(t, json.NewDecoder(appW.Body).Decode(&createdApp))
		appID := createdApp.ID

		// Test: Try to create version with "v" prefix (should fail - no prefix allowed)
		versionReqBody := dto.CreateVersionRequestModel{
			Version: "v1.0.0",
		}
		versionBody, _ := json.Marshal(versionReqBody)
		versionReq := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/v1/organizations/%s/application-groups/%s/applications/%s/versions", orgID, appGroupID, appID), bytes.NewBuffer(versionBody))
		versionReq.Header.Set("Content-Type", "application/json")
		versionW := httptest.NewRecorder()
		router.ServeHTTP(versionW, versionReq)
		assert.Equal(t, http.StatusUnprocessableEntity, versionW.Code)

		// Test: Create version without prefix (should succeed)
		versionReqBody = dto.CreateVersionRequestModel{
			Version: "1.0.0",
		}
		versionBody, _ = json.Marshal(versionReqBody)
		versionReq = httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/v1/organizations/%s/application-groups/%s/applications/%s/versions", orgID, appGroupID, appID), bytes.NewBuffer(versionBody))
		versionReq.Header.Set("Content-Type", "application/json")
		versionW = httptest.NewRecorder()
		router.ServeHTTP(versionW, versionReq)
		assert.Equal(t, http.StatusCreated, versionW.Code)

		// Test: Create prerelease version (should succeed)
		versionReqBody = dto.CreateVersionRequestModel{
			Version: "1.0.1-alpha.1",
		}
		versionBody, _ = json.Marshal(versionReqBody)
		versionReq = httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/v1/organizations/%s/application-groups/%s/applications/%s/versions", orgID, appGroupID, appID), bytes.NewBuffer(versionBody))
		versionReq.Header.Set("Content-Type", "application/json")
		versionW = httptest.NewRecorder()
		router.ServeHTTP(versionW, versionReq)
		assert.Equal(t, http.StatusCreated, versionW.Code)
	})

	t.Run("No requirements", func(t *testing.T) {
		// Create application without version requirements
		appReqBody := dto.CreateApplicationRequestModel{
			Name:             "test-app-no-reqs",
			DimensionGroupID: dimGroupID,
		}
		appBody, err := json.Marshal(appReqBody)
		require.NoError(t, err)

		appReq := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/v1/organizations/%s/application-groups/%s/applications", orgID, appGroupID), bytes.NewBuffer(appBody))
		appReq.Header.Set("Content-Type", "application/json")
		appW := httptest.NewRecorder()
		router.ServeHTTP(appW, appReq)
		require.Equal(t, http.StatusCreated, appW.Code)

		var createdApp dto.ApplicationDetailResponseModel
		require.NoError(t, json.NewDecoder(appW.Body).Decode(&createdApp))
		appID := createdApp.ID

		// Test: Create version with any version string (should succeed)
		versionReqBody := dto.CreateVersionRequestModel{
			Version: "arbitrary-version",
		}
		versionBody, _ := json.Marshal(versionReqBody)
		versionReq := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/v1/organizations/%s/application-groups/%s/applications/%s/versions", orgID, appGroupID, appID), bytes.NewBuffer(versionBody))
		versionReq.Header.Set("Content-Type", "application/json")
		versionW := httptest.NewRecorder()
		router.ServeHTTP(versionW, versionReq)
		assert.Equal(t, http.StatusCreated, versionW.Code)
	})

	t.Run("Draft version without metadata - publish should fail", func(t *testing.T) {
		// Create application with metadata requirements
		typeString := "string"
		optionalFalse := false
		appReqBody := dto.CreateApplicationRequestModel{
			Name:             "test-app-draft-metadata",
			DimensionGroupID: dimGroupID,
			VersionRequirements: &dto.VersionRequirements{
				VersionMetadataRequirements: []dto.VersionMetadataRequirement{
					{
						Key:      "git_commit",
						Type:     &typeString,
						Optional: &optionalFalse,
					},
				},
			},
		}
		appBody, err := json.Marshal(appReqBody)
		require.NoError(t, err)

		appReq := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/v1/organizations/%s/application-groups/%s/applications", orgID, appGroupID), bytes.NewBuffer(appBody))
		appReq.Header.Set("Content-Type", "application/json")
		appW := httptest.NewRecorder()
		router.ServeHTTP(appW, appReq)
		require.Equal(t, http.StatusCreated, appW.Code)

		var createdApp dto.ApplicationDetailResponseModel
		require.NoError(t, json.NewDecoder(appW.Body).Decode(&createdApp))
		appID := createdApp.ID

		// Test: Create draft version without required metadata (should succeed - it's a draft)
		draftTrue := true
		versionReqBody := dto.CreateVersionRequestModel{
			Version: "1.0.0",
			Draft:   &draftTrue,
		}
		versionBody, _ := json.Marshal(versionReqBody)
		versionReq := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/v1/organizations/%s/application-groups/%s/applications/%s/versions", orgID, appGroupID, appID), bytes.NewBuffer(versionBody))
		versionReq.Header.Set("Content-Type", "application/json")
		versionW := httptest.NewRecorder()
		router.ServeHTTP(versionW, versionReq)
		require.Equal(t, http.StatusCreated, versionW.Code)

		var createdVersion dto.VersionDetailResponseModel
		require.NoError(t, json.NewDecoder(versionW.Body).Decode(&createdVersion))
		versionID := createdVersion.ID
		assert.True(t, createdVersion.Draft)

		// Test: Try to publish the draft version without metadata (should fail)
		publishReq := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/v1/organizations/%s/application-groups/%s/applications/%s/versions/%s/publish", orgID, appGroupID, appID, versionID), nil)
		publishReq.Header.Set("Content-Type", "application/json")
		publishW := httptest.NewRecorder()
		router.ServeHTTP(publishW, publishReq)
		assert.Equal(t, http.StatusUnprocessableEntity, publishW.Code)

		// Test: Update draft version with required metadata
		updateReqBody := dto.UpdateVersionRequestModel{
			Metadata: map[string]interface{}{
				"git_commit": "abc123",
			},
		}
		updateBody, _ := json.Marshal(updateReqBody)
		updateReq := httptest.NewRequest(http.MethodPut, fmt.Sprintf("/api/v1/organizations/%s/application-groups/%s/applications/%s/versions/%s", orgID, appGroupID, appID, versionID), bytes.NewBuffer(updateBody))
		updateReq.Header.Set("Content-Type", "application/json")
		updateW := httptest.NewRecorder()
		router.ServeHTTP(updateW, updateReq)
		assert.Equal(t, http.StatusOK, updateW.Code)

		// Test: Now publish should succeed
		publishReq = httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/v1/organizations/%s/application-groups/%s/applications/%s/versions/%s/publish", orgID, appGroupID, appID, versionID), nil)
		publishReq.Header.Set("Content-Type", "application/json")
		publishW = httptest.NewRecorder()
		router.ServeHTTP(publishW, publishReq)
		assert.Equal(t, http.StatusOK, publishW.Code)

		var publishedVersion dto.VersionDetailResponseModel
		require.NoError(t, json.NewDecoder(publishW.Body).Decode(&publishedVersion))
		assert.False(t, publishedVersion.Draft)
	})

	t.Run("Draft version without artifacts - publish should fail", func(t *testing.T) {
		// Create application with artifact requirements
		optionalFalse := false
		appReqBody := dto.CreateApplicationRequestModel{
			Name:             "test-app-draft-artifacts",
			DimensionGroupID: dimGroupID,
			VersionRequirements: &dto.VersionRequirements{
				ArtifactRequirements: []dto.ArtifactRequirement{
					{
						Name:     "my-app.jar",
						Optional: &optionalFalse,
					},
				},
			},
		}
		appBody, err := json.Marshal(appReqBody)
		require.NoError(t, err)

		appReq := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/v1/organizations/%s/application-groups/%s/applications", orgID, appGroupID), bytes.NewBuffer(appBody))
		appReq.Header.Set("Content-Type", "application/json")
		appW := httptest.NewRecorder()
		router.ServeHTTP(appW, appReq)
		require.Equal(t, http.StatusCreated, appW.Code)

		var createdApp dto.ApplicationDetailResponseModel
		require.NoError(t, json.NewDecoder(appW.Body).Decode(&createdApp))
		appID := createdApp.ID

		// Test: Create draft version without artifacts (should succeed - it's a draft)
		draftTrue := true
		versionReqBody := dto.CreateVersionRequestModel{
			Version: "1.0.0",
			Draft:   &draftTrue,
		}
		versionBody, _ := json.Marshal(versionReqBody)
		versionReq := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/v1/organizations/%s/application-groups/%s/applications/%s/versions", orgID, appGroupID, appID), bytes.NewBuffer(versionBody))
		versionReq.Header.Set("Content-Type", "application/json")
		versionW := httptest.NewRecorder()
		router.ServeHTTP(versionW, versionReq)
		require.Equal(t, http.StatusCreated, versionW.Code)

		var createdVersion dto.VersionDetailResponseModel
		require.NoError(t, json.NewDecoder(versionW.Body).Decode(&createdVersion))
		versionID := createdVersion.ID
		assert.True(t, createdVersion.Draft)

		// Test: Try to publish the draft version without artifacts (should fail)
		publishReq := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/v1/organizations/%s/application-groups/%s/applications/%s/versions/%s/publish", orgID, appGroupID, appID, versionID), nil)
		publishReq.Header.Set("Content-Type", "application/json")
		publishW := httptest.NewRecorder()
		router.ServeHTTP(publishW, publishReq)
		assert.Equal(t, http.StatusUnprocessableEntity, publishW.Code)
		assert.Contains(t, publishW.Body.String(), "required artifact 'my-app.jar' is missing")
	})

	t.Run("Direct publish with artifact requirements should fail", func(t *testing.T) {
		// Create application with artifact requirements
		optionalFalse := false
		appReqBody := dto.CreateApplicationRequestModel{
			Name:             "test-app-direct-publish-artifacts",
			DimensionGroupID: dimGroupID,
			VersionRequirements: &dto.VersionRequirements{
				ArtifactRequirements: []dto.ArtifactRequirement{
					{
						Name:     "my-app.jar",
						Optional: &optionalFalse,
					},
				},
			},
		}
		appBody, err := json.Marshal(appReqBody)
		require.NoError(t, err)

		appReq := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/v1/organizations/%s/application-groups/%s/applications", orgID, appGroupID), bytes.NewBuffer(appBody))
		appReq.Header.Set("Content-Type", "application/json")
		appW := httptest.NewRecorder()
		router.ServeHTTP(appW, appReq)
		require.Equal(t, http.StatusCreated, appW.Code)

		var createdApp dto.ApplicationDetailResponseModel
		require.NoError(t, json.NewDecoder(appW.Body).Decode(&createdApp))
		appID := createdApp.ID

		// Test: Try to create a directly published version (draft=false) with artifact requirements (should fail)
		versionReqBody := dto.CreateVersionRequestModel{
			Version: "1.0.0",
			// Draft defaults to false, so this is a direct publish attempt
		}
		versionBody, _ := json.Marshal(versionReqBody)
		versionReq := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/v1/organizations/%s/application-groups/%s/applications/%s/versions", orgID, appGroupID, appID), bytes.NewBuffer(versionBody))
		versionReq.Header.Set("Content-Type", "application/json")
		versionW := httptest.NewRecorder()
		router.ServeHTTP(versionW, versionReq)
		assert.Equal(t, http.StatusUnprocessableEntity, versionW.Code)
		assert.Contains(t, versionW.Body.String(), "need to create a draft version first and upload artifacts before publishing")

		// Test: Explicitly set draft=false and try to create (should also fail)
		draftFalse := false
		versionReqBody = dto.CreateVersionRequestModel{
			Version: "1.0.0",
			Draft:   &draftFalse,
		}
		versionBody, _ = json.Marshal(versionReqBody)
		versionReq = httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/v1/organizations/%s/application-groups/%s/applications/%s/versions", orgID, appGroupID, appID), bytes.NewBuffer(versionBody))
		versionReq.Header.Set("Content-Type", "application/json")
		versionW = httptest.NewRecorder()
		router.ServeHTTP(versionW, versionReq)
		assert.Equal(t, http.StatusUnprocessableEntity, versionW.Code)
		assert.Contains(t, versionW.Body.String(), "need to create a draft version first and upload artifacts before publishing")
	})
}

// Helper function to convert UUID to string for URL formatting
func uuidToString(id uuid.UUID) string {
	return id.String()
}
