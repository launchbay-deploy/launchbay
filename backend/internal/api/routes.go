// Package api holds the definition of the HTTP route table.
//
// The route table lives here rather than in cmd/api so that everything which
// needs to know the shape of the API agrees on it by construction: the server,
// the OpenAPI dump used to generate the frontend client, and the test that
// asserts every org-scoped route is covered by OrgScopeMiddleware. A route
// added to one is a route added to all three.
package api

import (
	"launchbay/internal/handler"

	"github.com/danielgtaylor/huma/v2"
)

// Handlers is the set of handlers that contribute OpenAPI-documented routes.
//
// The satellite and deploy-log websocket handlers are deliberately absent: they
// register directly on a chi router and are not part of the OpenAPI document.
// SatelliteAPI below is the satellite handler's documented subset.
type Handlers struct {
	Health           *handler.HealthHandler
	Auth             *handler.AuthHandler
	Installation     *handler.InstallationHandler
	Organization     *handler.OrganizationHandler
	User             *handler.UserHandler
	APIKey           *handler.APIKeyHandler
	DimensionGroup   *handler.DimensionGroupHandler
	ApplicationGroup *handler.ApplicationGroupHandler
	Application      *handler.ApplicationHandler
	Reassign         *handler.DimensionGroupReassignHandler
	InvalidDeploys   *handler.InvalidDeploysHandler
	OpenValues       *handler.OpenValueHandler
	DeployFreezes    *handler.DeployFreezeHandler
	TargetVariables  *handler.TargetVariablesHandler
	Version          *handler.VersionHandler
	Artifact         *handler.ArtifactHandler
	Deploy           *handler.DeployHandler
	Rollout          *handler.RolloutHandler
	DeployLog        *handler.DeployLogHandler
	Secret           *handler.SecretHandler
	StepTypeRegistry *handler.StepTypeRegistryHandler
	Connection       *handler.ConnectionHandler
	SatelliteAPI     *handler.SatelliteHandler
	OAuthConsent     *handler.OAuthConsentHandler
}

// Register wires every OpenAPI-documented route onto the API.
//
// Health is registered at the root because probes should not be versioned;
// everything else goes under the v1 group.
func Register(root huma.API, v1 huma.API, h Handlers) {
	h.Health.RegisterRoutes(root)

	h.Auth.RegisterRoutes(v1)
	h.Installation.RegisterRoutes(v1)
	h.Organization.RegisterRoutes(v1)
	h.User.RegisterRoutes(v1)
	h.APIKey.RegisterRoutes(v1)
	h.DimensionGroup.RegisterRoutes(v1)
	h.ApplicationGroup.RegisterRoutes(v1)
	h.Application.RegisterRoutes(v1)
	h.Reassign.RegisterRoutes(v1)
	h.InvalidDeploys.RegisterRoutes(v1)
	h.OpenValues.RegisterRoutes(v1)
	h.DeployFreezes.RegisterRoutes(v1)
	h.TargetVariables.RegisterRoutes(v1)
	h.Version.RegisterRoutes(v1)
	h.Artifact.RegisterRoutes(v1)
	h.Deploy.RegisterRoutes(v1)
	h.Rollout.RegisterRoutes(v1)
	h.DeployLog.RegisterRoutes(v1)
	h.Secret.RegisterRoutes(v1)
	h.StepTypeRegistry.RegisterRoutes(v1)
	h.Connection.RegisterRoutes(v1)
	h.SatelliteAPI.RegisterAPIRoutes(v1)
	h.OAuthConsent.RegisterRoutes(v1)
}

// NilHandlers builds a Handlers whose dependencies are all nil.
//
// Registering a route only reads its operation definition — the handler
// function is stored, never called — so nil dependencies are enough to produce
// the complete route table and OpenAPI document. That is what lets the spec be
// dumped, and the route coverage test run, without a database, a bucket, a
// NATS connection or a GitHub app.
//
// Calling any handler built this way will panic. It is for describing the API,
// not serving it.
func NilHandlers() Handlers {
	return Handlers{
		Health:           handler.NewHealthHandler(),
		Auth:             handler.NewAuthHandler(nil),
		Installation:     handler.NewInstallationHandler("", nil),
		Organization:     handler.NewOrganizationHandler(nil),
		User:             handler.NewUserHandler(nil),
		APIKey:           handler.NewAPIKeyHandler(nil),
		DimensionGroup:   handler.NewDimensionGroupHandler(nil),
		ApplicationGroup: handler.NewApplicationGroupHandler(nil),
		Application:      handler.NewApplicationHandler(nil, nil, nil),
		Reassign:         handler.NewDimensionGroupReassignHandler(nil),
		InvalidDeploys:   handler.NewInvalidDeploysHandler(nil),
		OpenValues:       handler.NewOpenValueHandler(nil),
		DeployFreezes:    handler.NewDeployFreezeHandler(nil),
		TargetVariables:  handler.NewTargetVariablesHandler(nil),
		Version:          handler.NewVersionHandler(nil),
		Artifact:         handler.NewArtifactHandler(nil),
		Deploy:           handler.NewDeployHandler(nil),
		Rollout:          handler.NewRolloutHandler(nil),
		DeployLog:        handler.NewDeployLogHandler(nil),
		Secret:           handler.NewSecretHandler(nil),
		StepTypeRegistry: handler.NewStepTypeRegistryHandler(nil),
		Connection:       handler.NewConnectionHandler(nil, nil),
		SatelliteAPI:     handler.NewSatelliteHandler(nil, nil, nil, nil, nil, nil, nil, nil, 0),
		OAuthConsent:     handler.NewOAuthConsentHandler(nil),
	}
}
