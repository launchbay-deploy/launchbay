package satellitemsg

import (
	"encoding/json"
	"fmt"
	"launchbay/internal/logger"
	"launchbay/internal/secretref"
)

// MessageType represents the type of message being sent/received
type MessageType string

const (
	// Server to Satellite messages
	TypeSatelliteID     MessageType = "satellite_id"
	TypeDisconnect      MessageType = "disconnect"
	TypeDeployJob       MessageType = "deploy_job"
	TypeExecuteJob      MessageType = "execute_job"
	TypeCancelJob       MessageType = "cancel_job"
	TypePing            MessageType = "ping"
	TypeSimpleDeployJob MessageType = "simple_deploy_job"

	// Satellite to Server messages
	TypePong        MessageType = "pong"
	TypeHeartbeat   MessageType = "heartbeat"
	TypeJobAck      MessageType = "job_ack"
	TypeJobProgress MessageType = "job_progress"
	TypeJobLog      MessageType = "job_log"
	TypeJobComplete MessageType = "job_complete"
	TypeJobFailed   MessageType = "job_failed"
	TypeJobResult   MessageType = "job_result"
)

// JobType represents the type of job to execute
type JobType string

const (
	JobTypeDocker        JobType = "docker"
	JobTypeKubernetesPod JobType = "kubernetespod"
	JobTypeArgoWorkflow  JobType = "argoworkflow"
)

// Message is the base interface that all satellite messages implement
type Message interface {
	GetType() MessageType
}

// BaseMessage contains common fields for all messages
type BaseMessage struct {
	Type MessageType `json:"type"`
}

func (m BaseMessage) GetType() MessageType {
	return m.Type
}

// SatelliteIDMessage is sent by server when satellite first connects
type SatelliteIDMessage struct {
	BaseMessage
	SatelliteID string `json:"satellite_id"`
	Name        string `json:"name"`
}

// DisconnectMessage is sent by server to request satellite disconnect
type DisconnectMessage struct {
	BaseMessage
	Message string `json:"message"`
	Reason  string `json:"reason"` // e.g., "duplicate_connection", "shutdown"
}

// DeployJobMessage is sent by server to assign a deploy job to a satellite
type SimpleDeployJobMessage struct {
	BaseMessage
	DeployID string `json:"deploy_id"`
}

// DeployJobMessage is sent by server to assign a deploy job to a satellite
type DeployJobMessage struct {
	BaseMessage
	JobID    string            `json:"job_id"`
	DeployID string            `json:"deploy_id"`
	Targets  map[string]string `json:"targets"`
	Version  string            `json:"version,omitempty"`
	OciURL   string            `json:"oci_url,omitempty"`
	Script   string            `json:"script,omitempty"`
}

// DockerJobConfig defines the configuration for docker job type.
// This matches the structure defined in internal/execution/job_builder.go
type DockerJobConfig struct {
	Image       string            `json:"image"`       // Docker image to run
	Entrypoint  []string          `json:"entrypoint"`  // Override container entrypoint
	Command     []string          `json:"command"`     // Command to execute
	Environment map[string]string `json:"environment"` // Environment variables
	Timeout     int               `json:"timeout"`     // Timeout in seconds (0 = the satellite's default of 5 minutes)
}

// KubernetesPodJobConfig defines the configuration for kubernetes pod job type.
type KubernetesPodJobConfig struct {
	PodSpec         map[string]interface{} `json:"podSpec"`                   // Kubernetes pod spec
	PodMetadata     map[string]interface{} `json:"podMetadata"`               // Kubernetes pod metadata (name, namespace, labels, annotations)
	Timeout         int                    `json:"timeout"`                   // Timeout in seconds (0 = the satellite's default of 5 minutes)
	SkipPodDeletion string                 `json:"skipPodDeletion,omitempty"` // Never (default), Always, OnFailure
}

// ExecuteJobMessage is sent by server to execute an external step via docker/k8s/etc
// Uses a discriminator pattern where JobType determines how JobConfig is parsed
type ExecuteJobMessage struct {
	BaseMessage
	JobID          string            `json:"job_id"`
	DeployID       string            `json:"deploy_id"`
	DeployStepID   string            `json:"deploy_step_id"`
	HookStepIndex  int               `json:"hook_step_index"` // Index of the step within the hook (for unique naming)
	OrganizationID int               `json:"organization_id"`
	JobType        JobType           `json:"job_type"` // Strongly typed: "docker", "kubernetes", "argo"
	JobConfig      interface{}       `json:"-"`        // Type-specific configuration (use custom marshal/unmarshal)
	Targets        map[string]string `json:"targets"`  // Deploy target requirements
	// SecretTokens maps each placeholder token appearing in JobConfig to what
	// it stands for. The satellite resolves these; the control plane never puts a
	// value in this message.
	SecretTokens map[string]secretref.TokenRef `json:"secret_tokens,omitempty"`
	// JobToken is this job's short-lived credential for fetching centralized
	// secret values from the control plane. Present only when SecretTokens is.
	JobToken string `json:"job_token,omitempty"`
}

// UnmarshalJSON implements custom unmarshaling for ExecuteJobMessage
// It parses JobConfig into the appropriate type based on JobType
func (m *ExecuteJobMessage) UnmarshalJSON(data []byte) error {
	// Temporary struct to unmarshal the raw JSON
	type Alias struct {
		BaseMessage
		JobID          string                        `json:"job_id"`
		DeployID       string                        `json:"deploy_id"`
		DeployStepID   string                        `json:"deploy_step_id"`
		HookStepIndex  int                           `json:"hook_step_index"`
		OrganizationID int                           `json:"organization_id"`
		JobType        JobType                       `json:"job_type"`
		JobConfig      json.RawMessage               `json:"job_config"`
		Targets        map[string]string             `json:"targets"`
		SecretTokens   map[string]secretref.TokenRef `json:"secret_tokens,omitempty"`
		JobToken       string                        `json:"job_token,omitempty"`
	}

	var alias Alias
	if err := json.Unmarshal(data, &alias); err != nil {
		return fmt.Errorf("failed to unmarshal ExecuteJobMessage: %w", err)
	}

	// Set common fields
	m.BaseMessage = alias.BaseMessage
	m.JobID = alias.JobID
	m.DeployID = alias.DeployID
	m.DeployStepID = alias.DeployStepID
	m.HookStepIndex = alias.HookStepIndex
	m.OrganizationID = alias.OrganizationID
	m.JobType = alias.JobType
	m.Targets = alias.Targets
	m.SecretTokens = alias.SecretTokens
	m.JobToken = alias.JobToken

	// Unmarshal JobConfig based on JobType discriminator
	switch alias.JobType {
	case JobTypeDocker:
		var config DockerJobConfig
		if err := json.Unmarshal(alias.JobConfig, &config); err != nil {
			return fmt.Errorf("failed to unmarshal DockerJobConfig: %w", err)
		}
		m.JobConfig = config
	case JobTypeKubernetesPod:
		var config KubernetesPodJobConfig
		if err := json.Unmarshal(alias.JobConfig, &config); err != nil {
			return fmt.Errorf("failed to unmarshal KubernetesPodJobConfig: %w", err)
		}
		m.JobConfig = config
	case JobTypeArgoWorkflow:
		// Future: implement ArgoJobConfig
		// For now, keep as generic map
		var config map[string]interface{}
		if err := json.Unmarshal(alias.JobConfig, &config); err != nil {
			return fmt.Errorf("failed to unmarshal job config: %w", err)
		}
		m.JobConfig = config
	default:
		// Unknown job type - keep as generic map
		var config map[string]interface{}
		if err := json.Unmarshal(alias.JobConfig, &config); err != nil {
			return fmt.Errorf("failed to unmarshal job config: %w", err)
		}
		m.JobConfig = config
	}

	return nil
}

// MarshalJSON implements custom marshaling for ExecuteJobMessage
func (m ExecuteJobMessage) MarshalJSON() ([]byte, error) {
	type Alias struct {
		BaseMessage
		JobID          string                        `json:"job_id"`
		DeployID       string                        `json:"deploy_id"`
		DeployStepID   string                        `json:"deploy_step_id"`
		HookStepIndex  int                           `json:"hook_step_index"`
		OrganizationID int                           `json:"organization_id"`
		JobType        JobType                       `json:"job_type"`
		JobConfig      interface{}                   `json:"job_config"`
		Targets        map[string]string             `json:"targets"`
		SecretTokens   map[string]secretref.TokenRef `json:"secret_tokens,omitempty"`
		JobToken       string                        `json:"job_token,omitempty"`
	}

	return json.Marshal(Alias{
		BaseMessage:    m.BaseMessage,
		JobID:          m.JobID,
		DeployID:       m.DeployID,
		DeployStepID:   m.DeployStepID,
		HookStepIndex:  m.HookStepIndex,
		OrganizationID: m.OrganizationID,
		JobType:        m.JobType,
		JobConfig:      m.JobConfig,
		Targets:        m.Targets,
		SecretTokens:   m.SecretTokens,
		JobToken:       m.JobToken,
	})
}

// CancelJobMessage is sent by server to request cancellation of a running job
type CancelJobMessage struct {
	BaseMessage
	JobID    string `json:"job_id"`
	DeployID string `json:"deploy_id"`
	Reason   string `json:"reason,omitempty"` // Optional reason for cancellation
}

// PingMessage is sent by server to check if satellite is alive
type PingMessage struct {
	BaseMessage
}

// PongMessage is sent by satellite in response to ping
type PongMessage struct {
	BaseMessage
}

// HeartbeatMessage is sent periodically by satellite to indicate it's still alive and connected
type HeartbeatMessage struct {
	BaseMessage
	JobID string `json:"job_id,omitempty"` // Optional: The job currently being executed, if any
}

// JobAckMessage is sent by satellite to acknowledge receipt of a job
type JobAckMessage struct {
	BaseMessage
	JobID string `json:"job_id"`
}

// JobProgressMessage is sent by satellite to report job progress
type JobProgressMessage struct {
	BaseMessage
	JobID   string `json:"job_id"`
	Message string `json:"message"`
	Percent int    `json:"percent,omitempty"` // 0-100
}

// JobLogMessage is sent by the satellite to stream a batch of log lines while a job
// is still running. The satellite batches output (e.g. every few seconds) so the
// backend can forward it to the deploy log window in near real time, instead of
// waiting for the final JobResultMessage.
type JobLogMessage struct {
	BaseMessage
	JobID string   `json:"job_id"`
	Lines []string `json:"lines"`
}

// JobCompleteMessage is sent by satellite when job completes successfully
type JobCompleteMessage struct {
	BaseMessage
	JobID  string `json:"job_id"`
	Output string `json:"output,omitempty"`
}

// JobFailedMessage is sent by satellite when job fails
type JobFailedMessage struct {
	BaseMessage
	JobID  string `json:"job_id"`
	Error  string `json:"error"`
	Output string `json:"output,omitempty"`
}

// JobResultMessage is sent by satellite to report execution result (for external steps)
type JobResultMessage struct {
	BaseMessage
	JobID  string   `json:"job_id"`
	Status string   `json:"status"` // "completed", "failed", "timeout"
	Output []string `json:"output"`
	Error  string   `json:"error"`
	// Streamed indicates the satellite already streamed Output line-by-line via
	// JobLogMessage during execution. When true, the backend stores Output as the
	// job's recorded result but must NOT re-write it to the deploy log (the lines
	// are already there), otherwise the log window would show every line twice.
	Streamed bool `json:"streamed,omitempty"`
}

// UnmarshalMessage unmarshals a JSON message into the appropriate message type
// based on the "type" field. This implements a discriminated union pattern in Go.
func UnmarshalMessage(data []byte) (Message, error) {
	// First, peek at the type field
	var base BaseMessage
	if err := json.Unmarshal(data, &base); err != nil {
		return nil, fmt.Errorf("failed to unmarshal base message: %w", err)
	}

	// Create the appropriate message type based on the type field
	var msg Message
	switch base.Type {
	case TypeSatelliteID:
		msg = &SatelliteIDMessage{}
	case TypeDisconnect:
		msg = &DisconnectMessage{}
	case TypeSimpleDeployJob:
		msg = &SimpleDeployJobMessage{}
	case TypeDeployJob:
		msg = &DeployJobMessage{}
	case TypeExecuteJob:
		msg = &ExecuteJobMessage{}
	case TypeCancelJob:
		msg = &CancelJobMessage{}
	case TypePing:
		msg = &PingMessage{}
	case TypePong:
		msg = &PongMessage{}
	case TypeHeartbeat:
		msg = &HeartbeatMessage{}
	case TypeJobAck:
		msg = &JobAckMessage{}
	case TypeJobProgress:
		msg = &JobProgressMessage{}
	case TypeJobLog:
		msg = &JobLogMessage{}
	case TypeJobComplete:
		msg = &JobCompleteMessage{}
	case TypeJobFailed:
		msg = &JobFailedMessage{}
	case TypeJobResult:
		msg = &JobResultMessage{}

	default:
		return nil, fmt.Errorf("unknown message type: %s", base.Type)
	}

	// Unmarshal into the specific type
	if err := json.Unmarshal(data, msg); err != nil {
		return nil, fmt.Errorf("failed to unmarshal %s message: %w", base.Type, err)
	}
	// The payload is deliberately not logged: an execute-job message carries
	// backend keys and a job token. The type is enough to trace it.
	logger.Debug("Unmarshalled message", "type", base.Type)
	return msg, nil
}

// MarshalMessage marshals a message to JSON
func MarshalMessage(msg Message) ([]byte, error) {
	return json.Marshal(msg)
}

// Helper constructors for creating messages

func NewSatelliteIDMessage(satelliteID, name string) *SatelliteIDMessage {
	return &SatelliteIDMessage{
		BaseMessage: BaseMessage{Type: TypeSatelliteID},
		SatelliteID: satelliteID,
		Name:        name,
	}
}

func NewDisconnectMessage(message, reason string) *DisconnectMessage {
	return &DisconnectMessage{
		BaseMessage: BaseMessage{Type: TypeDisconnect},
		Message:     message,
		Reason:      reason,
	}
}

func NewDeployJobMessage(jobID, deployID string, targets map[string]string) *DeployJobMessage {
	return &DeployJobMessage{
		BaseMessage: BaseMessage{Type: TypeDeployJob},
		JobID:       jobID,
		DeployID:    deployID,
		Targets:     targets,
	}
}

func NewPingMessage() *PingMessage {
	return &PingMessage{
		BaseMessage: BaseMessage{Type: TypePing},
	}
}

func NewPongMessage() *PongMessage {
	return &PongMessage{
		BaseMessage: BaseMessage{Type: TypePong},
	}
}

func NewJobAckMessage(jobID string) *JobAckMessage {
	return &JobAckMessage{
		BaseMessage: BaseMessage{Type: TypeJobAck},
		JobID:       jobID,
	}
}

func NewJobProgressMessage(jobID, message string, percent int) *JobProgressMessage {
	return &JobProgressMessage{
		BaseMessage: BaseMessage{Type: TypeJobProgress},
		JobID:       jobID,
		Message:     message,
		Percent:     percent,
	}
}

func NewJobLogMessage(jobID string, lines []string) *JobLogMessage {
	return &JobLogMessage{
		BaseMessage: BaseMessage{Type: TypeJobLog},
		JobID:       jobID,
		Lines:       lines,
	}
}

func NewJobCompleteMessage(jobID, output string) *JobCompleteMessage {
	return &JobCompleteMessage{
		BaseMessage: BaseMessage{Type: TypeJobComplete},
		JobID:       jobID,
		Output:      output,
	}
}

func NewJobFailedMessage(jobID, errorMsg, output string) *JobFailedMessage {
	return &JobFailedMessage{
		BaseMessage: BaseMessage{Type: TypeJobFailed},
		JobID:       jobID,
		Error:       errorMsg,
		Output:      output,
	}
}

func NewJobResultMessage(jobID, status string, output []string, errorMsg string) *JobResultMessage {
	return &JobResultMessage{
		BaseMessage: BaseMessage{Type: TypeJobResult},
		JobID:       jobID,
		Status:      status,
		Output:      output,
		Error:       errorMsg,
	}
}

func NewExecuteJobMessage(jobID, deployID, deployStepID string, hookStepIndex int, orgID int, jobType JobType, jobConfig interface{}, targets map[string]string) *ExecuteJobMessage {
	return &ExecuteJobMessage{
		BaseMessage:    BaseMessage{Type: TypeExecuteJob},
		JobID:          jobID,
		DeployID:       deployID,
		DeployStepID:   deployStepID,
		HookStepIndex:  hookStepIndex,
		OrganizationID: orgID,
		JobType:        jobType,
		JobConfig:      jobConfig,
		Targets:        targets,
	}
}

func NewCancelJobMessage(jobID, deployID, reason string) *CancelJobMessage {
	return &CancelJobMessage{
		BaseMessage: BaseMessage{Type: TypeCancelJob},
		JobID:       jobID,
		DeployID:    deployID,
		Reason:      reason,
	}
}
