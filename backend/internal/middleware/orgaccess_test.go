package middleware

import (
	"context"
	"testing"

	"launchbay/internal/auth"
	apperrors "launchbay/internal/errors"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestOrgParamForPath(t *testing.T) {
	tests := []struct {
		name      string
		path      string
		wantParam string
		wantOK    bool
	}{
		{
			name:      "org_id spelling",
			path:      "/api/v1/organizations/{org_id}/application-groups",
			wantParam: "org_id",
			wantOK:    true,
		},
		{
			name:      "organization_id spelling",
			path:      "/api/v1/organizations/{organization_id}/satellites",
			wantParam: "organization_id",
			wantOK:    true,
		},
		{
			name:      "deeply nested org route",
			path:      "/api/v1/organizations/{org_id}/application-groups/{app_group_id}/applications/{application_id}/versions/{version_id}",
			wantParam: "org_id",
			wantOK:    true,
		},
		{
			name:   "collection route with no org",
			path:   "/api/v1/organizations",
			wantOK: false,
		},
		{
			name:   "org-less lookup route",
			path:   "/api/v1/versions/{version_id}",
			wantOK: false,
		},
		{
			name:   "public route",
			path:   "/api/v1/auth/login",
			wantOK: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			param, ok := OrgParamForPath(tt.path)
			assert.Equal(t, tt.wantOK, ok)
			if tt.wantOK {
				assert.Equal(t, tt.wantParam, param)
			}
		})
	}
}

func authedContext(orgID uuid.UUID, authType auth.AuthType) context.Context {
	return auth.SetAuthContext(context.Background(), &auth.AuthContext{
		AuthType:        authType,
		UserID:          uuid.New(),
		OrganizationID:  orgID,
		IsAuthenticated: true,
	})
}

func TestRequireOrgAccess_AllowsOwnOrganization(t *testing.T) {
	orgID := uuid.New()

	authCtx, err := RequireOrgAccess(authedContext(orgID, auth.AuthTypeUser), orgID)

	require.NoError(t, err)
	assert.Equal(t, orgID, authCtx.OrganizationID)
}

func TestRequireOrgAccess_DeniesOtherOrganization(t *testing.T) {
	callerOrg := uuid.New()
	otherOrg := uuid.New()

	_, err := RequireOrgAccess(authedContext(callerOrg, auth.AuthTypeUser), otherOrg)

	require.Error(t, err)

	var appErr *apperrors.AppError
	require.True(t, apperrors.As(err, &appErr), "expected an AppError, got %T", err)
	assert.Equal(t, 403, appErr.Code)
}

func TestRequireOrgAccess_DeniesOtherOrganizationForAPIKeys(t *testing.T) {
	callerOrg := uuid.New()
	otherOrg := uuid.New()

	_, err := RequireOrgAccess(authedContext(callerOrg, auth.AuthTypeAPIKey), otherOrg)

	require.Error(t, err)

	var appErr *apperrors.AppError
	require.True(t, apperrors.As(err, &appErr))
	assert.Equal(t, 403, appErr.Code)
}

func TestRequireOrgAccess_RequiresAuthentication(t *testing.T) {
	_, err := RequireOrgAccess(context.Background(), uuid.New())

	require.Error(t, err)

	var appErr *apperrors.AppError
	require.True(t, apperrors.As(err, &appErr))
	assert.Equal(t, 401, appErr.Code)
}

func TestRequireOrgAccess_DeniesUnauthenticatedContext(t *testing.T) {
	// An auth context that exists but was never marked authenticated must not
	// be treated as a valid principal.
	ctx := auth.SetAuthContext(context.Background(), &auth.AuthContext{
		OrganizationID:  uuid.New(),
		IsAuthenticated: false,
	})

	_, err := RequireOrgAccess(ctx, uuid.New())

	require.Error(t, err)
}
