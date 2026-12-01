package handler

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
)

// HealthHandler handles HTTP requests for health checks
type HealthHandler struct{}

// NewHealthHandler creates a new health handler
func NewHealthHandler() *HealthHandler {
	return &HealthHandler{}
}

// HealthInput defines the input for health check
type HealthInput struct{}

// HealthOutput defines the output for health check
type HealthOutput struct {
	Body struct {
		Status string `json:"status" doc:"Health status of the API"`
	}
}

// Check handles GET /healthz
func (h *HealthHandler) Check(ctx context.Context, input *HealthInput) (*HealthOutput, error) {
	output := &HealthOutput{}
	output.Body.Status = "ok"
	return output, nil
}

// RegisterRoutes registers the health routes with the API
func (h *HealthHandler) RegisterRoutes(api huma.API) {
	huma.Register(api, huma.Operation{
		OperationID: "health-check",
		Method:      http.MethodGet,
		Path:        "/healthz",
		Summary:     "Health check endpoint",
		Tags:        []string{"Health"},
	}, h.Check)
}
