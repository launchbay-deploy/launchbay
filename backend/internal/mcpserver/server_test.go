package mcpserver

import (
	"context"
	"testing"

	"launchbay/internal/auth"
	"launchbay/internal/service"

	"github.com/google/uuid"
	sdkauth "github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Every grant has read, so a call without it cannot be made over HTTP; the
// check every tool starts with is tested here instead.

func callWith(principal *service.GrantPrincipal) *mcp.CallToolRequest {
	return &mcp.CallToolRequest{Extra: &mcp.RequestExtra{TokenInfo: &sdkauth.TokenInfo{
		Extra: map[string]any{principalKey: principal},
	}}}
}

func TestAuthorize(t *testing.T) {
	principal := &service.GrantPrincipal{
		GrantID:        uuid.New(),
		UserID:         uuid.New(),
		Username:       "ada",
		OrganizationID: uuid.New(),
		Scopes:         []string{service.ScopeRead},
	}

	t.Run("a grant with the scope acts as its user", func(t *testing.T) {
		ctx, got, err := authorize(context.Background(), callWith(principal), service.ScopeRead)
		require.NoError(t, err)
		assert.Same(t, principal, got)
		authCtx := auth.GetAuthContext(ctx)
		require.NotNil(t, authCtx)
		assert.Equal(t, principal.UserID, authCtx.UserID)
		assert.Equal(t, principal.OrganizationID, authCtx.OrganizationID)
	})

	t.Run("a grant without the scope gets an error naming it", func(t *testing.T) {
		_, _, err := authorize(context.Background(), callWith(principal), service.ScopeDeploy)
		require.Error(t, err)
		assert.Contains(t, err.Error(), `"deploy"`)

		_, _, err = authorize(context.Background(), callWith(&service.GrantPrincipal{Scopes: []string{service.ScopeDeploy}}), service.ScopeRead)
		require.Error(t, err)
		assert.Contains(t, err.Error(), `"read"`)
	})

	t.Run("a call without a grant is refused", func(t *testing.T) {
		_, _, err := authorize(context.Background(), &mcp.CallToolRequest{}, service.ScopeRead)
		assert.Error(t, err)
	})
}
