package e2e

import (
	"context"
	"launchbay/internal/repository"
	"testing"
	"time"
)

func TestInstanceRepository(t *testing.T) {
	client, cleanup := SetupTestDB(t)
	defer cleanup()

	repo := repository.NewInstanceRepository(client)
	ctx := context.Background()

	t.Run("Register new instance", func(t *testing.T) {
		apiID := "test-api-01"

		instance, err := repo.Register(ctx, apiID)
		if err != nil {
			t.Fatalf("Failed to register instance: %v", err)
		}

		if instance.APIID != apiID {
			t.Errorf("Expected API ID %s, got %s", apiID, instance.APIID)
		}

		if instance.LastSeen.IsZero() {
			t.Error("LastSeen should not be zero")
		}
	})

	t.Run("Update existing instance", func(t *testing.T) {
		apiID := "test-api-02"

		// Register first time
		instance1, err := repo.Register(ctx, apiID)
		if err != nil {
			t.Fatalf("Failed to register instance: %v", err)
		}

		firstSeen := instance1.LastSeen

		// Wait a bit and register again
		time.Sleep(100 * time.Millisecond)

		instance2, err := repo.Register(ctx, apiID)
		if err != nil {
			t.Fatalf("Failed to update instance: %v", err)
		}

		// Should be the same instance (same ID)
		if instance1.ID != instance2.ID {
			t.Error("Expected same instance ID after re-registration")
		}

		// LastSeen should be updated
		if !instance2.LastSeen.After(firstSeen) {
			t.Error("LastSeen should be updated after re-registration")
		}
	})

	t.Run("Update heartbeat", func(t *testing.T) {
		apiID := "test-api-03"

		// Register instance
		instance, err := repo.Register(ctx, apiID)
		if err != nil {
			t.Fatalf("Failed to register instance: %v", err)
		}

		firstSeen := instance.LastSeen

		// Wait and update heartbeat
		time.Sleep(100 * time.Millisecond)

		err = repo.UpdateHeartbeat(ctx, apiID)
		if err != nil {
			t.Fatalf("Failed to update heartbeat: %v", err)
		}

		// Verify update
		updated, err := repo.GetByAPIID(ctx, apiID)
		if err != nil {
			t.Fatalf("Failed to get instance: %v", err)
		}

		if !updated.LastSeen.After(firstSeen) {
			t.Error("LastSeen should be updated after heartbeat")
		}
	})

	t.Run("Get all instances", func(t *testing.T) {
		// Register multiple instances
		apiIDs := []string{"test-api-04", "test-api-05", "test-api-06"}

		for _, apiID := range apiIDs {
			_, err := repo.Register(ctx, apiID)
			if err != nil {
				t.Fatalf("Failed to register instance %s: %v", apiID, err)
			}
		}

		// Get all instances
		instances, err := repo.GetAll(ctx)
		if err != nil {
			t.Fatalf("Failed to get all instances: %v", err)
		}

		// Should have at least the 3 we just created (plus any from previous tests)
		if len(instances) < 3 {
			t.Errorf("Expected at least 3 instances, got %d", len(instances))
		}
	})

	t.Run("Delete instance", func(t *testing.T) {
		apiID := "test-api-07"

		// Register instance
		_, err := repo.Register(ctx, apiID)
		if err != nil {
			t.Fatalf("Failed to register instance: %v", err)
		}

		// Delete instance
		err = repo.Delete(ctx, apiID)
		if err != nil {
			t.Fatalf("Failed to delete instance: %v", err)
		}

		// Verify it's gone
		_, err = repo.GetByAPIID(ctx, apiID)
		if err == nil {
			t.Error("Expected error when getting deleted instance")
		}
	})
}
