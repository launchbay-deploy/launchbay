package e2e

import (
	"context"
	"launchbay/internal/repository"
	"testing"
)

func TestSatelliteJobStatusTransitions(t *testing.T) {
	client, cleanup := SetupTestDB(t)
	defer cleanup()

	ctx := context.Background()
	orgRepo := repository.NewOrganizationRepository(client)
	satelliteRepo := repository.NewSatelliteRepository(client)
	satelliteJobRepo := repository.NewSatelliteJobRepository(client)
	applicationGroupRepo := repository.NewApplicationGroupRepository(client)
	dimensionGroupRepo := repository.NewDimensionGroupRepository(client)
	applicationRepo := repository.NewApplicationRepository(client)
	versionRepo := repository.NewVersionRepository(client)
	deployRepo := repository.NewDeployRepository(client)
	deployStepRepo := repository.NewDeployStepRepository(client)

	// Create test organization
	org, err := orgRepo.Create(ctx, "test-org-slug", "Test Org")
	if err != nil {
		t.Fatalf("Failed to create organization: %v", err)
	}

	// Create test satellite
	satellite, err := satelliteRepo.Create(ctx, "test-satellite", org.ID, nil, []string{"docker"})
	if err != nil {
		t.Fatalf("Failed to create satellite: %v", err)
	}

	// Create application group
	appGroup, err := applicationGroupRepo.Create(ctx, "test-group", org.ID)
	if err != nil {
		t.Fatalf("Failed to create application group: %v", err)
	}

	// Create dimension group
	dimGroup, err := dimensionGroupRepo.Create(ctx, "test-dimensions", "Test dimensions", nil, org.ID, false)
	if err != nil {
		t.Fatalf("Failed to create dimension group: %v", err)
	}

	// Create test application
	app, err := applicationRepo.Create(ctx, "test-app", appGroup.ID, dimGroup.ID, nil, nil, nil, repository.MetadataKeySettings{}, nil, false)
	if err != nil {
		t.Fatalf("Failed to create application: %v", err)
	}

	// Create test version (draft=false, no metadata)
	version, err := versionRepo.Create(ctx, "1.0.0", false, nil, app.ID)
	if err != nil {
		t.Fatalf("Failed to create version: %v", err)
	}

	// Create test deploy
	deploy, err := deployRepo.Create(ctx, app.QueryDimensiongroup().OnlyX(ctx), nil, nil, nil, nil, version.ID, app.ID, repository.DeployCreatedBy{}, nil, nil)
	if err != nil {
		t.Fatalf("Failed to create deploy: %v", err)
	}

	// Create test deploy step
	deployStep, err := deployStepRepo.Create(ctx, deploy.ID, "execute", 0, "run-container", "RunDockerV1", map[string]interface{}{
		"image": "alpine:latest",
	})
	if err != nil {
		t.Fatalf("Failed to create deploy step: %v", err)
	}

	t.Run("Job starts with pending status", func(t *testing.T) {
		job, err := satelliteJobRepo.CreateForExternalStep(ctx, satellite.ID, deploy.ID, deployStep.ID, org.ID, "docker", map[string]interface{}{
			"image": "alpine:latest",
		}, nil)
		if err != nil {
			t.Fatalf("Failed to create satellite job: %v", err)
		}

		if job.Status != "pending" {
			t.Errorf("Expected initial status 'pending', got '%s'", job.Status)
		}

		if job.StartedAt != nil {
			t.Error("Expected started_at to be nil for pending job")
		}
	})

	t.Run("Job ack updates status to running", func(t *testing.T) {
		// Create a new job
		job, err := satelliteJobRepo.CreateForExternalStep(ctx, satellite.ID, deploy.ID, deployStep.ID, org.ID, "docker", map[string]interface{}{
			"image": "alpine:latest",
		}, nil)
		if err != nil {
			t.Fatalf("Failed to create satellite job: %v", err)
		}

		// Verify initial state
		if job.Status != "pending" {
			t.Fatalf("Expected initial status 'pending', got '%s'", job.Status)
		}

		// Simulate receiving job_ack from satellite - this is what handleJobAck does
		updatedJob, err := satelliteJobRepo.UpdateStarted(ctx, job.PublicID, org.ID)
		if err != nil {
			t.Fatalf("Failed to update job status to running: %v", err)
		}

		// Verify status changed to running
		if updatedJob.Status != "running" {
			t.Errorf("Expected status 'running' after job ack, got '%s'", updatedJob.Status)
		}

		// Verify started_at is set
		if updatedJob.StartedAt == nil {
			t.Error("Expected started_at to be set after job ack")
		}
	})

	t.Run("Job result updates status to completed", func(t *testing.T) {
		// Create a new job
		job, err := satelliteJobRepo.CreateForExternalStep(ctx, satellite.ID, deploy.ID, deployStep.ID, org.ID, "docker", map[string]interface{}{
			"image": "alpine:latest",
		}, nil)
		if err != nil {
			t.Fatalf("Failed to create satellite job: %v", err)
		}

		// First, satellite sends job_ack -> status becomes running
		job, err = satelliteJobRepo.UpdateStarted(ctx, job.PublicID, org.ID)
		if err != nil {
			t.Fatalf("Failed to update job to running: %v", err)
		}

		if job.Status != "running" {
			t.Fatalf("Expected status 'running', got '%s'", job.Status)
		}

		// Then, satellite sends job_result -> status becomes completed
		output := []string{"line1", "line2"}
		job, err = satelliteJobRepo.UpdateResult(ctx, job.PublicID, "completed", output, "", org.ID)
		if err != nil {
			t.Fatalf("Failed to update job result: %v", err)
		}

		if job.Status != "completed" {
			t.Errorf("Expected status 'completed', got '%s'", job.Status)
		}

		if job.CompletedAt == nil {
			t.Error("Expected completed_at to be set")
		}

		if job.ResultOutput != "line1\nline2" {
			t.Errorf("Expected output 'line1\\nline2', got '%s'", job.ResultOutput)
		}
	})

	t.Run("Job result can indicate failure", func(t *testing.T) {
		// Create a new job
		job, err := satelliteJobRepo.CreateForExternalStep(ctx, satellite.ID, deploy.ID, deployStep.ID, org.ID, "docker", map[string]interface{}{
			"image": "alpine:latest",
		}, nil)
		if err != nil {
			t.Fatalf("Failed to create satellite job: %v", err)
		}

		// Satellite sends job_ack
		job, err = satelliteJobRepo.UpdateStarted(ctx, job.PublicID, org.ID)
		if err != nil {
			t.Fatalf("Failed to update job to running: %v", err)
		}

		// Satellite sends job_result with failure
		job, err = satelliteJobRepo.UpdateResult(ctx, job.PublicID, "failed", []string{"error output"}, "command exited with code 1", org.ID)
		if err != nil {
			t.Fatalf("Failed to update job result: %v", err)
		}

		if job.Status != "failed" {
			t.Errorf("Expected status 'failed', got '%s'", job.Status)
		}

		if job.ResultError != "command exited with code 1" {
			t.Errorf("Expected error message, got '%s'", job.ResultError)
		}
	})

	t.Run("Full job lifecycle: pending -> running -> completed", func(t *testing.T) {
		// Create job - starts as pending
		job, err := satelliteJobRepo.CreateForExternalStep(ctx, satellite.ID, deploy.ID, deployStep.ID, org.ID, "kubernetespod", map[string]interface{}{
			"podSpec": map[string]interface{}{
				"containers": []interface{}{
					map[string]interface{}{
						"name":  "main",
						"image": "alpine:latest",
					},
				},
			},
		}, nil)
		if err != nil {
			t.Fatalf("Failed to create satellite job: %v", err)
		}

		// Verify: pending, no started_at, no completed_at
		if job.Status != "pending" {
			t.Errorf("Step 1: Expected 'pending', got '%s'", job.Status)
		}
		if job.StartedAt != nil {
			t.Error("Step 1: started_at should be nil")
		}
		if job.CompletedAt != nil {
			t.Error("Step 1: completed_at should be nil")
		}

		// Satellite receives job and sends job_ack
		job, err = satelliteJobRepo.UpdateStarted(ctx, job.PublicID, org.ID)
		if err != nil {
			t.Fatalf("Failed to update to running: %v", err)
		}

		// Verify: running, started_at set, no completed_at
		if job.Status != "running" {
			t.Errorf("Step 2: Expected 'running', got '%s'", job.Status)
		}
		if job.StartedAt == nil {
			t.Error("Step 2: started_at should be set")
		}
		if job.CompletedAt != nil {
			t.Error("Step 2: completed_at should still be nil")
		}

		// Satellite completes job and sends job_result
		job, err = satelliteJobRepo.UpdateResult(ctx, job.PublicID, "completed", []string{"pod completed successfully"}, "", org.ID)
		if err != nil {
			t.Fatalf("Failed to update result: %v", err)
		}

		// Verify: completed, both timestamps set
		if job.Status != "completed" {
			t.Errorf("Step 3: Expected 'completed', got '%s'", job.Status)
		}
		if job.StartedAt == nil {
			t.Error("Step 3: started_at should still be set")
		}
		if job.CompletedAt == nil {
			t.Error("Step 3: completed_at should be set")
		}
	})
}
