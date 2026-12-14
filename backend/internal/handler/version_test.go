package handler

import (
	"context"
	"fmt"
	"net/http"
	"testing"

	"launchbay/ent"
	"launchbay/internal/auth"
	"launchbay/internal/dto"
	"launchbay/internal/errors"
	"launchbay/internal/service"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"
)

// releaseTreeService is a VersionService whose GetReleaseTree fails with err.
// Every other method is left to the nil embedded interface.
type releaseTreeService struct {
	service.VersionService
	err error
}

func (s releaseTreeService) GetReleaseTree(context.Context, uuid.UUID, uuid.UUID, uuid.UUID, string, int) (*dto.ReleaseTreeDetailResponseModel, error) {
	return nil, s.err
}

func TestGetReleaseTreeErrorStatus(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want int
	}{
		{"validation error", errors.NewValidationError("bad before"), http.StatusUnprocessableEntity},
		{"not found", &ent.NotFoundError{}, http.StatusNotFound},
		{"wrapped not found", fmt.Errorf("lookup: %w", &ent.NotFoundError{}), http.StatusNotFound},
		{"internal failure", fmt.Errorf("connection refused"), http.StatusInternalServerError},
	}

	ctx := auth.SetAuthContext(context.Background(), &auth.AuthContext{IsAuthenticated: true})
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := NewVersionHandler(releaseTreeService{err: tt.err})
			_, err := h.GetReleaseTree(ctx, &GetReleaseTreeInput{})
			var se huma.StatusError
			if !errors.As(err, &se) {
				t.Fatalf("got %v, want a huma status error", err)
			}
			if se.GetStatus() != tt.want {
				t.Errorf("status = %d, want %d", se.GetStatus(), tt.want)
			}
		})
	}
}
