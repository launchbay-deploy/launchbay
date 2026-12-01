package dto

import (
	"time"

	"github.com/google/uuid"
)

// ConnectedAppReferenceResponseModel names a connected app.
type ConnectedAppReferenceResponseModel struct {
	ID   uuid.UUID `json:"id" doc:"The connected app's ID, which is also its OAuth client_id"`
	Name string    `json:"name" doc:"The name the connected app registered with"`
}

// OrganizationReferenceResponseModel names an organization.
type OrganizationReferenceResponseModel struct {
	ID          uuid.UUID `json:"id"`
	Name        string    `json:"name"`
	DisplayName string    `json:"display_name"`
}

// AuthorizationRequestDetailResponseModel is what the consent screen shows: a
// connected app asking to act as the signed-in user in their organization.
type AuthorizationRequestDetailResponseModel struct {
	ID              uuid.UUID                          `json:"id"`
	ConnectedApp    ConnectedAppReferenceResponseModel `json:"connected_app"`
	Organization    OrganizationReferenceResponseModel `json:"organization" doc:"The signed-in user's organization, which the grant will act in"`
	RequestedScopes []string                           `json:"requested_scopes" doc:"The scopes the connected app asked for"`
	ExpiresAt       time.Time                          `json:"expires_at" doc:"When the request can no longer be decided"`
}

// ApproveAuthorizationRequestRequestModel is the signed-in user's approval.
type ApproveAuthorizationRequestRequestModel struct {
	Scopes []string `json:"scopes,omitempty" required:"false" enum:"read,deploy,configure" doc:"The scopes to grant, a subset of those requested. read is always granted"`
}

// AuthorizationDecisionResponseModel says where to send the browser after a
// decision: back to the connected app, with an authorization code when
// approved and an access_denied error when denied.
type AuthorizationDecisionResponseModel struct {
	RedirectTo string `json:"redirect_to" doc:"The connected app's redirect URI with the OAuth response parameters"`
}

// GrantListResponseModel is one of the signed-in user's live grants: a
// connected app that can act as them.
type GrantListResponseModel struct {
	ID           uuid.UUID                          `json:"id"`
	ConnectedApp ConnectedAppReferenceResponseModel `json:"connected_app"`
	Scopes       []string                           `json:"scopes" doc:"The scopes the grant permits"`
	CreatedAt    time.Time                          `json:"created_at" doc:"When the user connected the app"`
	LastUsedAt   *time.Time                         `json:"last_used_at,omitempty" required:"false" doc:"When the connected app last refreshed its tokens or called the MCP server. The grant ends after 30 days without use"`
	ExpiresAt    time.Time                          `json:"expires_at" doc:"When the grant ends if it goes unused until then"`
}

// GrantDetailResponseModel is one of the signed-in user's live grants.
type GrantDetailResponseModel struct {
	ID           uuid.UUID                          `json:"id"`
	ConnectedApp ConnectedAppReferenceResponseModel `json:"connected_app"`
	Scopes       []string                           `json:"scopes" doc:"The scopes the grant permits"`
	Resource     string                             `json:"resource" doc:"The resource the grant is valid for: the MCP server's URL"`
	CreatedAt    time.Time                          `json:"created_at" doc:"When the user connected the app"`
	LastUsedAt   *time.Time                         `json:"last_used_at,omitempty" required:"false" doc:"When the connected app last refreshed its tokens or called the MCP server. The grant ends after 30 days without use"`
	ExpiresAt    time.Time                          `json:"expires_at" doc:"When the grant ends if it goes unused until then"`
}
