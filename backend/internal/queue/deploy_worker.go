package queue

import (
	"context"
	"fmt"
	"launchbay/ent"
	"launchbay/internal/agentmsg"
	"launchbay/internal/logic"
	"launchbay/internal/repository"
	"log/slog"

	"github.com/google/uuid"
	"github.com/riverqueue/river"
)

// DeployWorker processes deploy jobs from the River queue
// NOTE: This worker is currently not used in the deploy flow. The deployment process
// uses InitializeDeployWorker instead, which directly transitions from "pending" to "running".
// This worker is kept for backwards compatibility and testing purposes.
type DeployWorker struct {
	river.WorkerDefaults[DeployJobArgs]
	deployRepo repository.DeployRepository
	agentRepo  repository.AgentRepository
}

// NewDeployWorker creates a new deploy worker
func NewDeployWorker(deployRepo repository.DeployRepository, agentRepo repository.AgentRepository) *DeployWorker {
	return &DeployWorker{
		deployRepo: deployRepo,
		agentRepo:  agentRepo,
	}
}

// Work processes a deploy job
func (w *DeployWorker) Work(ctx context.Context, job *river.Job[DeployJobArgs]) error {
	slog.Info("Processing deploy job",
		"job_id", job.ID,
		"organization_id", job.Args.OrganizationID,
		"deploy_id", job.Args.DeployID,
		"attempt", job.Attempt,
	)

	// Parse the deploy ID
	deployID, err := uuid.Parse(job.Args.DeployID)
	if err != nil {
		return fmt.Errorf("failed to parse deploy ID: %w", err)
	}

	// Look up the deploy from the database
	deploy, err := w.deployRepo.GetByPublicIDOnly(ctx, deployID)
	if err != nil {
		return fmt.Errorf("failed to get deploy from database: %w", err)
	}

	// NOTE: Previously this worker updated deploy status to "processing", but that status
	// has been removed. The deploy flow now goes directly from "pending" to "running"
	// when the first step executes.

	// Log the deploy details
	finishedStatus := "<not finished>"
	if !deploy.Finished.IsZero() {
		finishedStatus = deploy.Finished.String()
	}

	slog.Info("Processing deploy",
		"deploy_id", deploy.PublicID,
		"status", deploy.Status.String(),
		"targets", deploy.Targets,
		"started", deploy.Started,
		"finished", finishedStatus,
	)

	// Query the application to get the organization ID
	app, err := deploy.QueryApplication().Only(ctx)
	if err != nil {
		return fmt.Errorf("failed to get application for deploy: %w", err)
	}

	// Query the application group to get the organization ID
	appGroup, err := app.QueryApplicationgroup().Only(ctx)
	if err != nil {
		return fmt.Errorf("failed to get application group: %w", err)
	}

	orgID := appGroup.OrganizationID

	// Get all agents for this organization
	allAgents, err := w.agentRepo.GetAllByOrganizationID(ctx, orgID)
	if err != nil {
		return fmt.Errorf("failed to get agents: %w", err)
	}

	// Filter to active agents
	var activeAgents []*ent.Agent
	for _, agent := range allAgents {
		if agent.IsActive {
			activeAgents = append(activeAgents, agent)
		}
	}

	slog.Info("Found active agents", "count", len(activeAgents), "total_agents", len(allAgents))

	if len(activeAgents) == 0 {
		return fmt.Errorf("no active agents found for organization")
	}

	// Find agents that match the deploy targets
	matchingAgent := w.findMatchingAgent(activeAgents, deploy.Targets)
	if matchingAgent == nil {
		return fmt.Errorf("no agents match the deploy targets: %v", deploy.Targets)
	}

	slog.Info("Found matching agent for deploy",
		"agent_id", matchingAgent.PublicID,
		"agent_name", matchingAgent.Name,
		"agent_targets", matchingAgent.Targets,
		"deploy_targets", deploy.Targets,
	)

	// Create a SimpleDeployJobMessage for the agent
	deployJobMsg := &agentmsg.SimpleDeployJobMessage{
		BaseMessage: agentmsg.BaseMessage{Type: agentmsg.TypeSimpleDeployJob},
		DeployID:    deploy.PublicID.String(),
	}

	slog.Info("Broadcasting deploy job to agent",
		"deploy_id", deployJobMsg.DeployID,
		"agent_id", matchingAgent.PublicID.String(),
	)

	// Marshal the message to JSON
	messageJSON, err := agentmsg.MarshalMessage(deployJobMsg)
	if err != nil {
		return fmt.Errorf("failed to marshal deploy job message: %w", err)
	}

	// Send the JSON string and agent ID via NATS broadcast
	// Note: This still uses NATS for agent communication
	if err := PublishBroadcastToAgent(ctx, matchingAgent.PublicID.String(), string(messageJSON)); err != nil {
		return fmt.Errorf("failed to broadcast deploy job: %w", err)
	}

	slog.Info("Deploy assignment broadcast sent successfully",
		"job_id", job.ID,
		"deploy_id", deploy.PublicID,
	)

	// Return nil to mark job as completed successfully
	return nil
}

// findMatchingAgent finds an agent that can handle the given deploy targets
// Returns nil if no suitable agent is found
func (w *DeployWorker) findMatchingAgent(agents []*ent.Agent, deployTargets map[string]string) *ent.Agent {
	for _, agent := range agents {
		if logic.AgentMatchesDeployTarget(agent.Targets, deployTargets) {
			return agent
		}
	}
	return nil
}
