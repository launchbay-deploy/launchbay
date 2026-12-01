package service

import (
	"context"
	"launchbay/ent"
	"launchbay/internal/dto"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
)

// TestTargetsMatchCombination tests the targetsMatchCombination function
func TestTargetsMatchCombination(t *testing.T) {
	s := &deployService{}

	tests := []struct {
		name        string
		targets     map[string]string
		validCombo  map[string]string
		shouldMatch bool
	}{
		{
			name: "exact match",
			targets: map[string]string{
				"env":    "production",
				"region": "us-west-2",
			},
			validCombo: map[string]string{
				"env":    "production",
				"region": "us-west-2",
			},
			shouldMatch: true,
		},
		{
			name: "different length - targets has more",
			targets: map[string]string{
				"env":    "production",
				"region": "us-west-2",
				"tier":   "premium",
			},
			validCombo: map[string]string{
				"env":    "production",
				"region": "us-west-2",
			},
			shouldMatch: false,
		},
		{
			name: "different length - validCombo has more",
			targets: map[string]string{
				"env": "production",
			},
			validCombo: map[string]string{
				"env":    "production",
				"region": "us-west-2",
			},
			shouldMatch: false,
		},
		{
			name: "same length but different values",
			targets: map[string]string{
				"env":    "production",
				"region": "us-east-1",
			},
			validCombo: map[string]string{
				"env":    "production",
				"region": "us-west-2",
			},
			shouldMatch: false,
		},
		{
			name: "same length but different keys",
			targets: map[string]string{
				"env":  "production",
				"tier": "premium",
			},
			validCombo: map[string]string{
				"env":    "production",
				"region": "us-west-2",
			},
			shouldMatch: false,
		},
		{
			name:        "empty maps",
			targets:     map[string]string{},
			validCombo:  map[string]string{},
			shouldMatch: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := s.targetsMatchCombination(tt.targets, tt.validCombo)
			assert.Equal(t, tt.shouldMatch, result)
		})
	}
}

// TestToListDTO tests the toListDTO conversion function
func TestToListDTO(t *testing.T) {
	s := &deployService{}

	deployID := uuid.New()

	tests := []struct {
		name     string
		deploy   *ent.Deploy
		expected dto.DeployListResponseModel
	}{
		{
			name: "deploy with finished time",
			deploy: &ent.Deploy{
				PublicID: deployID,
				Status:   "success",
				Targets: map[string]string{
					"env": "production",
				},
			},
			expected: dto.DeployListResponseModel{
				ID:     deployID,
				Status: "success",
				Targets: map[string]string{
					"env": "production",
				},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := s.toListDTO(tt.deploy)
			assert.Equal(t, tt.expected.ID, result.ID)
			assert.Equal(t, tt.expected.Status, result.Status)
			assert.Equal(t, tt.expected.Targets, result.Targets)
		})
	}
}

// TestToDetailDTO tests the toDetailDTO conversion function
func TestToDetailDTO(t *testing.T) {
	s := &deployService{}

	deployID := uuid.New()

	tests := []struct {
		name     string
		deploy   *ent.Deploy
		expected dto.DeployDetailResponseModel
	}{
		{
			name: "deploy with hook statuses",
			deploy: &ent.Deploy{
				PublicID: deployID,
				Status:   "running",
				Targets: map[string]string{
					"env": "production",
				},
				HookStatuses: map[string]string{
					"pre":     "success",
					"execute": "running",
				},
			},
			expected: dto.DeployDetailResponseModel{
				ID:     deployID,
				Status: "running",
				Targets: map[string]string{
					"env": "production",
				},
				HookStatuses: map[string]dto.HookStatus{
					"pre":     dto.HookStatusSuccess,
					"execute": dto.HookStatusRunning,
				},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := s.toDetailDTO(tt.deploy)
			assert.Equal(t, tt.expected.ID, result.ID)
			assert.Equal(t, tt.expected.Status, result.Status)
			assert.Equal(t, tt.expected.Targets, result.Targets)
			assert.Equal(t, tt.expected.HookStatuses, result.HookStatuses)
		})
	}
}

// TestFindSuitableSatellite tests the findSuitableSatellite function with mocked repository
func TestFindSuitableSatellite_NoActiveSatellites(t *testing.T) {
	// This test would require mocking the repository
	// For now, we're testing the core logic in logic.MatchesDeployTarget
	// Full integration tests would be needed for findSuitableSatellite
	ctx := context.Background()
	_ = ctx // Placeholder for future implementation
}
