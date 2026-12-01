package middleware

import (
	"context"
	"net/http"
	"strings"

	"launchbay/internal/auth"
	apperrors "launchbay/internal/errors"
	"launchbay/internal/logger"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"
)

// orgPathParams are the path parameter names used to carry an organization's
// public ID. Both spellings exist in the route table, so both are enforced.
var orgPathParams = []string{"org_id", "organization_id"}

// OrgParamForPath reports whether an operation path is scoped to a single
// organization and, if so, which path parameter carries the organization ID.
//
// This is the single definition of "org-scoped route" used both by
// OrgScopeMiddleware and by the route coverage test, so a new route cannot be
// protected by one and missed by the other.
func OrgParamForPath(path string) (string, bool) {
	for _, name := range orgPathParams {
		if strings.Contains(path, "{"+name+"}") {
			return name, true
		}
	}
	return "", false
}

// RequireOrgAccess ensures the request is authenticated and that the caller
// belongs to orgID. Use this in handlers whose route does not carry the
// organization in its path, and which therefore cannot be covered by
// OrgScopeMiddleware.
//
// A user belongs to exactly one organization (User.organization_id is a
// required edge) and an API key is issued for exactly one organization, so
// equality is the correct test for both auth types.
func RequireOrgAccess(ctx context.Context, orgID uuid.UUID) (*auth.AuthContext, error) {
	authCtx, err := RequireAuth(ctx)
	if err != nil {
		return nil, err
	}

	if authCtx.OrganizationID != orgID {
		logger.Warn("Cross-organization access denied",
			"auth_type", authCtx.AuthType,
			"caller_org_id", authCtx.OrganizationID,
			"requested_org_id", orgID,
		)
		return nil, apperrors.NewPermissionDeniedError("you do not have access to this organization")
	}

	return authCtx, nil
}

// OrgScopeMiddleware rejects any request whose path names an organization the
// caller does not belong to.
//
// This runs for every operation registered on the API or group it is attached
// to, so org isolation is a property of the route table rather than something
// each handler has to remember to check. Handlers may still call RequireAuth
// for the auth context; they no longer need to re-check the organization.
func OrgScopeMiddleware(api huma.API) func(huma.Context, func(huma.Context)) {
	return func(ctx huma.Context, next func(huma.Context)) {
		op := ctx.Operation()
		if op == nil {
			next(ctx)
			return
		}

		paramName, scoped := OrgParamForPath(op.Path)
		if !scoped {
			// Not an org-scoped route. Handlers on these routes are responsible
			// for their own authorization; see RequireOrgAccess.
			next(ctx)
			return
		}

		raw := ctx.Param(paramName)
		if raw == "" {
			huma.WriteErr(api, ctx, http.StatusBadRequest, "organization id is required")
			return
		}

		pathOrgID, err := uuid.Parse(raw)
		if err != nil {
			huma.WriteErr(api, ctx, http.StatusBadRequest, "invalid organization id")
			return
		}

		authCtx := auth.GetAuthContext(ctx.Context())
		if authCtx == nil || !authCtx.IsAuthenticated {
			huma.WriteErr(api, ctx, http.StatusUnauthorized, "authentication required")
			return
		}

		if authCtx.OrganizationID != pathOrgID {
			logger.Warn("Cross-organization access denied",
				"auth_type", authCtx.AuthType,
				"caller_org_id", authCtx.OrganizationID,
				"requested_org_id", pathOrgID,
				"method", ctx.Method(),
				"path", op.Path,
			)
			huma.WriteErr(api, ctx, http.StatusForbidden, "you do not have access to this organization")
			return
		}

		next(ctx)
	}
}
