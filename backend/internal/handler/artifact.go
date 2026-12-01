package handler

import (
	"context"
	"errors"
	"launchbay/internal/dto"
	"launchbay/internal/middleware"
	"launchbay/internal/service"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"
)

// ArtifactHandler handles HTTP requests for artifacts
type ArtifactHandler struct {
	service service.ArtifactService
}

// NewArtifactHandler creates a new artifact handler
func NewArtifactHandler(service service.ArtifactService) *ArtifactHandler {
	return &ArtifactHandler{
		service: service,
	}
}

// GetAllArtifactsInput defines the input for GetAll
type GetAllArtifactsInput struct {
	OrgID      uuid.UUID `path:"org_id" doc:"Organization ID"`
	AppGroupID uuid.UUID `path:"app_group_id" doc:"Application Group ID"`
	AppID      uuid.UUID `path:"application_id" doc:"Application ID"`
	VersionID  uuid.UUID `path:"version_id" doc:"Version ID"`
}

// GetAllArtifactsOutput defines the output for GetAll
type GetAllArtifactsOutput struct {
	Body []dto.ArtifactListResponseModel
}

// GetAll handles GET /organizations/{org_id}/application-groups/{app_group_id}/applications/{application_id}/versions/{version_id}/artifacts
func (h *ArtifactHandler) GetAll(ctx context.Context, input *GetAllArtifactsInput) (*GetAllArtifactsOutput, error) {
	_, err := middleware.RequireAuth(ctx)
	if err != nil {
		return nil, middleware.ConvertToHumaError(err)
	}

	artifacts, err := h.service.GetAllByVersionPublicID(ctx, input.OrgID, input.AppGroupID, input.AppID, input.VersionID)
	if err != nil {
		return nil, huma.Error404NotFound("version not found")
	}

	return &GetAllArtifactsOutput{Body: artifacts}, nil
}

// GetArtifactByIDInput defines the input for GetByPublicID
type GetArtifactByIDInput struct {
	OrgID      uuid.UUID `path:"org_id" doc:"Organization ID"`
	AppGroupID uuid.UUID `path:"app_group_id" doc:"Application Group ID"`
	AppID      uuid.UUID `path:"application_id" doc:"Application ID"`
	VersionID  uuid.UUID `path:"version_id" doc:"Version ID"`
	ArtifactID uuid.UUID `path:"artifact_id" doc:"Artifact ID"`
}

// GetArtifactByIDOutput defines the output for GetByPublicID
type GetArtifactByIDOutput struct {
	Body dto.ArtifactDetailResponseModel
}

// GetByPublicID handles GET /organizations/{org_id}/application-groups/{app_group_id}/applications/{application_id}/versions/{version_id}/artifacts/{artifact_id}
func (h *ArtifactHandler) GetByPublicID(ctx context.Context, input *GetArtifactByIDInput) (*GetArtifactByIDOutput, error) {
	_, err := middleware.RequireAuth(ctx)
	if err != nil {
		return nil, middleware.ConvertToHumaError(err)
	}

	art, err := h.service.GetByPublicID(ctx, input.ArtifactID, input.OrgID, input.AppGroupID, input.AppID, input.VersionID)
	if err != nil {
		return nil, huma.Error404NotFound("artifact not found")
	}

	return &GetArtifactByIDOutput{Body: *art}, nil
}

// RequestArtifactUploadInput defines the input for RequestUpload
type RequestArtifactUploadInput struct {
	OrgID      uuid.UUID `path:"org_id" doc:"Organization ID"`
	AppGroupID uuid.UUID `path:"app_group_id" doc:"Application Group ID"`
	AppID      uuid.UUID `path:"application_id" doc:"Application ID"`
	VersionID  uuid.UUID `path:"version_id" doc:"Version ID"`
	Body       dto.RequestArtifactUploadRequestModel
}

// RequestArtifactUploadOutput defines the output for RequestUpload
type RequestArtifactUploadOutput struct {
	Status int
	Body   dto.RequestArtifactUploadResponseModel
}

// RequestUpload handles POST /organizations/{org_id}/application-groups/{app_group_id}/applications/{application_id}/versions/{version_id}/artifacts/request-upload
func (h *ArtifactHandler) RequestUpload(ctx context.Context, input *RequestArtifactUploadInput) (*RequestArtifactUploadOutput, error) {
	_, err := middleware.RequireAuth(ctx)
	if err != nil {
		return nil, middleware.ConvertToHumaError(err)
	}

	art, err := h.service.RequestUpload(ctx, input.OrgID, input.AppGroupID, input.AppID, input.VersionID, input.Body)
	if errors.Is(err, service.ErrArtifactStorageNotConfigured) {
		return nil, huma.Error501NotImplemented(err.Error())
	}
	if err != nil {
		return nil, err
	}

	return &RequestArtifactUploadOutput{Status: http.StatusCreated, Body: *art}, nil
}

// CompleteArtifactUploadInput defines the input for CompleteUpload
type CompleteArtifactUploadInput struct {
	OrgID      uuid.UUID `path:"org_id" doc:"Organization ID"`
	AppGroupID uuid.UUID `path:"app_group_id" doc:"Application Group ID"`
	AppID      uuid.UUID `path:"application_id" doc:"Application ID"`
	VersionID  uuid.UUID `path:"version_id" doc:"Version ID"`
	ArtifactID uuid.UUID `path:"artifact_id" doc:"Artifact ID"`
	Body       dto.CompleteArtifactUploadRequestModel
}

// CompleteArtifactUploadOutput defines the output for CompleteUpload
type CompleteArtifactUploadOutput struct {
	Body dto.ArtifactDetailResponseModel
}

// CompleteUpload handles POST /organizations/{org_id}/application-groups/{app_group_id}/applications/{application_id}/versions/{version_id}/artifacts/{artifact_id}/complete-upload
func (h *ArtifactHandler) CompleteUpload(ctx context.Context, input *CompleteArtifactUploadInput) (*CompleteArtifactUploadOutput, error) {
	_, err := middleware.RequireAuth(ctx)
	if err != nil {
		return nil, middleware.ConvertToHumaError(err)
	}

	art, err := h.service.CompleteUpload(ctx, input.ArtifactID, input.OrgID, input.AppGroupID, input.AppID, input.VersionID, input.Body)
	if errors.Is(err, service.ErrArtifactStorageNotConfigured) {
		return nil, huma.Error501NotImplemented(err.Error())
	}
	if err != nil {
		return nil, huma.Error404NotFound("artifact not found")
	}

	return &CompleteArtifactUploadOutput{Body: *art}, nil
}

// DeleteArtifactInput defines the input for Delete
type DeleteArtifactInput struct {
	OrgID      uuid.UUID `path:"org_id" doc:"Organization ID"`
	AppGroupID uuid.UUID `path:"app_group_id" doc:"Application Group ID"`
	AppID      uuid.UUID `path:"application_id" doc:"Application ID"`
	VersionID  uuid.UUID `path:"version_id" doc:"Version ID"`
	ArtifactID uuid.UUID `path:"artifact_id" doc:"Artifact ID"`
}

// DeleteArtifactOutput defines the output for Delete
type DeleteArtifactOutput struct {
	Status int
}

// Delete handles DELETE /organizations/{org_id}/application-groups/{app_group_id}/applications/{application_id}/versions/{version_id}/artifacts/{artifact_id}
func (h *ArtifactHandler) Delete(ctx context.Context, input *DeleteArtifactInput) (*DeleteArtifactOutput, error) {
	_, err := middleware.RequireAuth(ctx)
	if err != nil {
		return nil, middleware.ConvertToHumaError(err)
	}

	err = h.service.Delete(ctx, input.ArtifactID, input.OrgID, input.AppGroupID, input.AppID, input.VersionID)
	if errors.Is(err, service.ErrArtifactStorageNotConfigured) {
		return nil, huma.Error501NotImplemented(err.Error())
	}
	if err != nil {
		return nil, huma.Error404NotFound("artifact not found")
	}

	return &DeleteArtifactOutput{Status: http.StatusNoContent}, nil
}

// RegisterRoutes registers all artifact routes with the API
func (h *ArtifactHandler) RegisterRoutes(api huma.API) {
	huma.Register(api, huma.Operation{
		OperationID: "list-artifacts",
		Method:      http.MethodGet,
		Path:        "/organizations/{org_id}/application-groups/{app_group_id}/applications/{application_id}/versions/{version_id}/artifacts",
		Summary:     "List all artifacts for a version",
		Tags:        []string{"Artifacts"},
		Security: []map[string][]string{
			{"bearerAuth": {}},
			{"apiKeyAuth": {}},
		},
	}, h.GetAll)

	huma.Register(api, huma.Operation{
		OperationID: "get-artifact",
		Method:      http.MethodGet,
		Path:        "/organizations/{org_id}/application-groups/{app_group_id}/applications/{application_id}/versions/{version_id}/artifacts/{artifact_id}",
		Summary:     "Get artifact by ID",
		Tags:        []string{"Artifacts"},
		Security: []map[string][]string{
			{"bearerAuth": {}},
			{"apiKeyAuth": {}},
		},
	}, h.GetByPublicID)

	huma.Register(api, huma.Operation{
		OperationID: "request-artifact-upload",
		Method:      http.MethodPost,
		Path:        "/organizations/{org_id}/application-groups/{app_group_id}/applications/{application_id}/versions/{version_id}/artifacts/request-upload",
		Summary:     "Request a presigned URL for artifact upload",
		Tags:        []string{"Artifacts"},
		Security: []map[string][]string{
			{"bearerAuth": {}},
			{"apiKeyAuth": {}},
		},
	}, h.RequestUpload)

	huma.Register(api, huma.Operation{
		OperationID: "complete-artifact-upload",
		Method:      http.MethodPost,
		Path:        "/organizations/{org_id}/application-groups/{app_group_id}/applications/{application_id}/versions/{version_id}/artifacts/{artifact_id}/complete-upload",
		Summary:     "Complete an artifact upload",
		Tags:        []string{"Artifacts"},
		Security: []map[string][]string{
			{"bearerAuth": {}},
			{"apiKeyAuth": {}},
		},
	}, h.CompleteUpload)

	huma.Register(api, huma.Operation{
		OperationID: "delete-artifact",
		Method:      http.MethodDelete,
		Path:        "/organizations/{org_id}/application-groups/{app_group_id}/applications/{application_id}/versions/{version_id}/artifacts/{artifact_id}",
		Summary:     "Delete an artifact",
		Tags:        []string{"Artifacts"},
		Security: []map[string][]string{
			{"bearerAuth": {}},
			{"apiKeyAuth": {}},
		},
	}, h.Delete)
}
