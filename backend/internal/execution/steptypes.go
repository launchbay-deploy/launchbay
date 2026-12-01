package execution

import (
	"encoding/json"
	"fmt"
)

// WaitStepSpec defines the spec for stdlib.wait
type WaitStepSpec struct {
	WaitTimeSecs float64 `json:"waitTimeSecs"`
}

// LogStepSpec defines the spec for stdlib.log
type LogStepSpec struct {
	Message string `json:"message"`
}

// GitHubActionsStepSpec defines the spec for stdlib.githubactions
type GitHubActionsStepSpec struct {
	ConnectionName string                 `json:"connection_name"` // Required: Name of GitHub connection to use (contains owner)
	Repo           string                 `json:"repo"`            // Required: Repository name where the workflow exists
	Ref            string                 `json:"ref"`             // Required: Git ref to run the workflow on (e.g., "main", "develop", "v1.0.0")
	ActionPath     string                 `json:"action_path"`     // Required: Path to workflow file (e.g., ".github/workflows/deploy.yml")
	ActionInput    map[string]interface{} `json:"action_input"`    // Optional: Input to pass to the workflow
}

// ParseSpec unmarshals a generic spec map into a strongly-typed struct
func ParseSpec[T any](spec map[string]interface{}) (*T, error) {
	// Marshal to JSON and unmarshal to the target type
	data, err := json.Marshal(spec)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal spec: %w", err)
	}

	var result T
	if err := json.Unmarshal(data, &result); err != nil {
		return nil, fmt.Errorf("failed to unmarshal spec: %w", err)
	}

	return &result, nil
}

// StepTypeDefinition defines a step type with its schema and validation
type StepTypeDefinition struct {
	Name        string
	Description string
	SpecSchema  map[string]FieldDefinition
	Validate    func(spec map[string]interface{}) error
}

// FieldDefinition defines a field in the spec schema
type FieldDefinition struct {
	Type        string // "string", "number", "boolean", "object", "array"
	Description string
	Required    bool
	// Secret marks a field that holds a credential. Such a field must be
	// written as {{ secrets.NAME }}; a literal is refused when the step
	// sequence is saved. See adr/secrets/satellite-side-resolution.md.
	Secret  bool
	Minimum *float64 // for number types
	Maximum *float64 // for number types
	Enum    []string // for string types with limited values
	Default interface{}
}

// ToJSONSchema converts the FieldDefinition to JSON Schema format
func (f FieldDefinition) ToJSONSchema() map[string]interface{} {
	schema := map[string]interface{}{
		"type": f.Type,
	}

	if f.Description != "" {
		schema["description"] = f.Description
	}

	if f.Minimum != nil {
		schema["minimum"] = *f.Minimum
	}

	if f.Maximum != nil {
		schema["maximum"] = *f.Maximum
	}

	if len(f.Enum) > 0 {
		schema["enum"] = f.Enum
	}

	if f.Default != nil {
		schema["default"] = f.Default
	}

	if f.Secret {
		schema["x-launchbay-kind"] = "secret"
		if schema["description"] == nil {
			schema["description"] = "Holds a secret; write {{ secrets.NAME }}"
		} else {
			schema["description"] = fmt.Sprintf("%s. Holds a secret; write {{ secrets.NAME }}", schema["description"])
		}
	}

	return schema
}

// ToJSONSchema converts the StepTypeDefinition to JSON Schema format
func (d StepTypeDefinition) ToJSONSchema() map[string]interface{} {
	properties := make(map[string]interface{})
	required := make([]string, 0)

	for fieldName, fieldDef := range d.SpecSchema {
		properties[fieldName] = fieldDef.ToJSONSchema()
		if fieldDef.Required {
			required = append(required, fieldName)
		}
	}

	schema := map[string]interface{}{
		"type":       "object",
		"properties": properties,
	}

	if len(required) > 0 {
		schema["required"] = required
	}

	return schema
}

// StepTypeRegistry holds all registered step types
type StepTypeRegistry struct {
	types map[string]StepTypeDefinition
}

// NewStepTypeRegistry creates a new step type registry with stdlib types
func NewStepTypeRegistry() *StepTypeRegistry {
	registry := &StepTypeRegistry{
		types: make(map[string]StepTypeDefinition),
	}

	// Register stdlib types
	registry.RegisterStdlibTypes()

	return registry
}

// Register adds a step type to the registry
func (r *StepTypeRegistry) Register(def StepTypeDefinition) {
	r.types[def.Name] = def
}

// Get retrieves a step type definition
func (r *StepTypeRegistry) Get(name string) (StepTypeDefinition, bool) {
	def, ok := r.types[name]
	return def, ok
}

// GetAll returns all registered step types
func (r *StepTypeRegistry) GetAll() []StepTypeDefinition {
	defs := make([]StepTypeDefinition, 0, len(r.types))
	for _, def := range r.types {
		defs = append(defs, def)
	}
	return defs
}

// RegisterStdlibTypes registers all stdlib step types
func (r *StepTypeRegistry) RegisterStdlibTypes() {
	// stdlib.wait - waits for a specified number of seconds
	r.Register(StepTypeDefinition{
		Name:        "stdlib.wait",
		Description: "Wait for a specified number of seconds",
		SpecSchema: map[string]FieldDefinition{
			"waitTimeSecs": {
				Type:        "number",
				Description: "Number of seconds to wait",
				Required:    true,
				Minimum:     float64Ptr(0),
				Maximum:     float64Ptr(3600),
			},
		},
		Validate: func(spec map[string]interface{}) error {
			waitTime, ok := spec["waitTimeSecs"]
			if !ok {
				return fmt.Errorf("stdlib.wait requires 'waitTimeSecs' in spec")
			}

			switch v := waitTime.(type) {
			case float64:
				if v < 0 {
					return fmt.Errorf("waitTimeSecs must be >= 0")
				}
				if v > 3600 {
					return fmt.Errorf("waitTimeSecs cannot exceed 3600 seconds (1 hour)")
				}
			case int:
				if v < 0 {
					return fmt.Errorf("waitTimeSecs must be >= 0")
				}
				if v > 3600 {
					return fmt.Errorf("waitTimeSecs cannot exceed 3600 seconds (1 hour)")
				}
			default:
				return fmt.Errorf("waitTimeSecs must be a number")
			}

			return nil
		},
	})

	// stdlib.log - logs a message
	r.Register(StepTypeDefinition{
		Name:        "stdlib.log",
		Description: "Log a message",
		SpecSchema: map[string]FieldDefinition{
			"message": {
				Type:        "string",
				Description: "Message to log",
				Required:    true,
			},
		},
		Validate: func(spec map[string]interface{}) error {
			message, ok := spec["message"]
			if !ok {
				return fmt.Errorf("stdlib.log requires 'message' in spec")
			}

			if _, ok := message.(string); !ok {
				return fmt.Errorf("message must be a string")
			}

			return nil
		},
	})

	// stdlib.githubactions - triggers a GitHub Actions workflow
	r.Register(StepTypeDefinition{
		Name:        "stdlib.githubactions",
		Description: "Trigger a GitHub Actions workflow and wait for completion",
		SpecSchema: map[string]FieldDefinition{
			"connection_name": {
				Type:        "string",
				Description: "Name of the GitHub connection to use (contains owner info)",
				Required:    true,
			},
			"repo": {
				Type:        "string",
				Description: "Repository name where the workflow exists",
				Required:    true,
			},
			"ref": {
				Type:        "string",
				Description: "Git ref to run the workflow on (e.g., 'main', 'develop', 'v1.0.0')",
				Required:    true,
			},
			"action_path": {
				Type:        "string",
				Description: "Path to the workflow file (e.g., '.github/workflows/deploy.yml')",
				Required:    true,
			},
			"action_input": {
				Type:        "object",
				Description: "Input parameters to pass to the workflow",
				Required:    false,
				Default:     map[string]interface{}{},
			},
		},
		Validate: func(spec map[string]interface{}) error {
			// Validate connection_name
			connectionName, ok := spec["connection_name"]
			if !ok {
				return fmt.Errorf("stdlib.githubactions requires 'connection_name' in spec")
			}
			if _, ok := connectionName.(string); !ok {
				return fmt.Errorf("connection_name must be a string")
			}
			if connectionName.(string) == "" {
				return fmt.Errorf("connection_name cannot be empty")
			}

			// Validate repo
			repo, ok := spec["repo"]
			if !ok {
				return fmt.Errorf("stdlib.githubactions requires 'repo' in spec")
			}
			if _, ok := repo.(string); !ok {
				return fmt.Errorf("repo must be a string")
			}
			if repo.(string) == "" {
				return fmt.Errorf("repo cannot be empty")
			}

			// Validate ref
			ref, ok := spec["ref"]
			if !ok {
				return fmt.Errorf("stdlib.githubactions requires 'ref' in spec")
			}
			if _, ok := ref.(string); !ok {
				return fmt.Errorf("ref must be a string")
			}
			if ref.(string) == "" {
				return fmt.Errorf("ref cannot be empty")
			}

			// Validate action_path
			actionPath, ok := spec["action_path"]
			if !ok {
				return fmt.Errorf("stdlib.githubactions requires 'action_path' in spec")
			}
			if _, ok := actionPath.(string); !ok {
				return fmt.Errorf("action_path must be a string")
			}
			if actionPath.(string) == "" {
				return fmt.Errorf("action_path cannot be empty")
			}

			// Validate action_input (optional)
			if actionInput, ok := spec["action_input"]; ok && actionInput != nil {
				if _, ok := actionInput.(map[string]interface{}); !ok {
					return fmt.Errorf("action_input must be an object")
				}
			}

			return nil
		},
	})
}

// float64Ptr returns a pointer to a float64
func float64Ptr(f float64) *float64 {
	return &f
}
