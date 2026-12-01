package dto

import (
	"encoding/json"
	"reflect"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"
)

// StepTypeImplementation represents the type of step execution handler
type StepTypeImplementation string

const (
	StepTypeRunDockerContainerV1 StepTypeImplementation = "RunDockerContainerV1"
	StepTypeRunArgoWorkflowV1    StepTypeImplementation = "RunArgoWorkflowV1"
	StepTypeRunKubernetesPodV1   StepTypeImplementation = "RunKubernetesPodV1"
)

// StepTypeImplementationEnum is the enum constraint for Huma validation
const StepTypeImplementationEnum = "RunDockerContainerV1,RunArgoWorkflowV1"

// StepInputDefinition represents the definition of a step input parameter
type StepInputDefinition struct {
	Name         string      `json:"name" doc:"Input parameter name"`
	Type         string      `json:"type" doc:"Input type: string, bool, or number" enum:"string,bool,number"`
	Required     bool        `json:"required" doc:"Whether this input is required"`
	DefaultValue interface{} `json:"defaultValue,omitempty" doc:"Default value (required if not required)"`
	Renderable   bool        `json:"renderable" default:"false" doc:"Whether this input should be used to render the final step definition. Defaults to false."`
	Kind         string      `json:"kind,omitempty" enum:",secret" doc:"Set to \"secret\" when this input holds a credential. Such an input must reference a secret with {{ secrets.NAME }}; a literal value is refused when the step sequence is saved."`
}

// RunDockerContainerV1Spec represents the spec for RunDockerContainerV1 step type
type RunDockerContainerV1Spec struct {
	Type             string   `json:"type" doc:"Discriminator field" enum:"RunDockerContainerV1" default:"RunDockerContainerV1"`
	DockerImage      string   `json:"dockerImage" doc:"Docker image to execute" minLength:"1"`
	DockerEntrypoint []string `json:"dockerEntrypoint,omitempty" doc:"Custom docker entrypoint (optional)"`
	DockerCommand    []string `json:"dockerCommand,omitempty" doc:"Docker command to execute (optional)"`
	Timeout          int      `json:"timeout,omitempty" minimum:"0" doc:"How long a step of this type may run, in seconds. If omitted, the satellite's default of 5 minutes applies."`
}

type RunArgoWorkflowV1Spec struct {
	Type             string      `json:"type" doc:"Discriminator field" enum:"RunArgoWorkflowV1" default:"RunArgoWorkflowV1"`
	WorkflowSpec     interface{} `json:"workflowSpec" doc:"Argo workflow spec"`
	WorkflowMetadata interface{} `json:"workflowMetadata" doc:"Argo workflow metadata"`
}

type RunKubernetesPodV1Spec struct {
	Type            string      `json:"type" doc:"Discriminator field" enum:"RunKubernetesPodV1" default:"RunKubernetesPodV1"`
	PodSpec         interface{} `json:"podSpec" doc:"Kubernetes pod spec"`
	PodMetadata     interface{} `json:"podMetadata" doc:"Kubernetes pod metadata"`
	SkipPodDeletion string      `json:"skipPodDeletion,omitempty" doc:"When to skip pod deletion after completion. Never (default): always delete. Always: never delete. OnFailure: keep pod only when it fails." enum:"Never,Always,OnFailure" default:"Never"`
	Timeout         int         `json:"timeout,omitempty" minimum:"0" doc:"How long a step of this type may run, in seconds. If omitted, the satellite's default of 5 minutes applies."`
}

// StepSpec is a polymorphic type that can be one of the step spec types.
// The actual type depends on the parent StepTypeImplementation:
// - RunDockerContainerV1 -> RunDockerContainerV1Spec
// - RunArgoWorkflowV1 -> RunArgoWorkflowV1Spec
// - RunKubernetesPodV1 -> RunKubernetesPodV1Spec
type StepSpec struct {
	value interface{}
}

// MarshalJSON implements json.Marshaler
func (s StepSpec) MarshalJSON() ([]byte, error) {
	return json.Marshal(s.value)
}

// UnmarshalJSON implements json.Unmarshaler
func (s *StepSpec) UnmarshalJSON(data []byte) error {
	return json.Unmarshal(data, &s.value)
}

// Value returns the underlying value
func (s StepSpec) Value() interface{} {
	return s.value
}

// NewStepSpec creates a StepSpec from any spec struct
func NewStepSpec(spec interface{}) StepSpec {
	return StepSpec{value: spec}
}

// StepSpecFromMap creates a StepSpec from a map (used when loading from database)
func StepSpecFromMap(m map[string]interface{}) StepSpec {
	return StepSpec{value: m}
}

// Schema implements huma.SchemaProvider to generate a oneOf schema with discriminator
func (s StepSpec) Schema(r huma.Registry) *huma.Schema {
	// Register the individual spec types so they appear in components/schemas
	r.Schema(reflect.TypeOf(RunDockerContainerV1Spec{}), true, "RunDockerContainerV1Spec")
	r.Schema(reflect.TypeOf(RunArgoWorkflowV1Spec{}), true, "RunArgoWorkflowV1Spec")
	r.Schema(reflect.TypeOf(RunKubernetesPodV1Spec{}), true, "RunKubernetesPodV1Spec")

	return &huma.Schema{
		Description: "Type-specific configuration. Use the 'type' field to determine which schema applies.",
		OneOf: []*huma.Schema{
			{Ref: "#/components/schemas/RunDockerContainerV1Spec"},
			{Ref: "#/components/schemas/RunArgoWorkflowV1Spec"},
			{Ref: "#/components/schemas/RunKubernetesPodV1Spec"},
		},
		Discriminator: &huma.Discriminator{
			PropertyName: "type",
			Mapping: map[string]string{
				"RunDockerContainerV1": "#/components/schemas/RunDockerContainerV1Spec",
				"RunArgoWorkflowV1":    "#/components/schemas/RunArgoWorkflowV1Spec",
				"RunKubernetesPodV1":   "#/components/schemas/RunKubernetesPodV1Spec",
			},
		},
	}
}

// StepTypeEntrySpec contains the editable specification of a step type registry entry
type StepTypeEntrySpec struct {
	InputDefinition []StepInputDefinition `json:"inputDefinition" doc:"Array of input parameter definitions"`
	Spec            StepSpec              `json:"spec" doc:"Type-specific configuration (see oneOf schemas)"`
}

// StepTypeRegistryListResponseModel represents the public-facing step type registry data in list views
type StepTypeRegistryListResponseModel struct {
	ETag      string                 `json:"etag" doc:"The step type's ETag, as GET on it returns in its ETag header without the quotes; send it as If-Match to edit or delete it"`
	ID        uuid.UUID              `json:"id"`
	Name      string                 `json:"name"`
	Version   string                 `json:"version"`
	Type      StepTypeImplementation `json:"type" enum:"RunDockerContainerV1,RunArgoWorkflowV1,RunKubernetesPodV1"`
	EntrySpec StepTypeEntrySpec      `json:"entrySpec"`
	CreatedAt time.Time              `json:"createdAt"`
	UpdatedAt time.Time              `json:"updatedAt"`
}

// StepTypeRegistryDetailResponseModel represents the public-facing step type registry data in detail views
type StepTypeRegistryDetailResponseModel struct {
	ID        uuid.UUID              `json:"id"`
	Name      string                 `json:"name"`
	Version   string                 `json:"version"`
	Type      StepTypeImplementation `json:"type" enum:"RunDockerContainerV1,RunArgoWorkflowV1,RunKubernetesPodV1"`
	EntrySpec StepTypeEntrySpec      `json:"entrySpec"`
	CreatedAt time.Time              `json:"createdAt"`
	UpdatedAt time.Time              `json:"updatedAt"`
}

// CreateStepTypeRegistryRequestModel represents the request to create a new step type registry entry
type CreateStepTypeRegistryRequestModel struct {
	Name      string                 `json:"name" doc:"Step type name (e.g., custom.deploy-to-aws)" minLength:"1" maxLength:"255"`
	Version   string                 `json:"version" doc:"Version (e.g., v1, 1.0.0)" minLength:"1" maxLength:"50"`
	Type      StepTypeImplementation `json:"type" doc:"Step type implementation" minLength:"1" enum:"RunDockerContainerV1,RunArgoWorkflowV1,RunKubernetesPodV1"`
	EntrySpec StepTypeEntrySpec      `json:"entrySpec" doc:"Step type specification (editable fields)"`
}

// UpdateStepTypeRegistryRequestModel represents the request to update a step type registry entry
type UpdateStepTypeRegistryRequestModel struct {
	EntrySpec StepTypeEntrySpec `json:"entrySpec" doc:"Step type specification (editable fields)"`
}
