package secretref

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestSplitKubernetesKey is the shape both sides agree on: the control plane
// checks it when a key is registered, the satellite reads by it at deploy time.
func TestSplitKubernetesKey(t *testing.T) {
	namespace, name, field, err := SplitKubernetesKey("deploys/app-credentials/password")
	require.NoError(t, err)
	assert.Equal(t, "deploys", namespace)
	assert.Equal(t, "app-credentials", name)
	assert.Equal(t, "password", field)

	for _, key := range []string{"", "name", "ns/name", "ns/name/key/extra", "/n/k", "n//k", "n/k/"} {
		t.Run(key, func(t *testing.T) {
			err := ValidateKubernetesKey(key)
			require.Error(t, err)
			assert.Contains(t, err.Error(), "namespace/name/key")
		})
	}
}
