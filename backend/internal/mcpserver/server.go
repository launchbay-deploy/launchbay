package mcpserver

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"launchbay/ent"
	"launchbay/internal/auth"
	apperrors "launchbay/internal/errors"
	"launchbay/internal/logger"
	"launchbay/internal/service"

	sdkauth "github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// principalKey is where the verifier leaves the grant principal in
// TokenInfo.Extra.
const principalKey = "launchbay_grant"

// newMCPHandler serves the MCP server over Streamable HTTP, behind a bearer
// token check that accepts grant access tokens and nothing else: not user
// session tokens, not API keys.
func newMCPHandler(deps Dependencies) http.Handler {
	settings := deps.OAuth.Settings()

	server := mcp.NewServer(&mcp.Implementation{Name: "launchbay", Title: "launchbay"}, &mcp.ServerOptions{
		Instructions: "launchbay deploys applications to deploy targets. Everything here acts as the signed-in launchbay user, in their organization.",
	})
	registerTools(server, deps)

	// Stateless, so any API replica can answer any request without sticky
	// sessions.
	handler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server },
		&mcp.StreamableHTTPOptions{Stateless: true})

	verifier := func(ctx context.Context, token string, _ *http.Request) (*sdkauth.TokenInfo, error) {
		principal, err := deps.OAuth.VerifyAccessToken(ctx, token)
		if err != nil {
			var appErr *apperrors.AppError
			if errors.As(err, &appErr) && appErr.Code == http.StatusUnauthorized {
				return nil, fmt.Errorf("%w: %s", sdkauth.ErrInvalidToken, appErr.Message)
			}
			return nil, err
		}
		return &sdkauth.TokenInfo{
			Scopes:     principal.Scopes,
			Expiration: principal.ExpiresAt,
			UserID:     principal.UserID.String(),
			Extra:      map[string]any{principalKey: principal},
		}, nil
	}

	return sdkauth.RequireBearerToken(verifier, &sdkauth.RequireBearerTokenOptions{
		ResourceMetadataURL: settings.PublicURL + ProtectedResourceMetadataPath + MCPPath,
	})(handler)
}

// principalFrom returns the grant a tool call is made under, and a context
// carrying the grant's user as the authenticated principal, so the service
// layer sees the same caller a REST request from that user would give it.
func principalFrom(ctx context.Context, req *mcp.CallToolRequest) (context.Context, *service.GrantPrincipal, error) {
	if req.Extra == nil || req.Extra.TokenInfo == nil {
		return nil, nil, errors.New("not authenticated")
	}
	principal, ok := req.Extra.TokenInfo.Extra[principalKey].(*service.GrantPrincipal)
	if !ok {
		return nil, nil, errors.New("not authenticated")
	}
	ctx = auth.SetAuthContext(ctx, &auth.AuthContext{
		AuthType:        auth.AuthTypeUser,
		UserID:          principal.UserID,
		Username:        principal.Username,
		OrganizationID:  principal.OrganizationID,
		GrantID:         principal.GrantID,
		IsAuthenticated: true,
	})
	return ctx, principal, nil
}

// requireScope returns the tool error for a grant without scope.
func requireScope(p *service.GrantPrincipal, scope string) error {
	if !p.HasScope(scope) {
		return fmt.Errorf("this connection does not have the %q scope; reconnect launchbay and grant it", scope)
	}
	return nil
}

// authorize is how every tool starts: it returns the grant a call is made
// under and a context carrying its user, or the tool error for a call without
// a grant or a grant without scope.
func authorize(ctx context.Context, req *mcp.CallToolRequest, scope string) (context.Context, *service.GrantPrincipal, error) {
	ctx, principal, err := principalFrom(ctx, req)
	if err != nil {
		return nil, nil, err
	}
	if err := requireScope(principal, scope); err != nil {
		return nil, nil, err
	}
	return ctx, principal, nil
}

// toolError turns a service error into the error a tool returns, which the
// model reads. Not-found and validation errors say what was wrong; anything
// else is logged and reported only as an internal error, so no internals
// reach the client.
func toolError(err error) error {
	if err == nil {
		return nil
	}
	var validation *apperrors.ValidationError
	if errors.As(err, &validation) {
		return errors.New(validation.Message)
	}
	// A document REST refuses with its reasons, which say what to fix.
	var refusal *service.RequirementsRefusal
	if errors.As(err, &refusal) {
		return errors.New(refusal.Error())
	}
	var invalid *service.InvalidStepSequenceError
	if errors.As(err, &invalid) {
		return errors.New(invalid.Error())
	}
	var appErr *apperrors.AppError
	if errors.As(err, &appErr) && appErr.Code >= 400 && appErr.Code < 500 {
		return errors.New(appErr.Message)
	}
	if ent.IsNotFound(err) {
		return errors.New("not found")
	}
	logger.Error("MCP tool call failed", "error", err)
	return errors.New("internal error")
}
