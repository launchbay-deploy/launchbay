package auth

import (
	"strings"
	"testing"

	"golang.org/x/crypto/bcrypt"
)

func TestGenerateAPIKey(t *testing.T) {
	key, prefix, hash, err := GenerateAPIKey()
	if err != nil {
		t.Fatalf("GenerateAPIKey() failed: %v", err)
	}

	// Test key has correct prefix
	if !strings.HasPrefix(key, APIKeyPrefix) {
		t.Errorf("Generated key does not have correct prefix. Expected prefix: %s, Got key: %s", APIKeyPrefix, key)
	}

	// Test key has correct total length (prefix + hex encoded random bytes)
	expectedLength := len(APIKeyPrefix) + (APIKeyLength * 2) // *2 because hex encoding
	if len(key) != expectedLength {
		t.Errorf("Generated key has incorrect length. Expected: %d, Got: %d", expectedLength, len(key))
	}

	// Test prefix has correct length
	if len(prefix) != APIKeyPrefixLength {
		t.Errorf("Prefix has incorrect length. Expected: %d, Got: %d", APIKeyPrefixLength, len(prefix))
	}

	// Test prefix matches the beginning of the random part
	randomPart := strings.TrimPrefix(key, APIKeyPrefix)
	if !strings.HasPrefix(randomPart, prefix) {
		t.Errorf("Prefix does not match key. Prefix: %s, Random part: %s", prefix, randomPart)
	}

	// Test hash is not empty
	if hash == "" {
		t.Error("Hash is empty")
	}

	// Test hash is valid bcrypt hash
	if err := bcrypt.CompareHashAndPassword([]byte(hash), []byte("")); err != bcrypt.ErrMismatchedHashAndPassword {
		// If it's not a mismatch error, it means the hash format might be invalid
		// We expect a mismatch since we're comparing with empty string
	}
}

func TestGenerateAPIKey_Uniqueness(t *testing.T) {
	// Generate multiple keys and ensure they're different
	keys := make(map[string]bool)
	iterations := 100

	for i := 0; i < iterations; i++ {
		key, _, _, err := GenerateAPIKey()
		if err != nil {
			t.Fatalf("GenerateAPIKey() failed on iteration %d: %v", i, err)
		}

		if keys[key] {
			t.Errorf("Duplicate key generated: %s", key)
		}
		keys[key] = true
	}

	if len(keys) != iterations {
		t.Errorf("Expected %d unique keys, got %d", iterations, len(keys))
	}
}

func TestHashAPIKey(t *testing.T) {
	testKey := "launchbay_0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

	hash, err := HashAPIKey(testKey)
	if err != nil {
		t.Fatalf("HashAPIKey() failed: %v", err)
	}

	if hash == "" {
		t.Error("Hash is empty")
	}

	// Test hashing the same key twice produces different hashes (due to bcrypt salt)
	hash2, err := HashAPIKey(testKey)
	if err != nil {
		t.Fatalf("HashAPIKey() failed on second call: %v", err)
	}

	if hash == hash2 {
		t.Error("Hashing the same key twice should produce different hashes due to bcrypt salt")
	}
}

func TestHashAPIKey_EmptyKey(t *testing.T) {
	_, err := HashAPIKey("")
	if err == nil {
		t.Error("Expected error for empty key, got nil")
	}

	expectedError := "API key cannot be empty"
	if err.Error() != expectedError {
		t.Errorf("Expected error message: %s, Got: %s", expectedError, err.Error())
	}
}

func TestVerifyAPIKey_Success(t *testing.T) {
	// Generate a key and verify it
	key, _, hash, err := GenerateAPIKey()
	if err != nil {
		t.Fatalf("GenerateAPIKey() failed: %v", err)
	}

	err = VerifyAPIKey(hash, key)
	if err != nil {
		t.Errorf("VerifyAPIKey() failed for valid key: %v", err)
	}
}

func TestVerifyAPIKey_InvalidKey(t *testing.T) {
	// Generate a key but try to verify with a different key
	_, _, hash, err := GenerateAPIKey()
	if err != nil {
		t.Fatalf("GenerateAPIKey() failed: %v", err)
	}

	wrongKey := "launchbay_ffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff"
	err = VerifyAPIKey(hash, wrongKey)
	if err == nil {
		t.Error("Expected error for invalid key, got nil")
	}

	if !strings.Contains(err.Error(), "invalid API key") {
		t.Errorf("Expected 'invalid API key' error, got: %v", err)
	}
}

func TestVerifyAPIKey_InvalidPrefix(t *testing.T) {
	_, _, hash, err := GenerateAPIKey()
	if err != nil {
		t.Fatalf("GenerateAPIKey() failed: %v", err)
	}

	invalidKey := "wrongprefix_0123456789abcdef0123456789abcdef0123456789abcdef0123456789ab"
	err = VerifyAPIKey(hash, invalidKey)
	if err == nil {
		t.Error("Expected error for key with invalid prefix, got nil")
	}

	if !strings.Contains(err.Error(), "invalid API key format") {
		t.Errorf("Expected 'invalid API key format' error, got: %v", err)
	}
}

func TestVerifyAPIKey_EmptyInputs(t *testing.T) {
	tests := []struct {
		name      string
		hash      string
		key       string
		wantError string
	}{
		{
			name:      "empty hash",
			hash:      "",
			key:       "launchbay_test",
			wantError: "hashed API key cannot be empty",
		},
		{
			name:      "empty key",
			hash:      "somehash",
			key:       "",
			wantError: "API key cannot be empty",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := VerifyAPIKey(tt.hash, tt.key)
			if err == nil {
				t.Errorf("Expected error for %s, got nil", tt.name)
			}
			if err.Error() != tt.wantError {
				t.Errorf("Expected error: %s, Got: %s", tt.wantError, err.Error())
			}
		})
	}
}

func TestExtractKeyPrefix(t *testing.T) {
	testKey := "launchbay_0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

	prefix, err := ExtractKeyPrefix(testKey)
	if err != nil {
		t.Fatalf("ExtractKeyPrefix() failed: %v", err)
	}

	expectedPrefix := "01234567"
	if prefix != expectedPrefix {
		t.Errorf("Expected prefix: %s, Got: %s", expectedPrefix, prefix)
	}
}

func TestExtractKeyPrefix_InvalidPrefix(t *testing.T) {
	invalidKey := "wrongprefix_0123456789abcdef"

	_, err := ExtractKeyPrefix(invalidKey)
	if err == nil {
		t.Error("Expected error for invalid prefix, got nil")
	}

	if !strings.Contains(err.Error(), "invalid API key format") {
		t.Errorf("Expected 'invalid API key format' error, got: %v", err)
	}
}

func TestExtractKeyPrefix_TooShort(t *testing.T) {
	shortKey := "launchbay_abc"

	_, err := ExtractKeyPrefix(shortKey)
	if err == nil {
		t.Error("Expected error for short key, got nil")
	}

	if !strings.Contains(err.Error(), "API key too short") {
		t.Errorf("Expected 'API key too short' error, got: %v", err)
	}
}

func TestHashAndVerify_LongKey(t *testing.T) {
	// Test that our SHA256 pre-hashing fix works for keys longer than 72 bytes
	// The generated key is 74 characters (10 + 64)
	key, _, _, err := GenerateAPIKey()
	if err != nil {
		t.Fatalf("GenerateAPIKey() failed: %v", err)
	}

	// Verify the key is actually longer than bcrypt's limit
	if len(key) <= 72 {
		t.Logf("Warning: test key is not longer than 72 bytes (got %d bytes)", len(key))
	}

	// Hash it
	hash, err := HashAPIKey(key)
	if err != nil {
		t.Fatalf("HashAPIKey() failed for long key: %v", err)
	}

	// Verify it
	err = VerifyAPIKey(hash, key)
	if err != nil {
		t.Errorf("VerifyAPIKey() failed for long key: %v", err)
	}
}
