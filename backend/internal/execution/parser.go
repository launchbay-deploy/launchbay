package execution

import (
	"context"
	"encoding/json"
	"fmt"
	"launchbay/internal/repository"
	"log/slog"
)

// Parser parses and validates step sequence definitions
type Parser struct {
	registry             *StepTypeRegistry
	stepTypeRegistryRepo repository.StepTypeRegistryRepository
}

// NewParser creates a new parser with step type registry
func NewParser(stepTypeRegistryRepo repository.StepTypeRegistryRepository) *Parser {
	return &Parser{
		registry:             NewStepTypeRegistry(),
		stepTypeRegistryRepo: stepTypeRegistryRepo,
	}
}

// ParseStepSequence validates and parses step sequence JSON
func (p *Parser) ParseStepSequence(ctx context.Context, orgID int, raw string) (*StepSequence, error) {
	slog.Info(fmt.Sprintf("[Parser] Parsing step sequence for org %d (raw length: %d bytes)", orgID, len(raw)))

	if raw == "" {
		slog.Error("[Parser] Step sequence definition is empty")
		return nil, fmt.Errorf("step sequence definition is empty")
	}

	var seq StepSequence
	if err := json.Unmarshal([]byte(raw), &seq); err != nil {
		slog.Error(fmt.Sprintf("[Parser] Failed to parse step sequence JSON: %v", err))
		return nil, fmt.Errorf("failed to parse step sequence JSON: %w", err)
	}

	slog.Info(fmt.Sprintf("[Parser] JSON parsed successfully, validating step sequence for org %d", orgID))

	// Validate the parsed sequence
	if err := p.ValidateStepSequence(ctx, orgID, &seq); err != nil {
		slog.Error(fmt.Sprintf("[Parser] Step sequence validation failed for org %d: %v", orgID, err))
		return nil, fmt.Errorf("step sequence validation failed: %w", err)
	}

	slog.Info(fmt.Sprintf("[Parser] Step sequence validated successfully for org %d", orgID))
	return &seq, nil
}

// ValidateStepSequence validates a step sequence structure
func (p *Parser) ValidateStepSequence(ctx context.Context, orgID int, seq *StepSequence) error {
	slog.Info(fmt.Sprintf("[Parser] Validating step sequence structure for org %d", orgID))

	if seq.Spec.Deploy == nil && seq.Spec.Undeploy == nil {
		slog.Error("[Parser] Step sequence has no deploy or undeploy method defined")
		return fmt.Errorf("step sequence must define at least one method (deploy or undeploy)")
	}

	if seq.Spec.Deploy != nil {
		slog.Info("[Parser] Validating deploy hooks")
		if err := p.ValidateHookDefinition(ctx, orgID, &seq.Spec.Deploy.Hooks, "deploy"); err != nil {
			slog.Error(fmt.Sprintf("[Parser] Deploy hook validation failed: %v", err))
			return err
		}
	}

	if seq.Spec.Undeploy != nil {
		slog.Info("[Parser] Validating undeploy hooks")
		if err := p.ValidateUndeployHookDefinition(ctx, orgID, &seq.Spec.Undeploy.Hooks, "undeploy"); err != nil {
			slog.Error(fmt.Sprintf("[Parser] Undeploy hook validation failed: %v", err))
			return err
		}
	}

	slog.Info("[Parser] Step sequence validation completed successfully")
	return nil
}

// ValidateHookDefinition validates a hook definition for deploy operations
func (p *Parser) ValidateHookDefinition(ctx context.Context, orgID int, hooks *HookDefinition, method string) error {
	slog.Info(fmt.Sprintf("[Parser] Validating hook definition for method '%s'", method))

	// Validate each hook's steps
	if hooks.Pre != nil {
		slog.Info(fmt.Sprintf("[Parser] Validating %s.pre hook (%d steps)", method, len(hooks.Pre.Steps)))
		if err := p.ValidateSteps(ctx, orgID, hooks.Pre.Steps, method, "pre"); err != nil {
			return err
		}
	}
	if hooks.Execute != nil {
		slog.Info(fmt.Sprintf("[Parser] Validating %s.execute hook (%d steps)", method, len(hooks.Execute.Steps)))
		if err := p.ValidateSteps(ctx, orgID, hooks.Execute.Steps, method, "execute"); err != nil {
			return err
		}
	}
	if hooks.Post != nil {
		slog.Info(fmt.Sprintf("[Parser] Validating %s.post hook (%d steps)", method, len(hooks.Post.Steps)))
		if err := p.ValidateSteps(ctx, orgID, hooks.Post.Steps, method, "post"); err != nil {
			return err
		}
	}
	if hooks.OnFailure != nil {
		slog.Info(fmt.Sprintf("[Parser] Validating %s.onFailure hook (%d steps)", method, len(hooks.OnFailure.Steps)))
		if err := p.ValidateSteps(ctx, orgID, hooks.OnFailure.Steps, method, "onFailure"); err != nil {
			return err
		}
	}

	return nil
}

// ValidateUndeployHookDefinition validates a hook definition for undeploy operations
func (p *Parser) ValidateUndeployHookDefinition(ctx context.Context, orgID int, hooks *UndeployHookDefinition, method string) error {
	slog.Info(fmt.Sprintf("[Parser] Validating undeploy hook definition for method '%s'", method))

	// Validate execute hook's steps
	if hooks.Execute != nil {
		slog.Info(fmt.Sprintf("[Parser] Validating %s.execute hook (%d steps)", method, len(hooks.Execute.Steps)))
		if err := p.ValidateSteps(ctx, orgID, hooks.Execute.Steps, method, "execute"); err != nil {
			return err
		}
	}

	return nil
}

// ValidateSteps validates a slice of steps
func (p *Parser) ValidateSteps(ctx context.Context, orgID int, steps []Step, method, hook string) error {
	for i, step := range steps {
		if err := p.ValidateStep(ctx, orgID, step); err != nil {
			return fmt.Errorf("%s.%s[%d]: %w", method, hook, i, err)
		}
	}
	return nil
}

// ValidateStep checks if a step type is known and config is valid
func (p *Parser) ValidateStep(ctx context.Context, orgID int, step Step) error {
	slog.Info(fmt.Sprintf("[Parser] Validating step type '%s'", step.Type))

	if step.Type == "" {
		slog.Error("[Parser] Step type is empty")
		return fmt.Errorf("step type is required")
	}

	// Check if it's a custom step (must start with "custom.")
	if len(step.Type) > 7 && step.Type[:7] == "custom." {
		slog.Info(fmt.Sprintf("[Parser] Step type '%s' is a custom step, skipping validation", step.Type))
		// Custom steps don't need config validation
		return nil
	}

	// First check if it's a stdlib step type
	def, ok := p.registry.Get(step.Type)
	if ok {
		slog.Info(fmt.Sprintf("[Parser] Step type '%s' found in stdlib registry", step.Type))
		// Use the registered validation function for stdlib types
		if def.Validate != nil {
			if err := def.Validate(step.Spec); err != nil {
				slog.Error(fmt.Sprintf("[Parser] Stdlib step type '%s' validation failed: %v", step.Type, err))
				return err
			}
		}
		slog.Info(fmt.Sprintf("[Parser] Step type '%s' validated successfully", step.Type))
		return nil
	}

	slog.Info(fmt.Sprintf("[Parser] Step type '%s' not in stdlib, checking database for org %d", step.Type, orgID))

	// Not a stdlib type, check if it's an external step type in the database
	if p.stepTypeRegistryRepo != nil {
		// Check if any version of this step type exists in the database
		exists, err := p.stepTypeRegistryRepo.ExistsByName(ctx, orgID, step.Type)
		if err != nil {
			slog.Error(fmt.Sprintf("[Parser] Database error checking step type '%s': %v", step.Type, err))
			// Database error - log but don't fail validation
			// Fall through to unknown step type error
		} else if exists {
			slog.Info(fmt.Sprintf("[Parser] Step type '%s' found in database for org %d", step.Type, orgID))
			// Found in database, validation passes
			return nil
		} else {
			slog.Warn(fmt.Sprintf("[Parser] Step type '%s' not found in database for org %d", step.Type, orgID))
		}
	} else {
		slog.Warn("[Parser] stepTypeRegistryRepo is nil, cannot check database for step types")
	}

	slog.Error(fmt.Sprintf("[Parser] Unknown step type: %s", step.Type))
	return fmt.Errorf("unknown step type: %s", step.Type)
}

// GetHooksForMethod returns the hooks for a specific method (deploy/undeploy)
func (p *Parser) GetHooksForMethod(seq *StepSequence, method Method) (*HookDefinition, error) {
	switch method {
	case MethodDeploy:
		if seq.Spec.Deploy == nil {
			return nil, fmt.Errorf("deploy method not defined in step sequence")
		}
		return &seq.Spec.Deploy.Hooks, nil
	case MethodUndeploy:
		if seq.Spec.Undeploy == nil {
			return nil, fmt.Errorf("undeploy method not defined in step sequence")
		}
		// Convert UndeployHookDefinition to HookDefinition for compatibility
		return &HookDefinition{
			Execute: seq.Spec.Undeploy.Hooks.Execute,
		}, nil
	default:
		return nil, fmt.Errorf("unknown method: %s", method)
	}
}

// RegisterStepType registers a custom step type definition
func (p *Parser) RegisterStepType(def StepTypeDefinition) {
	p.registry.Register(def)
}

// IsKnownStepType checks if a step type is known
func (p *Parser) IsKnownStepType(stepType string) bool {
	_, ok := p.registry.Get(stepType)
	return ok
}
