package handler

import (
	"context"
	"errors"
	"launchbay/ent"
	"launchbay/internal/dto"
	apperrors "launchbay/internal/errors"
	"launchbay/internal/middleware"
	"launchbay/internal/precondition"
	"launchbay/internal/service"
	"launchbay/internal/validation"
	"net/http"
	"strings"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"
)

// ApplicationHandler handles HTTP requests for applications
type ApplicationHandler struct {
	service                   service.ApplicationService
	stepSequenceSchemaService service.StepSequenceSchemaService
	stepSequenceService       service.StepSequenceService
}

// NewApplicationHandler creates a new application handler
func NewApplicationHandler(service service.ApplicationService, stepSequenceSchemaService service.StepSequenceSchemaService, stepSequenceService service.StepSequenceService) *ApplicationHandler {
	return &ApplicationHandler{
		service:                   service,
		stepSequenceSchemaService: stepSequenceSchemaService,
		stepSequenceService:       stepSequenceService,
	}
}

// GetAllApplicationsInput defines the input for GetAll
type GetAllApplicationsInput struct {
	OrgID      uuid.UUID `path:"org_id" doc:"Organization ID"`
	AppGroupID uuid.UUID `path:"app_group_id" doc:"Application Group ID"`
}

// GetAllApplicationsOutput defines the output for GetAll
type GetAllApplicationsOutput struct {
	Body []dto.ApplicationListResponseModel
}

// GetAll handles GET /organizations/{org_id}/application-groups/{app_group_id}/applications
func (h *ApplicationHandler) GetAll(ctx context.Context, input *GetAllApplicationsInput) (*GetAllApplicationsOutput, error) {
	_, err := middleware.RequireAuth(ctx)
	if err != nil {
		return nil, middleware.ConvertToHumaError(err)
	}

	applications, err := h.service.GetAllByApplicationGroupPublicID(ctx, input.OrgID, input.AppGroupID)
	if err != nil {
		return nil, huma.Error404NotFound("application group not found")
	}

	return &GetAllApplicationsOutput{Body: applications}, nil
}

// GetApplicationByIDInput defines the input for GetByPublicID
type GetApplicationByIDInput struct {
	OrgID      uuid.UUID `path:"org_id" doc:"Organization ID"`
	AppGroupID uuid.UUID `path:"app_group_id" doc:"Application Group ID"`
	ID         uuid.UUID `path:"application_id" doc:"Application ID"`
}

// GetApplicationByIDOutput defines the output for GetByPublicID
type GetApplicationByIDOutput struct {
	ETag string `header:"ETag" doc:"ETag of the application's settings, to send as If-Match when updating or deleting it"`
	Body dto.ApplicationDetailResponseModel
}

// GetByPublicID handles GET /organizations/{org_id}/application-groups/{app_group_id}/applications/{id}
func (h *ApplicationHandler) GetByPublicID(ctx context.Context, input *GetApplicationByIDInput) (*GetApplicationByIDOutput, error) {
	_, err := middleware.RequireAuth(ctx)
	if err != nil {
		return nil, middleware.ConvertToHumaError(err)
	}

	app, etag, err := h.service.GetByPublicID(ctx, input.ID, input.OrgID, input.AppGroupID)
	if err != nil {
		return nil, huma.Error404NotFound("application not found")
	}

	return &GetApplicationByIDOutput{ETag: precondition.Header(etag), Body: *app}, nil
}

// CreateApplicationInput defines the input for Create
type CreateApplicationInput struct {
	precondition.DryRun
	OrgID      uuid.UUID `path:"org_id" doc:"Organization ID"`
	AppGroupID uuid.UUID `path:"app_group_id" doc:"Application Group ID"`
	Body       dto.CreateApplicationRequestModel
}

// CreateApplicationOutput defines the output for Create
type CreateApplicationOutput struct {
	Status int
	ETag   string `header:"ETag" doc:"ETag of the application's settings as created"`
	Body   dto.ApplicationDetailResponseModel
}

// Create handles POST /organizations/{org_id}/application-groups/{app_group_id}/applications
func (h *ApplicationHandler) Create(ctx context.Context, input *CreateApplicationInput) (*CreateApplicationOutput, error) {
	_, err := middleware.RequireAuth(ctx)
	if err != nil {
		return nil, middleware.ConvertToHumaError(err)
	}

	app, etag, err := h.service.Create(ctx, input.OrgID, input.AppGroupID, input.Body, input.DryRun.Enabled)
	if err != nil {
		return nil, applicationWriteError(err)
	}

	return &CreateApplicationOutput{Status: 201, ETag: precondition.Header(etag), Body: *app}, nil
}

// UpdateApplicationInput defines the input for Update
type UpdateApplicationInput struct {
	precondition.IfMatch
	precondition.DryRun
	OrgID      uuid.UUID `path:"org_id" doc:"Organization ID"`
	AppGroupID uuid.UUID `path:"app_group_id" doc:"Application Group ID"`
	ID         uuid.UUID `path:"application_id" doc:"Application ID"`
	Body       dto.UpdateApplicationRequestModel
}

// UpdateApplicationOutput defines the output for Update
type UpdateApplicationOutput struct {
	ETag string `header:"ETag" doc:"ETag of the application's settings as saved"`
	Body dto.ApplicationDetailResponseModel
}

// Update handles PUT /organizations/{org_id}/application-groups/{app_group_id}/applications/{id}
func (h *ApplicationHandler) Update(ctx context.Context, input *UpdateApplicationInput) (*UpdateApplicationOutput, error) {
	_, err := middleware.RequireAuth(ctx)
	if err != nil {
		return nil, middleware.ConvertToHumaError(err)
	}

	app, etag, err := h.service.Update(ctx, input.ID, input.OrgID, input.AppGroupID, input.Body, input.IfMatch.Value, input.DryRun.Enabled)
	if err != nil {
		return nil, applicationWriteError(err)
	}

	return &UpdateApplicationOutput{ETag: precondition.Header(etag), Body: *app}, nil
}

// applicationWriteError tells apart the ways creating or updating an
// application can fail: something in the path does not exist, the name is
// taken, or the request is invalid.
func applicationWriteError(err error) error {
	var appErr *apperrors.AppError
	var refusal *service.RequirementsRefusal
	switch {
	case errors.Is(err, precondition.ErrStale):
		return precondition.StaleError(err)
	case apperrors.As(err, &refusal):
		details := make([]error, len(refusal.Problems))
		for i, p := range refusal.Problems {
			details[i] = &huma.ErrorDetail{Message: p.Message, Location: p.Location}
		}
		return huma.Error422UnprocessableEntity("the requirements cannot be saved", details...)
	case ent.IsNotFound(err):
		return huma.Error404NotFound(strings.TrimPrefix(err.Error(), "ent: "))
	case apperrors.As(err, &appErr):
		return middleware.ConvertToHumaError(err)
	case apperrors.IsValidationError(err):
		return huma.Error422UnprocessableEntity(err.Error())
	case ent.IsConstraintError(err):
		return huma.Error409Conflict("an application with that name already exists in this application group")
	default:
		return huma.Error500InternalServerError("failed to save the application", err)
	}
}

// DeleteApplicationInput defines the input for Delete
type DeleteApplicationInput struct {
	precondition.IfMatch
	precondition.DryRun
	OrgID      uuid.UUID `path:"org_id" doc:"Organization ID"`
	AppGroupID uuid.UUID `path:"app_group_id" doc:"Application Group ID"`
	ID         uuid.UUID `path:"application_id" doc:"Application ID"`
}

// DeleteApplicationOutput defines the output for Delete
type DeleteApplicationOutput struct {
	Status int
}

// Delete handles DELETE /organizations/{org_id}/application-groups/{app_group_id}/applications/{id}
func (h *ApplicationHandler) Delete(ctx context.Context, input *DeleteApplicationInput) (*DeleteApplicationOutput, error) {
	_, err := middleware.RequireAuth(ctx)
	if err != nil {
		return nil, middleware.ConvertToHumaError(err)
	}

	err = h.service.Delete(ctx, input.ID, input.OrgID, input.AppGroupID, input.IfMatch.Value, input.DryRun.Enabled)
	var appErr *apperrors.AppError
	switch {
	case errors.Is(err, precondition.ErrStale):
		return nil, precondition.StaleError(err)
	case apperrors.As(err, &appErr):
		return nil, middleware.ConvertToHumaError(err)
	case ent.IsNotFound(err):
		return nil, huma.Error404NotFound("application not found")
	case err != nil:
		return nil, huma.Error500InternalServerError("failed to delete the application", err)
	}

	return &DeleteApplicationOutput{Status: http.StatusNoContent}, nil
}

// UpdateStepSequenceDefinitionInput defines the input for updating step sequence definition
type UpdateStepSequenceDefinitionInput struct {
	precondition.IfMatch
	precondition.DryRun
	OrgID      uuid.UUID `path:"org_id" doc:"Organization ID"`
	AppGroupID uuid.UUID `path:"app_group_id" doc:"Application Group ID"`
	AppID      uuid.UUID `path:"application_id" doc:"Application ID"`
	Body       dto.UpdateStepSequenceDefinitionRequestModel
}

// UpdateStepSequenceDefinitionOutput defines the output for updating step sequence definition
type UpdateStepSequenceDefinitionOutput struct {
	ETag string `header:"ETag" doc:"ETag of the step sequence as saved"`
	Body dto.StepSequenceDefinitionDetailResponseModel
}

// GetStepSequenceDefinitionInput defines the input for reading a step sequence
type GetStepSequenceDefinitionInput struct {
	OrgID      uuid.UUID `path:"org_id" doc:"Organization ID"`
	AppGroupID uuid.UUID `path:"app_group_id" doc:"Application Group ID"`
	AppID      uuid.UUID `path:"application_id" doc:"Application ID"`
}

// GetStepSequenceDefinitionOutput defines the output for reading a step sequence
type GetStepSequenceDefinitionOutput struct {
	ETag string `header:"ETag" doc:"ETag of the step sequence, to send as If-Match when saving it"`
	Body dto.StepSequenceDefinitionDetailResponseModel
}

// GetStepSequenceDefinition handles GET /organizations/{org_id}/application-groups/{app_group_id}/applications/{application_id}/step-sequence-definition
func (h *ApplicationHandler) GetStepSequenceDefinition(ctx context.Context, input *GetStepSequenceDefinitionInput) (*GetStepSequenceDefinitionOutput, error) {
	if _, err := middleware.RequireAuth(ctx); err != nil {
		return nil, middleware.ConvertToHumaError(err)
	}

	definition, etag, err := h.service.GetStepSequenceDefinition(ctx, input.AppID, input.OrgID, input.AppGroupID)
	if err != nil {
		return nil, huma.Error404NotFound("application not found")
	}

	return &GetStepSequenceDefinitionOutput{ETag: precondition.Header(etag), Body: *definition}, nil
}

// UpdateStepSequenceDefinition handles PUT /organizations/{org_id}/application-groups/{app_group_id}/applications/{application_id}/step-sequence-definition
func (h *ApplicationHandler) UpdateStepSequenceDefinition(ctx context.Context, input *UpdateStepSequenceDefinitionInput) (*UpdateStepSequenceDefinitionOutput, error) {
	_, err := middleware.RequireAuth(ctx)
	if err != nil {
		return nil, middleware.ConvertToHumaError(err)
	}

	definition, etag, err := h.stepSequenceService.Save(ctx, input.OrgID, input.AppGroupID, input.AppID, input.Body, input.IfMatch.Value, input.DryRun.Enabled)
	if err != nil {
		var invalid *service.InvalidStepSequenceError
		switch {
		case apperrors.IsValidationError(err):
			return nil, huma.Error400BadRequest(err.Error())
		case errors.As(err, &invalid):
			return nil, huma.Error400BadRequest("invalid step sequence definition", invalid.Err)
		}
		return nil, precondition.StaleError(err)
	}

	return &UpdateStepSequenceDefinitionOutput{ETag: precondition.Header(etag), Body: *definition}, nil
}

// GetStepSequenceSchemaInput defines the input for getting the step sequence schema
type GetStepSequenceSchemaInput struct {
	OrgID uuid.UUID `path:"org_id" doc:"Organization ID"`
}

// GetStepSequenceSchemaOutput defines the output for getting the step sequence schema
type GetStepSequenceSchemaOutput struct {
	Body map[string]interface{}
}

// GetStepSequenceSchema handles GET /organizations/{org_id}/step-sequence-schema
// Returns the OpenAPI/JSON schema for step sequence definitions including custom types
func (h *ApplicationHandler) GetStepSequenceSchema(ctx context.Context, input *GetStepSequenceSchemaInput) (*GetStepSequenceSchemaOutput, error) {
	_, err := middleware.RequireAuth(ctx)
	if err != nil {
		return nil, middleware.ConvertToHumaError(err)
	}

	schema, err := h.stepSequenceSchemaService.GetSchema(ctx, input.OrgID)
	if err != nil {
		return nil, huma.Error500InternalServerError("failed to get schema", err)
	}

	return &GetStepSequenceSchemaOutput{Body: schema}, nil
}

// RegisterRoutes registers all application routes with the API
func (h *ApplicationHandler) RegisterRoutes(api huma.API) {
	huma.Register(api, huma.Operation{
		OperationID: "check-deployment-requirements",
		Method:      http.MethodPost,
		Path:        "/organizations/{org_id}/application-groups/{app_group_id}/applications/{application_id}/versions/{version_id}/deployment-requirements-check",
		Summary:     "Check a version against the deployment requirements",
		Description: "Says, for each deploy target asked about, which of the application's deployment requirements refuse the version there, exactly as creating a deploy would judge it. Creates nothing.",
		Tags:        []string{"Applications"},
		Security: []map[string][]string{
			{"bearerAuth": {}},
			{"apiKeyAuth": {}},
		},
	}, h.CheckDeploymentRequirements)

	huma.Register(api, huma.Operation{
		OperationID: "try-version-pattern",
		Method:      http.MethodPost,
		Path:        "/organizations/{org_id}/deployment-requirements/try-version-pattern",
		Summary:     "Try a version against a version pattern",
		Description: "Says whether a version matches a version pattern exactly as a version_pattern deployment requirement would judge it, so a pattern can be tried before it is saved.",
		Tags:        []string{"Applications"},
		Security: []map[string][]string{
			{"bearerAuth": {}},
			{"apiKeyAuth": {}},
		},
	}, h.TryVersionPattern)

	// Main application CRUD routes
	huma.Register(api, huma.Operation{
		OperationID: "list-applications",
		Method:      http.MethodGet,
		Path:        "/organizations/{org_id}/application-groups/{app_group_id}/applications",
		Summary:     "List all applications for an application group",
		Tags:        []string{"Applications"},
		Security: []map[string][]string{
			{"bearerAuth": {}},
			{"apiKeyAuth": {}},
		},
	}, h.GetAll)

	huma.Register(api, huma.Operation{
		OperationID: "get-application",
		Method:      http.MethodGet,
		Path:        "/organizations/{org_id}/application-groups/{app_group_id}/applications/{application_id}",
		Summary:     "Get application by ID",
		Tags:        []string{"Applications"},
		Security: []map[string][]string{
			{"bearerAuth": {}},
			{"apiKeyAuth": {}},
		},
	}, h.GetByPublicID)

	huma.Register(api, huma.Operation{
		OperationID:   "create-application",
		Method:        http.MethodPost,
		Path:          "/organizations/{org_id}/application-groups/{app_group_id}/applications",
		Summary:       "Create a new application",
		DefaultStatus: http.StatusCreated,
		Tags:          []string{"Applications"},
		Security: []map[string][]string{
			{"bearerAuth": {}},
			{"apiKeyAuth": {}},
		},
	}, h.Create)

	huma.Register(api, huma.Operation{
		OperationID: "update-application",
		Method:      http.MethodPut,
		Path:        "/organizations/{org_id}/application-groups/{app_group_id}/applications/{application_id}",
		Summary:     "Update an application",
		Tags:        []string{"Applications"},
		Errors:      append([]int{http.StatusNotFound, http.StatusConflict, http.StatusUnprocessableEntity}, precondition.WriteErrors...),
		Security: []map[string][]string{
			{"bearerAuth": {}},
			{"apiKeyAuth": {}},
		},
	}, h.Update)

	huma.Register(api, huma.Operation{
		OperationID: "delete-application",
		Method:      http.MethodDelete,
		Path:        "/organizations/{org_id}/application-groups/{app_group_id}/applications/{application_id}",
		Summary:     "Delete an application",
		Tags:        []string{"Applications"},
		Errors:      append([]int{http.StatusNotFound, http.StatusConflict}, precondition.WriteErrors...),
		Security: []map[string][]string{
			{"bearerAuth": {}},
			{"apiKeyAuth": {}},
		},
	}, h.Delete)

	// Step sequence definition routes
	huma.Register(api, huma.Operation{
		OperationID: "get-step-sequence-definition",
		Method:      http.MethodGet,
		Path:        "/organizations/{org_id}/application-groups/{app_group_id}/applications/{application_id}/step-sequence-definition",
		Summary:     "Get step sequence definition",
		Description: "Get an application's step sequence definition, with the ETag a save of it has to send as If-Match",
		Tags:        []string{"Applications"},
		Security: []map[string][]string{
			{"bearerAuth": {}},
			{"apiKeyAuth": {}},
		},
	}, h.GetStepSequenceDefinition)

	huma.Register(api, huma.Operation{
		OperationID: "update-step-sequence-definition",
		Method:      http.MethodPut,
		Path:        "/organizations/{org_id}/application-groups/{app_group_id}/applications/{application_id}/step-sequence-definition",
		Summary:     "Update step sequence definition",
		Description: "Update the step sequence definition for an application. Send the ETag from reading it as If-Match.",
		Tags:        []string{"Applications"},
		Errors:      append([]int{http.StatusBadRequest, http.StatusNotFound}, precondition.WriteErrors...),
		Security: []map[string][]string{
			{"bearerAuth": {}},
			{"apiKeyAuth": {}},
		},
	}, h.UpdateStepSequenceDefinition)

	// Schema endpoint (organization-specific to include custom step types)
	huma.Register(api, huma.Operation{
		OperationID: "get-step-sequence-schema",
		Method:      http.MethodGet,
		Path:        "/organizations/{org_id}/step-sequence-schema",
		Summary:     "Get step sequence JSON schema",
		Description: "Returns the JSON schema for step sequence definitions including custom step types for this organization",
		Tags:        []string{"Schema"},
		Security: []map[string][]string{
			{"bearerAuth": {}},
			{"apiKeyAuth": {}},
		},
	}, h.GetStepSequenceSchema)
}

// TryVersionPatternInput defines the input for TryVersionPattern
type TryVersionPatternInput struct {
	OrgID uuid.UUID `path:"org_id" doc:"Organization ID"`
	Body  dto.TryVersionPatternRequestModel
}

// TryVersionPatternOutput defines the output for TryVersionPattern
type TryVersionPatternOutput struct {
	Body dto.TryVersionPatternResponseModel
}

// TryVersionPattern handles POST /organizations/{org_id}/deployment-requirements/try-version-pattern
func (h *ApplicationHandler) TryVersionPattern(ctx context.Context, input *TryVersionPatternInput) (*TryVersionPatternOutput, error) {
	if _, err := middleware.RequireAuth(ctx); err != nil {
		return nil, middleware.ConvertToHumaError(err)
	}
	matches, problem := validation.TryVersionPattern(input.Body.Pattern, input.Body.Version)
	return &TryVersionPatternOutput{Body: dto.TryVersionPatternResponseModel{
		Valid:   problem == "",
		Matches: matches,
		Problem: problem,
	}}, nil
}

// CheckDeploymentRequirementsInput defines the input for CheckDeploymentRequirements
type CheckDeploymentRequirementsInput struct {
	OrgID      uuid.UUID `path:"org_id" doc:"Organization ID"`
	AppGroupID uuid.UUID `path:"app_group_id" doc:"Application Group ID"`
	AppID      uuid.UUID `path:"application_id" doc:"Application ID"`
	VersionID  uuid.UUID `path:"version_id" doc:"Version ID"`
	Body       dto.DeploymentRequirementsCheckRequestModel
}

// CheckDeploymentRequirementsOutput defines the output for CheckDeploymentRequirements
type CheckDeploymentRequirementsOutput struct {
	Body dto.DeploymentRequirementsCheckResponseModel
}

// CheckDeploymentRequirements handles POST .../versions/{version_id}/deployment-requirements-check
func (h *ApplicationHandler) CheckDeploymentRequirements(ctx context.Context, input *CheckDeploymentRequirementsInput) (*CheckDeploymentRequirementsOutput, error) {
	if _, err := middleware.RequireAuth(ctx); err != nil {
		return nil, middleware.ConvertToHumaError(err)
	}
	result, err := h.service.CheckDeploymentRequirements(ctx, input.OrgID, input.AppGroupID, input.AppID, input.VersionID, input.Body)
	if err != nil {
		if ent.IsNotFound(err) {
			return nil, huma.Error404NotFound(strings.TrimPrefix(err.Error(), "ent: "))
		}
		return nil, huma.Error500InternalServerError("failed to check the deployment requirements", err)
	}
	return &CheckDeploymentRequirementsOutput{Body: *result}, nil
}
