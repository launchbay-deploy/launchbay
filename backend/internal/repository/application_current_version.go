package repository

import (
	"context"
	"encoding/json"
	"launchbay/ent"
	"launchbay/ent/application"
	"launchbay/ent/applicationcurrentversion"
)

// ApplicationCurrentVersionRepository defines the interface for application current version data access
type ApplicationCurrentVersionRepository interface {
	// UpsertCurrentVersion creates or updates the current version for a dimension combination
	UpsertCurrentVersion(ctx context.Context, applicationID int, dimensionCombination map[string]string, versionID int, deployID int) (*ent.ApplicationCurrentVersion, error)

	// GetCurrentVersionForDimensions retrieves the current version for a specific dimension combination
	GetCurrentVersionForDimensions(ctx context.Context, applicationID int, dimensionCombination map[string]string) (*ent.ApplicationCurrentVersion, error)

	// GetAllCurrentVersionsForApplication retrieves all current versions for an application
	GetAllCurrentVersionsForApplication(ctx context.Context, applicationID int) ([]*ent.ApplicationCurrentVersion, error)

	// GetAllCurrentVersionsForOrganization retrieves all current versions for an organization
	GetAllCurrentVersionsForOrganization(ctx context.Context, organizationID int) ([]*ent.ApplicationCurrentVersion, error)
}

// applicationCurrentVersionRepository implements ApplicationCurrentVersionRepository
type applicationCurrentVersionRepository struct {
	client *ent.Client
}

// NewApplicationCurrentVersionRepository creates a new application current version repository
func NewApplicationCurrentVersionRepository(client *ent.Client) ApplicationCurrentVersionRepository {
	return &applicationCurrentVersionRepository{
		client: client,
	}
}

// UpsertCurrentVersion creates or updates the current version for a dimension combination
func (r *applicationCurrentVersionRepository) UpsertCurrentVersion(ctx context.Context, applicationID int, dimensionCombination map[string]string, versionID int, deployID int) (*ent.ApplicationCurrentVersion, error) {
	// Check if a record already exists for this application and dimension combination
	existing, err := r.GetCurrentVersionForDimensions(ctx, applicationID, dimensionCombination)

	if err != nil && !ent.IsNotFound(err) {
		// Real error, not just "not found"
		return nil, err
	}

	if existing != nil {
		// Update existing record
		return existing.Update().
			SetCurrentVersionID(versionID).
			SetCurrentDeployID(deployID).
			Save(ctx)
	}

	// Create new record
	return r.client.ApplicationCurrentVersion.Create().
		SetApplicationID(applicationID).
		SetDimensionCombination(dimensionCombination).
		SetCurrentVersionID(versionID).
		SetCurrentDeployID(deployID).
		Save(ctx)
}

// GetCurrentVersionForDimensions retrieves the current version for a specific dimension combination
func (r *applicationCurrentVersionRepository) GetCurrentVersionForDimensions(ctx context.Context, applicationID int, dimensionCombination map[string]string) (*ent.ApplicationCurrentVersion, error) {
	// We need to query by comparing the JSON field
	// Since ent doesn't support direct JSON equality comparison easily,
	// we'll fetch all for the application and filter in code
	allCurrentVersions, err := r.client.ApplicationCurrentVersion.Query().
		Where(applicationcurrentversion.HasApplicationWith(application.ID(applicationID))).
		WithVersion().
		WithDeploy().
		All(ctx)

	if err != nil {
		return nil, err
	}

	// Filter by dimension combination
	for _, cv := range allCurrentVersions {
		if dimensionCombinationsEqual(cv.DimensionCombination, dimensionCombination) {
			return cv, nil
		}
	}

	return nil, &ent.NotFoundError{}
}

// GetAllCurrentVersionsForApplication retrieves all current versions for an application
func (r *applicationCurrentVersionRepository) GetAllCurrentVersionsForApplication(ctx context.Context, applicationID int) ([]*ent.ApplicationCurrentVersion, error) {
	return r.client.ApplicationCurrentVersion.Query().
		Where(applicationcurrentversion.HasApplicationWith(application.ID(applicationID))).
		WithVersion().
		WithDeploy().
		WithApplication().
		All(ctx)
}

// GetAllCurrentVersionsForOrganization retrieves all current versions for an organization
func (r *applicationCurrentVersionRepository) GetAllCurrentVersionsForOrganization(ctx context.Context, organizationID int) ([]*ent.ApplicationCurrentVersion, error) {
	return r.client.ApplicationCurrentVersion.Query().
		WithVersion().
		WithDeploy().
		WithApplication(func(aq *ent.ApplicationQuery) {
			aq.WithApplicationgroup()
		}).
		All(ctx)
}

// dimensionCombinationsEqual compares two dimension combinations for equality
func dimensionCombinationsEqual(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}

	for k, v := range a {
		if b[k] != v {
			return false
		}
	}

	return true
}

// dimensionCombinationToKey converts a dimension combination to a comparable string key
// This can be used for grouping/mapping operations
func DimensionCombinationToKey(dimensions map[string]string) (string, error) {
	// Sort keys and create a deterministic JSON representation
	bytes, err := json.Marshal(dimensions)
	if err != nil {
		return "", err
	}
	return string(bytes), nil
}
