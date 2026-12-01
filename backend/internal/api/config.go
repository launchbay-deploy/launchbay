package api

import "github.com/danielgtaylor/huma/v2"

// V1Prefix is the path prefix every documented route below the root carries.
const V1Prefix = "/api/v1"

// NewHumaConfig returns the huma configuration that shapes the OpenAPI
// document.
//
// The server and the spec dump share this so the generated client is described
// by the same document the server serves. Anything that affects only runtime
// behaviour — transformers, middleware — belongs at the call site, not here.
func NewHumaConfig(title, version string) huma.Config {
	cfg := huma.DefaultConfig(title, version)

	cfg.Components.SecuritySchemes = map[string]*huma.SecurityScheme{
		"bearerAuth": {
			Type:         "http",
			Scheme:       "bearer",
			BearerFormat: "JWT",
			Description:  "launchbay access token",
		},
		"apiKeyAuth": {
			Type:        "apiKey",
			In:          "header",
			Name:        "X-API-Key",
			Description: "API key for service-to-service authentication",
		},
	}

	return cfg
}
