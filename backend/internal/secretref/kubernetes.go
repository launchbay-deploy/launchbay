package secretref

import (
	"fmt"
	"strings"
)

// KubernetesBackendType is the backend type whose values live in Kubernetes
// Secrets, read by the satellite in its own cluster.
const KubernetesBackendType = "kubernetes"

// SplitKubernetesKey reads a Kubernetes Secret key: `namespace/name/key`.
func SplitKubernetesKey(key string) (namespace, name, field string, err error) {
	parts := strings.Split(key, "/")
	if len(parts) != 3 || parts[0] == "" || parts[1] == "" || parts[2] == "" {
		return "", "", "", fmt.Errorf("%q is not a Kubernetes Secret key; write namespace/name/key", key)
	}
	return parts[0], parts[1], parts[2], nil
}

// ValidateKubernetesKey reports whether a key names a Kubernetes Secret entry.
// The control plane applies this when a key is registered, so a typo is caught
// there rather than by a deploy.
func ValidateKubernetesKey(key string) error {
	_, _, _, err := SplitKubernetesKey(key)
	return err
}
