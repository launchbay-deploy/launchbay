package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"

	"golang.org/x/crypto/bcrypt"
)

const (
	// APIKeyPrefix is the prefix for all API keys
	APIKeyPrefix = "launchbay_"

	// APIKeyLength is the length of the random part of the API key in bytes
	APIKeyLength = 32

	// APIKeyPrefixLength is the number of characters from the key to store as prefix
	// This is used for identification without storing the full key
	APIKeyPrefixLength = 8
)

// GenerateAPIKey generates a new API key with the format: launchbay_<random_hex>
// Returns the full key, the prefix (for identification), and the bcrypt hash
func GenerateAPIKey() (key, prefix, hash string, err error) {
	// Generate random bytes
	randomBytes := make([]byte, APIKeyLength)
	if _, err := rand.Read(randomBytes); err != nil {
		return "", "", "", fmt.Errorf("failed to generate random bytes: %w", err)
	}

	// Convert to hex and create key with prefix
	randomHex := hex.EncodeToString(randomBytes)
	key = APIKeyPrefix + randomHex

	// Extract prefix for identification (first 8 chars after "launchbay_")
	if len(randomHex) < APIKeyPrefixLength {
		return "", "", "", fmt.Errorf("generated key is too short")
	}
	prefix = randomHex[:APIKeyPrefixLength]

	// Hash the full key
	hash, err = HashAPIKey(key)
	if err != nil {
		return "", "", "", fmt.Errorf("failed to hash API key: %w", err)
	}

	return key, prefix, hash, nil
}

// HashAPIKey hashes an API key using bcrypt
// Pre-hashes with SHA256 to ensure input stays within bcrypt's 72-byte limit
func HashAPIKey(key string) (string, error) {
	if key == "" {
		return "", fmt.Errorf("API key cannot be empty")
	}

	// Pre-hash with SHA256 to handle keys longer than 72 bytes
	// This is a common pattern for using bcrypt with long inputs
	sha := sha256.Sum256([]byte(key))
	shaHex := hex.EncodeToString(sha[:])

	hashedBytes, err := bcrypt.GenerateFromPassword([]byte(shaHex), BcryptCost)
	if err != nil {
		return "", fmt.Errorf("failed to hash API key: %w", err)
	}

	return string(hashedBytes), nil
}

// VerifyAPIKey checks if a plaintext API key matches a hashed API key
func VerifyAPIKey(hashedKey, key string) error {
	if hashedKey == "" {
		return fmt.Errorf("hashed API key cannot be empty")
	}
	if key == "" {
		return fmt.Errorf("API key cannot be empty")
	}

	// Verify the key has the correct prefix
	if !strings.HasPrefix(key, APIKeyPrefix) {
		return fmt.Errorf("invalid API key format")
	}

	// Pre-hash with SHA256 to match the hashing process
	sha := sha256.Sum256([]byte(key))
	shaHex := hex.EncodeToString(sha[:])

	err := bcrypt.CompareHashAndPassword([]byte(hashedKey), []byte(shaHex))
	if err != nil {
		if err == bcrypt.ErrMismatchedHashAndPassword {
			return fmt.Errorf("invalid API key")
		}
		return fmt.Errorf("failed to verify API key: %w", err)
	}

	return nil
}

// ExtractKeyPrefix extracts the prefix from a full API key
// Returns the first 8 characters of the random part
func ExtractKeyPrefix(key string) (string, error) {
	if !strings.HasPrefix(key, APIKeyPrefix) {
		return "", fmt.Errorf("invalid API key format")
	}

	// Remove the "launchbay_" prefix
	randomPart := strings.TrimPrefix(key, APIKeyPrefix)

	if len(randomPart) < APIKeyPrefixLength {
		return "", fmt.Errorf("API key too short")
	}

	return randomPart[:APIKeyPrefixLength], nil
}
