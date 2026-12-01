package secretref

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNewToken(t *testing.T) {
	first, err := NewToken()
	require.NoError(t, err)
	second, err := NewToken()
	require.NoError(t, err)

	assert.Regexp(t, `^__LB_SECRET_[0-9a-f]{16}__$`, first)
	assert.NotEqual(t, first, second)
}

func TestTokensByName(t *testing.T) {
	refs := []DeployReference{
		{Name: "A", SecretID: uuid.New(), Token: "__LB_SECRET_0000000000000001__"},
		{Name: "B", SecretID: uuid.New(), Token: "__LB_SECRET_0000000000000002__"},
	}
	assert.Equal(t, map[string]string{
		"A": "__LB_SECRET_0000000000000001__",
		"B": "__LB_SECRET_0000000000000002__",
	}, TokensByName(refs))
	assert.Empty(t, TokensByName(nil))
}
