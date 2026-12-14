package handler

import (
	"context"
	"launchbay/ent"
	"launchbay/internal/dto"
	"launchbay/internal/errors"
	"launchbay/internal/middleware"
	"launchbay/internal/service"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"
)

// VersionHandler handles HTTP requests for versions
type VersionHandler struct {
	service service.VersionService
}

// NewVersionHandler creates a new version handler
func NewVersionHandler(service service.VersionService) *VersionHandler {
	return &VersionHandler{
		service: service,
	}
}

// GetAllVersionsInput defines the input for GetAll
type GetAllVersionsInput struct {
	OrgID         uuid.UUID `path:"org_id" doc:"Organization ID"`
	AppGroupID    uuid.UUID `path:"app_group_id" doc:"Application Group ID"`
	AppID         uuid.UUID `path:"application_id" doc:"Application ID"`
	IncludeDrafts bool      `query:"include_drafts" default:"false" doc:"Include draft versions in the response (default: false)"`
	VersionFilter string    `query:"version" doc:"Filter versions by prefix (e.g., '1.1' matches '1.1.0', '1.1.1')"`
	Limit         int       `query:"limit" default:"100" minimum:"1" maximum:"500" doc:"Maximum number of items to return (default: 100, max: 500)"`
	Offset        int       `query:"offset" default:"0" minimum:"0" doc:"Number of items to skip (default: 0)"`
}

// VersionPaginatedResponseBody defines the paginated response body for versions
type VersionPaginatedResponseBody struct {
	Data       []dto.VersionListResponseModel `json:"data"`
	Pagination dto.PaginationMeta             `json:"pagination"`
}

// GetAllVersionsOutput defines the output for GetAll
type GetAllVersionsOutput struct {
	Body VersionPaginatedResponseBody
}

// GetAll handles GET /organizations/{org_id}/application-groups/{app_group_id}/applications/{application_id}/versions
func (h *VersionHandler) GetAll(ctx context.Context, input *GetAllVersionsInput) (*GetAllVersionsOutput, error) {
	_, err := middleware.RequireAuth(ctx)
	if err != nil {
		return nil, middleware.ConvertToHumaError(err)
	}

	params := service.VersionQueryParams{
		IncludeDrafts: input.IncludeDrafts,
		VersionFilter: input.VersionFilter,
		Limit:         input.Limit,
		Offset:        input.Offset,
	}

	result, err := h.service.GetAllByApplicationPublicIDPaginated(ctx, input.OrgID, input.AppGroupID, input.AppID, params)
	if err != nil {
		return nil, huma.Error404NotFound("application not found")
	}

	return &GetAllVersionsOutput{
		Body: VersionPaginatedResponseBody{
			Data:       result.Data,
			Pagination: result.Pagination,
		},
	}, nil
}

// GetVersionByIDInput defines the input for GetByPublicID
type GetVersionByIDInput struct {
	OrgID      uuid.UUID `path:"org_id" doc:"Organization ID"`
	AppGroupID uuid.UUID `path:"app_group_id" doc:"Application Group ID"`
	AppID      uuid.UUID `path:"application_id" doc:"Application ID"`
	VersionID  uuid.UUID `path:"version_id" doc:"Version ID"`
}

// GetVersionByIDOutput defines the output for GetByPublicID
type GetVersionByIDOutput struct {
	Body dto.VersionDetailResponseModel
}

// GetByPublicID handles GET /organizations/{org_id}/application-groups/{app_group_id}/applications/{application_id}/versions/{version_id}
func (h *VersionHandler) GetByPublicID(ctx context.Context, input *GetVersionByIDInput) (*GetVersionByIDOutput, error) {
	_, err := middleware.RequireAuth(ctx)
	if err != nil {
		return nil, middleware.ConvertToHumaError(err)
	}

	ver, err := h.service.GetByPublicID(ctx, input.VersionID, input.OrgID, input.AppGroupID, input.AppID)
	if err != nil {
		return nil, huma.Error404NotFound("version not found")
	}

	return &GetVersionByIDOutput{Body: *ver}, nil
}

// LookupVersionInput defines the input for version lookup
type LookupVersionInput struct {
	VersionID uuid.UUID `path:"version_id" doc:"Version ID"`
}

// LookupVersionOutput defines the output for version lookup
type LookupVersionOutput struct {
	Body dto.VersionLookupResponseModel
}

// LookupVersion handles GET /versions/{version_id} - simplified lookup endpoint
func (h *VersionHandler) LookupVersion(ctx context.Context, input *LookupVersionInput) (*LookupVersionOutput, error) {
	authCtx, err := middleware.RequireAuth(ctx)
	if err != nil {
		return nil, middleware.ConvertToHumaError(err)
	}

	ver, err := h.service.LookupByPublicID(ctx, input.VersionID)
	if err != nil {
		return nil, huma.Error404NotFound("version not found")
	}

	// This route carries no organization in its path, so OrgScopeMiddleware
	// cannot cover it. Versions outside the caller's organization are reported
	// as missing rather than forbidden, so this cannot be used to probe for the
	// existence of another organization's versions.
	if ver.OrganizationID != authCtx.OrganizationID {
		return nil, huma.Error404NotFound("version not found")
	}

	return &LookupVersionOutput{Body: *ver}, nil
}

// CreateVersionInput defines the input for Create
type CreateVersionInput struct {
	OrgID      uuid.UUID `path:"org_id" doc:"Organization ID"`
	AppGroupID uuid.UUID `path:"app_group_id" doc:"Application Group ID"`
	AppID      uuid.UUID `path:"application_id" doc:"Application ID"`
	Body       dto.CreateVersionRequestModel
}

// CreateVersionOutput defines the output for Create
type CreateVersionOutput struct {
	Status int
	Body   dto.VersionDetailResponseModel
}

// Create handles POST /organizations/{org_id}/application-groups/{app_group_id}/applications/{application_id}/versions
func (h *VersionHandler) Create(ctx context.Context, input *CreateVersionInput) (*CreateVersionOutput, error) {
	_, err := middleware.RequireAuth(ctx)
	if err != nil {
		return nil, middleware.ConvertToHumaError(err)
	}

	ver, err := h.service.Create(ctx, input.OrgID, input.AppGroupID, input.AppID, input.Body)
	if err != nil {
		// Check if it's a validation error
		if errors.IsValidationError(err) {
			return nil, huma.Error422UnprocessableEntity(err.Error())
		}
		return nil, err
	}

	return &CreateVersionOutput{Status: http.StatusCreated, Body: *ver}, nil
}

// UpdateVersionInput defines the input for Update
type UpdateVersionInput struct {
	OrgID      uuid.UUID `path:"org_id" doc:"Organization ID"`
	AppGroupID uuid.UUID `path:"app_group_id" doc:"Application Group ID"`
	AppID      uuid.UUID `path:"application_id" doc:"Application ID"`
	VersionID  uuid.UUID `path:"version_id" doc:"Version ID"`
	Body       dto.UpdateVersionRequestModel
}

// UpdateVersionOutput defines the output for Update
type UpdateVersionOutput struct {
	Body dto.VersionDetailResponseModel
}

// Update handles PUT /organizations/{org_id}/application-groups/{app_group_id}/applications/{application_id}/versions/{version_id}
func (h *VersionHandler) Update(ctx context.Context, input *UpdateVersionInput) (*UpdateVersionOutput, error) {
	_, err := middleware.RequireAuth(ctx)
	if err != nil {
		return nil, middleware.ConvertToHumaError(err)
	}

	ver, err := h.service.Update(ctx, input.VersionID, input.OrgID, input.AppGroupID, input.AppID, input.Body)
	if err != nil {
		// Check if it's a validation error
		if errors.IsValidationError(err) {
			return nil, huma.Error422UnprocessableEntity(err.Error())
		}
		return nil, huma.Error404NotFound("version not found")
	}

	return &UpdateVersionOutput{Body: *ver}, nil
}

// PublishVersionInput defines the input for Publish
type PublishVersionInput struct {
	OrgID      uuid.UUID `path:"org_id" doc:"Organization ID"`
	AppGroupID uuid.UUID `path:"app_group_id" doc:"Application Group ID"`
	AppID      uuid.UUID `path:"application_id" doc:"Application ID"`
	VersionID  uuid.UUID `path:"version_id" doc:"Version ID"`
}

// PublishVersionOutput defines the output for Publish
type PublishVersionOutput struct {
	Body dto.VersionDetailResponseModel
}

// Publish handles POST /organizations/{org_id}/application-groups/{app_group_id}/applications/{application_id}/versions/{version_id}/publish
func (h *VersionHandler) Publish(ctx context.Context, input *PublishVersionInput) (*PublishVersionOutput, error) {
	_, err := middleware.RequireAuth(ctx)
	if err != nil {
		return nil, middleware.ConvertToHumaError(err)
	}

	ver, err := h.service.Publish(ctx, input.VersionID, input.OrgID, input.AppGroupID, input.AppID)
	if err != nil {
		// Check if it's a validation error
		if errors.IsValidationError(err) {
			return nil, huma.Error422UnprocessableEntity(err.Error())
		}
		return nil, huma.Error404NotFound("version not found")
	}

	return &PublishVersionOutput{Body: *ver}, nil
}

// DeleteVersionInput defines the input for Delete
type DeleteVersionInput struct {
	OrgID      uuid.UUID `path:"org_id" doc:"Organization ID"`
	AppGroupID uuid.UUID `path:"app_group_id" doc:"Application Group ID"`
	AppID      uuid.UUID `path:"application_id" doc:"Application ID"`
	VersionID  uuid.UUID `path:"version_id" doc:"Version ID"`
}

// DeleteVersionOutput defines the output for Delete
type DeleteVersionOutput struct {
	Status int
}

// Delete handles DELETE /organizations/{org_id}/application-groups/{app_group_id}/applications/{application_id}/versions/{version_id}
func (h *VersionHandler) Delete(ctx context.Context, input *DeleteVersionInput) (*DeleteVersionOutput, error) {
	_, err := middleware.RequireAuth(ctx)
	if err != nil {
		return nil, middleware.ConvertToHumaError(err)
	}

	err = h.service.Delete(ctx, input.VersionID, input.OrgID, input.AppGroupID, input.AppID)
	var appErr *errors.AppError
	if errors.As(err, &appErr) && appErr.Code == http.StatusConflict {
		return nil, huma.Error409Conflict(appErr.Message)
	}
	if err != nil {
		return nil, huma.Error404NotFound("version not found")
	}

	return &DeleteVersionOutput{Status: http.StatusNoContent}, nil
}

// GetReleaseTreeInput defines the input for GetReleaseTree
type GetReleaseTreeInput struct {
	OrgID      uuid.UUID `path:"org_id" doc:"Organization ID"`
	AppGroupID uuid.UUID `path:"app_group_id" doc:"Application Group ID"`
	AppID      uuid.UUID `path:"application_id" doc:"Application ID"`
	Before     string    `query:"before" doc:"Show the newest release versions older than this release version (with the application's version prefix; build metadata is ignored) instead of the newest. Take it from older_before or newer_before"`
	Releases   int       `query:"releases" default:"6" minimum:"1" maximum:"30" doc:"How many existing release versions the window holds (default: 6, max: 30). Never-released base releases, the start and pinned live columns are not counted. Keep it when paging"`
}

// GetReleaseTreeOutput defines the output for GetReleaseTree
type GetReleaseTreeOutput struct {
	Body dto.ReleaseTreeDetailResponseModel
}

// GetReleaseTree handles GET /organizations/{org_id}/application-groups/{app_group_id}/applications/{application_id}/release-tree
func (h *VersionHandler) GetReleaseTree(ctx context.Context, input *GetReleaseTreeInput) (*GetReleaseTreeOutput, error) {
	_, err := middleware.RequireAuth(ctx)
	if err != nil {
		return nil, middleware.ConvertToHumaError(err)
	}

	tree, err := h.service.GetReleaseTree(ctx, input.OrgID, input.AppGroupID, input.AppID, input.Before, input.Releases)
	switch {
	case errors.IsValidationError(err):
		return nil, huma.Error422UnprocessableEntity(err.Error())
	case ent.IsNotFound(err):
		return nil, huma.Error404NotFound("application not found")
	case err != nil:
		return nil, huma.Error500InternalServerError("failed to build the release tree", err)
	}

	return &GetReleaseTreeOutput{Body: *tree}, nil
}

// RegisterRoutes registers all version routes with the API
func (h *VersionHandler) RegisterRoutes(api huma.API) {
	// Simplified lookup endpoint (no org/app-group/app required)
	huma.Register(api, huma.Operation{
		OperationID: "lookup-version",
		Method:      http.MethodGet,
		Path:        "/versions/{version_id}",
		Summary:     "Lookup version by ID with parent IDs",
		Tags:        []string{"Versions"},
		Security: []map[string][]string{
			{"bearerAuth": {}},
			{"apiKeyAuth": {}},
		},
	}, h.LookupVersion)

	huma.Register(api, huma.Operation{
		OperationID: "list-versions",
		Method:      http.MethodGet,
		Path:        "/organizations/{org_id}/application-groups/{app_group_id}/applications/{application_id}/versions",
		Summary:     "List all versions for an application",
		Tags:        []string{"Versions"},
		Security: []map[string][]string{
			{"bearerAuth": {}},
			{"apiKeyAuth": {}},
		},
	}, h.GetAll)

	huma.Register(api, huma.Operation{
		OperationID: "get-release-tree",
		Method:      http.MethodGet,
		Path:        "/organizations/{org_id}/application-groups/{app_group_id}/applications/{application_id}/release-tree",
		Summary:     "Get the application's versions as a release tree",
		Description: "The newest release versions (six unless releases asks for another number), newest first, or with before the ones older than it, with the pre-release lines that branch from each. Pre-release lines with no base release rise from a start column at the oldest end, shown on the oldest page. Columns outside that window holding a live version are shown too. Lines with no build in 14 days and none live are marked folded. Versions that do not parse as semver are left out; the tree is empty unless the application's version type is semver, and then any before is refused.",
		Tags:        []string{"Versions"},
		Security: []map[string][]string{
			{"bearerAuth": {}},
			{"apiKeyAuth": {}},
		},
	}, h.GetReleaseTree)

	huma.Register(api, huma.Operation{
		OperationID: "get-version",
		Method:      http.MethodGet,
		Path:        "/organizations/{org_id}/application-groups/{app_group_id}/applications/{application_id}/versions/{version_id}",
		Summary:     "Get version by ID",
		Tags:        []string{"Versions"},
		Security: []map[string][]string{
			{"bearerAuth": {}},
			{"apiKeyAuth": {}},
		},
	}, h.GetByPublicID)

	huma.Register(api, huma.Operation{
		OperationID: "create-version",
		Method:      http.MethodPost,
		Path:        "/organizations/{org_id}/application-groups/{app_group_id}/applications/{application_id}/versions",
		Summary:     "Create a new version",
		Tags:        []string{"Versions"},
		Security: []map[string][]string{
			{"bearerAuth": {}},
			{"apiKeyAuth": {}},
		},
	}, h.Create)

	huma.Register(api, huma.Operation{
		OperationID: "update-version",
		Method:      http.MethodPut,
		Path:        "/organizations/{org_id}/application-groups/{app_group_id}/applications/{application_id}/versions/{version_id}",
		Summary:     "Update a version",
		Tags:        []string{"Versions"},
		Security: []map[string][]string{
			{"bearerAuth": {}},
			{"apiKeyAuth": {}},
		},
	}, h.Update)

	huma.Register(api, huma.Operation{
		OperationID: "publish-version",
		Method:      http.MethodPost,
		Path:        "/organizations/{org_id}/application-groups/{app_group_id}/applications/{application_id}/versions/{version_id}/publish",
		Summary:     "Publish a draft version",
		Tags:        []string{"Versions"},
		Security: []map[string][]string{
			{"bearerAuth": {}},
			{"apiKeyAuth": {}},
		},
	}, h.Publish)

	huma.Register(api, huma.Operation{
		OperationID: "delete-version",
		Method:      http.MethodDelete,
		Path:        "/organizations/{org_id}/application-groups/{app_group_id}/applications/{application_id}/versions/{version_id}",
		Summary:     "Delete a version",
		Tags:        []string{"Versions"},
		Security: []map[string][]string{
			{"bearerAuth": {}},
			{"apiKeyAuth": {}},
		},
	}, h.Delete)
}
