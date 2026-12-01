package execution

import (
	"fmt"
	"launchbay/ent"
	"launchbay/internal/util"
	"strings"
)

// DockerJobConfig defines the configuration for docker job type.
// This is stored in SatelliteJob.job_config when job_type = "docker".
type DockerJobConfig struct {
	Image       string            `json:"image"`       // Docker image to run
	Entrypoint  []string          `json:"entrypoint"`  // Override container entrypoint
	Command     []string          `json:"command"`     // Command to execute
	Environment map[string]string `json:"environment"` // Environment variables
	Timeout     int               `json:"timeout"`     // Timeout in seconds (0 = the satellite's default of 5 minutes)
}

// KubernetesPodJobConfig defines the configuration for kubernetes pod job type.
// This is stored in SatelliteJob.job_config when job_type = "kubernetespod".
type KubernetesPodJobConfig struct {
	PodSpec         map[string]interface{} `json:"podSpec"`                   // Kubernetes pod spec
	PodMetadata     map[string]interface{} `json:"podMetadata"`               // Kubernetes pod metadata (name, namespace, labels, annotations)
	Timeout         int                    `json:"timeout"`                   // Timeout in seconds (0 = the satellite's default of 5 minutes)
	SkipPodDeletion string                 `json:"skipPodDeletion,omitempty"` // Never (default), Always, OnFailure
}

func mergeMaps(map1, map2 map[string]interface{}) map[string]interface{} {
	for k, v := range map2 {
		map1[k] = v // map2 values overwrite map1 if keys exist
	}
	return map1
}

// RenderStepTypeDefinition renders templates in the step type definition using values from the step spec.
// It builds a variables map from "renderable" inputs in the inputDefinition, then renders
// the spec fields (but NOT inputDefinition itself).
// Returns a new StepTypeRegistry with rendered values.
func RenderStepTypeDefinition(stepType *ent.StepTypeRegistry, stepSpec map[string]interface{}, preRendered map[string]interface{}) (*ent.StepTypeRegistry, error) {
	// Build variables map from renderable inputs
	variables := make(map[string]interface{})
	for _, inputDef := range stepType.InputDefinition {
		// Check if this input is marked as renderable (default to false if not specified)
		renderable, ok := inputDef["renderable"].(bool)
		if !ok {
			renderable = false
		}

		if !renderable {
			continue
		}

		// Get the input name
		name, ok := inputDef["name"].(string)
		if !ok {
			continue
		}

		// Get the value from stepSpec
		if value, exists := stepSpec[name]; exists {
			variables[name] = value
		} else {
			// Use default value if available
			if defaultValue, hasDefault := inputDef["defaultValue"]; hasDefault {
				variables[name] = defaultValue
			}
		}
	}

	mergedVars := mergeMaps(variables, preRendered)

	// Render the spec
	renderedSpec, err := util.RenderTemplates(stepType.Spec, mergedVars)
	if err != nil {
		return nil, fmt.Errorf("failed to render step type definition: %w", err)
	}

	// Create a copy of the step type with rendered spec
	rendered := &ent.StepTypeRegistry{
		ID:              stepType.ID,
		PublicID:        stepType.PublicID,
		Name:            stepType.Name,
		Version:         stepType.Version,
		Type:            stepType.Type,
		InputDefinition: stepType.InputDefinition, // Keep original, don't render
		Spec:            renderedSpec,
		CreatedAt:       stepType.CreatedAt,
		UpdatedAt:       stepType.UpdatedAt,
		Edges:           stepType.Edges,
	}

	return rendered, nil
}

// BuildDockerJobConfig creates a DockerJobConfig from a step type definition and step spec.
// It converts step spec inputs into environment variables (upper-cased) per the ADR.
func BuildDockerJobConfig(stepType *ent.StepTypeRegistry, stepSpec map[string]interface{}) (*DockerJobConfig, error) {
	// Extract Docker-specific fields from spec
	dockerImage, _ := stepType.Spec["dockerImage"].(string)

	var dockerEntrypoint []string
	if entrypoint, ok := stepType.Spec["dockerEntrypoint"].([]interface{}); ok {
		dockerEntrypoint = make([]string, len(entrypoint))
		for i, v := range entrypoint {
			if s, ok := v.(string); ok {
				dockerEntrypoint[i] = s
			} else {
				dockerEntrypoint[i] = fmt.Sprintf("%v", v)
			}
		}
	}

	var dockerCommand []string
	if command, ok := stepType.Spec["dockerCommand"].([]interface{}); ok {
		dockerCommand = make([]string, len(command))
		for i, v := range command {
			if s, ok := v.(string); ok {
				dockerCommand[i] = s
			} else {
				dockerCommand[i] = fmt.Sprintf("%v", v)
			}
		}
	}

	config := &DockerJobConfig{
		Image:       dockerImage,
		Entrypoint:  dockerEntrypoint,
		Command:     dockerCommand,
		Environment: make(map[string]string),
		Timeout:     specTimeout(stepType.Spec),
	}

	// Convert all step spec inputs to environment variables (upper-cased)
	for key, value := range stepSpec {
		envKey := strings.ToUpper(key)

		// Convert value to string
		var envValue string
		switch v := value.(type) {
		case string:
			envValue = v
		case int, int64, int32:
			envValue = fmt.Sprintf("%d", v)
		case float64, float32:
			envValue = fmt.Sprintf("%f", v)
		case bool:
			envValue = fmt.Sprintf("%t", v)
		default:
			envValue = fmt.Sprintf("%v", v)
		}

		// Values are passed to the runtime verbatim. The satellite hands them to
		// docker as argv elements, never through a shell, so no quoting is
		// needed and none may be added: it would end up inside the container.
		config.Environment[envKey] = envValue
	}

	return config, nil
}

// JobConfigToMap converts a DockerJobConfig to a generic map for storage in SatelliteJob.job_config
func JobConfigToMap(config *DockerJobConfig) map[string]interface{} {
	return map[string]interface{}{
		"image":       config.Image,
		"entrypoint":  config.Entrypoint,
		"command":     config.Command,
		"environment": config.Environment,
		"timeout":     config.Timeout,
	}
}

// BuildKubernetesPodJobConfig creates a KubernetesPodJobConfig from a step type definition and step spec.
// It extracts podSpec and podMetadata from the step type definition and injects step spec values as environment variables.
func BuildKubernetesPodJobConfig(stepType *ent.StepTypeRegistry, stepSpec map[string]interface{}) (*KubernetesPodJobConfig, error) {
	// Extract pod spec and metadata from the step type spec
	podSpec, _ := stepType.Spec["podSpec"].(map[string]interface{})
	if podSpec == nil {
		podSpec = make(map[string]interface{})
	}

	podMetadata, _ := stepType.Spec["podMetadata"].(map[string]interface{})
	if podMetadata == nil {
		podMetadata = make(map[string]interface{})
	}

	// Build environment variables from step spec inputs (similar to Docker)
	envVars := make([]map[string]interface{}, 0)
	for key, value := range stepSpec {
		envKey := strings.ToUpper(key)
		var envValue string
		switch v := value.(type) {
		case string:
			envValue = v
		case int, int64, int32:
			envValue = fmt.Sprintf("%d", v)
		case float64, float32:
			envValue = fmt.Sprintf("%f", v)
		case bool:
			envValue = fmt.Sprintf("%t", v)
		default:
			envValue = fmt.Sprintf("%v", v)
		}
		envVars = append(envVars, map[string]interface{}{
			"name":  envKey,
			"value": envValue,
		})
	}

	// Inject environment variables into pod spec containers
	if len(envVars) > 0 {
		podSpec = injectEnvVarsIntoPodSpec(podSpec, envVars)
	}

	// Add serviceAccountName if specified in the step type spec
	if serviceAccountName, ok := stepType.Spec["serviceAccountName"].(string); ok && serviceAccountName != "" {
		podSpec["serviceAccountName"] = serviceAccountName
	}

	skipPodDeletion, _ := stepType.Spec["skipPodDeletion"].(string)

	config := &KubernetesPodJobConfig{
		PodSpec:         podSpec,
		PodMetadata:     podMetadata,
		Timeout:         specTimeout(stepType.Spec),
		SkipPodDeletion: skipPodDeletion,
	}

	return config, nil
}

// specTimeout reads how long a step of this type may run, in seconds. A step
// type that sets none leaves the limit to the satellite, which has its own
// default. A spec read back from the database holds a JSON number, hence
// float64; an int is what a spec built in Go holds.
func specTimeout(spec map[string]interface{}) int {
	switch v := spec["timeout"].(type) {
	case float64:
		return int(v)
	case int:
		return v
	}
	return 0
}

// injectEnvVarsIntoPodSpec adds environment variables to all containers in a pod spec
func injectEnvVarsIntoPodSpec(podSpec map[string]interface{}, envVars []map[string]interface{}) map[string]interface{} {
	// Deep copy the podSpec to avoid mutating the original
	result := make(map[string]interface{})
	for k, v := range podSpec {
		result[k] = v
	}

	// Get or create containers array
	containers, ok := result["containers"].([]interface{})
	if !ok {
		return result
	}

	// Add env vars to each container
	newContainers := make([]interface{}, len(containers))
	for i, c := range containers {
		container, ok := c.(map[string]interface{})
		if !ok {
			newContainers[i] = c
			continue
		}

		// Copy container
		newContainer := make(map[string]interface{})
		for k, v := range container {
			newContainer[k] = v
		}

		// Get existing env vars or create new slice
		existingEnv, _ := newContainer["env"].([]interface{})
		newEnv := make([]interface{}, 0, len(existingEnv)+len(envVars))
		newEnv = append(newEnv, existingEnv...)
		for _, ev := range envVars {
			newEnv = append(newEnv, ev)
		}
		newContainer["env"] = newEnv

		newContainers[i] = newContainer
	}
	result["containers"] = newContainers

	return result
}

// KubernetesPodJobConfigToMap converts a KubernetesPodJobConfig to a generic map for storage in SatelliteJob.job_config
func KubernetesPodJobConfigToMap(config *KubernetesPodJobConfig) map[string]interface{} {
	return map[string]interface{}{
		"podSpec":         config.PodSpec,
		"podMetadata":     config.PodMetadata,
		"timeout":         config.Timeout,
		"skipPodDeletion": config.SkipPodDeletion,
	}
}
