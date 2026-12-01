package handler

import (
	"context"
	"launchbay/internal/dto"
	apperrors "launchbay/internal/errors"
	"launchbay/internal/middleware"
	"launchbay/internal/service"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"
)

// OAuthConsentHandler serves the consent operations the SPA's consent screen
// calls when a connected app asks to act as the signed-in user.
//
// The OAuth endpoints themselves (/oauth/*, /.well-known/*) follow external
// specs and are served by internal/mcpserver, outside the OpenAPI document.
// These operations are launchbay's own API and are documented like any other.
type OAuthConsentHandler struct {
	// service is nil when the installation has not enabled MCP; every
	// operation then answers 404.
	service service.OAuthService
}

// NewOAuthConsentHandler creates a new consent handler. Pass a nil service
// when MCP is not enabled.
func NewOAuthConsentHandler(service service.OAuthService) *OAuthConsentHandler {
	return &OAuthConsentHandler{service: service}
}

// AuthorizationRequestInput identifies an authorization request.
type AuthorizationRequestInput struct {
	AuthorizationRequestID uuid.UUID `path:"authorization_request_id" doc:"Authorization request ID, from the consent route's request query parameter"`
}

// AuthorizationRequestOutput is a pending authorization request.
type AuthorizationRequestOutput struct {
	Body dto.AuthorizationRequestDetailResponseModel
}

// ApproveAuthorizationRequestInput approves an authorization request.
type ApproveAuthorizationRequestInput struct {
	AuthorizationRequestID uuid.UUID `path:"authorization_request_id" doc:"Authorization request ID"`
	Body                   dto.ApproveAuthorizationRequestRequestModel
}

// AuthorizationDecisionOutput says where to send the browser next.
type AuthorizationDecisionOutput struct {
	Body dto.AuthorizationDecisionResponseModel
}

func (h *OAuthConsentHandler) enabled() error {
	if h.service == nil {
		return huma.Error404NotFound("MCP is not enabled on this installation")
	}
	return nil
}

func consentError(err error) error {
	if apperrors.IsValidationError(err) {
		return huma.Error422UnprocessableEntity(err.Error())
	}
	return middleware.ConvertToHumaError(err)
}

// Get handles GET /auth/authorization-requests/{authorization_request_id}
func (h *OAuthConsentHandler) Get(ctx context.Context, input *AuthorizationRequestInput) (*AuthorizationRequestOutput, error) {
	if err := h.enabled(); err != nil {
		return nil, err
	}
	if _, err := middleware.RequireUser(ctx); err != nil {
		return nil, middleware.ConvertToHumaError(err)
	}
	res, err := h.service.GetAuthorizationRequest(ctx, input.AuthorizationRequestID)
	if err != nil {
		return nil, consentError(err)
	}
	return &AuthorizationRequestOutput{Body: *res}, nil
}

// Approve handles POST /auth/authorization-requests/{authorization_request_id}/approve
func (h *OAuthConsentHandler) Approve(ctx context.Context, input *ApproveAuthorizationRequestInput) (*AuthorizationDecisionOutput, error) {
	if err := h.enabled(); err != nil {
		return nil, err
	}
	if _, err := middleware.RequireUser(ctx); err != nil {
		return nil, middleware.ConvertToHumaError(err)
	}
	res, err := h.service.ApproveAuthorizationRequest(ctx, input.AuthorizationRequestID, input.Body)
	if err != nil {
		return nil, consentError(err)
	}
	return &AuthorizationDecisionOutput{Body: *res}, nil
}

// Deny handles POST /auth/authorization-requests/{authorization_request_id}/deny
func (h *OAuthConsentHandler) Deny(ctx context.Context, input *AuthorizationRequestInput) (*AuthorizationDecisionOutput, error) {
	if err := h.enabled(); err != nil {
		return nil, err
	}
	if _, err := middleware.RequireUser(ctx); err != nil {
		return nil, middleware.ConvertToHumaError(err)
	}
	res, err := h.service.DenyAuthorizationRequest(ctx, input.AuthorizationRequestID)
	if err != nil {
		return nil, consentError(err)
	}
	return &AuthorizationDecisionOutput{Body: *res}, nil
}

// GrantInput identifies one of the signed-in user's grants.
type GrantInput struct {
	GrantID uuid.UUID `path:"grant_id" doc:"Grant ID"`
}

// ListGrantsOutput is the signed-in user's live grants.
type ListGrantsOutput struct {
	Body []dto.GrantListResponseModel
}

// GrantOutput is one of the signed-in user's live grants.
type GrantOutput struct {
	Body dto.GrantDetailResponseModel
}

// RevokeGrantOutput is an empty 204 response.
type RevokeGrantOutput struct {
	Status int
}

// ListGrants handles GET /auth/me/grants
func (h *OAuthConsentHandler) ListGrants(ctx context.Context, _ *struct{}) (*ListGrantsOutput, error) {
	if err := h.enabled(); err != nil {
		return nil, err
	}
	if _, err := middleware.RequireUser(ctx); err != nil {
		return nil, middleware.ConvertToHumaError(err)
	}
	res, err := h.service.ListGrants(ctx)
	if err != nil {
		return nil, consentError(err)
	}
	return &ListGrantsOutput{Body: res}, nil
}

// GetGrant handles GET /auth/me/grants/{grant_id}
func (h *OAuthConsentHandler) GetGrant(ctx context.Context, input *GrantInput) (*GrantOutput, error) {
	if err := h.enabled(); err != nil {
		return nil, err
	}
	if _, err := middleware.RequireUser(ctx); err != nil {
		return nil, middleware.ConvertToHumaError(err)
	}
	res, err := h.service.GetGrant(ctx, input.GrantID)
	if err != nil {
		return nil, consentError(err)
	}
	return &GrantOutput{Body: *res}, nil
}

// RevokeGrant handles POST /auth/me/grants/{grant_id}/revoke
func (h *OAuthConsentHandler) RevokeGrant(ctx context.Context, input *GrantInput) (*RevokeGrantOutput, error) {
	if err := h.enabled(); err != nil {
		return nil, err
	}
	if _, err := middleware.RequireUser(ctx); err != nil {
		return nil, middleware.ConvertToHumaError(err)
	}
	if err := h.service.RevokeGrant(ctx, input.GrantID); err != nil {
		return nil, consentError(err)
	}
	return &RevokeGrantOutput{Status: http.StatusNoContent}, nil
}

// RegisterRoutes registers the consent routes with the API
func (h *OAuthConsentHandler) RegisterRoutes(api huma.API) {
	security := []map[string][]string{{"bearerAuth": {}}}

	huma.Register(api, huma.Operation{
		OperationID: "get-authorization-request",
		Method:      http.MethodGet,
		Path:        "/auth/authorization-requests/{authorization_request_id}",
		Summary:     "Get a pending authorization request",
		Description: "What the consent screen shows: the connected app asking to act as the signed-in user, the organization it would act in, and the scopes it asked for. 404 once the request has expired or been decided, or when MCP is not enabled",
		Tags:        []string{"Connected Apps"},
		Security:    security,
	}, h.Get)

	huma.Register(api, huma.Operation{
		OperationID: "approve-authorization-request",
		Method:      http.MethodPost,
		Path:        "/auth/authorization-requests/{authorization_request_id}/approve",
		Summary:     "Approve an authorization request",
		Description: "Grant the connected app the chosen scopes, a subset of those it asked for; read is always granted. Replaces any earlier grant the signed-in user made to the same connected app. Returns the redirect back to the connected app, carrying an authorization code",
		Tags:        []string{"Connected Apps"},
		Security:    security,
	}, h.Approve)

	huma.Register(api, huma.Operation{
		OperationID: "deny-authorization-request",
		Method:      http.MethodPost,
		Path:        "/auth/authorization-requests/{authorization_request_id}/deny",
		Summary:     "Deny an authorization request",
		Description: "Refuse the connected app. Returns the redirect back to it, carrying an access_denied error",
		Tags:        []string{"Connected Apps"},
		Security:    security,
	}, h.Deny)

	huma.Register(api, huma.Operation{
		OperationID: "list-my-grants",
		Method:      http.MethodGet,
		Path:        "/auth/me/grants",
		Summary:     "List your connected apps",
		Description: "The signed-in user's live grants: each connected app that can act as them, with its scopes, when it was connected and when it was last used. Revoked grants and grants unused for 30 days are not listed. 404 when MCP is not enabled",
		Tags:        []string{"Connected Apps"},
		Security:    security,
	}, h.ListGrants)

	huma.Register(api, huma.Operation{
		OperationID: "get-my-grant",
		Method:      http.MethodGet,
		Path:        "/auth/me/grants/{grant_id}",
		Summary:     "Get one of your connected apps",
		Description: "One of the signed-in user's live grants. Another user's grant is not found",
		Tags:        []string{"Connected Apps"},
		Security:    security,
	}, h.GetGrant)

	huma.Register(api, huma.Operation{
		OperationID:   "revoke-my-grant",
		Method:        http.MethodPost,
		Path:          "/auth/me/grants/{grant_id}/revoke",
		Summary:       "Revoke a connected app",
		Description:   "End one of the signed-in user's grants. The connected app's access token fails on its next request and its refresh token no longer works; connecting again needs a new approval. Another user's grant is not found",
		Tags:          []string{"Connected Apps"},
		Security:      security,
		DefaultStatus: http.StatusNoContent,
	}, h.RevokeGrant)
}
