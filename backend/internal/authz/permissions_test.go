package authz

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// TestSecretPermissions pins the vocabulary: the strings are what a future
// enforcement layer and any seeded role will both match on, so a rename is a
// breaking change rather than a tidy-up.
func TestSecretPermissions(t *testing.T) {
	permissions := SecretPermissions()

	actions := make([]string, 0, len(permissions))
	for _, permission := range permissions {
		assert.Equal(t, ResourceSecret, permission.ResourceType)
		assert.Equal(t, []string{"application", "application_group", "organization"}, permission.Scopes,
			"a secret permission is grantable at every level a secret can live at")
		actions = append(actions, permission.Action)
	}

	assert.Equal(t, []string{"secret:read", "secret:write", "secret:delete"}, actions)
}
