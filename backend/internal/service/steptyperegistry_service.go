package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"launchbay/ent"
	"launchbay/internal/dto"
	apperrors "launchbay/internal/errors"
	"launchbay/internal/repository"
	"sort"
	"strings"

	"github.com/google/uuid"
)

// StepTypeRegistryService handles business logic for step type registry
type StepTypeRegistryService interface {
	// Create, GetByPublicID and Update return the step type with its ETag.
	// Update and Delete refuse with precondition.ErrStale unless ifMatch names
	// the step type as stored. Every write checks everything and keeps
	// nothing when dryRun is set. A refused step type is an
	// apperrors.ValidationError.
	Create(ctx context.Context, orgPublicID uuid.UUID, req dto.CreateStepTypeRegistryRequestModel, dryRun bool) (*dto.StepTypeRegistryDetailResponseModel, string, error)
	GetByPublicID(ctx context.Context, publicID uuid.UUID, orgPublicID uuid.UUID) (*dto.StepTypeRegistryDetailResponseModel, string, error)
	GetAll(ctx context.Context, orgPublicID uuid.UUID) ([]dto.StepTypeRegistryListResponseModel, error)
	Update(ctx context.Context, publicID uuid.UUID, orgPublicID uuid.UUID, req dto.UpdateStepTypeRegistryRequestModel, ifMatch string, dryRun bool) (*dto.StepTypeRegistryDetailResponseModel, string, error)
	Delete(ctx context.Context, publicID uuid.UUID, orgPublicID uuid.UUID, ifMatch string, dryRun bool) error
	// Resolve finds one step type by its ID, or by its name and, when the
	// name has several versions, its version.
	Resolve(ctx context.Context, orgPublicID uuid.UUID, idOrName, version string) (*dto.StepTypeRegistryListResponseModel, error)
}

type stepTypeRegistryService struct {
	repo    repository.StepTypeRegistryRepository
	orgRepo repository.OrganizationRepository
}

// NewStepTypeRegistryService creates a new step type registry service
func NewStepTypeRegistryService(repo repository.StepTypeRegistryRepository, orgRepo repository.OrganizationRepository) StepTypeRegistryService {
	return &stepTypeRegistryService{
		repo:    repo,
		orgRepo: orgRepo,
	}
}

func (s *stepTypeRegistryService) Create(ctx context.Context, orgPublicID uuid.UUID, req dto.CreateStepTypeRegistryRequestModel, dryRun bool) (*dto.StepTypeRegistryDetailResponseModel, string, error) {
	inputDef, spec, err := s.storedEntrySpec(req.EntrySpec)
	if err != nil {
		return nil, "", err
	}

	org, err := s.orgRepo.GetByPublicID(ctx, orgPublicID)
	if err != nil {
		return nil, "", fmt.Errorf("organization not found: %w", err)
	}

	entity, err := s.repo.Create(ctx, org.ID, req.Name, req.Version, string(req.Type), inputDef, spec, dryRun)
	if errors.Is(err, repository.ErrStepTypeExists) {
		return nil, "", apperrors.NewValidationErrorf("step type with name '%s' and version '%s' already exists", req.Name, req.Version)
	}
	if err != nil {
		return nil, "", fmt.Errorf("failed to create step type registry: %w", err)
	}

	return s.mapToDetailResponse(entity), repository.StepTypeETag(entity), nil
}

func (s *stepTypeRegistryService) GetByPublicID(ctx context.Context, publicID uuid.UUID, orgPublicID uuid.UUID) (*dto.StepTypeRegistryDetailResponseModel, string, error) {
	entity, err := s.repo.GetByPublicID(ctx, publicID, orgPublicID)
	if err != nil {
		return nil, "", err
	}

	return s.mapToDetailResponse(entity), repository.StepTypeETag(entity), nil
}

func (s *stepTypeRegistryService) GetAll(ctx context.Context, orgPublicID uuid.UUID) ([]dto.StepTypeRegistryListResponseModel, error) {
	entities, err := s.repo.GetAllByOrganization(ctx, orgPublicID)
	if err != nil {
		return nil, err
	}

	result := make([]dto.StepTypeRegistryListResponseModel, len(entities))
	for i, entity := range entities {
		result[i] = s.mapToListResponse(entity)
	}

	return result, nil
}

func (s *stepTypeRegistryService) Update(ctx context.Context, publicID uuid.UUID, orgPublicID uuid.UUID, req dto.UpdateStepTypeRegistryRequestModel, ifMatch string, dryRun bool) (*dto.StepTypeRegistryDetailResponseModel, string, error) {
	inputDef, spec, err := s.storedEntrySpec(req.EntrySpec)
	if err != nil {
		return nil, "", err
	}

	entity, err := s.repo.Update(ctx, publicID, orgPublicID, inputDef, spec, ifMatch, dryRun)
	if err != nil {
		return nil, "", err
	}

	return s.mapToDetailResponse(entity), repository.StepTypeETag(entity), nil
}

func (s *stepTypeRegistryService) Delete(ctx context.Context, publicID uuid.UUID, orgPublicID uuid.UUID, ifMatch string, dryRun bool) error {
	return s.repo.Delete(ctx, publicID, orgPublicID, ifMatch, dryRun)
}

func (s *stepTypeRegistryService) Resolve(ctx context.Context, orgPublicID uuid.UUID, idOrName, version string) (*dto.StepTypeRegistryListResponseModel, error) {
	idOrName = strings.TrimSpace(idOrName)
	all, err := s.GetAll(ctx, orgPublicID)
	if err != nil {
		return nil, err
	}

	var named []dto.StepTypeRegistryListResponseModel
	for _, st := range all {
		if st.ID.String() == idOrName || st.Name == idOrName {
			named = append(named, st)
		}
	}
	if len(named) == 0 {
		return nil, apperrors.NewNotFoundError(fmt.Sprintf("step type %q not found", idOrName))
	}
	if version != "" {
		for _, st := range named {
			if st.Version == version {
				return &st, nil
			}
		}
		return nil, apperrors.NewNotFoundError(fmt.Sprintf("step type %q has no version %q", idOrName, version))
	}
	if len(named) == 1 {
		return &named[0], nil
	}

	versions := make([]string, len(named))
	for i, st := range named {
		versions[i] = st.Version
	}
	sort.Strings(versions)
	return nil, apperrors.NewValidationErrorf("step type %q has versions %s; give the version", idOrName, strings.Join(versions, ", "))
}

// storedEntrySpec checks an entry spec and returns it as it is stored.
func (s *stepTypeRegistryService) storedEntrySpec(entrySpec dto.StepTypeEntrySpec) ([]map[string]interface{}, map[string]interface{}, error) {
	if err := s.validateInputDefinitions(entrySpec.InputDefinition); err != nil {
		return nil, nil, apperrors.NewValidationErrorf("invalid input definition: %v", err)
	}

	inputDef := make([]map[string]interface{}, len(entrySpec.InputDefinition))
	for i, def := range entrySpec.InputDefinition {
		inputDef[i] = map[string]interface{}{
			"name":       def.Name,
			"type":       def.Type,
			"required":   def.Required,
			"renderable": def.Renderable,
		}
		if def.Kind != "" {
			inputDef[i]["kind"] = def.Kind
		}
		if def.DefaultValue != nil {
			inputDef[i]["defaultValue"] = def.DefaultValue
		}
	}

	spec, err := s.convertSpecToMap(entrySpec.Spec)
	if err != nil {
		return nil, nil, apperrors.NewValidationErrorf("invalid spec: %v", err)
	}
	return inputDef, spec, nil
}

// validateInputDefinitions validates the input definitions
func (s *stepTypeRegistryService) validateInputDefinitions(defs []dto.StepInputDefinition) error {
	for _, def := range defs {
		// Validate type
		if def.Type != "string" && def.Type != "bool" && def.Type != "number" {
			return fmt.Errorf("invalid type '%s' for input '%s': must be string, bool, or number", def.Type, def.Name)
		}

		// If not required, it must have a default value
		if !def.Required && def.DefaultValue == nil && def.Kind != "secret" {
			return fmt.Errorf("input '%s' is not required but has no default value", def.Name)
		}

		if def.Kind != "" && def.Kind != "secret" {
			return fmt.Errorf("invalid kind '%s' for input '%s': the only kind is 'secret'", def.Kind, def.Name)
		}
		// A secret input is written as a reference, so a default would be a
		// literal credential stored on the step type.
		if def.Kind == "secret" {
			if def.Type != "string" {
				return fmt.Errorf("input '%s' holds a secret and must be of type string", def.Name)
			}
			if def.DefaultValue != nil {
				return fmt.Errorf("input '%s' holds a secret and cannot have a default value", def.Name)
			}
		}
	}

	return nil
}

// convertSpecToMap converts StepSpec to map[string]interface{}
func (s *stepTypeRegistryService) convertSpecToMap(spec dto.StepSpec) (map[string]interface{}, error) {
	value := spec.Value()
	if value == nil {
		return nil, fmt.Errorf("spec cannot be nil")
	}

	// If already a map, return it
	if specMap, ok := value.(map[string]interface{}); ok {
		return specMap, nil
	}

	// Otherwise, try to convert via JSON marshaling/unmarshaling
	// This handles struct types like RunDockerContainerV1Spec
	jsonBytes, err := json.Marshal(value)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal spec: %w", err)
	}

	var result map[string]interface{}
	if err := json.Unmarshal(jsonBytes, &result); err != nil {
		return nil, fmt.Errorf("failed to unmarshal spec: %w", err)
	}

	return result, nil
}

// specWithType adds the discriminator type field to the spec map
func (s *stepTypeRegistryService) specWithType(spec map[string]interface{}, stepType string) map[string]interface{} {
	// Create a new map with the type field added
	result := make(map[string]interface{}, len(spec)+1)
	result["type"] = stepType
	for k, v := range spec {
		result[k] = v
	}
	return result
}

// mapToDetailResponse converts entity to detail response
func (s *stepTypeRegistryService) mapToDetailResponse(entity *ent.StepTypeRegistry) *dto.StepTypeRegistryDetailResponseModel {
	// Convert input definition from map format to DTO format
	inputDef := make([]dto.StepInputDefinition, len(entity.InputDefinition))
	for i, def := range entity.InputDefinition {
		inputDef[i] = dto.StepInputDefinition{
			Name:     def["name"].(string),
			Type:     def["type"].(string),
			Required: def["required"].(bool),
		}
		if defaultVal, ok := def["defaultValue"]; ok {
			inputDef[i].DefaultValue = defaultVal
		}
		// Read renderable field, default to false if not present
		if renderable, ok := def["renderable"].(bool); ok {
			inputDef[i].Renderable = renderable
		} else {
			inputDef[i].Renderable = false
		}
		// Kind marks an input that holds a secret; absent means an ordinary one.
		if kind, ok := def["kind"].(string); ok {
			inputDef[i].Kind = kind
		}
	}

	// Add the discriminator type field to the spec for proper client deserialization
	specWithType := s.specWithType(entity.Spec, entity.Type)

	return &dto.StepTypeRegistryDetailResponseModel{
		ID:      entity.PublicID,
		Name:    entity.Name,
		Version: entity.Version,
		Type:    dto.StepTypeImplementation(entity.Type),
		EntrySpec: dto.StepTypeEntrySpec{
			InputDefinition: inputDef,
			Spec:            dto.StepSpecFromMap(specWithType),
		},
		CreatedAt: entity.CreatedAt,
		UpdatedAt: entity.UpdatedAt,
	}
}

// mapToListResponse converts entity to list response
func (s *stepTypeRegistryService) mapToListResponse(entity *ent.StepTypeRegistry) dto.StepTypeRegistryListResponseModel {
	// Convert input definition from map format to DTO format
	inputDef := make([]dto.StepInputDefinition, len(entity.InputDefinition))
	for i, def := range entity.InputDefinition {
		inputDef[i] = dto.StepInputDefinition{
			Name:     def["name"].(string),
			Type:     def["type"].(string),
			Required: def["required"].(bool),
		}
		if defaultVal, ok := def["defaultValue"]; ok {
			inputDef[i].DefaultValue = defaultVal
		}
		// Read renderable field, default to false if not present
		if renderable, ok := def["renderable"].(bool); ok {
			inputDef[i].Renderable = renderable
		} else {
			inputDef[i].Renderable = false
		}
		// Kind marks an input that holds a secret; absent means an ordinary one.
		if kind, ok := def["kind"].(string); ok {
			inputDef[i].Kind = kind
		}
	}

	// Add the discriminator type field to the spec for proper client deserialization
	specWithType := s.specWithType(entity.Spec, entity.Type)

	return dto.StepTypeRegistryListResponseModel{
		ETag:    repository.StepTypeETag(entity),
		ID:      entity.PublicID,
		Name:    entity.Name,
		Version: entity.Version,
		Type:    dto.StepTypeImplementation(entity.Type),
		EntrySpec: dto.StepTypeEntrySpec{
			InputDefinition: inputDef,
			Spec:            dto.StepSpecFromMap(specWithType),
		},
		CreatedAt: entity.CreatedAt,
		UpdatedAt: entity.UpdatedAt,
	}
}
