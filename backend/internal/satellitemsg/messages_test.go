package satellitemsg

import (
	"encoding/json"
	"launchbay/internal/secretref"
	"testing"
)

func TestUnmarshalMessage_SatelliteID(t *testing.T) {
	jsonData := `{"type":"satellite_id","satellite_id":"123","name":"test-satellite"}`

	msg, err := UnmarshalMessage([]byte(jsonData))
	if err != nil {
		t.Fatalf("UnmarshalMessage failed: %v", err)
	}

	satelliteIDMsg, ok := msg.(*SatelliteIDMessage)
	if !ok {
		t.Fatalf("Expected *SatelliteIDMessage, got %T", msg)
	}

	if satelliteIDMsg.SatelliteID != "123" {
		t.Errorf("Expected satellite_id=123, got %s", satelliteIDMsg.SatelliteID)
	}
	if satelliteIDMsg.Name != "test-satellite" {
		t.Errorf("Expected name=test-satellite, got %s", satelliteIDMsg.Name)
	}
}

func TestUnmarshalMessage_Disconnect(t *testing.T) {
	jsonData := `{"type":"disconnect","message":"Goodbye","reason":"duplicate_connection"}`

	msg, err := UnmarshalMessage([]byte(jsonData))
	if err != nil {
		t.Fatalf("UnmarshalMessage failed: %v", err)
	}

	disconnectMsg, ok := msg.(*DisconnectMessage)
	if !ok {
		t.Fatalf("Expected *DisconnectMessage, got %T", msg)
	}

	if disconnectMsg.Reason != "duplicate_connection" {
		t.Errorf("Expected reason=duplicate_connection, got %s", disconnectMsg.Reason)
	}
}

func TestUnmarshalMessage_DeployJob(t *testing.T) {
	jsonData := `{"type":"deploy_job","job_id":"job123","deploy_id":"deploy456","targets":{"env":"prod","region":"us-east"}}`

	msg, err := UnmarshalMessage([]byte(jsonData))
	if err != nil {
		t.Fatalf("UnmarshalMessage failed: %v", err)
	}

	jobMsg, ok := msg.(*DeployJobMessage)
	if !ok {
		t.Fatalf("Expected *DeployJobMessage, got %T", msg)
	}

	if jobMsg.JobID != "job123" {
		t.Errorf("Expected job_id=job123, got %s", jobMsg.JobID)
	}
	if jobMsg.Targets["env"] != "prod" {
		t.Errorf("Expected targets[env]=prod, got %s", jobMsg.Targets["env"])
	}
}

func TestUnmarshalMessage_UnknownType(t *testing.T) {
	jsonData := `{"type":"unknown_type"}`

	_, err := UnmarshalMessage([]byte(jsonData))
	if err == nil {
		t.Fatal("Expected error for unknown message type")
	}
}

func TestMarshalMessage(t *testing.T) {
	msg := NewJobCompleteMessage("job123", "Success!")

	data, err := MarshalMessage(msg)
	if err != nil {
		t.Fatalf("MarshalMessage failed: %v", err)
	}

	// Unmarshal back to verify
	var result map[string]interface{}
	if err := json.Unmarshal(data, &result); err != nil {
		t.Fatalf("Failed to unmarshal result: %v", err)
	}

	if result["type"] != "job_complete" {
		t.Errorf("Expected type=job_complete, got %s", result["type"])
	}
	if result["job_id"] != "job123" {
		t.Errorf("Expected job_id=job123, got %s", result["job_id"])
	}
}

func TestNewConstructors(t *testing.T) {
	tests := []struct {
		name     string
		msg      Message
		expected MessageType
	}{
		{"SatelliteID", NewSatelliteIDMessage("id1", "name1"), TypeSatelliteID},
		{"Disconnect", NewDisconnectMessage("msg", "reason"), TypeDisconnect},
		{"DeployJob", NewDeployJobMessage("j1", "d1", nil), TypeDeployJob},
		{"Ping", NewPingMessage(), TypePing},
		{"Pong", NewPongMessage(), TypePong},
		{"JobAck", NewJobAckMessage("j1"), TypeJobAck},
		{"JobProgress", NewJobProgressMessage("j1", "msg", 50), TypeJobProgress},
		{"JobComplete", NewJobCompleteMessage("j1", "out"), TypeJobComplete},
		{"JobFailed", NewJobFailedMessage("j1", "err", "out"), TypeJobFailed},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.msg.GetType() != tt.expected {
				t.Errorf("Expected type=%s, got %s", tt.expected, tt.msg.GetType())
			}
		})
	}
}

func TestRoundTrip(t *testing.T) {
	original := NewDeployJobMessage("job123", "deploy456", map[string]string{
		"env":    "production",
		"region": "us-west",
	})
	original.Version = "v1.2.3"
	original.OciURL = "registry.example.com/app:v1.2.3"

	// Marshal
	data, err := MarshalMessage(original)
	if err != nil {
		t.Fatalf("MarshalMessage failed: %v", err)
	}

	// Unmarshal
	msg, err := UnmarshalMessage(data)
	if err != nil {
		t.Fatalf("UnmarshalMessage failed: %v", err)
	}

	// Verify
	result, ok := msg.(*DeployJobMessage)
	if !ok {
		t.Fatalf("Expected *DeployJobMessage, got %T", msg)
	}

	if result.JobID != original.JobID {
		t.Errorf("JobID mismatch: expected %s, got %s", original.JobID, result.JobID)
	}
	if result.Version != original.Version {
		t.Errorf("Version mismatch: expected %s, got %s", original.Version, result.Version)
	}
	if result.Targets["env"] != original.Targets["env"] {
		t.Errorf("Target mismatch: expected %s, got %s", original.Targets["env"], result.Targets["env"])
	}
}

func TestExecuteJobMessage_SecretTokensRoundTrip(t *testing.T) {
	msg := NewExecuteJobMessage("job", "deploy", "step", 0, 1, JobTypeDocker,
		DockerJobConfig{Image: "alpine", Environment: map[string]string{"PW": "__LB_SECRET_0000000000000001__"}}, nil)
	msg.SecretTokens = map[string]secretref.TokenRef{
		"__LB_SECRET_0000000000000001__": {Backend: "database", BackendType: "database", BackendKey: "k", SecretName: "PW", Scope: "application"},
	}

	data, err := MarshalMessage(msg)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := UnmarshalMessage(data)
	if err != nil {
		t.Fatal(err)
	}
	got, ok := parsed.(*ExecuteJobMessage)
	if !ok {
		t.Fatalf("wrong type %T", parsed)
	}
	if got.SecretTokens["__LB_SECRET_0000000000000001__"].SecretName != "PW" {
		t.Fatalf("token map lost in transit: %+v", got.SecretTokens)
	}
	if got.JobConfig.(DockerJobConfig).Environment["PW"] != "__LB_SECRET_0000000000000001__" {
		t.Fatalf("config lost the placeholder: %+v", got.JobConfig)
	}
}
