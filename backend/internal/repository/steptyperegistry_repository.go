package repository

import (
	"context"
	"errors"
	"fmt"
	"launchbay/ent"
	"launchbay/ent/organization"
	"launchbay/ent/steptyperegistry"
	"launchbay/internal/precondition"
	"sort"
	"strconv"

	"github.com/google/uuid"
)

// StepTypeRegistryRepository handles database operations for step type registry
type StepTypeRegistryRepository interface {
	// Create stores a new step type, unless one with the same name and
	// version exists (ErrStepTypeExists); a dry run stores nothing.
	Create(ctx context.Context, orgID int, name, version, stepType string, inputDef []map[string]interface{}, spec map[string]interface{}, dryRun bool) (*ent.StepTypeRegistry, error)
	GetByPublicID(ctx context.Context, publicID uuid.UUID, orgPublicID uuid.UUID) (*ent.StepTypeRegistry, error)
	GetAllByOrganization(ctx context.Context, orgPublicID uuid.UUID) ([]*ent.StepTypeRegistry, error)
	GetLatestByName(ctx context.Context, orgID int, name string) (*ent.StepTypeRegistry, error)
	ExistsByName(ctx context.Context, orgID int, name string) (bool, error)
	// Update and Delete lock the step type and check ifMatch against it
	// (precondition.Check) before changing it; a dry run changes nothing.
	Update(ctx context.Context, publicID uuid.UUID, orgPublicID uuid.UUID, inputDef []map[string]interface{}, spec map[string]interface{}, ifMatch string, dryRun bool) (*ent.StepTypeRegistry, error)
	Delete(ctx context.Context, publicID uuid.UUID, orgPublicID uuid.UUID, ifMatch string, dryRun bool) error
}

// ErrStepTypeExists is returned when creating a step type whose name and
// version an organization already has.
var ErrStepTypeExists = errors.New("step type exists")

// StepTypeETag is the ETag of a stored step type.
func StepTypeETag(stepType *ent.StepTypeRegistry) string {
	return precondition.ETag(stepTypeETagSource(stepType))
}

// stepTypeVersion is what a step type's ETag is a checksum of: everything a
// write can set, so the ETag changes exactly when the step type does.
func stepTypeETagSource(stepType *ent.StepTypeRegistry) map[string]any {
	return map[string]any{
		"name":            stepType.Name,
		"version":         stepType.Version,
		"type":            stepType.Type,
		"inputDefinition": stepType.InputDefinition,
		"spec":            stepType.Spec,
	}
}

type stepTypeRegistryRepository struct {
	client *ent.Client
}

// NewStepTypeRegistryRepository creates a new step type registry repository
func NewStepTypeRegistryRepository(client *ent.Client) StepTypeRegistryRepository {
	return &stepTypeRegistryRepository{client: client}
}

func (r *stepTypeRegistryRepository) Create(ctx context.Context, orgID int, name, version, stepType string, inputDef []map[string]interface{}, spec map[string]interface{}, dryRun bool) (*ent.StepTypeRegistry, error) {
	return inTx(ctx, r.client, dryRun, func(tx *ent.Tx) (*ent.StepTypeRegistry, error) {
		exists, err := tx.StepTypeRegistry.Query().
			Where(
				steptyperegistry.Name(name),
				steptyperegistry.Version(version),
				steptyperegistry.HasOrganizationWith(organization.ID(orgID)),
			).
			Exist(ctx)
		if err != nil {
			return nil, err
		}
		if exists {
			return nil, ErrStepTypeExists
		}
		created, err := tx.StepTypeRegistry.Create().
			SetName(name).
			SetVersion(version).
			SetType(stepType).
			SetInputDefinition(inputDef).
			SetSpec(spec).
			SetOrganizationID(orgID).
			Save(ctx)
		// A concurrent create of the same name and version gets past the
		// check above; the unique index stops it here.
		if ent.IsConstraintError(err) {
			return nil, ErrStepTypeExists
		}
		if err != nil {
			return nil, err
		}
		// Unwrapped, so that it can still be queried once the transaction
		// has ended.
		return created.Unwrap(), nil
	})
}

func (r *stepTypeRegistryRepository) GetByPublicID(ctx context.Context, publicID uuid.UUID, orgPublicID uuid.UUID) (*ent.StepTypeRegistry, error) {
	return r.client.StepTypeRegistry.Query().
		Where(steptyperegistry.PublicID(publicID)).
		Where(steptyperegistry.HasOrganizationWith(organization.PublicID(orgPublicID))).
		WithOrganization().
		Only(ctx)
}

func (r *stepTypeRegistryRepository) GetAllByOrganization(ctx context.Context, orgPublicID uuid.UUID) ([]*ent.StepTypeRegistry, error) {
	return r.client.StepTypeRegistry.Query().
		Where(steptyperegistry.HasOrganizationWith(organization.PublicID(orgPublicID))).
		WithOrganization().
		Order(ent.Asc(steptyperegistry.FieldName), ent.Asc(steptyperegistry.FieldVersion)).
		All(ctx)
}

func (r *stepTypeRegistryRepository) GetLatestByName(ctx context.Context, orgID int, name string) (*ent.StepTypeRegistry, error) {
	// Get all versions of the step type
	versions, err := r.client.StepTypeRegistry.Query().
		Where(
			steptyperegistry.Name(name),
			steptyperegistry.HasOrganizationWith(organization.ID(orgID)),
		).
		All(ctx)

	if err != nil {
		return nil, err
	}

	if len(versions) == 0 {
		return nil, fmt.Errorf("step type not found: %s", name)
	}

	// Sort versions as integers (highest version first)
	sort.Slice(versions, func(i, j int) bool {
		vi, errI := strconv.Atoi(versions[i].Version)
		vj, errJ := strconv.Atoi(versions[j].Version)

		// If either version can't be parsed as an integer, fall back to string comparison
		if errI != nil || errJ != nil {
			return versions[i].Version > versions[j].Version
		}

		// Return true if vi > vj (descending order)
		return vi > vj
	})

	return versions[0], nil
}

func (r *stepTypeRegistryRepository) ExistsByName(ctx context.Context, orgID int, name string) (bool, error) {
	count, err := r.client.StepTypeRegistry.Query().
		Where(
			steptyperegistry.Name(name),
			steptyperegistry.HasOrganizationWith(organization.ID(orgID)),
		).
		Count(ctx)
	if err != nil {
		return false, err
	}
	return count > 0, nil
}

func (r *stepTypeRegistryRepository) Update(ctx context.Context, publicID uuid.UUID, orgPublicID uuid.UUID, inputDef []map[string]interface{}, spec map[string]interface{}, ifMatch string, dryRun bool) (*ent.StepTypeRegistry, error) {
	return inTx(ctx, r.client, dryRun, func(tx *ent.Tx) (*ent.StepTypeRegistry, error) {
		entity, err := lockStepType(ctx, tx, publicID, orgPublicID, ifMatch)
		if err != nil {
			return nil, err
		}

		builder := tx.StepTypeRegistry.UpdateOne(entity)
		if inputDef != nil {
			builder.SetInputDefinition(inputDef)
		}
		if spec != nil {
			builder.SetSpec(spec)
		}
		saved, err := builder.Save(ctx)
		if err != nil {
			return nil, err
		}
		return saved.Unwrap(), nil
	})
}

func (r *stepTypeRegistryRepository) Delete(ctx context.Context, publicID uuid.UUID, orgPublicID uuid.UUID, ifMatch string, dryRun bool) error {
	_, err := inTx(ctx, r.client, dryRun, func(tx *ent.Tx) (struct{}, error) {
		entity, err := lockStepType(ctx, tx, publicID, orgPublicID, ifMatch)
		if err != nil {
			return struct{}{}, err
		}
		if err := tx.StepTypeRegistry.DeleteOne(entity).Exec(ctx); err != nil {
			return struct{}{}, fmt.Errorf("failed to delete step type registry: %w", err)
		}
		return struct{}{}, nil
	})
	return err
}

// lockStepType locks one of an organization's step types for the rest of tx
// and checks that ifMatch names it as stored.
func lockStepType(ctx context.Context, tx *ent.Tx, publicID uuid.UUID, orgPublicID uuid.UUID, ifMatch string) (*ent.StepTypeRegistry, error) {
	entity, err := tx.StepTypeRegistry.Query().
		Where(steptyperegistry.PublicID(publicID)).
		Where(steptyperegistry.HasOrganizationWith(organization.PublicID(orgPublicID))).
		ForUpdate().
		Only(ctx)
	if err != nil {
		return nil, err
	}
	if err := precondition.Check(ifMatch, stepTypeETagSource(entity)); err != nil {
		return nil, err
	}
	return entity, nil
}
