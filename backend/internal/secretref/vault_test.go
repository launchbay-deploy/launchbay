package secretref

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSplitVaultKey(t *testing.T) {
	cases := []struct {
		key                string
		mount, path, field string
	}{
		{key: "secret/app/db#password", mount: "secret", path: "app/db", field: "password"},
		{key: "kv/app#token", mount: "kv", path: "app", field: "token"},
		{key: "secret/teams/acme/prod/db#password", mount: "secret", path: "teams/acme/prod/db", field: "password"},
	}

	for _, tc := range cases {
		t.Run(tc.key, func(t *testing.T) {
			mount, path, field, err := SplitVaultKey(tc.key)
			require.NoError(t, err)
			assert.Equal(t, tc.mount, mount)
			assert.Equal(t, tc.path, path, "the path keeps every segment between the mount and the field")
			assert.Equal(t, tc.field, field)
		})
	}
}

func TestValidateVaultKey_RejectsWhatCannotBeRead(t *testing.T) {
	for _, key := range []string{
		"",
		"secret/app/db",    // no field
		"secret/app/db#",   // empty field
		"#password",        // no path
		"secret#password",  // no path under the mount
		"/app#password",    // no mount
		"secret/#password", // empty path
		"secret/app#a/b",   // a field is one segment
	} {
		t.Run(key, func(t *testing.T) {
			err := ValidateVaultKey(key)
			require.Error(t, err)
			assert.Contains(t, err.Error(), "mount/path#field")
		})
	}
}
