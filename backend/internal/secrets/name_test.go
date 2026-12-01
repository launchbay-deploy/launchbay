package secrets

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestValidateName(t *testing.T) {
	cases := []struct {
		name  string
		input string
		wants string
	}{
		{name: "simple", input: "DB_PASSWORD"},
		{name: "digits", input: "S3_KEY_2"},
		{name: "single letter", input: "X"},
		{name: "empty", input: "", wants: "uppercase"},
		{name: "lowercase", input: "db_password", wants: "uppercase"},
		{name: "leading underscore", input: "_DB", wants: "uppercase"},
		{name: "leading digit", input: "1DB", wants: "uppercase"},
		{name: "hyphen", input: "DB-PASSWORD", wants: "uppercase"},
		{name: "space", input: "DB PASSWORD", wants: "uppercase"},
		{name: "too long", input: string(make([]byte, 0, 129)) + strings1(129), wants: "128"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := ValidateName(tc.input)
			if tc.wants == "" {
				assert.NoError(t, err)
				return
			}
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.wants)
		})
	}
}

// strings1 returns a valid name of exactly n characters.
func strings1(n int) string {
	out := make([]byte, n)
	for i := range out {
		out[i] = 'A'
	}
	return string(out)
}
