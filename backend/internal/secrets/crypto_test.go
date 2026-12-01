package secrets

import (
	"crypto/rand"
	"encoding/base64"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func testKey(t *testing.T) string {
	t.Helper()
	key := make([]byte, 32)
	_, err := rand.Read(key)
	require.NoError(t, err)
	return base64.StdEncoding.EncodeToString(key)
}

func TestKeyRing_RoundTrip(t *testing.T) {
	ring, err := NewKeyRing("v1:"+testKey(t), "")
	require.NoError(t, err)

	ciphertext, keyID, err := ring.Encrypt("hunter2", nil)
	require.NoError(t, err)
	assert.Equal(t, "v1", keyID)
	assert.NotContains(t, string(ciphertext), "hunter2", "the stored bytes must not contain the plaintext")

	plaintext, err := ring.Decrypt(ciphertext, "v1", nil)
	require.NoError(t, err)
	assert.Equal(t, "hunter2", plaintext)
}

func TestKeyRing_EncryptsWithTheNewestKeyAndDecryptsWithAny(t *testing.T) {
	old, current := testKey(t), testKey(t)

	oldRing, err := NewKeyRing("v1:"+old, "")
	require.NoError(t, err)
	ciphertext, keyID, err := oldRing.Encrypt("written-under-v1", nil)
	require.NoError(t, err)
	require.Equal(t, "v1", keyID)

	// A newer key is added. New writes use it; the old ciphertext still reads.
	ring, err := NewKeyRing("v1:"+old+",v2:"+current, "")
	require.NoError(t, err)
	assert.Equal(t, "v2", ring.PrimaryKeyID(), "the last key listed encrypts by default")

	plaintext, err := ring.Decrypt(ciphertext, "v1", nil)
	require.NoError(t, err)
	assert.Equal(t, "written-under-v1", plaintext)

	_, newKeyID, err := ring.Encrypt("written-later", nil)
	require.NoError(t, err)
	assert.Equal(t, "v2", newKeyID)
}

func TestKeyRing_ExplicitPrimaryWins(t *testing.T) {
	ring, err := NewKeyRing("v1:"+testKey(t)+",v2:"+testKey(t), "v1")
	require.NoError(t, err)

	_, keyID, err := ring.Encrypt("x", nil)
	require.NoError(t, err)
	assert.Equal(t, "v1", keyID)
}

func TestKeyRing_DecryptRejectsUnknownOrWrongKey(t *testing.T) {
	ring, err := NewKeyRing("v1:"+testKey(t), "")
	require.NoError(t, err)
	ciphertext, _, err := ring.Encrypt("hunter2", nil)
	require.NoError(t, err)

	_, err = ring.Decrypt(ciphertext, "v9", nil)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "v9")

	other, err := NewKeyRing("v1:"+testKey(t), "")
	require.NoError(t, err)
	_, err = other.Decrypt(ciphertext, "v1", nil)
	assert.Error(t, err, "a different key under the same id must not decrypt")
}

func TestKeyRing_DecryptRejectsTamperedCiphertext(t *testing.T) {
	ring, err := NewKeyRing("v1:"+testKey(t), "")
	require.NoError(t, err)
	ciphertext, _, err := ring.Encrypt("hunter2", nil)
	require.NoError(t, err)

	ciphertext[len(ciphertext)-1] ^= 0xff
	_, err = ring.Decrypt(ciphertext, "v1", nil)
	assert.Error(t, err, "GCM must reject a modified ciphertext")
}

func TestKeyRing_EncryptIsNonDeterministic(t *testing.T) {
	ring, err := NewKeyRing("v1:"+testKey(t), "")
	require.NoError(t, err)

	first, _, err := ring.Encrypt("same", nil)
	require.NoError(t, err)
	second, _, err := ring.Encrypt("same", nil)
	require.NoError(t, err)

	assert.NotEqual(t, first, second, "a fresh nonce must be used per write")
}

// TestKeyRing_AdditionalDataBindsCiphertextToItsAddress is what stops a stored
// row being moved: copied to another address it no longer opens, rather than
// decrypting into whatever secret now points there.
func TestKeyRing_AdditionalDataBindsCiphertextToItsAddress(t *testing.T) {
	ring, err := NewKeyRing("v1:"+testKey(t), "")
	require.NoError(t, err)

	here := []byte("1\x00launchbay/acme/DB_PASSWORD/x")
	elsewhere := []byte("2\x00launchbay/other/DB_PASSWORD/x")

	ciphertext, _, err := ring.Encrypt("hunter2", here)
	require.NoError(t, err)

	plaintext, err := ring.Decrypt(ciphertext, "v1", here)
	require.NoError(t, err)
	assert.Equal(t, "hunter2", plaintext)

	_, err = ring.Decrypt(ciphertext, "v1", elsewhere)
	assert.Error(t, err, "the same ciphertext at another address must not open")

	_, err = ring.Decrypt(ciphertext, "v1", nil)
	assert.Error(t, err, "and must not open with the binding dropped")
}

func TestNewKeyRing_RejectsBadSpecs(t *testing.T) {
	shortKey := base64.StdEncoding.EncodeToString([]byte("too-short"))

	cases := []struct {
		name    string
		spec    string
		primary string
		wants   string
	}{
		{name: "empty", spec: "", wants: "no encryption keys"},
		{name: "missing id", spec: testKey(t), wants: "id:base64"},
		{name: "not base64", spec: "v1:not base64!", wants: "base64"},
		{name: "wrong length", spec: "v1:" + shortKey, wants: "32 bytes"},
		{name: "duplicate id", spec: "v1:" + testKey(t) + ",v1:" + testKey(t), wants: "duplicate"},
		{name: "unknown primary", spec: "v1:" + testKey(t), primary: "v2", wants: "v2"},
		{name: "empty id", spec: ":" + testKey(t), wants: "id:base64"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := NewKeyRing(tc.spec, tc.primary)
			require.Error(t, err)
			assert.Contains(t, strings.ToLower(err.Error()), strings.ToLower(tc.wants))
		})
	}
}

func TestKeyRing_IgnoresSurroundingWhitespace(t *testing.T) {
	ring, err := NewKeyRing(" v1: "+testKey(t)+" , v2:"+testKey(t)+" ", " v2 ")
	require.NoError(t, err)
	assert.Equal(t, "v2", ring.PrimaryKeyID())
}
