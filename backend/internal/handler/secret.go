package handler

import (
	"context"
	"net/http"

	"launchbay/ent"
	"launchbay/internal/auth"
	"launchbay/internal/dto"
	apperrors "launchbay/internal/errors"
	"launchbay/internal/middleware"
	"launchbay/internal/service"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"
)

// SecretHandler handles HTTP requests for application-scoped secrets.
//
// No route here returns a secret value, and none ever should: a secret is
// write-only through Launchbay. See adr/secrets/satellite-side-resolution.md.
type SecretHandler struct {
	service service.SecretService
}

// NewSecretHandler creates a new secret handler.
func NewSecretHandler(service service.SecretService) *SecretHandler {
	return &SecretHandler{service: service}
}

// ListSecretBackendsInput defines the input for ListBackends.
type ListSecretBackendsInput struct {
	OrgID uuid.UUID `path:"org_id" doc:"Organization ID"`
}

// ListSecretBackendsOutput defines the output for ListBackends.
type ListSecretBackendsOutput struct {
	Body []dto.SecretBackendResponseModel
}

// ListBackends handles GET /organizations/{org_id}/secret-backends
func (h *SecretHandler) ListBackends(ctx context.Context, input *ListSecretBackendsInput) (*ListSecretBackendsOutput, error) {
	if _, err := middleware.RequireAuth(ctx); err != nil {
		return nil, middleware.ConvertToHumaError(err)
	}

	backends, err := h.service.ListBackends(ctx, input.OrgID)
	if err != nil {
		return nil, secretError(err, "organization not found")
	}

	return &ListSecretBackendsOutput{Body: backends}, nil
}

// ListSecretsInput defines the input for listing an application's secrets.
type ListSecretsInput struct {
	OrgID         uuid.UUID `path:"org_id" doc:"Organization ID"`
	AppGroupID    uuid.UUID `path:"app_group_id" doc:"Application Group ID"`
	ApplicationID uuid.UUID `path:"application_id" doc:"Application ID"`
}

// Organization-scoped inputs.
type (
	// ListOrgSecretsInput lists an organization's own secrets.
	ListOrgSecretsInput struct {
		OrgID uuid.UUID `path:"org_id" doc:"Organization ID"`
	}
	// GetOrgSecretInput reads one of them.
	GetOrgSecretInput struct {
		OrgID    uuid.UUID `path:"org_id" doc:"Organization ID"`
		SecretID uuid.UUID `path:"secret_id" doc:"Secret ID"`
	}
	// CreateOrgSecretInput creates one.
	CreateOrgSecretInput struct {
		OrgID uuid.UUID `path:"org_id" doc:"Organization ID"`
		Body  dto.CreateSecretRequestModel
	}
	// UpdateOrgSecretInput changes one.
	UpdateOrgSecretInput struct {
		OrgID    uuid.UUID `path:"org_id" doc:"Organization ID"`
		SecretID uuid.UUID `path:"secret_id" doc:"Secret ID"`
		Body     dto.UpdateSecretRequestModel
	}
	// DeleteOrgSecretInput removes one.
	DeleteOrgSecretInput struct {
		OrgID    uuid.UUID `path:"org_id" doc:"Organization ID"`
		SecretID uuid.UUID `path:"secret_id" doc:"Secret ID"`
	}
)

// Application-group-scoped inputs.
type (
	// ListGroupSecretsInput lists an application group's own secrets.
	ListGroupSecretsInput struct {
		OrgID      uuid.UUID `path:"org_id" doc:"Organization ID"`
		AppGroupID uuid.UUID `path:"app_group_id" doc:"Application Group ID"`
	}
	// GetGroupSecretInput reads one of them.
	GetGroupSecretInput struct {
		OrgID      uuid.UUID `path:"org_id" doc:"Organization ID"`
		AppGroupID uuid.UUID `path:"app_group_id" doc:"Application Group ID"`
		SecretID   uuid.UUID `path:"secret_id" doc:"Secret ID"`
	}
	// CreateGroupSecretInput creates one.
	CreateGroupSecretInput struct {
		OrgID      uuid.UUID `path:"org_id" doc:"Organization ID"`
		AppGroupID uuid.UUID `path:"app_group_id" doc:"Application Group ID"`
		Body       dto.CreateSecretRequestModel
	}
	// UpdateGroupSecretInput changes one.
	UpdateGroupSecretInput struct {
		OrgID      uuid.UUID `path:"org_id" doc:"Organization ID"`
		AppGroupID uuid.UUID `path:"app_group_id" doc:"Application Group ID"`
		SecretID   uuid.UUID `path:"secret_id" doc:"Secret ID"`
		Body       dto.UpdateSecretRequestModel
	}
	// DeleteGroupSecretInput removes one.
	DeleteGroupSecretInput struct {
		OrgID      uuid.UUID `path:"org_id" doc:"Organization ID"`
		AppGroupID uuid.UUID `path:"app_group_id" doc:"Application Group ID"`
		SecretID   uuid.UUID `path:"secret_id" doc:"Secret ID"`
	}
)

// References inputs, one per scope. Each names the secret whose references are
// being listed; the scope decides which applications are searched.
type (
	// OrgSecretReferencesInput lists what references an organization secret.
	OrgSecretReferencesInput struct {
		OrgID    uuid.UUID `path:"org_id" doc:"Organization ID"`
		SecretID uuid.UUID `path:"secret_id" doc:"Secret ID"`
	}
	// GroupSecretReferencesInput lists what references a group secret.
	GroupSecretReferencesInput struct {
		OrgID      uuid.UUID `path:"org_id" doc:"Organization ID"`
		AppGroupID uuid.UUID `path:"app_group_id" doc:"Application Group ID"`
		SecretID   uuid.UUID `path:"secret_id" doc:"Secret ID"`
	}
	// SecretReferencesInput lists what references an application secret.
	SecretReferencesInput struct {
		OrgID         uuid.UUID `path:"org_id" doc:"Organization ID"`
		AppGroupID    uuid.UUID `path:"app_group_id" doc:"Application Group ID"`
		ApplicationID uuid.UUID `path:"application_id" doc:"Application ID"`
		SecretID      uuid.UUID `path:"secret_id" doc:"Secret ID"`
	}
)

// Organization backend inputs.
type (
	// CreateOrganizationBackendInput declares one.
	CreateOrganizationBackendInput struct {
		OrgID uuid.UUID `path:"org_id" doc:"Organization ID"`
		Body  dto.CreateOrganizationBackendRequestModel
	}
	// OrganizationBackendInput addresses one backend an organization declared,
	// for the two operations that do so: deleting it, and listing what points
	// at it first.
	OrganizationBackendInput struct {
		OrgID     uuid.UUID `path:"org_id" doc:"Organization ID"`
		BackendID uuid.UUID `path:"backend_id" doc:"Secret backend ID"`
	}
)

// BackendTypesInput asks what an organization may declare.
type BackendTypesInput struct {
	OrgID uuid.UUID `path:"org_id" doc:"Organization ID"`
}

// ListBackendTypesOutput defines the output for the declarable types.
type ListBackendTypesOutput struct {
	Body []dto.SecretBackendTypeResponseModel
}

// ListBackendTypes handles GET /organizations/{org_id}/secret-backend-types
func (h *SecretHandler) ListBackendTypes(ctx context.Context, input *BackendTypesInput) (*ListBackendTypesOutput, error) {
	if _, err := middleware.RequireAuth(ctx); err != nil {
		return nil, middleware.ConvertToHumaError(err)
	}

	return &ListBackendTypesOutput{Body: h.service.DeclarableBackendTypes()}, nil
}

// CreateSecretBackendOutput defines the output for declaring a backend.
type CreateSecretBackendOutput struct {
	Status int
	Body   dto.SecretBackendResponseModel
}

// DeleteSecretBackendOutput defines the output for removing one.
type DeleteSecretBackendOutput struct {
	Status int
}

// CreateOrganizationBackend handles POST /organizations/{org_id}/secret-backends
func (h *SecretHandler) CreateOrganizationBackend(ctx context.Context, input *CreateOrganizationBackendInput) (*CreateSecretBackendOutput, error) {
	authCtx, err := middleware.RequireAuth(ctx)
	if err != nil {
		return nil, middleware.ConvertToHumaError(err)
	}

	backend, err := h.service.CreateOrganizationBackend(ctx, input.OrgID, actorName(authCtx), input.Body)
	if err != nil {
		return nil, secretError(err, "organization not found")
	}

	return &CreateSecretBackendOutput{Status: http.StatusCreated, Body: *backend}, nil
}

// DeleteOrganizationBackend handles DELETE /organizations/{org_id}/secret-backends/{backend_id}
func (h *SecretHandler) DeleteOrganizationBackend(ctx context.Context, input *OrganizationBackendInput) (*DeleteSecretBackendOutput, error) {
	if _, err := middleware.RequireAuth(ctx); err != nil {
		return nil, middleware.ConvertToHumaError(err)
	}

	if err := h.service.DeleteOrganizationBackend(ctx, input.OrgID, input.BackendID); err != nil {
		return nil, secretError(err, "secret backend not found")
	}

	return &DeleteSecretBackendOutput{Status: http.StatusNoContent}, nil
}

// BackendSecrets handles GET /organizations/{org_id}/secret-backends/{backend_id}/secrets
func (h *SecretHandler) BackendSecrets(ctx context.Context, input *OrganizationBackendInput) (*ListSecretsOutput, error) {
	if _, err := middleware.RequireAuth(ctx); err != nil {
		return nil, middleware.ConvertToHumaError(err)
	}

	rows, err := h.service.SecretsInBackend(ctx, input.OrgID, input.BackendID)
	if err != nil {
		return nil, secretError(err, "secret backend not found")
	}

	return &ListSecretsOutput{Body: rows}, nil
}

// SecretReferencesOutput defines the output for the references endpoints.
type SecretReferencesOutput struct {
	Body []dto.SecretReferencedByResponseModel
}

// ListSecretsOutput defines the output for GetAll.
type ListSecretsOutput struct {
	Body []dto.SecretListResponseModel
}

// GetAll handles GET .../applications/{application_id}/secrets
func (h *SecretHandler) GetAll(ctx context.Context, input *ListSecretsInput) (*ListSecretsOutput, error) {
	if _, err := middleware.RequireAuth(ctx); err != nil {
		return nil, middleware.ConvertToHumaError(err)
	}

	rows, err := h.service.GetAll(ctx, service.ApplicationScope(input.OrgID, input.AppGroupID, input.ApplicationID))
	if err != nil {
		return nil, huma.Error404NotFound("application not found")
	}

	return &ListSecretsOutput{Body: rows}, nil
}

// GetSecretInput defines the input for GetByPublicID.
type GetSecretInput struct {
	OrgID         uuid.UUID `path:"org_id" doc:"Organization ID"`
	AppGroupID    uuid.UUID `path:"app_group_id" doc:"Application Group ID"`
	ApplicationID uuid.UUID `path:"application_id" doc:"Application ID"`
	SecretID      uuid.UUID `path:"secret_id" doc:"Secret ID"`
}

// GetSecretOutput defines the output for GetByPublicID.
type GetSecretOutput struct {
	Body dto.SecretDetailResponseModel
}

// GetByPublicID handles GET .../secrets/{secret_id}
func (h *SecretHandler) GetByPublicID(ctx context.Context, input *GetSecretInput) (*GetSecretOutput, error) {
	if _, err := middleware.RequireAuth(ctx); err != nil {
		return nil, middleware.ConvertToHumaError(err)
	}

	row, err := h.service.GetByPublicID(ctx, service.ApplicationScope(input.OrgID, input.AppGroupID, input.ApplicationID), input.SecretID)
	if err != nil {
		return nil, huma.Error404NotFound("secret not found")
	}

	return &GetSecretOutput{Body: *row}, nil
}

// CreateSecretInput defines the input for Create.
type CreateSecretInput struct {
	OrgID         uuid.UUID `path:"org_id" doc:"Organization ID"`
	AppGroupID    uuid.UUID `path:"app_group_id" doc:"Application Group ID"`
	ApplicationID uuid.UUID `path:"application_id" doc:"Application ID"`
	Body          dto.CreateSecretRequestModel
}

// CreateSecretOutput defines the output for Create.
type CreateSecretOutput struct {
	Status int
	Body   dto.SecretDetailResponseModel
}

// Create handles POST .../applications/{application_id}/secrets
func (h *SecretHandler) Create(ctx context.Context, input *CreateSecretInput) (*CreateSecretOutput, error) {
	authCtx, err := middleware.RequireAuth(ctx)
	if err != nil {
		return nil, middleware.ConvertToHumaError(err)
	}

	row, err := h.service.Create(ctx, service.ApplicationScope(input.OrgID, input.AppGroupID, input.ApplicationID), actorName(authCtx), input.Body)
	if err != nil {
		return nil, secretError(err, "application not found")
	}

	return &CreateSecretOutput{Status: http.StatusCreated, Body: *row}, nil
}

// UpdateSecretInput defines the input for Update.
type UpdateSecretInput struct {
	OrgID         uuid.UUID `path:"org_id" doc:"Organization ID"`
	AppGroupID    uuid.UUID `path:"app_group_id" doc:"Application Group ID"`
	ApplicationID uuid.UUID `path:"application_id" doc:"Application ID"`
	SecretID      uuid.UUID `path:"secret_id" doc:"Secret ID"`
	Body          dto.UpdateSecretRequestModel
}

// UpdateSecretOutput defines the output for Update.
type UpdateSecretOutput struct {
	Body dto.SecretDetailResponseModel
}

// Update handles PUT .../secrets/{secret_id}
func (h *SecretHandler) Update(ctx context.Context, input *UpdateSecretInput) (*UpdateSecretOutput, error) {
	authCtx, err := middleware.RequireAuth(ctx)
	if err != nil {
		return nil, middleware.ConvertToHumaError(err)
	}

	row, err := h.service.Update(ctx, service.ApplicationScope(input.OrgID, input.AppGroupID, input.ApplicationID), input.SecretID, actorName(authCtx), input.Body)
	if err != nil {
		return nil, secretError(err, "secret not found")
	}

	return &UpdateSecretOutput{Body: *row}, nil
}

// DeleteSecretInput defines the input for Delete.
type DeleteSecretInput struct {
	OrgID         uuid.UUID `path:"org_id" doc:"Organization ID"`
	AppGroupID    uuid.UUID `path:"app_group_id" doc:"Application Group ID"`
	ApplicationID uuid.UUID `path:"application_id" doc:"Application ID"`
	SecretID      uuid.UUID `path:"secret_id" doc:"Secret ID"`
}

// DeleteSecretOutput defines the output for Delete.
type DeleteSecretOutput struct {
	Status int
}

// Delete handles DELETE .../secrets/{secret_id}
func (h *SecretHandler) Delete(ctx context.Context, input *DeleteSecretInput) (*DeleteSecretOutput, error) {
	if _, err := middleware.RequireAuth(ctx); err != nil {
		return nil, middleware.ConvertToHumaError(err)
	}

	if err := h.service.Delete(ctx, service.ApplicationScope(input.OrgID, input.AppGroupID, input.ApplicationID), input.SecretID); err != nil {
		return nil, secretError(err, "secret not found")
	}

	return &DeleteSecretOutput{Status: http.StatusNoContent}, nil
}

// OrgSecretReferences handles GET /organizations/{org_id}/secrets/{secret_id}/references
func (h *SecretHandler) OrgSecretReferences(ctx context.Context, input *OrgSecretReferencesInput) (*SecretReferencesOutput, error) {
	return h.references(ctx, service.OrganizationScope(input.OrgID), input.SecretID)
}

// GroupSecretReferences handles the same for an application group's secret.
func (h *SecretHandler) GroupSecretReferences(ctx context.Context, input *GroupSecretReferencesInput) (*SecretReferencesOutput, error) {
	return h.references(ctx, service.ApplicationGroupScope(input.OrgID, input.AppGroupID), input.SecretID)
}

// SecretReferences handles the same for an application's own secret.
func (h *SecretHandler) SecretReferences(ctx context.Context, input *SecretReferencesInput) (*SecretReferencesOutput, error) {
	return h.references(ctx, service.ApplicationScope(input.OrgID, input.AppGroupID, input.ApplicationID), input.SecretID)
}

func (h *SecretHandler) references(ctx context.Context, scope service.SecretScopeRef, secretID uuid.UUID) (*SecretReferencesOutput, error) {
	if _, err := middleware.RequireAuth(ctx); err != nil {
		return nil, middleware.ConvertToHumaError(err)
	}

	rows, err := h.service.ReferencedBy(ctx, scope, secretID)
	if err != nil {
		return nil, secretError(err, "secret not found")
	}

	return &SecretReferencesOutput{Body: rows}, nil
}

// secretError maps a service failure onto an HTTP response. A row that is not
// there is a 404 rather than an unexplained 500; everything else keeps the
// typed-error mapping the rest of the API uses.
func secretError(err error, notFound string) error {
	if ent.IsNotFound(err) {
		return huma.Error404NotFound(notFound)
	}
	if apperrors.IsValidationError(err) {
		return huma.Error400BadRequest(err.Error())
	}
	return middleware.ConvertToHumaError(err)
}

// actorName is who to record as having made a change. An API key has no
// username, so it is recorded by its prefix rather than left blank.
func actorName(authCtx *auth.AuthContext) string {
	if authCtx == nil {
		return ""
	}
	if authCtx.Username != "" {
		return authCtx.Username
	}
	if authCtx.APIKeyPrefix != "" {
		return "api-key:" + authCtx.APIKeyPrefix
	}
	return ""
}

// PullJobSecretsInput defines the input for PullJobSecrets.
type PullJobSecretsInput struct {
	OrgID uuid.UUID `path:"organization_id" doc:"Organization ID"`
	JobID uuid.UUID `path:"job_id" doc:"Satellite job ID"`
	Body  dto.PullJobSecretsRequestModel
}

// PullJobSecretsOutput defines the output for PullJobSecrets.
type PullJobSecretsOutput struct {
	Body dto.PullJobSecretsResponseModel
}

// PullJobSecrets handles POST /organizations/{organization_id}/satellites/jobs/{job_id}/secrets
//
// The caller authenticates as the satellite (its API key, which the organization
// scope middleware checks like any other route) and proves it holds the job by
// presenting the job token. Every refusal is a 403 without values.
func (h *SecretHandler) PullJobSecrets(ctx context.Context, input *PullJobSecretsInput) (*PullJobSecretsOutput, error) {
	authCtx, err := middleware.RequireAuth(ctx)
	if err != nil {
		return nil, middleware.ConvertToHumaError(err)
	}
	// Satellites authenticate with API keys. A user's bearer token holding a job
	// token would only ever mean the token had leaked; refuse rather than
	// let a leaked token be spent from a browser.
	if authCtx.AuthType != auth.AuthTypeAPIKey {
		return nil, huma.Error403Forbidden("secret values are served to satellites only; authenticate with the satellite's API key")
	}

	values, err := h.service.PullJobSecrets(ctx, input.OrgID, input.JobID, input.Body.JobToken, input.Body.Tokens)
	if err != nil {
		if ent.IsNotFound(err) {
			return nil, huma.Error404NotFound("job not found")
		}
		return nil, middleware.ConvertToHumaError(err)
	}

	return &PullJobSecretsOutput{Body: dto.PullJobSecretsResponseModel{Values: values}}, nil
}

// RegisterRoutes registers the secret routes.
func (h *SecretHandler) RegisterRoutes(api huma.API) {
	const collection = "/organizations/{org_id}/application-groups/{app_group_id}/applications/{application_id}/secrets"
	const item = collection + "/{secret_id}"

	huma.Register(api, huma.Operation{
		OperationID: "list-secret-backends",
		Method:      http.MethodGet,
		Path:        "/organizations/{org_id}/secret-backends",
		Summary:     "List the secret backends this organization may use",
		Description: "Each backend reports whether a secret can be created in it by supplying a value, " +
			"or only registered by pointing at a path that already holds a value there.",
		Tags: []string{"Secrets"},
		Security: []map[string][]string{
			{"bearerAuth": {}},
			{"apiKeyAuth": {}},
		},
	}, h.ListBackends)

	huma.Register(api, huma.Operation{
		OperationID: "list-secret-backend-types",
		Method:      http.MethodGet,
		Path:        "/organizations/{org_id}/secret-backend-types",
		Summary:     "List the secret backend types this organization may declare",
		Description: "The types a backend can be created with here, and the environment variables a satellite must be equipped with for each. A type only Launchbay itself can reach is not among them.",
		Tags:        []string{"Secrets"},
		Security: []map[string][]string{
			{"bearerAuth": {}},
			{"apiKeyAuth": {}},
		},
	}, h.ListBackendTypes)

	huma.Register(api, huma.Operation{
		OperationID:   "create-organization-secret-backend",
		Method:        http.MethodPost,
		Path:          "/organizations/{org_id}/secret-backends",
		Summary:       "Declare a secret backend for this organization",
		Description:   backendDescription,
		DefaultStatus: http.StatusCreated,
		Tags:          []string{"Secrets"},
		Security: []map[string][]string{
			{"bearerAuth": {}},
			{"apiKeyAuth": {}},
		},
	}, h.CreateOrganizationBackend)

	huma.Register(api, huma.Operation{
		OperationID:   "delete-organization-secret-backend",
		Method:        http.MethodDelete,
		Path:          "/organizations/{org_id}/secret-backends/{backend_id}",
		Summary:       "Remove a secret backend this organization declared",
		Description:   "Secrets recorded as living in it are left alone and stop resolving, which is what a reference to a deleted secret already does.",
		DefaultStatus: http.StatusNoContent,
		Tags:          []string{"Secrets"},
		Security: []map[string][]string{
			{"bearerAuth": {}},
			{"apiKeyAuth": {}},
		},
	}, h.DeleteOrganizationBackend)

	huma.Register(api, huma.Operation{
		OperationID: "list-secret-backend-secrets",
		Method:      http.MethodGet,
		Path:        "/organizations/{org_id}/secret-backends/{backend_id}/secrets",
		Summary:     "List the secrets recorded as living in one backend",
		Description: "What deleting the backend would leave unresolvable. Values are never returned.",
		Tags:        []string{"Secrets"},
		Security: []map[string][]string{
			{"bearerAuth": {}},
			{"apiKeyAuth": {}},
		},
	}, h.BackendSecrets)

	huma.Register(api, huma.Operation{
		OperationID: "list-organization-secrets",
		Method:      http.MethodGet,
		Path:        "/organizations/{org_id}/secrets",
		Summary:     "List secrets owned by this organization",
		Description: "Secret values are never returned. Secrets owned by narrower scopes are not listed here.",
		Tags:        []string{"Secrets"},
		Security: []map[string][]string{
			{"bearerAuth": {}},
			{"apiKeyAuth": {}},
		},
	}, h.ListOrgSecrets)

	huma.Register(api, huma.Operation{
		OperationID: "get-organization-secret",
		Method:      http.MethodGet,
		Path:        "/organizations/{org_id}/secrets/{secret_id}",
		Summary:     "Get a organization secret by ID",
		Description: "Secret values are never returned.",
		Tags:        []string{"Secrets"},
		Security: []map[string][]string{
			{"bearerAuth": {}},
			{"apiKeyAuth": {}},
		},
	}, h.GetOrgSecret)

	huma.Register(api, huma.Operation{
		OperationID:   "create-organization-secret",
		Method:        http.MethodPost,
		Path:          "/organizations/{org_id}/secrets",
		Summary:       "Create a secret owned by this organization",
		Description:   "Every application in this scope can reference the secret, unless a narrower scope defines the same name.",
		DefaultStatus: http.StatusCreated,
		Tags:          []string{"Secrets"},
		Security: []map[string][]string{
			{"bearerAuth": {}},
			{"apiKeyAuth": {}},
		},
	}, h.CreateOrgSecret)

	huma.Register(api, huma.Operation{
		OperationID: "update-organization-secret",
		Method:      http.MethodPut,
		Path:        "/organizations/{org_id}/secrets/{secret_id}",
		Summary:     "Update a organization secret",
		Tags:        []string{"Secrets"},
		Security: []map[string][]string{
			{"bearerAuth": {}},
			{"apiKeyAuth": {}},
		},
	}, h.UpdateOrgSecret)

	huma.Register(api, huma.Operation{
		OperationID:   "delete-organization-secret",
		Method:        http.MethodDelete,
		Path:          "/organizations/{org_id}/secrets/{secret_id}",
		Summary:       "Delete a organization secret",
		DefaultStatus: http.StatusNoContent,
		Tags:          []string{"Secrets"},
		Security: []map[string][]string{
			{"bearerAuth": {}},
			{"apiKeyAuth": {}},
		},
	}, h.DeleteOrgSecret)

	huma.Register(api, huma.Operation{
		OperationID: "list-organization-secret-references",
		Method:      http.MethodGet,
		Path:        "/organizations/{org_id}/secrets/{secret_id}/references",
		Summary:     "List where this organization secret is used",
		Description: referencesDescription,
		Tags:        []string{"Secrets"},
		Security: []map[string][]string{
			{"bearerAuth": {}},
			{"apiKeyAuth": {}},
		},
	}, h.OrgSecretReferences)

	huma.Register(api, huma.Operation{
		OperationID: "list-application-group-secrets",
		Method:      http.MethodGet,
		Path:        "/organizations/{org_id}/application-groups/{app_group_id}/secrets",
		Summary:     "List secrets owned by this application group",
		Description: "Secret values are never returned. Secrets owned by narrower scopes are not listed here.",
		Tags:        []string{"Secrets"},
		Security: []map[string][]string{
			{"bearerAuth": {}},
			{"apiKeyAuth": {}},
		},
	}, h.ListGroupSecrets)

	huma.Register(api, huma.Operation{
		OperationID: "get-application-group-secret",
		Method:      http.MethodGet,
		Path:        "/organizations/{org_id}/application-groups/{app_group_id}/secrets/{secret_id}",
		Summary:     "Get a application group secret by ID",
		Description: "Secret values are never returned.",
		Tags:        []string{"Secrets"},
		Security: []map[string][]string{
			{"bearerAuth": {}},
			{"apiKeyAuth": {}},
		},
	}, h.GetGroupSecret)

	huma.Register(api, huma.Operation{
		OperationID:   "create-application-group-secret",
		Method:        http.MethodPost,
		Path:          "/organizations/{org_id}/application-groups/{app_group_id}/secrets",
		Summary:       "Create a secret owned by this application group",
		Description:   "Every application in this scope can reference the secret, unless a narrower scope defines the same name.",
		DefaultStatus: http.StatusCreated,
		Tags:          []string{"Secrets"},
		Security: []map[string][]string{
			{"bearerAuth": {}},
			{"apiKeyAuth": {}},
		},
	}, h.CreateGroupSecret)

	huma.Register(api, huma.Operation{
		OperationID: "update-application-group-secret",
		Method:      http.MethodPut,
		Path:        "/organizations/{org_id}/application-groups/{app_group_id}/secrets/{secret_id}",
		Summary:     "Update a application group secret",
		Tags:        []string{"Secrets"},
		Security: []map[string][]string{
			{"bearerAuth": {}},
			{"apiKeyAuth": {}},
		},
	}, h.UpdateGroupSecret)

	huma.Register(api, huma.Operation{
		OperationID:   "delete-application-group-secret",
		Method:        http.MethodDelete,
		Path:          "/organizations/{org_id}/application-groups/{app_group_id}/secrets/{secret_id}",
		Summary:       "Delete a application group secret",
		DefaultStatus: http.StatusNoContent,
		Tags:          []string{"Secrets"},
		Security: []map[string][]string{
			{"bearerAuth": {}},
			{"apiKeyAuth": {}},
		},
	}, h.DeleteGroupSecret)

	huma.Register(api, huma.Operation{
		OperationID: "list-application-group-secret-references",
		Method:      http.MethodGet,
		Path:        "/organizations/{org_id}/application-groups/{app_group_id}/secrets/{secret_id}/references",
		Summary:     "List where this application group secret is used",
		Description: referencesDescription,
		Tags:        []string{"Secrets"},
		Security: []map[string][]string{
			{"bearerAuth": {}},
			{"apiKeyAuth": {}},
		},
	}, h.GroupSecretReferences)

	huma.Register(api, huma.Operation{
		OperationID: "pull-job-secrets",
		Method:      http.MethodPost,
		Path:        "/organizations/{organization_id}/satellites/jobs/{job_id}/secrets",
		Summary:     "Fetch the values behind a running job's secret placeholders",
		Description: "For satellites. Serves only the tokens in this job's own map, only while the job runs, " +
			"only from backends the control plane can reach, and only to the holder of the job token. " +
			"This is the one response in the API that carries secret values; it is never logged or stored.",
		Tags: []string{"Secrets", "Satellites"},
		Security: []map[string][]string{
			{"apiKeyAuth": {}},
			{"bearerAuth": {}},
		},
	}, h.PullJobSecrets)

	huma.Register(api, huma.Operation{
		OperationID: "get-effective-secrets",
		Method:      http.MethodGet,
		Path:        "/organizations/{org_id}/application-groups/{app_group_id}/applications/{application_id}/effective-secrets",
		Summary:     "List the secrets an application resolves",
		Description: "Every visible name with the scope it resolves from, the wider scopes it shadows, and where this application uses it " +
			"(target variable entries naming it and direct references in the step sequence). The same on every deploy target. " +
			"Names and sources only; never values or secret paths.",
		Tags: []string{"Secrets"},
		Security: []map[string][]string{
			{"bearerAuth": {}},
			{"apiKeyAuth": {}},
		},
	}, h.EffectiveSecrets)

	huma.Register(api, huma.Operation{
		OperationID: "list-secrets",
		Method:      http.MethodGet,
		Path:        collection,
		Summary:     "List secrets for an application",
		Description: "Secret values are never returned. Only names and where the value is stored.",
		Tags:        []string{"Secrets"},
		Security: []map[string][]string{
			{"bearerAuth": {}},
			{"apiKeyAuth": {}},
		},
	}, h.GetAll)

	huma.Register(api, huma.Operation{
		OperationID: "get-secret",
		Method:      http.MethodGet,
		Path:        item,
		Summary:     "Get a secret by ID",
		Description: "Secret values are never returned.",
		Tags:        []string{"Secrets"},
		Security: []map[string][]string{
			{"bearerAuth": {}},
			{"apiKeyAuth": {}},
		},
	}, h.GetByPublicID)

	huma.Register(api, huma.Operation{
		OperationID:   "create-secret",
		Method:        http.MethodPost,
		Path:          collection,
		Summary:       "Create a secret for an application",
		Description:   "The value is encrypted at rest and cannot be read back through any endpoint.",
		DefaultStatus: http.StatusCreated,
		Tags:          []string{"Secrets"},
		Security: []map[string][]string{
			{"bearerAuth": {}},
			{"apiKeyAuth": {}},
		},
	}, h.Create)

	huma.Register(api, huma.Operation{
		OperationID: "update-secret",
		Method:      http.MethodPut,
		Path:        item,
		Summary:     "Update a secret's description, value or path",
		Tags:        []string{"Secrets"},
		Security: []map[string][]string{
			{"bearerAuth": {}},
			{"apiKeyAuth": {}},
		},
	}, h.Update)

	huma.Register(api, huma.Operation{
		OperationID:   "delete-secret",
		Method:        http.MethodDelete,
		Path:          item,
		Summary:       "Delete a secret",
		DefaultStatus: http.StatusNoContent,
		Tags:          []string{"Secrets"},
		Security: []map[string][]string{
			{"bearerAuth": {}},
			{"apiKeyAuth": {}},
		},
	}, h.Delete)

	huma.Register(api, huma.Operation{
		OperationID: "list-secret-references",
		Method:      http.MethodGet,
		Path:        item + "/references",
		Summary:     "List where this secret is used",
		Description: referencesDescription,
		Tags:        []string{"Secrets"},
		Security: []map[string][]string{
			{"bearerAuth": {}},
			{"apiKeyAuth": {}},
		},
	}, h.SecretReferences)
}

// referencesDescription is the same caveat on all three scopes: the endpoint
// matches names, and says nothing about whether a deletion would break a
// deploy.
// backendDescription is the caveat on declaring one: an organization's own
// backend is always decentralized, so Launchbay records that it exists and
// never reads it.
const backendDescription = "A backend declared here is always decentralized: Launchbay holds no connection details for it and never reads it. " +
	"The satellite running a deploy reads the store, using settings named after this backend. " +
	"The name must not collide with any backend already visible to this organization, including after it is uppercased with hyphens as underscores."

const referencesDescription = "Where the secret is used: each application in its scope that it resolves for, " +
	"with that application's target variable entries naming it and its step sequence's direct references to it. " +
	"An application that sees a narrower secret of the same name uses that one and is not listed. " +
	"Deleting a secret is always allowed; this is what to look at first."

// The organization and application-group scopes reuse the same service, so
// these handlers only differ in which scope they name and what a miss is
// called. Their bodies and responses are the application ones.

// ListOrgSecrets handles GET /organizations/{org_id}/secrets
func (h *SecretHandler) ListOrgSecrets(ctx context.Context, input *ListOrgSecretsInput) (*ListSecretsOutput, error) {
	if _, err := middleware.RequireAuth(ctx); err != nil {
		return nil, middleware.ConvertToHumaError(err)
	}
	rows, err := h.service.GetAll(ctx, service.OrganizationScope(input.OrgID))
	if err != nil {
		return nil, secretError(err, "organization not found")
	}
	return &ListSecretsOutput{Body: rows}, nil
}

// GetOrgSecret handles GET /organizations/{org_id}/secrets/{secret_id}
func (h *SecretHandler) GetOrgSecret(ctx context.Context, input *GetOrgSecretInput) (*GetSecretOutput, error) {
	if _, err := middleware.RequireAuth(ctx); err != nil {
		return nil, middleware.ConvertToHumaError(err)
	}
	row, err := h.service.GetByPublicID(ctx, service.OrganizationScope(input.OrgID), input.SecretID)
	if err != nil {
		return nil, secretError(err, "secret not found")
	}
	return &GetSecretOutput{Body: *row}, nil
}

// CreateOrgSecret handles POST /organizations/{org_id}/secrets
func (h *SecretHandler) CreateOrgSecret(ctx context.Context, input *CreateOrgSecretInput) (*CreateSecretOutput, error) {
	authCtx, err := middleware.RequireAuth(ctx)
	if err != nil {
		return nil, middleware.ConvertToHumaError(err)
	}
	row, err := h.service.Create(ctx, service.OrganizationScope(input.OrgID), actorName(authCtx), input.Body)
	if err != nil {
		return nil, secretError(err, "organization not found")
	}
	return &CreateSecretOutput{Status: http.StatusCreated, Body: *row}, nil
}

// UpdateOrgSecret handles PUT /organizations/{org_id}/secrets/{secret_id}
func (h *SecretHandler) UpdateOrgSecret(ctx context.Context, input *UpdateOrgSecretInput) (*UpdateSecretOutput, error) {
	authCtx, err := middleware.RequireAuth(ctx)
	if err != nil {
		return nil, middleware.ConvertToHumaError(err)
	}
	row, err := h.service.Update(ctx, service.OrganizationScope(input.OrgID), input.SecretID, actorName(authCtx), input.Body)
	if err != nil {
		return nil, secretError(err, "secret not found")
	}
	return &UpdateSecretOutput{Body: *row}, nil
}

// DeleteOrgSecret handles DELETE /organizations/{org_id}/secrets/{secret_id}
func (h *SecretHandler) DeleteOrgSecret(ctx context.Context, input *DeleteOrgSecretInput) (*DeleteSecretOutput, error) {
	if _, err := middleware.RequireAuth(ctx); err != nil {
		return nil, middleware.ConvertToHumaError(err)
	}
	if err := h.service.Delete(ctx, service.OrganizationScope(input.OrgID), input.SecretID); err != nil {
		return nil, secretError(err, "secret not found")
	}
	return &DeleteSecretOutput{Status: http.StatusNoContent}, nil
}

// ListGroupSecrets handles GET .../application-groups/{app_group_id}/secrets
func (h *SecretHandler) ListGroupSecrets(ctx context.Context, input *ListGroupSecretsInput) (*ListSecretsOutput, error) {
	if _, err := middleware.RequireAuth(ctx); err != nil {
		return nil, middleware.ConvertToHumaError(err)
	}
	rows, err := h.service.GetAll(ctx, service.ApplicationGroupScope(input.OrgID, input.AppGroupID))
	if err != nil {
		return nil, secretError(err, "application group not found")
	}
	return &ListSecretsOutput{Body: rows}, nil
}

// GetGroupSecret handles GET .../application-groups/{app_group_id}/secrets/{secret_id}
func (h *SecretHandler) GetGroupSecret(ctx context.Context, input *GetGroupSecretInput) (*GetSecretOutput, error) {
	if _, err := middleware.RequireAuth(ctx); err != nil {
		return nil, middleware.ConvertToHumaError(err)
	}
	row, err := h.service.GetByPublicID(ctx, service.ApplicationGroupScope(input.OrgID, input.AppGroupID), input.SecretID)
	if err != nil {
		return nil, secretError(err, "secret not found")
	}
	return &GetSecretOutput{Body: *row}, nil
}

// CreateGroupSecret handles POST .../application-groups/{app_group_id}/secrets
func (h *SecretHandler) CreateGroupSecret(ctx context.Context, input *CreateGroupSecretInput) (*CreateSecretOutput, error) {
	authCtx, err := middleware.RequireAuth(ctx)
	if err != nil {
		return nil, middleware.ConvertToHumaError(err)
	}
	row, err := h.service.Create(ctx, service.ApplicationGroupScope(input.OrgID, input.AppGroupID), actorName(authCtx), input.Body)
	if err != nil {
		return nil, secretError(err, "application group not found")
	}
	return &CreateSecretOutput{Status: http.StatusCreated, Body: *row}, nil
}

// UpdateGroupSecret handles PUT .../application-groups/{app_group_id}/secrets/{secret_id}
func (h *SecretHandler) UpdateGroupSecret(ctx context.Context, input *UpdateGroupSecretInput) (*UpdateSecretOutput, error) {
	authCtx, err := middleware.RequireAuth(ctx)
	if err != nil {
		return nil, middleware.ConvertToHumaError(err)
	}
	row, err := h.service.Update(ctx, service.ApplicationGroupScope(input.OrgID, input.AppGroupID), input.SecretID, actorName(authCtx), input.Body)
	if err != nil {
		return nil, secretError(err, "secret not found")
	}
	return &UpdateSecretOutput{Body: *row}, nil
}

// DeleteGroupSecret handles DELETE .../application-groups/{app_group_id}/secrets/{secret_id}
func (h *SecretHandler) DeleteGroupSecret(ctx context.Context, input *DeleteGroupSecretInput) (*DeleteSecretOutput, error) {
	if _, err := middleware.RequireAuth(ctx); err != nil {
		return nil, middleware.ConvertToHumaError(err)
	}
	if err := h.service.Delete(ctx, service.ApplicationGroupScope(input.OrgID, input.AppGroupID), input.SecretID); err != nil {
		return nil, secretError(err, "secret not found")
	}
	return &DeleteSecretOutput{Status: http.StatusNoContent}, nil
}

// EffectiveSecretsInput defines the input for EffectiveSecrets.
type EffectiveSecretsInput struct {
	OrgID         uuid.UUID `path:"org_id" doc:"Organization ID"`
	AppGroupID    uuid.UUID `path:"app_group_id" doc:"Application Group ID"`
	ApplicationID uuid.UUID `path:"application_id" doc:"Application ID"`
}

// EffectiveSecretsOutput defines the output for EffectiveSecrets.
type EffectiveSecretsOutput struct {
	Body []dto.EffectiveSecretResponseModel
}

// EffectiveSecrets handles GET .../applications/{application_id}/effective-secrets
func (h *SecretHandler) EffectiveSecrets(ctx context.Context, input *EffectiveSecretsInput) (*EffectiveSecretsOutput, error) {
	if _, err := middleware.RequireAuth(ctx); err != nil {
		return nil, middleware.ConvertToHumaError(err)
	}

	rows, err := h.service.EffectiveSecrets(ctx, input.OrgID, input.AppGroupID, input.ApplicationID)
	if err != nil {
		return nil, secretError(err, "application not found")
	}

	return &EffectiveSecretsOutput{Body: rows}, nil
}
