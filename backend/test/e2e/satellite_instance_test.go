package e2e

import (
	"context"
	"launchbay/ent/satellite"
	"launchbay/internal/repository"
	"testing"
)

func TestSatelliteInstanceRelationship(t *testing.T) {
	client, cleanup := SetupTestDB(t)
	defer cleanup()

	ctx := context.Background()
	instanceRepo := repository.NewInstanceRepository(client)
	satelliteRepo := repository.NewSatelliteRepository(client)
	orgRepo := repository.NewOrganizationRepository(client)

	// Create test organization
	org, err := orgRepo.Create(ctx, "test-org-slug", "Test Org")
	if err != nil {
		t.Fatalf("Failed to create organization: %v", err)
	}

	// Create test instances
	instance1, err := instanceRepo.Register(ctx, "api-instance-1")
	if err != nil {
		t.Fatalf("Failed to create instance 1: %v", err)
	}

	instance2, err := instanceRepo.Register(ctx, "api-instance-2")
	if err != nil {
		t.Fatalf("Failed to create instance 2: %v", err)
	}

	t.Run("Satellite connected to instance", func(t *testing.T) {
		// Create satellite
		satellite, err := satelliteRepo.Create(ctx, "test-satellite-1", org.ID, nil, nil)
		if err != nil {
			t.Fatalf("Failed to create satellite: %v", err)
		}

		// Initially not connected to any instance
		if satellite.InstanceID != nil {
			t.Error("New satellite should not be connected to any instance")
		}

		// Connect satellite to instance 1
		updatedSatellite, err := satelliteRepo.UpdateActiveStatusAndInstance(ctx, satellite.PublicID, true, &instance1.ID, org.ID)
		if err != nil {
			t.Fatalf("Failed to update satellite with instance: %v", err)
		}

		if updatedSatellite.InstanceID == nil {
			t.Fatal("Satellite should be connected to instance")
		}

		if *updatedSatellite.InstanceID != instance1.ID {
			t.Errorf("Expected satellite connected to instance %d, got %d", instance1.ID, *updatedSatellite.InstanceID)
		}

		if !updatedSatellite.IsActive {
			t.Error("Satellite should be active")
		}
	})

	t.Run("Satellite moves between instances", func(t *testing.T) {
		// Create satellite
		satellite, err := satelliteRepo.Create(ctx, "test-satellite-2", org.ID, nil, nil)
		if err != nil {
			t.Fatalf("Failed to create satellite: %v", err)
		}

		// Connect to instance 1
		satellite, err = satelliteRepo.UpdateActiveStatusAndInstance(ctx, satellite.PublicID, true, &instance1.ID, org.ID)
		if err != nil {
			t.Fatalf("Failed to connect to instance 1: %v", err)
		}

		if *satellite.InstanceID != instance1.ID {
			t.Error("Satellite should be connected to instance 1")
		}

		// Move to instance 2
		satellite, err = satelliteRepo.UpdateActiveStatusAndInstance(ctx, satellite.PublicID, true, &instance2.ID, org.ID)
		if err != nil {
			t.Fatalf("Failed to connect to instance 2: %v", err)
		}

		if *satellite.InstanceID != instance2.ID {
			t.Errorf("Satellite should be connected to instance 2, got instance %d", *satellite.InstanceID)
		}
	})

	t.Run("Satellite disconnects from instance", func(t *testing.T) {
		// Create satellite
		satellite, err := satelliteRepo.Create(ctx, "test-satellite-3", org.ID, nil, nil)
		if err != nil {
			t.Fatalf("Failed to create satellite: %v", err)
		}

		// Connect to instance
		satellite, err = satelliteRepo.UpdateActiveStatusAndInstance(ctx, satellite.PublicID, true, &instance1.ID, org.ID)
		if err != nil {
			t.Fatalf("Failed to connect to instance: %v", err)
		}

		// Disconnect
		satellite, err = satelliteRepo.UpdateActiveStatusAndInstance(ctx, satellite.PublicID, false, nil, org.ID)
		if err != nil {
			t.Fatalf("Failed to disconnect satellite: %v", err)
		}

		if satellite.InstanceID != nil {
			t.Error("Satellite should not be connected to any instance after disconnect")
		}

		if satellite.IsActive {
			t.Error("Satellite should be inactive after disconnect")
		}
	})

	t.Run("Query satellites by instance", func(t *testing.T) {
		// Create multiple satellites
		satellite1, _ := satelliteRepo.Create(ctx, "test-satellite-4", org.ID, nil, nil)
		satellite2, _ := satelliteRepo.Create(ctx, "test-satellite-5", org.ID, nil, nil)
		satellite3, _ := satelliteRepo.Create(ctx, "test-satellite-6", org.ID, nil, nil)

		// Connect satellites to different instances
		satelliteRepo.UpdateActiveStatusAndInstance(ctx, satellite1.PublicID, true, &instance1.ID, org.ID)
		satelliteRepo.UpdateActiveStatusAndInstance(ctx, satellite2.PublicID, true, &instance1.ID, org.ID)
		satelliteRepo.UpdateActiveStatusAndInstance(ctx, satellite3.PublicID, true, &instance2.ID, org.ID)

		// Query satellites connected to instance 1
		satellitesOnInstance1, err := client.Satellite.Query().
			Where(satellite.InstanceIDEQ(instance1.ID)).
			All(ctx)

		if err != nil {
			t.Fatalf("Failed to query satellites for instance: %v", err)
		}

		if len(satellitesOnInstance1) < 2 {
			t.Errorf("Expected at least 2 satellites connected to instance 1, got %d", len(satellitesOnInstance1))
		}
	})
}
