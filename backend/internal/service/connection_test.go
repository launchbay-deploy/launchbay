package service

import (
	"context"
	"testing"

	"launchbay/internal/config"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

// An installation without a GitHub App says so, rather than sending the user
// to an installation page for an app with no name.
func TestGitHubInstallationURLWithoutGitHubApp(t *testing.T) {
	svc := NewConnectionService(nil, nil, &config.Config{})

	_, err := svc.GetGitHubInstallationURL(context.Background(), uuid.New())

	require.ErrorIs(t, err, ErrGitHubAppNotConfigured)
}
