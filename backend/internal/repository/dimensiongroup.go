package repository

import (
	"context"
	"encoding/json"
	"fmt"
	"launchbay/ent"
	"launchbay/ent/application"
	"launchbay/ent/deploy"
	"launchbay/ent/dimensiongroup"
	"launchbay/ent/openvalue"
	"launchbay/ent/predicate"
	"launchbay/internal/logic"
	"launchbay/internal/precondition"

	"entgo.io/ent/dialect/sql"
	"entgo.io/ent/dialect/sql/sqljson"

	"github.com/google/uuid"
)

// DimensionGroupRepository defines the interface for dimension group data access
type DimensionGroupRepository interface {
	GetAllByOrganizationID(ctx context.Context, organizationID int) ([]*ent.DimensionGroup, error)
	GetByPublicID(ctx context.Context, publicID uuid.UUID, organizationID int) (*ent.DimensionGroup, error)
	GetByID(ctx context.Context, id int) (*ent.DimensionGroup, error)
	// Create stores a new dimension group; a dry run stores nothing.
	Create(ctx context.Context, name, description string, config *logic.DimensionConfig, organizationID int, dryRun bool) (*ent.DimensionGroup, error)
	// Update saves a dimension group. With a type change it does so in one
	// transaction holding every application on the group locked, the lock
	// creating a deploy takes: dimensions made fixed are refused with an
	// *ActiveOpenValuesError while an application has an active open value on
	// them, and every value an application has deployed to on a dimension made
	// open becomes an active open value of that application, as it is.
	// Either way the group is locked and ifMatch checked against it
	// (DimensionGroupETag) before anything changes; a dry run keeps nothing.
	Update(ctx context.Context, publicID uuid.UUID, name, description *string, config *logic.DimensionConfig, organizationID int, change TypeChange, ifMatch string, dryRun bool) (*ent.DimensionGroup, error)
	// ApplicationsOn returns the applications on a dimension group, by name.
	ApplicationsOn(ctx context.Context, dimensionGroupID int) ([]*ent.Application, error)
	// Delete locks the group and checks ifMatch before deleting it; a dry run
	// deletes nothing.
	Delete(ctx context.Context, publicID uuid.UUID, organizationID int, ifMatch string, dryRun bool) error
}

// DimensionGroupInUseError refuses deleting a dimension group applications
// are on.
type DimensionGroupInUseError struct {
	Applications []*ent.Application
}

func (e *DimensionGroupInUseError) Error() string {
	return fmt.Sprintf("%d applications use the dimension group", len(e.Applications))
}

// DimensionGroupETag is the ETag of a stored dimension group.
func DimensionGroupETag(group *ent.DimensionGroup) string {
	return precondition.ETag(dimensionGroupETagSource(group))
}

// dimensionGroupETagSource is what a dimension group's ETag is a checksum
// of: everything a write can set.
func dimensionGroupETagSource(group *ent.DimensionGroup) map[string]any {
	return map[string]any{"name": group.Name, "description": group.Description, "config": group.Config}
}

// dimensionGroupRepository implements DimensionGroupRepository
type dimensionGroupRepository struct {
	client *ent.Client
}

// NewDimensionGroupRepository creates a new dimension group repository
func NewDimensionGroupRepository(client *ent.Client) DimensionGroupRepository {
	return &dimensionGroupRepository{
		client: client,
	}
}

// GetAllByOrganizationID retrieves all dimension groups for a specific organization
func (r *dimensionGroupRepository) GetAllByOrganizationID(ctx context.Context, organizationID int) ([]*ent.DimensionGroup, error) {
	return r.client.DimensionGroup.Query().
		Where(dimensiongroup.OrganizationID(organizationID)).
		All(ctx)
}

// GetByID retrieves a dimension group by its internal ID. Callers that already
// hold an entity referencing the group (an application, say) have the internal
// id rather than the public one.
func (r *dimensionGroupRepository) GetByID(ctx context.Context, id int) (*ent.DimensionGroup, error) {
	return r.client.DimensionGroup.Get(ctx, id)
}

// GetByPublicID retrieves a dimension group by its public ID within an organization
func (r *dimensionGroupRepository) GetByPublicID(ctx context.Context, publicID uuid.UUID, organizationID int) (*ent.DimensionGroup, error) {
	return r.client.DimensionGroup.Query().
		Where(
			dimensiongroup.PublicID(publicID),
			dimensiongroup.OrganizationID(organizationID),
		).
		Only(ctx)
}

// Create creates a new dimension group
func (r *dimensionGroupRepository) Create(ctx context.Context, name, description string, config *logic.DimensionConfig, organizationID int, dryRun bool) (*ent.DimensionGroup, error) {
	configMap, err := configToMap(config)
	if err != nil {
		return nil, err
	}

	return inTx(ctx, r.client, dryRun, func(tx *ent.Tx) (*ent.DimensionGroup, error) {
		created, err := tx.DimensionGroup.Create().
			SetName(name).
			SetDescription(description).
			SetConfig(configMap).
			SetOrganizationID(organizationID).
			Save(ctx)
		if err != nil {
			return nil, err
		}
		return created.Unwrap(), nil
	})
}

// TypeChange is which existing dimensions a save changes the type of.
type TypeChange struct {
	Opened []string
	Fixed  []string
}

// ActiveOpenValue is one application's active open value.
type ActiveOpenValue struct {
	Application string
	Dimension   string
	Value       string
}

// ActiveOpenValuesError refuses making a dimension fixed while applications
// have active open values on it.
type ActiveOpenValuesError struct {
	Values []ActiveOpenValue
}

func (e *ActiveOpenValuesError) Error() string {
	return fmt.Sprintf("%d active open values", len(e.Values))
}

func (r *dimensionGroupRepository) Update(ctx context.Context, publicID uuid.UUID, name, description *string, config *logic.DimensionConfig, organizationID int, change TypeChange, ifMatch string, dryRun bool) (*ent.DimensionGroup, error) {
	return inTx(ctx, r.client, dryRun, func(tx *ent.Tx) (*ent.DimensionGroup, error) {
		return updateDimensionGroup(ctx, tx, publicID, name, description, config, organizationID, change, ifMatch)
	})
}

func updateDimensionGroup(ctx context.Context, tx *ent.Tx, publicID uuid.UUID, name, description *string, config *logic.DimensionConfig, organizationID int, change TypeChange, ifMatch string) (*ent.DimensionGroup, error) {
	groupID, err := tx.DimensionGroup.Query().
		Where(dimensiongroup.PublicID(publicID), dimensiongroup.OrganizationID(organizationID)).
		OnlyID(ctx)
	if err != nil {
		return nil, err
	}
	// The applications, then the group: the order creating a deploy and
	// cleaning deploys up take them in, so none of them can deadlock another.
	var apps []*ent.Application
	if len(change.Opened) > 0 || len(change.Fixed) > 0 {
		apps, err = tx.Application.Query().
			Where(application.DimensionGroupID(groupID)).
			Order(ent.Asc(application.FieldID)).
			ForUpdate().
			All(ctx)
		if err != nil {
			return nil, err
		}
	}
	dg, err := lockDimensionGroup(ctx, tx, dimensiongroup.ID(groupID), ifMatch)
	if err != nil {
		return nil, err
	}

	if len(change.Opened) > 0 || len(change.Fixed) > 0 {
		if err := refuseActiveOpenValues(ctx, tx, apps, change.Fixed); err != nil {
			return nil, err
		}
		for _, app := range apps {
			if err := adoptDeployedValues(ctx, tx, app, organizationID, change.Opened); err != nil {
				return nil, err
			}
		}
	}

	update := dg.Update()
	if name != nil {
		update = update.SetName(*name)
	}
	if description != nil {
		update = update.SetDescription(*description)
	}
	if config != nil {
		configMap, err := configToMap(config)
		if err != nil {
			return nil, err
		}
		update = update.SetConfig(configMap)
	}
	saved, err := update.Save(ctx)
	if err != nil {
		return nil, err
	}
	return saved.Unwrap(), nil
}

// refuseActiveOpenValues returns an *ActiveOpenValuesError naming every active
// open value the applications have on dimensions.
func refuseActiveOpenValues(ctx context.Context, tx *ent.Tx, apps []*ent.Application, dimensions []string) error {
	if len(dimensions) == 0 || len(apps) == 0 {
		return nil
	}
	names := make(map[int]string, len(apps))
	ids := make([]int, len(apps))
	for i, app := range apps {
		names[app.ID] = app.Name
		ids[i] = app.ID
	}
	active, err := tx.OpenValue.Query().
		Where(
			openvalue.ApplicationIDIn(ids...),
			openvalue.DimensionIn(dimensions...),
			openvalue.StatusEQ(openvalue.StatusActive),
		).
		Order(ent.Asc(openvalue.FieldApplicationID), ent.Asc(openvalue.FieldDimension), ent.Asc(openvalue.FieldValue)).
		All(ctx)
	if err != nil || len(active) == 0 {
		return err
	}
	refusal := &ActiveOpenValuesError{}
	for _, v := range active {
		refusal.Values = append(refusal.Values, ActiveOpenValue{Application: names[v.ApplicationID], Dimension: v.Dimension, Value: v.Value})
	}
	return refusal
}

// adoptDeployedValues makes every value the application has deployed to on
// each of dimensions an active open value of it, as it is: the format applies
// to values created after the change only.
func adoptDeployedValues(ctx context.Context, tx *ent.Tx, app *ent.Application, organizationID int, dimensions []string) error {
	for _, dimension := range dimensions {
		targets, err := tx.Deploy.Query().
			Where(
				deploy.HasApplicationWith(application.ID(app.ID)),
				predicate.Deploy(func(s *sql.Selector) { s.Where(sqljson.HasKey(s.C(deploy.FieldTargets), sqljson.Path(dimension))) }),
			).
			Select(deploy.FieldTargets).
			All(ctx)
		if err != nil {
			return err
		}
		seen := map[string]bool{}
		for _, d := range targets {
			value := d.Targets[dimension]
			if value == "" || seen[value] {
				continue
			}
			seen[value] = true
			existing, err := tx.OpenValue.Query().
				Where(openvalue.ApplicationID(app.ID), openvalue.Dimension(dimension), openvalue.Value(value)).
				Only(ctx)
			switch {
			case ent.IsNotFound(err):
				err = tx.OpenValue.Create().
					SetOrganizationID(organizationID).
					SetApplicationID(app.ID).
					SetDimension(dimension).
					SetValue(value).
					Exec(ctx)
			case err == nil && existing.Status != openvalue.StatusActive:
				err = existing.Update().SetStatus(openvalue.StatusActive).Exec(ctx)
			}
			if err != nil {
				return fmt.Errorf("adopt %s=%s for application %s: %w", dimension, value, app.Name, err)
			}
		}
	}
	return nil
}

func (r *dimensionGroupRepository) ApplicationsOn(ctx context.Context, dimensionGroupID int) ([]*ent.Application, error) {
	return applicationsOn(r.client.Application, dimensionGroupID).WithDeployFreezes().All(ctx)
}

// applicationsOn queries the applications on a dimension group, by name.
func applicationsOn(applications *ent.ApplicationClient, dimensionGroupID int) *ent.ApplicationQuery {
	return applications.Query().
		Where(application.DimensionGroupID(dimensionGroupID)).
		Order(ent.Asc(application.FieldName))
}

// Delete deletes a dimension group within an organization
func (r *dimensionGroupRepository) Delete(ctx context.Context, publicID uuid.UUID, organizationID int, ifMatch string, dryRun bool) error {
	_, err := inTx(ctx, r.client, dryRun, func(tx *ent.Tx) (struct{}, error) {
		dg, err := lockDimensionGroup(ctx, tx, dimensiongroup.And(dimensiongroup.PublicID(publicID), dimensiongroup.OrganizationID(organizationID)), ifMatch)
		if err != nil {
			return struct{}{}, err
		}
		using, err := applicationsOn(tx.Application, dg.ID).All(ctx)
		if err != nil {
			return struct{}{}, err
		}
		if len(using) > 0 {
			return struct{}{}, &DimensionGroupInUseError{Applications: using}
		}
		return struct{}{}, tx.DimensionGroup.DeleteOne(dg).Exec(ctx)
	})
	return err
}

// lockDimensionGroup locks the dimension group which for the rest of tx and
// checks that ifMatch names it as stored.
func lockDimensionGroup(ctx context.Context, tx *ent.Tx, which predicate.DimensionGroup, ifMatch string) (*ent.DimensionGroup, error) {
	dg, err := tx.DimensionGroup.Query().Where(which).ForUpdate().Only(ctx)
	if err != nil {
		return nil, err
	}
	if err := precondition.Check(ifMatch, dimensionGroupETagSource(dg)); err != nil {
		return nil, err
	}
	return dg, nil
}

// configToMap converts DimensionConfig to map[string]interface{} for storage
func configToMap(config *logic.DimensionConfig) (map[string]interface{}, error) {
	if config == nil {
		return make(map[string]interface{}), nil
	}

	data, err := json.Marshal(config)
	if err != nil {
		return nil, err
	}

	var result map[string]interface{}
	if err := json.Unmarshal(data, &result); err != nil {
		return nil, err
	}

	return result, nil
}
