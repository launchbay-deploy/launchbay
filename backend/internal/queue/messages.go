package queue

import (
	"encoding/json"

	"github.com/google/uuid"
)

// DeployCreatedMessage is sent when a new deploy is created
type DeployCreatedMessage struct {
	OrganizationID string `json:"organization_id"`
	DeployID       string `json:"deploy_id"`
}

// DeployAssignmentMessage is the payload sent to agents when a deploy is assigned
type DeployAssignmentMessage struct {
	DeployID string `json:"deploy_id"`
	AgentID  string `json:"agent_id"`
}

// AgentBroadcastEnvelope wraps messages broadcast to all API instances for agent forwarding
type AgentBroadcastEnvelope struct {
	AgentID string          `json:"agent_id"` // Agent public ID to send to (optional - if empty, broadcast to all)
	Message json.RawMessage `json:"message"`  // The actual message JSON to forward to the agent
}

// Message types for agent communication
const (
	// MessageTypeExecuteJob is sent from worker to agent to execute a job
	MessageTypeExecuteJob = "execute_job"

	// MessageTypeJobResult is sent from agent to API when job completes
	MessageTypeJobResult = "job_result"
)

// ExecuteJobMessage is broadcast from worker to agents to execute an external step.
// Agents should check if they match the target requirements before executing.
type ExecuteJobMessage struct {
	MessageType    string                 `json:"message_type"` // "execute_job"
	JobID          uuid.UUID              `json:"job_id"`       // AgentJob.PublicID
	DeployID       uuid.UUID              `json:"deploy_id"`
	DeployStepID   uuid.UUID              `json:"deploy_step_id"`
	OrganizationID int                    `json:"organization_id"`
	JobType        string                 `json:"job_type"`   // "docker", "kubernetes", "argo", etc.
	JobConfig      map[string]interface{} `json:"job_config"` // Type-specific configuration
	Targets        map[string]string      `json:"targets"`    // Deploy dimension requirements (e.g., {"region": "us-west-2"})
}

// JobResultMessage is sent from agent to API via WebSocket when a job completes.
type JobResultMessage struct {
	MessageType string    `json:"message_type"` // "job_result"
	JobID       uuid.UUID `json:"job_id"`       // AgentJob.PublicID
	Status      string    `json:"status"`       // "completed", "failed", "timeout"
	Output      string    `json:"output"`       // Standard output from execution
	Error       string    `json:"error"`        // Error message or stderr
}
