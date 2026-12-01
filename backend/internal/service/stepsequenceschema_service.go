package service

import (
	"context"
	"encoding/json"
	"fmt"
	"launchbay/internal/dto"
	"launchbay/internal/execution"
	"strings"

	"github.com/google/uuid"
	"github.com/santhosh-tekuri/jsonschema/v5"
)

// StepSequenceSchemaService handles step sequence schema generation and validation
type StepSequenceSchemaService interface {
	GetSchema(ctx context.Context, orgPublicID uuid.UUID) (map[string]interface{}, error)
	ValidateStepSequenceDefinition(ctx context.Context, orgPublicID uuid.UUID, stepSeqDef map[string]interface{}) error
}

type stepSequenceSchemaService struct {
	stepTypeRegistryService StepTypeRegistryService
	stdlibRegistry          *execution.StepTypeRegistry
}

// NewStepSequenceSchemaService creates a new step sequence schema service
func NewStepSequenceSchemaService(stepTypeRegistryService StepTypeRegistryService) StepSequenceSchemaService {
	return &stepSequenceSchemaService{
		stepTypeRegistryService: stepTypeRegistryService,
		stdlibRegistry:          execution.NewStepTypeRegistry(),
	}
}

// GetSchema generates the JSON schema for step sequence definitions
// Uses dto.StepSequenceDefinition as the base structure with dynamic step type schemas
func (s *stepSequenceSchemaService) GetSchema(ctx context.Context, orgPublicID uuid.UUID) (map[string]interface{}, error) {
	// Fetch registry step types for this organization
	registryTypes, err := s.stepTypeRegistryService.GetAll(ctx, orgPublicID)
	if err != nil {
		return nil, fmt.Errorf("failed to fetch step type registry: %w", err)
	}

	// Build step type enum and schemas from stdlib registry and custom types (dynamic part)
	stepTypeEnum := make([]string, 0)
	stepTypeSchemas := make(map[string]map[string]interface{})

	// Add stdlib types from registry
	for _, stdlibDef := range s.stdlibRegistry.GetAll() {
		stepTypeEnum = append(stepTypeEnum, stdlibDef.Name)
		stepTypeSchemas[stdlibDef.Name] = stdlibDef.ToJSONSchema()
	}

	// Add custom types
	for _, regType := range registryTypes {
		stepTypeEnum = append(stepTypeEnum, regType.Name)
		stepTypeSchemas[regType.Name] = s.buildCustomStepTypeSchema(regType)
	}

	// Build step item schema with discriminator (dynamic based on available step types)
	stepItemSchema := s.buildStepItemSchema(stepTypeEnum, stepTypeSchemas)

	// Build the complete schema using DTO structure (static) with dynamic step schemas
	schema := map[string]interface{}{
		"$schema":  "http://json-schema.org/draft-07/schema#",
		"type":     "object",
		"required": []string{"type", "name", "spec"},
		"properties": map[string]interface{}{
			"type": s.buildTypeFieldSchema(),
			"name": s.buildNameFieldSchema(),
			"spec": s.buildSpecSchema(stepItemSchema),
		},
	}

	return schema, nil
}

// ValidateStepSequenceDefinition validates a step sequence definition against the schema
func (s *stepSequenceSchemaService) ValidateStepSequenceDefinition(ctx context.Context, orgPublicID uuid.UUID, stepSeqDef map[string]interface{}) error {
	// Get the schema for this organization
	schemaMap, err := s.GetSchema(ctx, orgPublicID)
	if err != nil {
		return fmt.Errorf("failed to get schema: %w", err)
	}

	// Convert schema map to JSON string
	schemaJSON, err := json.Marshal(schemaMap)
	if err != nil {
		return fmt.Errorf("failed to marshal schema: %w", err)
	}

	// Compile the JSON schema
	compiler := jsonschema.NewCompiler()
	if err := compiler.AddResource("schema.json", strings.NewReader(string(schemaJSON))); err != nil {
		return fmt.Errorf("failed to add schema resource: %w", err)
	}

	schema, err := compiler.Compile("schema.json")
	if err != nil {
		return fmt.Errorf("failed to compile schema: %w", err)
	}

	// Validate the step sequence definition
	if err := schema.Validate(stepSeqDef); err != nil {
		return fmt.Errorf("validation failed: %w", err)
	}

	return nil
}

// buildCustomStepTypeSchema generates JSON schema for a custom step type
func (s *stepSequenceSchemaService) buildCustomStepTypeSchema(regType dto.StepTypeRegistryListResponseModel) map[string]interface{} {
	// Build properties and required fields from input definition
	properties := make(map[string]interface{})
	required := make([]string, 0)

	for _, input := range regType.EntrySpec.InputDefinition {
		// Map input type to JSON Schema type
		jsonType := "string"
		switch input.Type {
		case "string":
			jsonType = "string"
		case "bool":
			jsonType = "boolean"
		case "number":
			jsonType = "number"
		}

		property := map[string]interface{}{
			"type": jsonType,
		}
		if input.Kind == "secret" {
			// Editors show this; the save-time rules enforce it.
			property["x-launchbay-kind"] = "secret"
			property["description"] = "Holds a secret; write {{ secrets.NAME }}"
		}
		properties[input.Name] = property

		if input.Required {
			required = append(required, input.Name)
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

// buildStepItemSchema creates the step item schema with discriminator
// Corresponds to dto.Step with dynamic spec based on step type
func (s *stepSequenceSchemaService) buildStepItemSchema(stepTypeEnum []string, stepTypeSchemas map[string]map[string]interface{}) map[string]interface{} {
	// Build oneOf schemas for each step type
	oneOfSchemas := make([]map[string]interface{}, 0)

	for _, stepType := range stepTypeEnum {
		stepSchema := map[string]interface{}{
			"type":     "object",
			"required": []string{"name", "type", "spec"},
			"properties": map[string]interface{}{
				"name": map[string]interface{}{
					"type":        "string",
					"description": "Step name",
				},
				"type": map[string]interface{}{
					"type":        "string",
					"const":       stepType,
					"description": "Step type identifier",
				},
				"if": map[string]interface{}{
					"type":        "string",
					"description": "Optional condition to run the step",
				},
				"spec": stepTypeSchemas[stepType],
			},
		}

		// Add spec as required if the step type has a schema
		if stepTypeSchemas[stepType] != nil {
			stepSchema["required"] = []string{"name", "type", "spec"}
		}

		oneOfSchemas = append(oneOfSchemas, stepSchema)
	}

	return map[string]interface{}{
		"oneOf": oneOfSchemas,
		"discriminator": map[string]interface{}{
			"propertyName": "type",
		},
	}
}

// buildTypeFieldSchema builds the schema for the type field
// Corresponds to dto.StepSequenceDefinition.Type
func (s *stepSequenceSchemaService) buildTypeFieldSchema() map[string]interface{} {
	return map[string]interface{}{
		"type":        "string",
		"const":       "StepSequence/v1",
		"description": "The type identifier for the step sequence",
	}
}

// buildNameFieldSchema builds the schema for the name field
// Corresponds to dto.StepSequenceDefinition.Name
func (s *stepSequenceSchemaService) buildNameFieldSchema() map[string]interface{} {
	return map[string]interface{}{
		"type":        "string",
		"description": "Name of the step sequence",
	}
}

// buildSpecSchema builds the schema for the spec field
// Corresponds to dto.StepSequenceSpec
func (s *stepSequenceSchemaService) buildSpecSchema(stepItemSchema map[string]interface{}) map[string]interface{} {
	return map[string]interface{}{
		"type":        "object",
		"description": "Specification of the step sequence",
		"properties": map[string]interface{}{
			"deploy":   s.buildDeployOperationSchema(stepItemSchema),
			"undeploy": s.buildUndeployOperationSchema(stepItemSchema),
		},
	}
}

// buildDeployOperationSchema builds the schema for the deploy operation
// Corresponds to dto.DeployOperation
func (s *stepSequenceSchemaService) buildDeployOperationSchema(stepItemSchema map[string]interface{}) map[string]interface{} {
	return map[string]interface{}{
		"type":        "object",
		"description": "Deploy operation specification",
		"properties": map[string]interface{}{
			"inputs":    s.buildDeployInputsSchema(),
			"artifacts": s.buildArtifactsSchema(),
			"hooks":     s.buildDeployHooksSchema(stepItemSchema),
		},
	}
}

// buildUndeployOperationSchema builds the schema for the undeploy operation
// Corresponds to dto.UndeployOperation
func (s *stepSequenceSchemaService) buildUndeployOperationSchema(stepItemSchema map[string]interface{}) map[string]interface{} {
	return map[string]interface{}{
		"type":        "object",
		"description": "Undeploy operation specification",
		"properties": map[string]interface{}{
			"hooks": s.buildUndeployHooksSchema(stepItemSchema),
		},
	}
}

// buildDeployInputsSchema builds the schema for deploy input parameters array
// Corresponds to []dto.DeployInput
func (s *stepSequenceSchemaService) buildDeployInputsSchema() map[string]interface{} {
	return map[string]interface{}{
		"type":        "array",
		"description": "Input parameters for the deploy operation",
		"items": map[string]interface{}{
			"type":     "object",
			"required": []string{"name", "type"},
			"properties": map[string]interface{}{
				"name": map[string]interface{}{
					"type":        "string",
					"description": "Input parameter name",
				},
				"type": map[string]interface{}{
					"type":        "string",
					"enum":        []string{"string", "bool", "number"},
					"description": "Input type",
				},
				"default": map[string]interface{}{
					"description": "Default value for the input",
				},
				"prompt": map[string]interface{}{
					"type":        "boolean",
					"description": "If true, can be set on the deploy itself",
				},
				"required": map[string]interface{}{
					"type":        "boolean",
					"description": "If true, the value is required",
				},
			},
		},
	}
}

// buildArtifactsSchema builds the schema for artifacts array
// Corresponds to []dto.ArtifactReference
func (s *stepSequenceSchemaService) buildArtifactsSchema() map[string]interface{} {
	return map[string]interface{}{
		"type":        "array",
		"description": "Artifacts to make available during deploy",
		"items": map[string]interface{}{
			"type":     "object",
			"required": []string{"name"},
			"properties": map[string]interface{}{
				"name": map[string]interface{}{
					"type":        "string",
					"description": "Artifact name. A step reads its download URL as {{ version.artifacts.NAME.url }}",
				},
			},
		},
	}
}

// buildDeployHooksSchema builds the schema for deploy hooks
// Corresponds to dto.DeployHooks
func (s *stepSequenceSchemaService) buildDeployHooksSchema(stepItemSchema map[string]interface{}) map[string]interface{} {
	hookSchema := s.buildHookSchema(stepItemSchema)
	return map[string]interface{}{
		"type":        "object",
		"description": "Hooks for different deploy phases",
		"properties": map[string]interface{}{
			"pre":       hookSchema,
			"execute":   hookSchema,
			"post":      hookSchema,
			"onFailure": hookSchema,
		},
	}
}

// buildUndeployHooksSchema builds the schema for undeploy hooks
// Corresponds to dto.UndeployHooks
func (s *stepSequenceSchemaService) buildUndeployHooksSchema(stepItemSchema map[string]interface{}) map[string]interface{} {
	return map[string]interface{}{
		"type":        "object",
		"description": "Hooks for different undeploy phases",
		"properties": map[string]interface{}{
			"execute": s.buildHookSchema(stepItemSchema),
		},
	}
}

// buildHookSchema builds the schema for a hook
// Corresponds to dto.Hook
func (s *stepSequenceSchemaService) buildHookSchema(stepItemSchema map[string]interface{}) map[string]interface{} {
	return map[string]interface{}{
		"type":        "object",
		"description": "Hook containing steps to execute",
		"properties": map[string]interface{}{
			"steps": map[string]interface{}{
				"type":        "array",
				"description": "Steps to execute in this hook",
				"items":       stepItemSchema,
			},
		},
	}
}
