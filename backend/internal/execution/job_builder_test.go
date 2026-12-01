package execution

import (
	"fmt"
	"launchbay/ent"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestBuildDockerJobConfig(t *testing.T) {
	tests := []struct {
		name        string
		stepType    *ent.StepTypeRegistry
		stepSpec    map[string]interface{}
		expected    *DockerJobConfig
		expectError bool
	}{
		{
			name: "basic config with string environment variable",
			stepType: &ent.StepTypeRegistry{
				Type: "RunDockerContainerV1",
				Spec: map[string]interface{}{
					"dockerImage":      "ubuntu",
					"dockerEntrypoint": []interface{}{"/bin/bash", "-c"},
					"dockerCommand":    []interface{}{"echo $STUFF"},
				},
			},
			stepSpec: map[string]interface{}{
				"stuff": "ruff",
			},
			expected: &DockerJobConfig{
				Image:      "ubuntu",
				Entrypoint: []string{"/bin/bash", "-c"},
				Command:    []string{"echo $STUFF"},
				Environment: map[string]string{
					"STUFF": "ruff",
				},
				Timeout: 0,
			},
			expectError: false,
		},
		{
			name: "multiple environment variables with different types",
			stepType: &ent.StepTypeRegistry{
				Type: "RunDockerContainerV1",
				Spec: map[string]interface{}{
					"dockerImage":      "alpine",
					"dockerEntrypoint": []interface{}{"/bin/sh"},
					"dockerCommand":    []interface{}{"-c", "echo $NAME $COUNT $ENABLED"},
				},
			},
			stepSpec: map[string]interface{}{
				"name":    "test",
				"count":   42,
				"enabled": true,
			},
			expected: &DockerJobConfig{
				Image:      "alpine",
				Entrypoint: []string{"/bin/sh"},
				Command:    []string{"-c", "echo $NAME $COUNT $ENABLED"},
				Environment: map[string]string{
					"NAME":    "test",
					"COUNT":   "42",
					"ENABLED": "true",
				},
				Timeout: 0,
			},
			expectError: false,
		},
		{
			name: "empty step spec",
			stepType: &ent.StepTypeRegistry{
				Type: "RunDockerContainerV1",
				Spec: map[string]interface{}{
					"dockerImage":      "busybox",
					"dockerEntrypoint": []interface{}{"/bin/sh"},
					"dockerCommand":    []interface{}{"-c", "echo hello"},
				},
			},
			stepSpec: map[string]interface{}{},
			expected: &DockerJobConfig{
				Image:       "busybox",
				Entrypoint:  []string{"/bin/sh"},
				Command:     []string{"-c", "echo hello"},
				Environment: map[string]string{},
				Timeout:     0,
			},
			expectError: false,
		},
		{
			name: "optional fields nil",
			stepType: &ent.StepTypeRegistry{
				Type: "RunDockerContainerV1",
				Spec: map[string]interface{}{
					"dockerImage": "nginx",
				},
			},
			stepSpec: map[string]interface{}{
				"port": 8080,
			},
			expected: &DockerJobConfig{
				Image:      "nginx",
				Entrypoint: nil,
				Command:    nil,
				Environment: map[string]string{
					"PORT": "8080",
				},
				Timeout: 0,
			},
			expectError: false,
		},
		{
			name: "environment variable key conversion to uppercase",
			stepType: &ent.StepTypeRegistry{
				Type: "RunDockerContainerV1",
				Spec: map[string]interface{}{
					"dockerImage": "python",
				},
			},
			stepSpec: map[string]interface{}{
				"api_key":      "secret123",
				"database_url": "postgres://localhost",
			},
			expected: &DockerJobConfig{
				Image:      "python",
				Entrypoint: nil,
				Command:    nil,
				Environment: map[string]string{
					"API_KEY":      "secret123",
					"DATABASE_URL": "postgres://localhost",
				},
				Timeout: 0,
			},
			expectError: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result, err := BuildDockerJobConfig(tt.stepType, tt.stepSpec)

			if tt.expectError {
				require.Error(t, err)
			} else {
				require.NoError(t, err)
				assert.Equal(t, tt.expected.Image, result.Image)
				assert.Equal(t, tt.expected.Entrypoint, result.Entrypoint)
				assert.Equal(t, tt.expected.Command, result.Command)
				assert.Equal(t, tt.expected.Environment, result.Environment)
				assert.Equal(t, tt.expected.Timeout, result.Timeout)
			}
		})
	}
}

func TestBuildDockerJobConfigTimeout(t *testing.T) {
	stepType := func(spec map[string]interface{}) *ent.StepTypeRegistry {
		spec["dockerImage"] = "alpine"
		return &ent.StepTypeRegistry{Type: "RunDockerContainerV1", Spec: spec}
	}

	t.Run("a step type without a timeout leaves it to the satellite", func(t *testing.T) {
		config, err := BuildDockerJobConfig(stepType(map[string]interface{}{}), nil)
		require.NoError(t, err)
		assert.Zero(t, config.Timeout)
	})

	t.Run("a step type's timeout is carried to the job", func(t *testing.T) {
		// A spec read back from the database holds JSON numbers.
		config, err := BuildDockerJobConfig(stepType(map[string]interface{}{"timeout": float64(1800)}), nil)
		require.NoError(t, err)
		assert.Equal(t, 1800, config.Timeout)
	})
}

func TestBuildKubernetesPodJobConfig(t *testing.T) {
	stepType := func(spec map[string]interface{}) *ent.StepTypeRegistry {
		spec["podSpec"] = map[string]interface{}{
			"containers": []interface{}{map[string]interface{}{"name": "main", "image": "alpine"}},
		}
		spec["podMetadata"] = map[string]interface{}{"namespace": "deploys"}
		return &ent.StepTypeRegistry{Type: "RunKubernetesPodV1", Spec: spec}
	}

	t.Run("a step type without a timeout leaves it to the satellite", func(t *testing.T) {
		config, err := BuildKubernetesPodJobConfig(stepType(map[string]interface{}{}), nil)
		require.NoError(t, err)
		assert.Zero(t, config.Timeout)
	})

	t.Run("a step type's timeout is carried to the job", func(t *testing.T) {
		config, err := BuildKubernetesPodJobConfig(stepType(map[string]interface{}{"timeout": float64(1800)}), nil)
		require.NoError(t, err)
		assert.Equal(t, 1800, config.Timeout)
	})

	t.Run("a timeout does not disturb the rest of the pod configuration", func(t *testing.T) {
		config, err := BuildKubernetesPodJobConfig(
			stepType(map[string]interface{}{"timeout": float64(60)}),
			map[string]interface{}{"stuff": "ruff"},
		)
		require.NoError(t, err)
		assert.Equal(t, "deploys", config.PodMetadata["namespace"])

		containers := config.PodSpec["containers"].([]interface{})
		env := containers[0].(map[string]interface{})["env"]
		assert.Contains(t, fmt.Sprintf("%v", env), "STUFF")
		assert.Contains(t, fmt.Sprintf("%v", env), "ruff")
	})
}

func TestJobConfigToMap(t *testing.T) {
	config := &DockerJobConfig{
		Image:      "ubuntu",
		Entrypoint: []string{"/bin/bash", "-c"},
		Command:    []string{"echo hello"},
		Environment: map[string]string{
			"VAR1": "value1",
			"VAR2": "value2",
		},
		Timeout: 30,
	}

	result := JobConfigToMap(config)

	assert.Equal(t, "ubuntu", result["image"])
	assert.Equal(t, []string{"/bin/bash", "-c"}, result["entrypoint"])
	assert.Equal(t, []string{"echo hello"}, result["command"])
	assert.Equal(t, map[string]string{"VAR1": "value1", "VAR2": "value2"}, result["environment"])
	assert.Equal(t, 30, result["timeout"])
}

func TestRenderStepTypeDefinition(t *testing.T) {
	tests := []struct {
		name         string
		stepType     *ent.StepTypeRegistry
		stepSpec     map[string]interface{}
		expectedSpec map[string]interface{}
		expectError  bool
	}{
		{
			name: "render dockerImage with tag variable",
			stepType: &ent.StepTypeRegistry{
				Type: "RunDockerContainerV1",
				Spec: map[string]interface{}{
					"dockerImage": "ubuntu:{{tag}}",
				},
				InputDefinition: []map[string]interface{}{
					{
						"name":       "tag",
						"type":       "string",
						"required":   true,
						"renderable": true,
					},
				},
			},
			stepSpec: map[string]interface{}{
				"tag": "22.04",
			},
			expectedSpec: map[string]interface{}{
				"dockerImage": "ubuntu:22.04",
			},
			expectError: false,
		},
		{
			name: "render dockerImage with multiple variables",
			stepType: &ent.StepTypeRegistry{
				Type: "RunDockerContainerV1",
				Spec: map[string]interface{}{
					"dockerImage": "{{registry}}/{{image}}:{{tag}}",
				},
				InputDefinition: []map[string]interface{}{
					{
						"name":       "registry",
						"type":       "string",
						"required":   true,
						"renderable": true,
					},
					{
						"name":       "image",
						"type":       "string",
						"required":   true,
						"renderable": true,
					},
					{
						"name":       "tag",
						"type":       "string",
						"required":   true,
						"renderable": true,
					},
				},
			},
			stepSpec: map[string]interface{}{
				"registry": "myregistry.io",
				"image":    "myapp",
				"tag":      "v1.2.3",
			},
			expectedSpec: map[string]interface{}{
				"dockerImage": "myregistry.io/myapp:v1.2.3",
			},
			expectError: false,
		},
		{
			name: "render dockerEntrypoint and dockerCommand",
			stepType: &ent.StepTypeRegistry{
				Type: "RunDockerContainerV1",
				Spec: map[string]interface{}{
					"dockerImage":      "alpine:{{version}}",
					"dockerEntrypoint": []interface{}{"/bin/{{shell}}"},
					"dockerCommand":    []interface{}{"-c", "echo {{message}}"},
				},
				InputDefinition: []map[string]interface{}{
					{
						"name":       "version",
						"type":       "string",
						"required":   true,
						"renderable": true,
					},
					{
						"name":       "shell",
						"type":       "string",
						"required":   true,
						"renderable": true,
					},
					{
						"name":       "message",
						"type":       "string",
						"required":   true,
						"renderable": true,
					},
				},
			},
			stepSpec: map[string]interface{}{
				"version": "3.18",
				"shell":   "sh",
				"message": "Hello World",
			},
			expectedSpec: map[string]interface{}{
				"dockerImage":      "alpine:3.18",
				"dockerEntrypoint": []interface{}{"/bin/sh"},
				"dockerCommand":    []interface{}{"-c", "echo Hello World"},
			},
			expectError: false,
		},
		{
			name: "non-renderable inputs are not used for rendering",
			stepType: &ent.StepTypeRegistry{
				Type: "RunDockerContainerV1",
				Spec: map[string]interface{}{
					"dockerImage": "ubuntu:{{tag}}",
				},
				InputDefinition: []map[string]interface{}{
					{
						"name":       "tag",
						"type":       "string",
						"required":   true,
						"renderable": true,
					},
					{
						"name":       "api_key",
						"type":       "string",
						"required":   true,
						"renderable": false, // Not used for rendering
					},
				},
			},
			stepSpec: map[string]interface{}{
				"tag":     "20.04",
				"api_key": "secret123",
			},
			expectedSpec: map[string]interface{}{
				"dockerImage": "ubuntu:20.04",
			},
			expectError: false,
		},
		{
			name: "use default value if not provided in stepSpec",
			stepType: &ent.StepTypeRegistry{
				Type: "RunDockerContainerV1",
				Spec: map[string]interface{}{
					"dockerImage": "node:{{version}}",
				},
				InputDefinition: []map[string]interface{}{
					{
						"name":         "version",
						"type":         "string",
						"required":     false,
						"defaultValue": "18",
						"renderable":   true,
					},
				},
			},
			stepSpec: map[string]interface{}{}, // No version provided
			expectedSpec: map[string]interface{}{
				"dockerImage": "node:18",
			},
			expectError: false,
		},
		{
			name: "no renderable inputs - no rendering happens",
			stepType: &ent.StepTypeRegistry{
				Type: "RunDockerContainerV1",
				Spec: map[string]interface{}{
					"dockerImage": "ubuntu:latest",
				},
				InputDefinition: []map[string]interface{}{
					{
						"name":       "api_key",
						"type":       "string",
						"required":   true,
						"renderable": false,
					},
				},
			},
			stepSpec: map[string]interface{}{
				"api_key": "secret123",
			},
			expectedSpec: map[string]interface{}{
				"dockerImage": "ubuntu:latest",
			},
			expectError: false,
		},
		{
			name: "insert an input's value exactly as it is",
			stepType: &ent.StepTypeRegistry{
				Type: "RunDockerContainerV1",
				Spec: map[string]interface{}{
					"dockerImage":   "alpine:3",
					"dockerCommand": []interface{}{"echo", "{{ greeting }}"},
				},
				InputDefinition: []map[string]interface{}{
					{"name": "greeting", "type": "string", "required": true, "renderable": true},
				},
			},
			stepSpec: map[string]interface{}{
				"greeting": "say \"hi\" & <b>it's</b> C:\\path\nnext",
			},
			expectedSpec: map[string]interface{}{
				"dockerImage":   "alpine:3",
				"dockerCommand": []interface{}{"echo", "say \"hi\" & <b>it's</b> C:\\path\nnext"},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result, err := RenderStepTypeDefinition(tt.stepType, tt.stepSpec, nil)

			if tt.expectError {
				require.Error(t, err)
			} else {
				require.NoError(t, err)
				assert.Equal(t, tt.expectedSpec, result.Spec)
				// Verify inputDefinition is not modified
				assert.Equal(t, tt.stepType.InputDefinition, result.InputDefinition)
			}
		})
	}
}
