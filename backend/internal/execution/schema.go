package execution

// StepSequence defines the complete step sequence for an application
// This matches the API schema format with type, name, and spec
type StepSequence struct {
	Type string           `json:"type"` // "StepSequence/v1"
	Name string           `json:"name"` // Name of the step sequence
	Spec StepSequenceSpec `json:"spec"` // Specification
}

// StepSequenceSpec contains the deploy and undeploy operations
type StepSequenceSpec struct {
	Deploy   *DeployOperation   `json:"deploy,omitempty"`
	Undeploy *UndeployOperation `json:"undeploy,omitempty"`
}

// DeployOperation defines the deploy operation with inputs and hooks
type DeployOperation struct {
	Inputs    []DeployInput       `json:"inputs,omitempty"`
	Artifacts []ArtifactReference `json:"artifacts,omitempty"`
	Hooks     HookDefinition      `json:"hooks,omitempty"`
}

// UndeployOperation defines the undeploy operation with hooks
type UndeployOperation struct {
	Hooks UndeployHookDefinition `json:"hooks,omitempty"`
}

// DeployInput represents an input parameter for deploy operations
type DeployInput struct {
	Name     string      `json:"name"`
	Type     string      `json:"type"`
	Default  interface{} `json:"default,omitempty"`
	Prompt   bool        `json:"prompt,omitempty"`
	Required bool        `json:"required,omitempty"`
}

// ArtifactReference represents a reference to an artifact that should be available during deploy
type ArtifactReference struct {
	Name string `json:"name"`
}

// HookDefinition defines the hooks available for deploy operations
type HookDefinition struct {
	Pre       *HookSteps `json:"pre,omitempty"`
	Execute   *HookSteps `json:"execute,omitempty"`
	Post      *HookSteps `json:"post,omitempty"`
	OnFailure *HookSteps `json:"onFailure,omitempty"`
}

// UndeployHookDefinition defines the hooks available for undeploy operations
type UndeployHookDefinition struct {
	Execute *HookSteps `json:"execute,omitempty"`
}

// HookSteps contains an array of steps for a hook
type HookSteps struct {
	Steps []Step `json:"steps"`
}

// Step represents a single executable step within a hook
type Step struct {
	Name string                 `json:"name"`           // Step name
	Type string                 `json:"type"`           // e.g., "stdlib.wait", "stdlib.log", "custom.foo"
	If   string                 `json:"if,omitempty"`   // Optional condition
	Spec map[string]interface{} `json:"spec,omitempty"` // Step-specific parameters (renamed from config)
}

// HookName represents the name of a hook
type HookName string

const (
	HookPre       HookName = "pre"
	HookExecute   HookName = "execute"
	HookPost      HookName = "post"
	HookOnFailure HookName = "onFailure"
)

// Method represents the deployment method
type Method string

const (
	MethodDeploy   Method = "deploy"
	MethodUndeploy Method = "undeploy"
)

// AllHooks returns all hook names in execution order
func AllHooks() []HookName {
	return []HookName{HookPre, HookExecute, HookPost}
}

// GetSteps returns the steps for a given hook
func (h *HookDefinition) GetSteps(hook HookName) []Step {
	switch hook {
	case HookPre:
		if h.Pre != nil {
			return h.Pre.Steps
		}
	case HookExecute:
		if h.Execute != nil {
			return h.Execute.Steps
		}
	case HookPost:
		if h.Post != nil {
			return h.Post.Steps
		}
	case HookOnFailure:
		if h.OnFailure != nil {
			return h.OnFailure.Steps
		}
	}
	return nil
}

// HasSteps returns true if the hook has any steps defined
func (h *HookDefinition) HasSteps(hook HookName) bool {
	return len(h.GetSteps(hook)) > 0
}

// TotalSteps returns the total number of steps across all main hooks (excludes onFailure)
func (h *HookDefinition) TotalSteps() int {
	total := 0
	for _, hook := range AllHooks() {
		total += len(h.GetSteps(hook))
	}
	return total
}
