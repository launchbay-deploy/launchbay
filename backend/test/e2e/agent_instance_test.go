package e2e

import (
	"context"
	"launchbay/ent/agent"
	"launchbay/internal/repository"
	"testing"
)

func TestAgentInstanceRelationship(t *testing.T) {
	client, cleanup := SetupTestDB(t)
	defer cleanup()

	ctx := context.Background()
	instanceRepo := repository.NewInstanceRepository(client)
	agentRepo := repository.NewAgentRepository(client)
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

	t.Run("Agent connected to instance", func(t *testing.T) {
		// Create agent
		agent, err := agentRepo.Create(ctx, "test-agent-1", org.ID, nil, nil)
		if err != nil {
			t.Fatalf("Failed to create agent: %v", err)
		}

		// Initially not connected to any instance
		if agent.InstanceID != nil {
			t.Error("New agent should not be connected to any instance")
		}

		// Connect agent to instance 1
		updatedAgent, err := agentRepo.UpdateActiveStatusAndInstance(ctx, agent.PublicID, true, &instance1.ID, org.ID)
		if err != nil {
			t.Fatalf("Failed to update agent with instance: %v", err)
		}

		if updatedAgent.InstanceID == nil {
			t.Fatal("Agent should be connected to instance")
		}

		if *updatedAgent.InstanceID != instance1.ID {
			t.Errorf("Expected agent connected to instance %d, got %d", instance1.ID, *updatedAgent.InstanceID)
		}

		if !updatedAgent.IsActive {
			t.Error("Agent should be active")
		}
	})

	t.Run("Agent moves between instances", func(t *testing.T) {
		// Create agent
		agent, err := agentRepo.Create(ctx, "test-agent-2", org.ID, nil, nil)
		if err != nil {
			t.Fatalf("Failed to create agent: %v", err)
		}

		// Connect to instance 1
		agent, err = agentRepo.UpdateActiveStatusAndInstance(ctx, agent.PublicID, true, &instance1.ID, org.ID)
		if err != nil {
			t.Fatalf("Failed to connect to instance 1: %v", err)
		}

		if *agent.InstanceID != instance1.ID {
			t.Error("Agent should be connected to instance 1")
		}

		// Move to instance 2
		agent, err = agentRepo.UpdateActiveStatusAndInstance(ctx, agent.PublicID, true, &instance2.ID, org.ID)
		if err != nil {
			t.Fatalf("Failed to connect to instance 2: %v", err)
		}

		if *agent.InstanceID != instance2.ID {
			t.Errorf("Agent should be connected to instance 2, got instance %d", *agent.InstanceID)
		}
	})

	t.Run("Agent disconnects from instance", func(t *testing.T) {
		// Create agent
		agent, err := agentRepo.Create(ctx, "test-agent-3", org.ID, nil, nil)
		if err != nil {
			t.Fatalf("Failed to create agent: %v", err)
		}

		// Connect to instance
		agent, err = agentRepo.UpdateActiveStatusAndInstance(ctx, agent.PublicID, true, &instance1.ID, org.ID)
		if err != nil {
			t.Fatalf("Failed to connect to instance: %v", err)
		}

		// Disconnect
		agent, err = agentRepo.UpdateActiveStatusAndInstance(ctx, agent.PublicID, false, nil, org.ID)
		if err != nil {
			t.Fatalf("Failed to disconnect agent: %v", err)
		}

		if agent.InstanceID != nil {
			t.Error("Agent should not be connected to any instance after disconnect")
		}

		if agent.IsActive {
			t.Error("Agent should be inactive after disconnect")
		}
	})

	t.Run("Query agents by instance", func(t *testing.T) {
		// Create multiple agents
		agent1, _ := agentRepo.Create(ctx, "test-agent-4", org.ID, nil, nil)
		agent2, _ := agentRepo.Create(ctx, "test-agent-5", org.ID, nil, nil)
		agent3, _ := agentRepo.Create(ctx, "test-agent-6", org.ID, nil, nil)

		// Connect agents to different instances
		agentRepo.UpdateActiveStatusAndInstance(ctx, agent1.PublicID, true, &instance1.ID, org.ID)
		agentRepo.UpdateActiveStatusAndInstance(ctx, agent2.PublicID, true, &instance1.ID, org.ID)
		agentRepo.UpdateActiveStatusAndInstance(ctx, agent3.PublicID, true, &instance2.ID, org.ID)

		// Query agents connected to instance 1
		agentsOnInstance1, err := client.Agent.Query().
			Where(agent.InstanceIDEQ(instance1.ID)).
			All(ctx)

		if err != nil {
			t.Fatalf("Failed to query agents for instance: %v", err)
		}

		if len(agentsOnInstance1) < 2 {
			t.Errorf("Expected at least 2 agents connected to instance 1, got %d", len(agentsOnInstance1))
		}
	})
}
