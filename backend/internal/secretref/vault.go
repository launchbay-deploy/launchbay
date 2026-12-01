package secretref

import (
	"fmt"
	"strings"
)

// VaultBackendType is the backend type whose values live in HashiCorp Vault,
// read by the satellite from a Vault only it can reach.
const VaultBackendType = "vault"

// SplitVaultKey reads a Vault KV v2 key: `mount/path#field`. The path may have
// any number of segments, as Vault paths do; the field is the entry within the
// secret at that path.
func SplitVaultKey(key string) (mount, path, field string, err error) {
	malformed := fmt.Errorf("%q is not a Vault key; write mount/path#field", key)

	address, field, found := strings.Cut(key, "#")
	if !found || field == "" {
		return "", "", "", malformed
	}
	mount, path, found = strings.Cut(address, "/")
	if !found || mount == "" || path == "" {
		return "", "", "", malformed
	}
	if strings.Contains(field, "/") {
		return "", "", "", malformed
	}
	return mount, path, field, nil
}

// ValidateVaultKey reports whether a key names a Vault KV v2 entry.
func ValidateVaultKey(key string) error {
	_, _, _, err := SplitVaultKey(key)
	return err
}
