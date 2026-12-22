// Package mcpserver serves launchbay's MCP server and the OAuth authorization
// server MCP clients use to get a token for it.
//
// None of these routes are part of launchbay's OpenAPI document: they follow
// external specs (RFC 8414, 9728, 7591, 8707, OAuth 2.1 and MCP) and are
// mounted directly on the chi router, and only when the installation sets
// MCP_ENABLED. The consent operations the SPA calls in the middle of the flow
// are launchbay's own API; see handler.OAuthConsentHandler.
package mcpserver

import (
	"net/http"
	"strings"

	"launchbay/internal/config"
	"launchbay/internal/service"

	"github.com/go-chi/chi/v5"
	"github.com/rs/cors"
)

// Paths of the routes this package serves.
const (
	MCPPath                       = "/mcp"
	ProtectedResourceMetadataPath = "/.well-known/oauth-protected-resource"
	AuthServerMetadataPath        = "/.well-known/oauth-authorization-server"
	RegisterPath                  = "/oauth/register"
	AuthorizePath                 = "/oauth/authorize"
	TokenPath                     = "/oauth/token"
)

// Dependencies are what the MCP server and its authorization server need.
type Dependencies struct {
	OAuth            service.OAuthService
	Applications     service.ApplicationService
	StepSequences    service.StepSequenceService
	StepTypes        service.StepTypeRegistryService
	TargetVariables  service.TargetVariablesService
	ApplicationGroup service.ApplicationGroupService
	DimensionGroups  service.DimensionGroupService
	Reassign         service.DimensionGroupReassignService
	Versions         service.VersionService
	Deploys          service.DeployService
	Rollouts         service.RolloutService
	DeployLogs       service.DeployLogService
	DeployTargets    service.DeployTargetService
	OpenValues       service.OpenValueService
	DeployFreezes    service.DeployFreezeService
	// Version is the installation's version, as GET /api/v1/installation
	// reports it (buildinfo.Version).
	Version string
}

// SettingsFromConfig returns the authorization server's settings, and whether
// the installation has enabled MCP at all.
func SettingsFromConfig(cfg *config.Config) (service.OAuthSettings, bool) {
	if !cfg.MCPEnabled {
		return service.OAuthSettings{}, false
	}
	return service.OAuthSettings{
		PublicURL:       cfg.APIPublicURL,
		FrontendBaseURL: cfg.FrontendBaseURL,
		JWTSecret:       cfg.JWTSecret,
	}, true
}

// Mount adds the MCP server, the OAuth endpoints and their metadata documents
// to router. With no OAuth service, because MCP is not enabled, it adds
// nothing and none of these routes exist.
func Mount(router chi.Router, deps Dependencies) {
	if deps.OAuth == nil {
		return
	}
	settings := deps.OAuth.Settings()
	prm := protectedResourceMetadataHandler(settings)

	// RFC 9728 puts the metadata for https://host/mcp at
	// /.well-known/oauth-protected-resource/mcp. Clients that only look at the
	// root find the same document there.
	router.Handle(ProtectedResourceMetadataPath+MCPPath, prm)
	router.Handle(ProtectedResourceMetadataPath, prm)
	router.Handle(AuthServerMetadataPath, authServerMetadataHandler(settings))

	as := &authorizationServer{oauth: deps.OAuth}
	router.Post(RegisterPath, as.register)
	router.Get(AuthorizePath, as.authorize)
	router.Post(TokenPath, as.token)

	router.Handle(MCPPath, newMCPHandler(deps))
}

// openCORSPaths are called by native MCP clients and by browser-based ones
// from origins the installation cannot know, so they answer cross-origin
// requests whatever CORS_ALLOWED_ORIGINS says. None of them rely on cookies or
// the user's session.
func isOpenCORSPath(path string) bool {
	return strings.HasPrefix(path, "/.well-known/") || path == RegisterPath || path == TokenPath
}

// WithOpenCORS routes requests for the metadata, registration and token
// endpoints through a CORS policy that allows any origin, and everything else
// through configured, the installation's own CORS handling. next is the
// router without any CORS handling.
func WithOpenCORS(configured http.Handler, next http.Handler) http.Handler {
	open := cors.New(cors.Options{
		AllowedOrigins:   []string{"*"},
		AllowedMethods:   []string{http.MethodGet, http.MethodPost, http.MethodOptions},
		AllowedHeaders:   []string{"Authorization", "Content-Type", "MCP-Protocol-Version"},
		AllowCredentials: false,
	}).Handler(next)

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if isOpenCORSPath(r.URL.Path) {
			open.ServeHTTP(w, r)
			return
		}
		configured.ServeHTTP(w, r)
	})
}
