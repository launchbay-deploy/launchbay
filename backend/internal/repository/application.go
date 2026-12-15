package repository

import (
	"context"
	"fmt"
	"launchbay/ent"
	"launchbay/ent/application"
	"launchbay/ent/applicationcurrentversion"
	"launchbay/ent/applicationgroup"
	"launchbay/ent/artifact"
	"launchbay/ent/deploy"
	"launchbay/ent/predicate"
	"launchbay/ent/rollout"
	"launchbay/ent/secret"
	"launchbay/ent/version"
	"launchbay/internal/precondition"
	"launchbay/internal/targetvar"

	"github.com/google/uuid"
)

// ApplicationRepository defines the interface for application data access
type ApplicationRepository interface {
	GetAllByApplicationGroupID(ctx context.Context, applicationGroupID int) ([]*ent.Application, error)
	GetAllByOrganizationID(ctx context.Context, organizationID int) ([]*ent.Application, error)
	GetAllByOrganizationIDWithGroup(ctx context.Context, organizationID int) ([]*ent.Application, error)
	GetByPublicID(ctx context.Context, publicID uuid.UUID, applicationGroupID int) (*ent.Application, error)
	GetByPublicIDWithGroup(ctx context.Context, publicID uuid.UUID, organizationID int) (*ent.Application, error)
	// Create stores a new application and returns it with its dimension
	// group; a dry run stores nothing.
	Create(ctx context.Context, name string, applicationGroupID int, dimensionGroupID int, versionRequirements map[string]interface{}, deploymentRequirements map[string]interface{}, allowForcedDeploys *bool, keys MetadataKeySettings, stepSequenceDefinition map[string]interface{}, dryRun bool) (*ent.Application, error)
	// Update and Delete lock the application and check ifMatch against its
	// settings (ApplicationETag) before changing it; a dry run changes
	// nothing. Update keeps each metadata key setting that keys leaves nil
	// and clears one that is empty.
	Update(ctx context.Context, publicID uuid.UUID, name *string, versionRequirements map[string]interface{}, deploymentRequirements map[string]interface{}, allowForcedDeploys *bool, keys MetadataKeySettings, applicationGroupID int, ifMatch string, dryRun bool) (*ent.Application, error)
	Delete(ctx context.Context, publicID uuid.UUID, applicationGroupID int, ifMatch string, dryRun bool) (*DeletedApplication, error)
	ReassignDimensionGroup(ctx context.Context, publicID uuid.UUID, applicationGroupID int, dimensionGroupID int, ifMatch string, dryRun bool) (app *ent.Application, live []*ent.Deploy, err error)
	UpdateStepSequenceDefinition(ctx context.Context, publicID uuid.UUID, applicationGroupID int, stepSequenceDefinition map[string]interface{}, ifMatch string, dryRun bool) (*ent.Application, error)
	ReplaceTargetVariables(ctx context.Context, applicationID int, variables []targetvar.TargetVariable, ifMatch string, dryRun bool) (*ent.Application, error)
}

// applicationRepository implements ApplicationRepository
type applicationRepository struct {
	client *ent.Client
}

// NewApplicationRepository creates a new application repository
func NewApplicationRepository(client *ent.Client) ApplicationRepository {
	return &applicationRepository{
		client: client,
	}
}

// GetAllByApplicationGroupID retrieves all applications for a specific application group
func (r *applicationRepository) GetAllByApplicationGroupID(ctx context.Context, applicationGroupID int) ([]*ent.Application, error) {
	return r.client.Application.Query().
		Where(application.HasApplicationgroupWith(applicationgroup.ID(applicationGroupID))).
		WithDimensiongroup().
		All(ctx)
}

// GetAllByOrganizationID retrieves every application in an organization,
// across all of its application groups.
func (r *applicationRepository) GetAllByOrganizationID(ctx context.Context, organizationID int) ([]*ent.Application, error) {
	return r.client.Application.Query().
		Where(application.HasApplicationgroupWith(applicationgroup.OrganizationID(organizationID))).
		All(ctx)
}

// GetAllByOrganizationIDWithGroup is the same listing with each application's
// group loaded. Applications here span groups, so a caller that shows them has
// no other way to say which group each one is in; a caller that does not care
// should take the cheaper listing above.
func (r *applicationRepository) GetAllByOrganizationIDWithGroup(ctx context.Context, organizationID int) ([]*ent.Application, error) {
	return r.client.Application.Query().
		Where(application.HasApplicationgroupWith(applicationgroup.OrganizationID(organizationID))).
		WithApplicationgroup().
		All(ctx)
}

// GetByPublicID retrieves an application by its public ID within an application group
func (r *applicationRepository) GetByPublicID(ctx context.Context, publicID uuid.UUID, applicationGroupID int) (*ent.Application, error) {
	return r.client.Application.Query().
		Where(
			application.PublicID(publicID),
			application.HasApplicationgroupWith(applicationgroup.ID(applicationGroupID)),
		).
		WithDimensiongroup().
		Only(ctx)
}

// GetByPublicIDWithGroup retrieves an application by its public ID within an organization, eagerly loading its application group and dimension group
func (r *applicationRepository) GetByPublicIDWithGroup(ctx context.Context, publicID uuid.UUID, organizationID int) (*ent.Application, error) {
	return r.client.Application.Query().
		Where(
			application.PublicID(publicID),
			application.HasApplicationgroupWith(applicationgroup.OrganizationID(organizationID)),
		).
		WithApplicationgroup().
		WithDimensiongroup().
		Only(ctx)
}

// ApplicationETag is the ETag of an application's settings: what creating or
// updating it sets, and its dimension group. Its step sequence and target
// variables are resources of their own, with ETags of their own.
func ApplicationETag(app *ent.Application) string {
	return precondition.ETag(applicationETagSource(app))
}

// MetadataKeySettings are an application's settings that name a version
// metadata key: the shading and linkage keys, which must be declared ones,
// and the info URL key, which is free text. nil leaves a setting as it is
// (none, on create), and an empty string turns it off.
type MetadataKeySettings struct {
	ShadingKey *string
	LinkageKey *string
	InfoURLKey *string
}

func optionalString(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func applicationETagSource(app *ent.Application) map[string]any {
	return map[string]any{
		"name":                   app.Name,
		"dimensionGroup":         app.DimensionGroupID,
		"versionRequirements":    app.VersionRequirements,
		"deploymentRequirements": app.DeploymentRequirements,
		"allowForcedDeploys":     app.AllowForcedDeploys,
		"shadingKey":             app.ShadingKey,
		"linkageKey":             app.LinkageKey,
		"infoURLKey":             app.InfoURLKey,
	}
}

// Create creates a new application
func (r *applicationRepository) Create(ctx context.Context, name string, applicationGroupID int, dimensionGroupID int, versionRequirements map[string]interface{}, deploymentRequirements map[string]interface{}, allowForcedDeploys *bool, keys MetadataKeySettings, stepSequenceDefinition map[string]interface{}, dryRun bool) (*ent.Application, error) {
	return inTx(ctx, r.client, dryRun, func(tx *ent.Tx) (*ent.Application, error) {
		create := tx.Application.Create().
			SetName(name).
			SetApplicationgroupID(applicationGroupID).
			SetDimensiongroupID(dimensionGroupID)

		if stepSequenceDefinition != nil {
			create = create.SetStepSequenceDefinition(stepSequenceDefinition)
		}

		if versionRequirements != nil {
			create = create.SetVersionRequirements(versionRequirements)
		}

		if deploymentRequirements != nil {
			create = create.SetDeploymentRequirements(deploymentRequirements)
		}

		if allowForcedDeploys != nil {
			create = create.SetAllowForcedDeploys(*allowForcedDeploys)
		}

		if key := optionalString(keys.ShadingKey); key != "" {
			create = create.SetShadingKey(key)
		}

		if key := optionalString(keys.LinkageKey); key != "" {
			create = create.SetLinkageKey(key)
		}

		if key := optionalString(keys.InfoURLKey); key != "" {
			create = create.SetInfoURLKey(key)
		}

		app, err := create.Save(ctx)
		if err != nil {
			return nil, err
		}
		return reloadedApplication(ctx, tx, app.ID)
	})
}

// Update updates an application within an application group
func (r *applicationRepository) Update(ctx context.Context, publicID uuid.UUID, name *string, versionRequirements map[string]interface{}, deploymentRequirements map[string]interface{}, allowForcedDeploys *bool, keys MetadataKeySettings, applicationGroupID int, ifMatch string, dryRun bool) (*ent.Application, error) {
	return inTx(ctx, r.client, dryRun, func(tx *ent.Tx) (*ent.Application, error) {
		app, err := lockApplication(ctx, tx, publicID, applicationGroupID, ifMatch)
		if err != nil {
			return nil, err
		}

		update := tx.Application.UpdateOne(app)

		if name != nil {
			update = update.SetName(*name)
		}

		if versionRequirements != nil {
			update = update.SetVersionRequirements(versionRequirements)
		}

		if deploymentRequirements != nil {
			update = update.SetDeploymentRequirements(deploymentRequirements)
		}

		if allowForcedDeploys != nil {
			update = update.SetAllowForcedDeploys(*allowForcedDeploys)
		}

		if keys.ShadingKey != nil {
			if *keys.ShadingKey == "" {
				update = update.ClearShadingKey()
			} else {
				update = update.SetShadingKey(*keys.ShadingKey)
			}
		}

		if keys.LinkageKey != nil {
			if *keys.LinkageKey == "" {
				update = update.ClearLinkageKey()
			} else {
				update = update.SetLinkageKey(*keys.LinkageKey)
			}
		}

		if keys.InfoURLKey != nil {
			if *keys.InfoURLKey == "" {
				update = update.ClearInfoURLKey()
			} else {
				update = update.SetInfoURLKey(*keys.InfoURLKey)
			}
		}

		if err := update.Exec(ctx); err != nil {
			return nil, err
		}
		return reloadedApplication(ctx, tx, app.ID)
	})
}

// lockedApplication locks the application which names for the rest of tx.
// Each of an application's documents checks its own If-Match against it.
func lockedApplication(ctx context.Context, tx *ent.Tx, which ...predicate.Application) (*ent.Application, error) {
	return tx.Application.Query().Where(which...).ForUpdate().Only(ctx)
}

// reloadedApplication is the application as tx left it, with its dimension group,
// unwrapped from tx so that it can still be queried once tx has ended.
func reloadedApplication(ctx context.Context, tx *ent.Tx, applicationID int) (*ent.Application, error) {
	app, err := tx.Application.Query().Where(application.ID(applicationID)).WithDimensiongroup().Only(ctx)
	if err != nil {
		return nil, err
	}
	return app.Unwrap(), nil
}

// lockApplication locks an application for the rest of tx and checks that
// ifMatch names its settings as stored.
func lockApplication(ctx context.Context, tx *ent.Tx, publicID uuid.UUID, applicationGroupID int, ifMatch string) (*ent.Application, error) {
	app, err := lockedApplication(ctx, tx,
		application.PublicID(publicID),
		application.HasApplicationgroupWith(applicationgroup.ID(applicationGroupID)))
	if err != nil {
		return nil, err
	}
	if err := precondition.Check(ifMatch, applicationETagSource(app)); err != nil {
		return nil, err
	}
	return app, nil
}

// ReassignDimensionGroup points an application at a different dimension
// group, unless it has a deploy that has not finished. Those deploys are
// returned instead and nothing changes. It is refused with a
// *TargetLockedError while a rollout has one of its deploy targets locked.
//
// It changes the application, so ifMatch must name the application's
// settings as stored (ApplicationETag), as for an update. The check and the
// update happen under the application's row lock, which creating a deploy
// also takes, so a deploy cannot slip in between them. A dry run changes
// nothing, but returns the application as reassigning would leave it.
func (r *applicationRepository) ReassignDimensionGroup(ctx context.Context, publicID uuid.UUID, applicationGroupID int, dimensionGroupID int, ifMatch string, dryRun bool) (*ent.Application, []*ent.Deploy, error) {
	type reassigned struct {
		app  *ent.Application
		live []*ent.Deploy
	}
	result, err := inTx(ctx, r.client, dryRun, func(tx *ent.Tx) (reassigned, error) {
		app, err := lockApplication(ctx, tx, publicID, applicationGroupID, ifMatch)
		if err != nil {
			return reassigned{}, err
		}
		if app.DimensionGroupID != dimensionGroupID {
			live, err := liveDeploysQuery(tx.Deploy, app.ID).All(ctx)
			if err != nil {
				return reassigned{}, err
			}
			if len(live) > 0 {
				return reassigned{live: live}, nil
			}
			// A rollout's deploy targets were checked against the group the
			// application has now, and it has yet to deploy to these.
			locked, err := anyTargetLock(ctx, tx.RolloutTarget, app.ID)
			if err != nil {
				return reassigned{}, err
			}
			if locked != nil {
				return reassigned{}, locked
			}
			if err := tx.Application.UpdateOneID(app.ID).SetDimensiongroupID(dimensionGroupID).Exec(ctx); err != nil {
				return reassigned{}, err
			}
		}
		app, err = reloadedApplication(ctx, tx, app.ID)
		return reassigned{app: app}, err
	})
	return result.app, result.live, err
}

// DeletedApplication is what a deleted application owned outside the
// database, for the caller to remove once the delete has committed.
type DeletedApplication struct {
	// Secrets are the application's secrets, whose records are gone; a
	// managed one's value is still stored in its backend.
	Secrets []*ent.Secret
	// ArtifactPaths are the storage objects of its versions' artifacts.
	ArtifactPaths []string
}

// UnfinishedDeploysError refuses deleting an application while some of its
// deploys have not finished.
type UnfinishedDeploysError struct {
	Deploys []*ent.Deploy
}

func (e *UnfinishedDeploysError) Error() string {
	return fmt.Sprintf("%d deploy(s) have not finished", len(e.Deploys))
}

// Delete deletes an application and everything it owns, once ifMatch has
// been checked under its row lock: its deploys with everything they own (see
// deleteDeploys), what is live where, its versions and their artifacts, its
// open values and its secrets. It is refused with an *UnfinishedDeploysError
// while a deploy of it has not finished, since one would go on running for
// an application that no longer exists. A dry run deletes nothing.
func (r *applicationRepository) Delete(ctx context.Context, publicID uuid.UUID, applicationGroupID int, ifMatch string, dryRun bool) (*DeletedApplication, error) {
	return inTx(ctx, r.client, dryRun, func(tx *ent.Tx) (*DeletedApplication, error) {
		// Moving a rollout on locks the rollout and then, to create a deploy,
		// the application. Deleting the application deletes its rollouts, so
		// it takes their locks first, in the same order, rather than meet a
		// rollout being moved on half way.
		if _, err := tx.Rollout.Query().
			Where(
				rollout.HasApplicationWith(application.PublicID(publicID)),
				rollout.StatusIn(UnfinishedRolloutStatuses...),
			).
			ForUpdate().
			IDs(ctx); err != nil {
			return nil, err
		}
		app, err := lockApplication(ctx, tx, publicID, applicationGroupID, ifMatch)
		if err != nil {
			return nil, err
		}
		live, err := liveDeploysQuery(tx.Deploy, app.ID).All(ctx)
		if err != nil {
			return nil, err
		}
		if len(live) > 0 {
			return nil, &UnfinishedDeploysError{Deploys: live}
		}

		deployIDs, err := tx.Deploy.Query().Where(deploy.HasApplicationWith(application.ID(app.ID))).IDs(ctx)
		if err != nil {
			return nil, err
		}
		if _, err := deleteDeploys(ctx, tx, deployIDs); err != nil {
			return nil, err
		}
		if _, err := tx.ApplicationCurrentVersion.Delete().Where(applicationcurrentversion.ApplicationID(app.ID)).Exec(ctx); err != nil {
			return nil, err
		}

		// Locked, so no artifact can be added to them between reading their
		// artifacts' paths and deleting the artifacts.
		versionIDs, err := tx.Version.Query().Where(version.HasApplicationWith(application.ID(app.ID))).ForUpdate().IDs(ctx)
		if err != nil {
			return nil, err
		}
		artifacts, err := tx.Artifact.Query().Where(artifact.VersionIDIn(versionIDs...)).All(ctx)
		if err != nil {
			return nil, err
		}
		deleted := &DeletedApplication{}
		for _, a := range artifacts {
			// An artifact never uploaded has no object.
			if a.StoragePath != "" {
				deleted.ArtifactPaths = append(deleted.ArtifactPaths, a.StoragePath)
			}
		}
		if _, err := tx.Artifact.Delete().Where(artifact.VersionIDIn(versionIDs...)).Exec(ctx); err != nil {
			return nil, err
		}
		if _, err := tx.Version.Delete().Where(version.IDIn(versionIDs...)).Exec(ctx); err != nil {
			return nil, err
		}

		if deleted.Secrets, err = tx.Secret.Query().Where(secret.ApplicationID(app.ID)).All(ctx); err != nil {
			return nil, err
		}
		if _, err := tx.Secret.Delete().Where(secret.ApplicationID(app.ID)).Exec(ctx); err != nil {
			return nil, err
		}

		// Open values cascade with the application.
		return deleted, tx.Application.DeleteOne(app).Exec(ctx)
	})
}

// UpdateStepSequenceDefinition replaces an application's step sequence,
// provided ifMatch names the stored one (precondition.ErrStale otherwise).
// The check and the write happen under the application's row lock, so two
// writers holding the same ETag cannot both succeed. With dryRun nothing is
// kept, but the application comes back as the write would have left it.
func (r *applicationRepository) UpdateStepSequenceDefinition(ctx context.Context, publicID uuid.UUID, applicationGroupID int, stepSequenceDefinition map[string]interface{}, ifMatch string, dryRun bool) (*ent.Application, error) {
	return inTx(ctx, r.client, dryRun, func(tx *ent.Tx) (*ent.Application, error) {
		app, err := lockedApplication(ctx, tx,
			application.PublicID(publicID),
			application.HasApplicationgroupWith(applicationgroup.ID(applicationGroupID)))
		if err != nil {
			return nil, err
		}
		if err := precondition.Check(ifMatch, app.StepSequenceDefinition); err != nil {
			return nil, err
		}

		if err := tx.Application.UpdateOne(app).SetStepSequenceDefinition(stepSequenceDefinition).Exec(ctx); err != nil {
			return nil, err
		}
		return reloadedApplication(ctx, tx, app.ID)
	})
}

// TargetVariablesETag is the ETag of an application's target variables, a
// document of their own, separate from its settings (ApplicationETag).
func TargetVariablesETag(app *ent.Application) string {
	return precondition.ETag(targetVariablesETagSource(app))
}

func targetVariablesETagSource(app *ent.Application) any {
	return app.TargetVariables
}

// ReplaceTargetVariables replaces all of an application's target variables
// with variables, provided ifMatch names the stored ones
// (precondition.ErrStale otherwise), under the application's row lock. With
// dryRun nothing is kept, but the application comes back as the replace
// would have left it.
func (r *applicationRepository) ReplaceTargetVariables(ctx context.Context, applicationID int, variables []targetvar.TargetVariable, ifMatch string, dryRun bool) (*ent.Application, error) {
	return inTx(ctx, r.client, dryRun, func(tx *ent.Tx) (*ent.Application, error) {
		app, err := lockedApplication(ctx, tx, application.ID(applicationID))
		if err != nil {
			return nil, err
		}
		if err := precondition.Check(ifMatch, targetVariablesETagSource(app)); err != nil {
			return nil, err
		}
		if err := tx.Application.UpdateOneID(applicationID).SetTargetVariables(variables).Exec(ctx); err != nil {
			return nil, err
		}
		return reloadedApplication(ctx, tx, applicationID)
	})
}
