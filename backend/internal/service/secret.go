package service

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"launchbay/ent"
	"launchbay/internal/dto"
	apperrors "launchbay/internal/errors"
	"launchbay/internal/execution"
	"launchbay/internal/repository"
	"launchbay/internal/secretref"
	"launchbay/internal/secrets"
	"launchbay/internal/targetvar"
	"launchbay/internal/templatevar"

	"github.com/google/uuid"
)

// SecretService defines the business logic for application-scoped secrets.
type SecretService interface {
	ListBackends(ctx context.Context, orgPublicID uuid.UUID) ([]dto.SecretBackendResponseModel, error)

	// DeclarableBackendTypes are the types an organization may declare for
	// itself, with the satellite settings each one needs. It is what the create
	// form offers and what it tells the user they will have to set.
	DeclarableBackendTypes() []dto.SecretBackendTypeResponseModel

	// Scope is where a secret lives. The four public ids below name it: an
	// organization-scoped secret passes only orgPublicID, a group-scoped one
	// adds appGroupPublicID, an application-scoped one adds applicationPublicID.
	GetAll(ctx context.Context, scope SecretScopeRef) ([]dto.SecretListResponseModel, error)
	GetByPublicID(ctx context.Context, scope SecretScopeRef, secretPublicID uuid.UUID) (*dto.SecretDetailResponseModel, error)
	Create(ctx context.Context, scope SecretScopeRef, actor string, req dto.CreateSecretRequestModel) (*dto.SecretDetailResponseModel, error)
	Update(ctx context.Context, scope SecretScopeRef, secretPublicID uuid.UUID, actor string, req dto.UpdateSecretRequestModel) (*dto.SecretDetailResponseModel, error)
	Delete(ctx context.Context, scope SecretScopeRef, secretPublicID uuid.UUID) error

	// DeleteStoredValues removes the values Launchbay stored for secrets
	// whose records are already gone, as deleting each would: only a managed
	// secret's value, and only while its backend is configured. It goes
	// through every secret and returns the errors joined.
	DeleteStoredValues(ctx context.Context, org *ent.Organization, rows []*ent.Secret) error

	// PinDeployReferences is the DeployReferencePinner deploy creation
	// uses; see that interface.
	PinDeployReferences(ctx context.Context, orgID, groupID, applicationID int, target map[string]string, wanted []SecretToPin) ([]secretref.DeployReference, error)

	// VisibleSecrets is the part of SecretRules target variables are
	// checked and previewed against; see that interface.
	VisibleSecrets(ctx context.Context, orgID, groupID, applicationID int) (*VisibleSecrets, error)

	// PullJobSecrets serves a satellite the values behind its job's placeholder
	// tokens, from centralized backends only, while the job runs. See
	// adr/secrets/satellite-side-resolution.md.
	PullJobSecrets(ctx context.Context, orgPublicID, jobPublicID, jobToken uuid.UUID, tokens []string) (map[string]string, error)

	// ValidateStepSequence applies the rules that govern where a secret may be
	// referenced, for a step sequence about to be saved on an application.
	ValidateStepSequence(ctx context.Context, orgPublicID, appGroupPublicID, applicationPublicID uuid.UUID, definition map[string]interface{}) error

	// StepSequenceProblemsIntroduced is the part of SecretRules target
	// variables are saved with; see that interface.
	StepSequenceProblemsIntroduced(ctx context.Context, orgPublicID, appGroupPublicID, applicationPublicID uuid.UUID, proposed []targetvar.TargetVariable) ([]string, error)

	// CreateOrganizationBackend declares a backend for one organization. Every
	// one is decentralized: Launchbay records that it exists and never opens it.
	CreateOrganizationBackend(ctx context.Context, orgPublicID uuid.UUID, actor string, req dto.CreateOrganizationBackendRequestModel) (*dto.SecretBackendResponseModel, error)

	// DeleteOrganizationBackend removes one. Secrets that point at it are left
	// alone and stop resolving, which is what a dangling reference already
	// does; SecretsInBackend is what warns about them first.
	DeleteOrganizationBackend(ctx context.Context, orgPublicID, backendPublicID uuid.UUID) error

	// SecretsInBackend lists the secrets recorded as living in one backend.
	SecretsInBackend(ctx context.Context, orgPublicID, backendPublicID uuid.UUID) ([]dto.SecretListResponseModel, error)

	// ReferencedBy lists the applications in a secret's scope whose step
	// sequence mentions its name, so a user can see what a deletion might
	// affect before making it.
	ReferencedBy(ctx context.Context, scope SecretScopeRef, secretPublicID uuid.UUID) ([]dto.SecretReferencedByResponseModel, error)

	// EffectiveSecrets is what an application resolves: every visible name
	// with the scope it comes from, after shadowing. Names and sources only,
	// never values.
	EffectiveSecrets(ctx context.Context, orgPublicID, appGroupPublicID, applicationPublicID uuid.UUID) ([]dto.EffectiveSecretResponseModel, error)
}

// SecretToPin is one secret a deploy needs pinned: a name its step sequence
// references as {{ secrets.NAME }}, or, when TargetVariable is set, the secret
// the applicable entry of that secret-valued target variable names.
type SecretToPin struct {
	Name           string
	TargetVariable string
}

// DeployReferencePinner is what deploy creation needs from secrets: pin each
// secret it wants to the secret it will use for one application, or say
// which matches nothing. The target only names what was wanted in a refusal:
// which secret a target gets is a target variable's choice, made before
// this. Pinning chooses
// the secret; resolution, turning it into a value, happens on the satellite.
type DeployReferencePinner interface {
	PinDeployReferences(ctx context.Context, orgID, groupID, applicationID int, target map[string]string, wanted []SecretToPin) ([]secretref.DeployReference, error)
}

// SecretScopeRef names a scope by public id. AppGroupID is set for the group
// and application scopes, ApplicationID only for the application scope.
type SecretScopeRef struct {
	OrgID         uuid.UUID
	AppGroupID    *uuid.UUID
	ApplicationID *uuid.UUID
}

// OrganizationScope refers to an organization's own secrets.
func OrganizationScope(orgID uuid.UUID) SecretScopeRef {
	return SecretScopeRef{OrgID: orgID}
}

// ApplicationGroupScope refers to an application group's own secrets.
func ApplicationGroupScope(orgID, groupID uuid.UUID) SecretScopeRef {
	return SecretScopeRef{OrgID: orgID, AppGroupID: &groupID}
}

// ApplicationScope refers to an application's own secrets.
func ApplicationScope(orgID, groupID, applicationID uuid.UUID) SecretScopeRef {
	return SecretScopeRef{OrgID: orgID, AppGroupID: &groupID, ApplicationID: &applicationID}
}

type secretService struct {
	repo             repository.SecretRepository
	orgRepo          repository.OrganizationRepository
	orgBackendRepo   repository.OrganizationBackendRepository
	appGroupRepo     repository.ApplicationGroupRepository
	appRepo          repository.ApplicationRepository
	dimGroupRepo     repository.DimensionGroupRepository
	satelliteJobRepo repository.SatelliteJobRepository
	stepTypes        StepTypeRegistryService
	stdlib           *execution.StepTypeRegistry
	backends         *secrets.Registry
}

// NewSecretService creates a new secret service.
func NewSecretService(
	repo repository.SecretRepository,
	orgRepo repository.OrganizationRepository,
	orgBackendRepo repository.OrganizationBackendRepository,
	appGroupRepo repository.ApplicationGroupRepository,
	appRepo repository.ApplicationRepository,
	dimGroupRepo repository.DimensionGroupRepository,
	satelliteJobRepo repository.SatelliteJobRepository,
	stepTypes StepTypeRegistryService,
	backends *secrets.Registry,
) SecretService {
	return &secretService{
		repo:             repo,
		orgRepo:          orgRepo,
		orgBackendRepo:   orgBackendRepo,
		appGroupRepo:     appGroupRepo,
		appRepo:          appRepo,
		dimGroupRepo:     dimGroupRepo,
		satelliteJobRepo: satelliteJobRepo,
		stepTypes:        stepTypes,
		stdlib:           execution.NewStepTypeRegistry(),
		backends:         backends,
	}
}

// resolvedScope is everything the service needs about where a secret lives,
// with the entities loaded.
type resolvedScope struct {
	org   *ent.Organization
	group *ent.ApplicationGroup // nil at organization scope
	app   *ent.Application      // nil above application scope
}

// owner is the repository's view of this scope.
func (r *resolvedScope) owner() repository.SecretOwner {
	switch {
	case r.app != nil:
		return repository.ApplicationOwner(r.org.ID, r.app.ID)
	case r.group != nil:
		return repository.ApplicationGroupOwner(r.org.ID, r.group.ID)
	default:
		return repository.OrganizationOwner(r.org.ID)
	}
}

// scopeID is the entity a derived secret path names.
func (r *resolvedScope) scopeID() uuid.UUID {
	switch {
	case r.app != nil:
		return r.app.PublicID
	case r.group != nil:
		return r.group.PublicID
	default:
		return uuid.Nil
	}
}

func (r *resolvedScope) secretsScope() secrets.Scope {
	return secrets.Scope(r.owner().Scope)
}

func (s *secretService) resolveScope(ctx context.Context, ref SecretScopeRef) (*resolvedScope, error) {
	org, err := s.orgRepo.GetByPublicID(ctx, ref.OrgID)
	if err != nil {
		return nil, err
	}
	scope := &resolvedScope{org: org}

	if ref.AppGroupID != nil {
		group, err := s.appGroupRepo.GetByPublicID(ctx, *ref.AppGroupID, org.ID)
		if err != nil {
			return nil, err
		}
		scope.group = group
	}
	if ref.ApplicationID != nil {
		app, err := s.appRepo.GetByPublicID(ctx, *ref.ApplicationID, scope.group.ID)
		if err != nil {
			return nil, err
		}
		scope.app = app
	}

	return scope, nil
}

func (s *secretService) ListBackends(ctx context.Context, orgPublicID uuid.UUID) ([]dto.SecretBackendResponseModel, error) {
	org, err := s.orgRepo.GetByPublicID(ctx, orgPublicID)
	if err != nil {
		return nil, err
	}

	// The rows are read here rather than through backendsFor, because the
	// listing needs the public ids too: the merged view answers what a backend
	// *is*, and an id is only how this API addresses one for deletion.
	rows, err := s.orgBackendRepo.ListByOrganizationID(ctx, org.ID)
	if err != nil {
		return nil, err
	}

	view := s.backends.ForOrganization(org.Name, repository.DeclaredInstances(rows))

	ids := make(map[string]string, len(rows))
	descriptions := make(map[string]string, len(rows))
	for _, row := range rows {
		ids[row.Name] = row.PublicID.String()
		descriptions[row.Name] = row.Description
	}

	instances := view.Available()
	response := make([]dto.SecretBackendResponseModel, 0, len(instances)+len(view.Unusable()))
	for _, instance := range instances {
		response = append(response, toBackendDTO(instance, ids[instance.Name], descriptions[instance.Name]))
	}

	// A row the registry set aside is still listed, with the reason and its
	// id. It is the organization's to delete, and leaving it out of the
	// listing would be hiding the one thing that can be done about it.
	for _, row := range view.Unusable() {
		response = append(response, dto.SecretBackendResponseModel{
			Name:                row.Name,
			Type:                row.Type,
			OwnedByOrganization: true,
			ID:                  ids[row.Name],
			Description:         descriptions[row.Name],
			UnusableReason:      row.Reason,
			SatelliteSettings:   satelliteSettingsFor(row.Name, row.Type),
		})
	}
	return response, nil
}

func (s *secretService) DeclarableBackendTypes() []dto.SecretBackendTypeResponseModel {
	names := s.backends.DeclarableTypes()
	types := make([]dto.SecretBackendTypeResponseModel, len(names))
	for i, name := range names {
		// No backend name yet, so the prefix stays a placeholder for the form
		// to fill in as it is typed.
		types[i] = dto.SecretBackendTypeResponseModel{
			Type:              name,
			SatelliteSettings: satelliteSettingsFor("", name),
		}
	}
	return types
}

// satelliteSettingsFor describes what a satellite needs for one backend type. An
// empty backend name leaves the prefix as a placeholder, which is what a
// create form shows before the backend exists.
func satelliteSettingsFor(backendName, backendType string) []dto.SatelliteSettingResponseModel {
	declared := secretref.SatelliteSettingsFor(backendType)
	settings := make([]dto.SatelliteSettingResponseModel, len(declared))
	for i, setting := range declared {
		name := secretref.SatelliteEnvTemplate(backendType, setting.Suffix)
		if backendName != "" {
			name = secretref.SatelliteEnvName(secretref.BackendEnvPrefix(backendName), backendType, setting.Suffix)
		}
		settings[i] = dto.SatelliteSettingResponseModel{
			Name:         name,
			Required:     setting.Required,
			DefaultValue: setting.Default,
			Description:  setting.Description,
		}
	}
	return settings
}

// pathToPointAt applies the rules a secret path must pass before a secret may
// point at it, and reports whether it was confirmed to hold something.
//
// Registering a path and correcting one are the same act - naming a place and
// asking whether it is real - so they are the same code. The only difference
// is that a correction can happen when the backend is gone.
//
// instance is nil for exactly that case: a secret stranded on a backend that
// was set aside or removed is the one that most needs repointing, and refusing
// the edit because the old backend is missing would leave it unfixable. The
// shape is then checked against the type the secret itself records, and
// nothing can verify, so the path is taken on trust - which is what most
// backends do anyway.
func (s *secretService) pathToPointAt(ctx context.Context, orgID int, backendName, backendType string, instance *secrets.Instance, path string) (bool, error) {
	// Paths Launchbay derives belong to the secrets that own them. Pointing at
	// one would read another secret's value, inside the same organization
	// where nothing else would stop the read.
	if strings.HasPrefix(path, secrets.DerivedKeyPrefix) {
		return false, apperrors.NewValidationError(fmt.Sprintf(
			"paths beginning %q are managed by Launchbay and cannot be pointed at", secrets.DerivedKeyPrefix))
	}
	if err := s.backends.ValidateKeyForType(backendType, path); err != nil {
		return false, apperrors.NewValidationError(err.Error())
	}

	if instance == nil || !instance.CanVerify() {
		return false, nil
	}

	// CanVerify already established the instance is centralized, so this
	// cannot fail; the error is returned rather than ignored in case that
	// stops being true.
	backend, err := instance.Backend()
	if err != nil {
		return false, err
	}
	exists, err := backend.Exists(ctx, orgID, path)
	if err != nil {
		return false, fmt.Errorf("failed to check the path in backend %q: %w", backendName, err)
	}
	if !exists {
		return false, apperrors.NewValidationError(fmt.Sprintf(
			"backend %q holds nothing at path %q", backendName, path))
	}
	return true, nil
}

func (s *secretService) GetAll(ctx context.Context, ref SecretScopeRef) ([]dto.SecretListResponseModel, error) {
	scope, err := s.resolveScope(ctx, ref)
	if err != nil {
		return nil, err
	}

	rows, err := s.repo.GetAllForOwner(ctx, scope.owner())
	if err != nil {
		return nil, err
	}

	response := make([]dto.SecretListResponseModel, len(rows))
	for i, row := range rows {
		response[i] = toSecretListDTO(row)
	}
	return response, nil
}

func (s *secretService) GetByPublicID(ctx context.Context, ref SecretScopeRef, secretPublicID uuid.UUID) (*dto.SecretDetailResponseModel, error) {
	scope, err := s.resolveScope(ctx, ref)
	if err != nil {
		return nil, err
	}

	row, err := s.repo.GetByPublicIDForOwner(ctx, secretPublicID, scope.owner())
	if err != nil {
		return nil, err
	}

	response := toSecretDetailDTO(row)
	return &response, nil
}

func (s *secretService) Create(ctx context.Context, ref SecretScopeRef, actor string, req dto.CreateSecretRequestModel) (*dto.SecretDetailResponseModel, error) {
	scope, err := s.resolveScope(ctx, ref)
	if err != nil {
		return nil, err
	}

	if err := refuseBinding(req.Binding); err != nil {
		return nil, err
	}
	if err := secrets.ValidateName(req.Name); err != nil {
		return nil, apperrors.NewValidationError(err.Error())
	}
	exists, err := s.repo.ExistsByNameForOwner(ctx, req.Name, scope.owner())
	if err != nil {
		return nil, err
	}
	if exists {
		return nil, nameTaken(req.Name, scope)
	}

	view, err := s.backendsFor(ctx, scope.org)
	if err != nil {
		return nil, err
	}

	instance, err := s.resolveBackend(view, req.Backend)
	if err != nil {
		return nil, err
	}

	// The secret path is derived from the secret's id, so the id is chosen
	// here rather than defaulted by the database.
	publicID := uuid.New()
	params := repository.CreateSecretParams{
		PublicID:    publicID,
		Name:        req.Name,
		Description: req.Description,
		Backend:     instance.Name,
		BackendType: instance.Type,
		CreatedBy:   actor,
	}

	switch {
	case req.Value != "" && req.BackendKey != "":
		return nil, apperrors.NewValidationError(
			"give either a value for Launchbay to store, or an existing secret path to point at, not both")

	case req.Value != "":
		if !instance.CanCreate() {
			return nil, apperrors.NewValidationError(createRefusal(instance))
		}
		params.BackendKey = secrets.DeriveBackendKey(scope.org.Name, scope.secretsScope(), scope.scopeID(), req.Name, publicID)
		params.Managed = true
		params.Verified = true

		// CanCreate already established the instance is centralized, so this
		// cannot fail; the error is returned rather than ignored in case that
		// stops being true.
		backend, err := instance.Backend()
		if err != nil {
			return nil, err
		}
		if err := backend.Write(ctx, scope.org.ID, params.BackendKey, req.Value); err != nil {
			return nil, fmt.Errorf("failed to store secret value: %w", err)
		}

	case req.BackendKey != "":
		verified, err := s.pathToPointAt(ctx, scope.org.ID, instance.Name, instance.Type, instance, req.BackendKey)
		if err != nil {
			return nil, err
		}
		params.BackendKey = req.BackendKey
		params.Managed = false
		params.Verified = verified

	default:
		return nil, apperrors.NewValidationError(
			"a secret needs either a value for Launchbay to store, or an existing secret path to point at")
	}

	row, err := s.repo.Create(ctx, scope.owner(), params)
	if err != nil {
		if ent.IsConstraintError(err) {
			// Two requests raced for the name, and the unique index decided
			// it. Only say so when that is what happened.
			if taken, lookupErr := s.repo.ExistsByNameForOwner(ctx, req.Name, scope.owner()); lookupErr == nil && taken {
				err = nameTaken(req.Name, scope)
			}
		}
		// Leaving a value behind with no secret pointing at it would be an
		// orphan nobody can see or remove through the API. Only a value
		// Launchbay wrote is Launchbay's to clean up.
		if params.Managed {
			if backend, backendErr := instance.Backend(); backendErr == nil {
				if deleteErr := backend.Delete(ctx, scope.org.ID, params.BackendKey); deleteErr != nil {
					return nil, fmt.Errorf(
						"failed to create the secret (%w), and its stored value could not be cleaned up: %w", err, deleteErr)
				}
			}
		}
		return nil, err
	}

	response := toSecretDetailDTO(row)
	return &response, nil
}

func (s *secretService) Update(ctx context.Context, ref SecretScopeRef, secretPublicID uuid.UUID, actor string, req dto.UpdateSecretRequestModel) (*dto.SecretDetailResponseModel, error) {
	scope, err := s.resolveScope(ctx, ref)
	if err != nil {
		return nil, err
	}

	row, err := s.repo.GetByPublicIDForOwner(ctx, secretPublicID, scope.owner())
	if err != nil {
		return nil, err
	}

	if err := refuseBinding(req.Binding); err != nil {
		return nil, err
	}

	if req.Value != nil {
		if *req.Value == "" {
			return nil, apperrors.NewValidationError("a secret value cannot be set to empty; delete the secret instead")
		}
		if !row.Managed {
			return nil, apperrors.NewValidationError(fmt.Sprintf(
				"secret %q points at a path Launchbay does not own; change the value in backend %q instead",
				row.Name, row.Backend))
		}
	}

	params := repository.UpdateSecretParams{
		Description: req.Description,
		UpdatedBy:   actor,
	}

	if req.BackendKey != nil {
		// A managed secret's path is derived from its scope and name, and
		// Launchbay wrote the value there. Repointing it would leave that
		// value orphaned and aim the secret at something it does not own.
		if row.Managed {
			return nil, apperrors.NewValidationError(fmt.Sprintf(
				"secret %q points at a path Launchbay derives and owns, so it cannot be moved; register a secret instead to point at a path of your own",
				row.Name))
		}
		if *req.BackendKey == "" {
			return nil, apperrors.NewValidationError("a secret path cannot be empty; delete the secret instead")
		}

		view, err := s.backendsFor(ctx, scope.org)
		if err != nil {
			return nil, err
		}
		// A backend that is gone leaves a nil instance rather than an error:
		// that is the case pathToPointAt exists to keep working.
		instance, _ := view.Lookup(row.Backend)

		verified, err := s.pathToPointAt(ctx, scope.org.ID, row.Backend, row.BackendType, instance, *req.BackendKey)
		if err != nil {
			return nil, err
		}
		params.Repoint = &repository.Repoint{Path: *req.BackendKey, Verified: verified}
	}

	// Metadata first, then the value. There is no transaction spanning the two
	// (a backend need not be this database), so the order decides what a
	// half-done update leaves behind. This way a failed metadata write leaves
	// the value untouched, and a failed value write is reported as exactly
	// that rather than silently replacing what a deploy would resolve.
	updated, err := s.repo.Update(ctx, row.ID, params)
	if err != nil {
		return nil, err
	}

	if req.Value != nil {
		view, err := s.backendsFor(ctx, scope.org)
		if err != nil {
			return nil, err
		}

		backend, err := s.reachableBackend(view, row.Backend)
		if err != nil {
			return nil, err
		}
		if err := backend.Write(ctx, scope.org.ID, row.BackendKey, *req.Value); err != nil {
			return nil, fmt.Errorf("the secret was updated but its value was not replaced: %w", err)
		}
	}

	response := toSecretDetailDTO(updated)
	return &response, nil
}

func (s *secretService) Delete(ctx context.Context, ref SecretScopeRef, secretPublicID uuid.UUID) error {
	scope, err := s.resolveScope(ctx, ref)
	if err != nil {
		return err
	}

	row, err := s.repo.GetByPublicIDForOwner(ctx, secretPublicID, scope.owner())
	if err != nil {
		return err
	}

	// The value goes first. If removing the record then fails, the secret is
	// still visible and can be deleted again; the reverse order would leave
	// a stored value nobody can see or reach through the API.
	//
	// Only a value Launchbay wrote is Launchbay's to remove, and only while
	// the backend is still configured. A backend an operator has since removed
	// must not make its secrets undeletable: the record is what the user can
	// see and act on, so it goes either way.
	if row.Managed {
		view, err := s.backendsFor(ctx, scope.org)
		if err != nil {
			return err
		}

		if err := s.deleteStoredValue(ctx, view, scope.org, row); err != nil {
			return fmt.Errorf("failed to delete the stored secret value: %w", err)
		}
	}

	return s.repo.Delete(ctx, row.ID)
}

func (s *secretService) DeleteStoredValues(ctx context.Context, org *ent.Organization, rows []*ent.Secret) error {
	var managed []*ent.Secret
	for _, row := range rows {
		if row.Managed {
			managed = append(managed, row)
		}
	}
	if len(managed) == 0 {
		return nil
	}
	view, err := s.backendsFor(ctx, org)
	if err != nil {
		return err
	}
	var errs []error
	for _, row := range managed {
		if err := s.deleteStoredValue(ctx, view, org, row); err != nil {
			errs = append(errs, fmt.Errorf("secret %s: %w", row.Name, err))
		}
	}
	return errors.Join(errs...)
}

// deleteStoredValue removes a managed secret's stored value. A backend an
// operator has since removed is no longer Launchbay's to clean up, and its
// value is left where it is.
func (s *secretService) deleteStoredValue(ctx context.Context, view *secrets.OrganizationRegistry, org *ent.Organization, row *ent.Secret) error {
	backend, err := s.reachableBackend(view, row.Backend)
	if err != nil {
		return nil
	}
	return backend.Delete(ctx, org.ID, row.BackendKey)
}

// PinDeployReferences pins each wanted secret with the same scope walk the
// effective view uses and mints a placeholder token per pinned secret. One
// that no visible scope holds is a validation error naming it, and for a
// target variable the variable and the target too: the deploy is rejected
// before anything is queued rather than failing a step minutes later.
func (s *secretService) PinDeployReferences(ctx context.Context, orgID, groupID, applicationID int, target map[string]string, wanted []SecretToPin) ([]secretref.DeployReference, error) {
	if len(wanted) == 0 {
		return nil, nil
	}

	visible, err := s.VisibleSecrets(ctx, orgID, groupID, applicationID)
	if err != nil {
		return nil, err
	}

	var unresolved, unresolvedVariables []string
	refs := make([]secretref.DeployReference, 0, len(wanted))
	for _, want := range wanted {
		row := visible.WouldPin(want.Name)
		if row == nil {
			if want.TargetVariable != "" {
				unresolvedVariables = append(unresolvedVariables, fmt.Sprintf(
					"target variable %s: its entry for this target names secret %s, which cannot be pinned: no secret of that name is visible to this application (target %s)",
					want.TargetVariable, want.Name, secrets.Describe(target)))
			} else {
				unresolved = append(unresolved, want.Name)
			}
			continue
		}
		token, err := secretref.NewToken()
		if err != nil {
			return nil, err
		}
		refs = append(refs, secretref.DeployReference{
			Name:           row.Name,
			SecretID:       row.PublicID,
			Scope:          string(row.Scope),
			Backend:        row.Backend,
			Token:          token,
			TargetVariable: want.TargetVariable,
		})
	}

	var problems []string
	if len(unresolved) > 0 {
		problems = append(problems, fmt.Sprintf("no secret of that name is visible to this application for: %s",
			strings.Join(unresolved, ", ")))
	}
	problems = append(problems, unresolvedVariables...)
	if len(problems) > 0 {
		return nil, apperrors.NewValidationError(strings.Join(problems, "; "))
	}
	return refs, nil
}

// VisibleSecrets is every secret a scope on the application's walk holds.
func (s *secretService) VisibleSecrets(ctx context.Context, orgID, groupID, applicationID int) (*VisibleSecrets, error) {
	rows, err := s.repo.GetVisibleToApplication(ctx, orgID, groupID, applicationID)
	if err != nil {
		return nil, err
	}
	entries := make([]secrets.Entry, len(rows))
	for i, row := range rows {
		entries[i] = secrets.Entry{Scope: secrets.Scope(row.Scope), Name: row.Name}
	}
	return &VisibleSecrets{rows: rows, entries: entries}, nil
}

// VisibleSecrets is the secrets one application can see, for asking which
// names it can use and which secret a name would be pinned to. Only names,
// scopes and backends come out of it, never a value.
type VisibleSecrets struct {
	rows    []*ent.Secret
	entries []secrets.Entry
}

// Holds reports whether any scope on the application's walk holds a secret
// named name.
func (v *VisibleSecrets) Holds(name string) bool {
	for _, entry := range v.entries {
		if entry.Name == name {
			return true
		}
	}
	return false
}

// WouldPin is the secret a deploy pins for name, by the scope walk, or nil
// when no visible scope holds it.
func (v *VisibleSecrets) WouldPin(name string) *ent.Secret {
	winner := secrets.Resolve(v.entries, name)
	if winner == nil {
		return nil
	}
	return v.rows[*winner]
}

// Shadowed is the secrets name's winner hides from the application: the
// ones of the same name at wider scopes, narrowest first.
func (v *VisibleSecrets) Shadowed(name string) []*ent.Secret {
	indices := secrets.Shadowed(v.entries, name)
	rows := make([]*ent.Secret, len(indices))
	for i, index := range indices {
		rows[i] = v.rows[index]
	}
	return rows
}

// ValidateStepSequence applies the rules to a step sequence about to be saved,
// with the application's saved target variables: the rules on where a secret
// may be referenced (see secrets.ValidateStepSequence), and that every
// template variable it reads is one a deploy of the application could provide
// (see templatevar.SaveUndefined).
func (s *secretService) ValidateStepSequence(ctx context.Context, orgPublicID, appGroupPublicID, applicationPublicID uuid.UUID, definition map[string]interface{}) error {
	scope, rules, provided, err := s.stepSequenceRules(ctx, orgPublicID, appGroupPublicID, applicationPublicID)
	if err != nil {
		return err
	}
	problems := stepSequenceProblems(rules, provided, definition, scope.app.TargetVariables)
	if len(problems) == 0 {
		return nil
	}
	messages := make([]string, len(problems))
	for i, problem := range problems {
		messages[i] = problem.Message
	}
	return apperrors.NewValidationError(strings.Join(messages, "; "))
}

// StepSequenceProblemsIntroduced is every problem the application's saved step
// sequence would have under the rules with the proposed target variables that
// it does not have with its saved ones: a secret rule it would break, or a
// vars.NAME it reads that would no longer be declared. A problem the step
// sequence already has is the step sequence's to fix, not a reason to refuse
// an unrelated edit to the target variables. See secrets.Problem for what
// counts as the same problem.
func (s *secretService) StepSequenceProblemsIntroduced(ctx context.Context, orgPublicID, appGroupPublicID, applicationPublicID uuid.UUID, proposed []targetvar.TargetVariable) ([]string, error) {
	scope, rules, provided, err := s.stepSequenceRules(ctx, orgPublicID, appGroupPublicID, applicationPublicID)
	if err != nil {
		return nil, err
	}
	definition := scope.app.StepSequenceDefinition

	existing := map[string]bool{}
	for _, problem := range stepSequenceProblems(rules, provided, definition, scope.app.TargetVariables) {
		existing[problem.Key] = true
	}

	var introduced []string
	for _, problem := range stepSequenceProblems(rules, provided, definition, proposed) {
		if !existing[problem.Key] {
			introduced = append(introduced, problem.Message)
		}
	}
	return introduced, nil
}

// stepSequenceProblems is every problem definition has on the application
// with the given target variables: the secret rules', and each template
// variable it reads that nothing would provide. provided is what the
// application provides apart from its target variables.
func stepSequenceProblems(rules secrets.Rules, provided templatevar.Provided, definition map[string]interface{}, variables []targetvar.TargetVariable) []secrets.Problem {
	rules.TargetVariables = variables
	problems := secrets.Problems(definition, rules)

	declared := map[string]bool{}
	for _, variable := range variables {
		declared[variable.Name] = true
	}
	provided.TargetVariable = func(name string) bool { return declared[name] }
	for _, undefined := range templatevar.SaveUndefined(definition, provided) {
		problems = append(problems, undefined.Problem())
	}
	return problems
}

// stepSequenceRules gathers the facts the rules need, apart from the target
// variables: what each step type declared, which names come from a backend
// only a satellite can read, and what else the application provides a template:
// its dimension group's dimensions and the secrets visible to it.
func (s *secretService) stepSequenceRules(ctx context.Context, orgPublicID, appGroupPublicID, applicationPublicID uuid.UUID) (*resolvedScope, secrets.Rules, templatevar.Provided, error) {
	scope, err := s.resolveScope(ctx, ApplicationScope(orgPublicID, appGroupPublicID, applicationPublicID))
	if err != nil {
		return nil, secrets.Rules{}, templatevar.Provided{}, err
	}

	stepTypes, err := s.stepTypeInfo(ctx, orgPublicID)
	if err != nil {
		return nil, secrets.Rules{}, templatevar.Provided{}, err
	}

	decentralized, err := s.decentralizedNames(ctx, scope)
	if err != nil {
		return nil, secrets.Rules{}, templatevar.Provided{}, err
	}

	dimensionConfig, err := dimensionConfigFor(scope.app.Edges.Dimensiongroup)
	if err != nil {
		return nil, secrets.Rules{}, templatevar.Provided{}, err
	}
	visible, err := s.VisibleSecrets(ctx, scope.org.ID, scope.group.ID, scope.app.ID)
	if err != nil {
		return nil, secrets.Rules{}, templatevar.Provided{}, err
	}

	return scope, secrets.Rules{
		StepType:      func(name string) (secrets.StepTypeInfo, bool) { info, ok := stepTypes[name]; return info, ok },
		Decentralized: func(name string) bool { return decentralized[name] },
	}, templatevar.Provided{
		Dimensions: dimensionConfig.Dimensions,
		Secret:     visible.Holds,
	}, nil
}

// stepTypeInfo describes every step type this organization can use: the
// stdlib ones, which Launchbay runs itself, and the registry ones, which an
// satellite runs.
func (s *secretService) stepTypeInfo(ctx context.Context, orgPublicID uuid.UUID) (map[string]secrets.StepTypeInfo, error) {
	info := map[string]secrets.StepTypeInfo{}

	for _, definition := range s.stdlib.GetAll() {
		entry := secrets.StepTypeInfo{WorkerRun: true, SecretInputs: map[string]bool{}}
		for fieldName, field := range definition.SpecSchema {
			if field.Secret {
				entry.SecretInputs[fieldName] = true
			}
		}
		info[definition.Name] = entry
	}

	if s.stepTypes == nil {
		return info, nil
	}
	registered, err := s.stepTypes.GetAll(ctx, orgPublicID)
	if err != nil {
		return nil, fmt.Errorf("failed to load step types: %w", err)
	}
	for _, registryType := range registered {
		entry := secrets.StepTypeInfo{SecretInputs: map[string]bool{}}
		for _, input := range registryType.EntrySpec.InputDefinition {
			if input.Kind == "secret" {
				entry.SecretInputs[input.Name] = true
			}
		}
		info[registryType.Name] = entry
	}
	return info, nil
}

// decentralizedNames is every secret name visible to an application that is
// held, at some scope, in a backend only a satellite can read. Any visible match
// counts, not only the one the scope walk picks today: a narrower secret can
// be added or deleted after the step sequence is saved, and a worker-run step
// must not reference a name that could then land there.
func (s *secretService) decentralizedNames(ctx context.Context, scope *resolvedScope) (map[string]bool, error) {
	rows, err := s.repo.GetVisibleToApplication(ctx, scope.org.ID, scope.group.ID, scope.app.ID)
	if err != nil {
		return nil, err
	}

	// The organization's own backends are all decentralized, so this has to see
	// them: otherwise a stdlib step could reference a secret the worker cannot
	// possibly read.
	view, err := s.backendsFor(ctx, scope.org)
	if err != nil {
		return nil, err
	}

	names := map[string]bool{}
	for _, row := range rows {
		instance, err := view.Lookup(row.Backend)
		if err != nil {
			// A backend that is no longer configured cannot be read from
			// anywhere, so it cannot make a worker-run step work either.
			names[row.Name] = true
			continue
		}
		if !instance.Centralized {
			names[row.Name] = true
		}
	}
	return names, nil
}

// PullJobSecrets is the only path by which a value leaves the control plane,
// and every check here narrows it: the job must exist in this organization
// and not have ended, the token must be the one minted for it and unexpired,
// each placeholder must be in the job's own map, and the backend must be one
// the control plane can reach. A decentralized backend's value is the satellite's
// to fetch itself; asking here for it is refused.
//
// Nothing about the values is logged or stored. The response is the only copy.
func (s *secretService) PullJobSecrets(ctx context.Context, orgPublicID, jobPublicID, jobToken uuid.UUID, tokens []string) (map[string]string, error) {
	org, err := s.orgRepo.GetByPublicID(ctx, orgPublicID)
	if err != nil {
		return nil, err
	}

	job, err := s.satelliteJobRepo.GetByPublicID(ctx, jobPublicID, org.ID)
	if err != nil {
		return nil, err
	}

	// A job is fetchable from dispatch until it ends. "pending" covers the
	// moment between the satellite receiving the job and its ack being processed.
	if job.Status != "pending" && job.Status != "running" {
		return nil, apperrors.NewPermissionDeniedError("this job is no longer running; its secrets can no longer be fetched")
	}
	if job.JobToken == nil || subtle.ConstantTimeCompare(job.JobToken[:], jobToken[:]) != 1 {
		return nil, apperrors.NewPermissionDeniedError("the job token does not match this job")
	}
	if job.JobTokenExpiresAt == nil || !time.Now().Before(*job.JobTokenExpiresAt) {
		return nil, apperrors.NewPermissionDeniedError("the job token has expired")
	}

	view, err := s.backendsFor(ctx, org)
	if err != nil {
		return nil, err
	}

	values := make(map[string]string, len(tokens))
	for _, token := range tokens {
		ref, ok := job.SecretTokens[token]
		if !ok {
			return nil, apperrors.NewPermissionDeniedError(fmt.Sprintf("token %q does not belong to this job", token))
		}

		instance, err := view.Lookup(ref.Backend)
		if err != nil {
			return nil, apperrors.NewPermissionDeniedError(fmt.Sprintf(
				"secret %s (%s scope) lives in backend %q, which is not configured", ref.SecretName, ref.Scope, ref.Backend))
		}
		backend, err := instance.Backend()
		if err != nil {
			return nil, apperrors.NewPermissionDeniedError(fmt.Sprintf(
				"secret %s (%s scope) lives in backend %q, which only the satellite can reach; resolve it there",
				ref.SecretName, ref.Scope, ref.Backend))
		}

		value, err := backend.Read(ctx, org.ID, ref.BackendKey)
		if err != nil {
			// Backend errors name key-ring ids and sentinels, never the
			// secret path or a value, so wrapping them is safe.
			return nil, fmt.Errorf("failed to read secret %s (%s scope) from backend %q: %w",
				ref.SecretName, ref.Scope, ref.Backend, err)
		}
		values[token] = value
	}
	return values, nil
}

// CreateOrganizationBackend declares a backend this organization can store
// secrets in.
//
// The name is checked against everything already visible to the organization,
// including the environment prefix each name maps to, because two backends
// sharing a prefix would have a satellite read both from one store. Building the
// merged view is what performs that check: the same code that refuses it here
// refuses it on every later lookup.
func (s *secretService) CreateOrganizationBackend(ctx context.Context, orgPublicID uuid.UUID, actor string, req dto.CreateOrganizationBackendRequestModel) (*dto.SecretBackendResponseModel, error) {
	org, err := s.orgRepo.GetByPublicID(ctx, orgPublicID)
	if err != nil {
		return nil, err
	}

	rows, err := s.orgBackendRepo.ListByOrganizationID(ctx, org.ID)
	if err != nil {
		return nil, err
	}

	declared := secrets.OrganizationInstance{Name: req.Name, Type: req.Type}
	view := s.backends.ForOrganization(org.Name, repository.DeclaredInstances(rows))
	if err := view.Accepts(declared); err != nil {
		return nil, apperrors.NewValidationError(err.Error())
	}

	created, err := s.orgBackendRepo.Create(ctx, org.ID, req.Name, req.Type, req.Description, actor)
	if err != nil {
		if ent.IsConstraintError(err) {
			// Two requests raced for the name. The unique index decided it.
			return nil, apperrors.NewValidationError(
				fmt.Sprintf("this organization already has a secret backend called %q", req.Name))
		}
		return nil, err
	}

	instance, err := s.backends.
		ForOrganization(org.Name, append(repository.DeclaredInstances(rows), declared)).
		Lookup(created.Name)
	if err != nil {
		return nil, err
	}
	response := toBackendDTO(instance, created.PublicID.String(), created.Description)
	return &response, nil
}

// DeleteOrganizationBackend removes a backend an organization declared.
//
// Secrets recorded as living in it are deliberately left alone. Deleting them
// would remove Launchbay's record of something that still exists in the store,
// which is the wrong side to be wrong on; instead they stop resolving, exactly
// as a reference to a deleted secret already does.
func (s *secretService) DeleteOrganizationBackend(ctx context.Context, orgPublicID, backendPublicID uuid.UUID) error {
	org, err := s.orgRepo.GetByPublicID(ctx, orgPublicID)
	if err != nil {
		return err
	}

	row, err := s.orgBackendRepo.GetByPublicID(ctx, backendPublicID, org.ID)
	if err != nil {
		return err
	}

	return s.orgBackendRepo.Delete(ctx, row.ID)
}

// SecretsInBackend is what the delete confirmation shows: every secret in this
// organization recorded as living in one backend, at any scope.
func (s *secretService) SecretsInBackend(ctx context.Context, orgPublicID, backendPublicID uuid.UUID) ([]dto.SecretListResponseModel, error) {
	org, err := s.orgRepo.GetByPublicID(ctx, orgPublicID)
	if err != nil {
		return nil, err
	}

	row, err := s.orgBackendRepo.GetByPublicID(ctx, backendPublicID, org.ID)
	if err != nil {
		return nil, err
	}

	rows, err := s.repo.GetAllInBackend(ctx, org.ID, row.Name)
	if err != nil {
		return nil, err
	}

	response := make([]dto.SecretListResponseModel, len(rows))
	for i, secret := range rows {
		response[i] = toSecretListDTO(secret)
	}
	return response, nil
}

// toBackendDTO describes one backend. The id and description are present only
// for a backend the organization owns: the id is what deletion addresses, and
// an operator's own configuration carries no description.
func toBackendDTO(instance *secrets.Instance, id, description string) dto.SecretBackendResponseModel {
	return dto.SecretBackendResponseModel{
		Name:                instance.Name,
		Type:                instance.Type,
		Centralized:         instance.Centralized,
		Writable:            instance.Capabilities.Writable,
		Verifiable:          instance.Capabilities.Verifiable,
		CanCreate:           instance.CanCreate(),
		CanVerify:           instance.CanVerify(),
		OwnedByOrganization: instance.OwnedByOrganization,
		ID:                  id,
		Description:         description,
		// Resolved here rather than in the client, so a listing carries the
		// variables a satellite actually reads instead of a rule for building
		// them. Only a create form, which has no saved name yet, has to build
		// its own.
		SatelliteSettings: satelliteSettingsFor(instance.Name, instance.Type),
	}
}

// ReferencedBy is where a secret is used: every application in its scope
// that it resolves for, with the secret entries of that application's target
// variables naming it and the step sequence's direct references to it.
//
// An application that sees a narrower secret of the same name is left out:
// its entries and references pin that one, not this. Deletion is allowed
// either way; this is what the user sees before deciding.
func (s *secretService) ReferencedBy(ctx context.Context, ref SecretScopeRef, secretPublicID uuid.UUID) ([]dto.SecretReferencedByResponseModel, error) {
	scope, err := s.resolveScope(ctx, ref)
	if err != nil {
		return nil, err
	}

	row, err := s.repo.GetByPublicIDForOwner(ctx, secretPublicID, scope.owner())
	if err != nil {
		return nil, err
	}

	applications, err := s.applicationsInScope(ctx, scope)
	if err != nil {
		return nil, err
	}

	references := []dto.SecretReferencedByResponseModel{}
	for _, application := range applications {
		paths, entries := usesIn(application, row.Name)
		if len(paths) == 0 && len(entries) == 0 {
			continue
		}

		group, err := s.groupOf(scope, application)
		if err != nil {
			return nil, err
		}

		// An application-scope secret is the narrowest there is, so only a
		// wider one can be shadowed here.
		if scope.app == nil {
			visible, err := s.VisibleSecrets(ctx, scope.org.ID, group.ID, application.ID)
			if err != nil {
				return nil, err
			}
			if winner := visible.WouldPin(row.Name); winner == nil || winner.ID != row.ID {
				continue
			}
		}

		references = append(references, dto.SecretReferencedByResponseModel{
			ApplicationID:         application.PublicID,
			ApplicationName:       application.Name,
			ApplicationGroupID:    group.PublicID,
			ApplicationGroupName:  group.Name,
			Paths:                 paths,
			TargetVariableEntries: entries,
		})
	}
	return references, nil
}

// usesIn is where one application uses a secret name: the paths in its step
// sequence referencing it directly, and its target variables' secret entries
// naming it. Both are empty lists, never nil, so a response says "none"
// rather than nothing.
func usesIn(application *ent.Application, name string) ([]string, []dto.SecretEntryUseResponseModel) {
	paths := []string{}
	for _, reference := range secrets.FindReferences(application.StepSequenceDefinition) {
		if reference.Name == name {
			paths = append(paths, reference.Path)
		}
	}

	entries := []dto.SecretEntryUseResponseModel{}
	for _, variable := range application.TargetVariables {
		for i, entry := range variable.Entries {
			if entry.Secret != name {
				continue
			}
			dimensions := entry.Dimensions
			if dimensions == nil {
				dimensions = map[string][]string{}
			}
			entries = append(entries, dto.SecretEntryUseResponseModel{
				TargetVariable: variable.Name,
				Entry:          i,
				Dimensions:     dimensions,
			})
		}
	}
	return paths, entries
}

// applicationsInScope is every application a secret at this scope is visible
// to: the application itself, the group's applications, or the organization's.
func (s *secretService) applicationsInScope(ctx context.Context, scope *resolvedScope) ([]*ent.Application, error) {
	switch {
	case scope.app != nil:
		return []*ent.Application{scope.app}, nil
	case scope.group != nil:
		return s.appRepo.GetAllByApplicationGroupID(ctx, scope.group.ID)
	default:
		// Each row names its group, and at this scope they differ.
		return s.appRepo.GetAllByOrganizationIDWithGroup(ctx, scope.org.ID)
	}
}

// groupOf names the application group an application belongs to. Above
// organization scope the scope already knows it; at organization scope the
// applications span groups and each carries its own.
func (s *secretService) groupOf(scope *resolvedScope, application *ent.Application) (*ent.ApplicationGroup, error) {
	if scope.group != nil {
		return scope.group, nil
	}
	if application.Edges.Applicationgroup != nil {
		return application.Edges.Applicationgroup, nil
	}
	return nil, fmt.Errorf("application %q is in no application group", application.Name)
}

// EffectiveSecrets is what an application resolves.
func (s *secretService) EffectiveSecrets(
	ctx context.Context,
	orgPublicID, appGroupPublicID, applicationPublicID uuid.UUID,
) ([]dto.EffectiveSecretResponseModel, error) {
	scope, err := s.resolveScope(ctx, ApplicationScope(orgPublicID, appGroupPublicID, applicationPublicID))
	if err != nil {
		return nil, err
	}

	visible, err := s.VisibleSecrets(ctx, scope.org.ID, scope.group.ID, scope.app.ID)
	if err != nil {
		return nil, err
	}

	effective := secrets.ResolveAll(visible.entries)
	response := make([]dto.EffectiveSecretResponseModel, 0, len(effective))
	for _, name := range sortedNames(effective) {
		row := visible.rows[effective[name]]
		paths, entries := usesIn(scope.app, name)
		response = append(response, dto.EffectiveSecretResponseModel{
			Name:                  row.Name,
			ID:                    row.PublicID,
			Scope:                 string(row.Scope),
			Backend:               row.Backend,
			Shadows:               toShadowedDTOs(visible.Shadowed(name)),
			Paths:                 paths,
			TargetVariableEntries: entries,
		})
	}
	return response, nil
}

// toShadowedDTOs is the secrets a winner hides, as the API names them; an
// empty list, never nil.
func toShadowedDTOs(rows []*ent.Secret) []dto.ShadowedSecretResponseModel {
	shadowed := make([]dto.ShadowedSecretResponseModel, len(rows))
	for i, row := range rows {
		shadowed[i] = dto.ShadowedSecretResponseModel{
			ID:      row.PublicID,
			Scope:   string(row.Scope),
			Backend: row.Backend,
		}
	}
	return shadowed
}

func sortedNames(effective map[string]int) []string {
	names := make([]string, 0, len(effective))
	for name := range effective {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// backendsFor is what one organization can use: the installation's backends
// filtered to it, plus the ones it declared for itself.
//
// Built per call rather than cached. An organization's backends are all
// decentralized, so nothing here is opened and there is no client to reuse; the
// cost is a query and a map over a handful of rows, and it cannot go stale.
func (s *secretService) backendsFor(ctx context.Context, org *ent.Organization) (*secrets.OrganizationRegistry, error) {
	rows, err := s.orgBackendRepo.ListByOrganizationID(ctx, org.ID)
	if err != nil {
		return nil, err
	}
	return s.backends.ForOrganization(org.Name, repository.DeclaredInstances(rows)), nil
}

// resolveBackend finds the backend a request named, defaulting to the built-in
// one when it named none.
func (s *secretService) resolveBackend(view *secrets.OrganizationRegistry, name string) (*secrets.Instance, error) {
	if name == "" {
		return view.Default(), nil
	}
	instance, err := view.Lookup(name)
	if err != nil {
		return nil, apperrors.NewValidationError(err.Error())
	}
	return instance, nil
}

// reachableBackend is the client for a backend the control plane can talk to.
func (s *secretService) reachableBackend(view *secrets.OrganizationRegistry, name string) (secrets.Backend, error) {
	instance, err := s.resolveBackend(view, name)
	if err != nil {
		return nil, err
	}
	return instance.Backend()
}

// createRefusal explains which half of "writable type on a centralized
// instance" the chosen backend fails, since the two have different remedies.
func createRefusal(instance *secrets.Instance) string {
	if !instance.Capabilities.Writable {
		return fmt.Sprintf("backend %q does not accept values written by Launchbay; register an existing path instead", instance.Name)
	}
	return fmt.Sprintf("backend %q is only reachable by the satellite running the deploy, so Launchbay cannot write to it; register an existing path instead", instance.Name)
}

// refuseBinding refuses a request that still sends a binding narrower than
// every deploy target. One that applies to every target is what a secret now
// means anyway, so it is ignored and an old client sending the default keeps
// working.
func refuseBinding(binding map[string][]string) error {
	if secrets.BindingIsAllValues(binding) {
		return nil
	}
	return apperrors.NewValidationError(secrets.BindingRemovedMessage)
}

// nameTaken says that a scope already holds a secret of this name.
func nameTaken(name string, scope *resolvedScope) error {
	return apperrors.NewValidationError(fmt.Sprintf(
		"this %s already has a secret called %s; a secret name is unique within its scope",
		strings.ReplaceAll(string(scope.secretsScope()), "_", " "), name))
}

func toSecretListDTO(row *ent.Secret) dto.SecretListResponseModel {
	return dto.SecretListResponseModel{
		ID:          row.PublicID,
		Name:        row.Name,
		Description: row.Description,
		Backend:     row.Backend,
		BackendKey:  row.BackendKey,
		Managed:     row.Managed,
		Verified:    row.Verified,
		CreatedBy:   row.CreatedBy,
		UpdatedBy:   row.UpdatedBy,
		CreatedAt:   row.CreatedAt,
		UpdatedAt:   row.UpdatedAt,
	}
}

func toSecretDetailDTO(row *ent.Secret) dto.SecretDetailResponseModel {
	return dto.SecretDetailResponseModel{
		ID:          row.PublicID,
		Name:        row.Name,
		Description: row.Description,
		Backend:     row.Backend,
		BackendKey:  row.BackendKey,
		Managed:     row.Managed,
		Verified:    row.Verified,
		CreatedBy:   row.CreatedBy,
		UpdatedBy:   row.UpdatedBy,
		CreatedAt:   row.CreatedAt,
		UpdatedAt:   row.UpdatedAt,
	}
}
