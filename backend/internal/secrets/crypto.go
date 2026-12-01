// Package secrets holds the domain rules for Launchbay secrets: how values are
// encrypted at rest in the built-in database backend, how names are found by
// the scope walk, and where a secret may be referenced.
//
// See backend/CONTEXT.md for the vocabulary and
// adr/secrets/satellite-side-resolution.md for where values are allowed to exist.
package secrets

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"io"
	"strings"
)

// keyLength is the AES-256 key size. Anything else is a configuration error
// rather than something to pad or truncate.
const keyLength = 32

// KeyRing is the set of encryption keys the database backend may use. Every
// key can decrypt; one, the primary, encrypts. Rotation is therefore adding a
// key and re-encrypting in the background rather than a migration: ciphertext
// written under an older key keeps reading until it is rewritten.
type KeyRing struct {
	keys    map[string][]byte
	primary string
}

// NewKeyRing parses a key ring from configuration.
//
// spec is a comma-separated list of `id:base64key` pairs, each key exactly 32
// bytes once decoded. primary names the key that encrypts; empty means the
// last key listed, so appending a key rotates by default.
func NewKeyRing(spec, primary string) (*KeyRing, error) {
	ring := &KeyRing{keys: map[string][]byte{}}

	var lastID string
	for _, entry := range strings.Split(spec, ",") {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}

		id, encoded, found := strings.Cut(entry, ":")
		id = strings.TrimSpace(id)
		if !found || id == "" {
			return nil, fmt.Errorf("encryption key %q is not in the form id:base64key", entry)
		}

		key, err := base64.StdEncoding.DecodeString(strings.TrimSpace(encoded))
		if err != nil {
			return nil, fmt.Errorf("encryption key %q is not valid base64: %w", id, err)
		}
		if len(key) != keyLength {
			return nil, fmt.Errorf("encryption key %q must be %d bytes once decoded, got %d", id, keyLength, len(key))
		}
		if _, exists := ring.keys[id]; exists {
			return nil, fmt.Errorf("duplicate encryption key id %q", id)
		}

		ring.keys[id] = key
		lastID = id
	}

	if len(ring.keys) == 0 {
		return nil, fmt.Errorf("no encryption keys configured")
	}

	primary = strings.TrimSpace(primary)
	if primary == "" {
		primary = lastID
	}
	if _, exists := ring.keys[primary]; !exists {
		return nil, fmt.Errorf("primary encryption key id %q is not in the key ring", primary)
	}
	ring.primary = primary

	return ring, nil
}

// PrimaryKeyID is the id of the key new writes are encrypted under.
func (r *KeyRing) PrimaryKeyID() string { return r.primary }

// Encrypt seals a value under the primary key and returns the ciphertext with
// the id of the key that wrote it. The id must be stored alongside the
// ciphertext: without it the value cannot be read back after a rotation.
//
// aad is authenticated but not encrypted, and must identify where the
// ciphertext is being stored. Decryption fails unless the same aad is
// supplied, so a row copied to another address, another organization's key
// say, no longer opens.
func (r *KeyRing) Encrypt(plaintext string, aad []byte) ([]byte, string, error) {
	gcm, err := r.gcm(r.primary)
	if err != nil {
		return nil, "", err
	}

	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, "", fmt.Errorf("failed to generate nonce: %w", err)
	}

	// The nonce is prepended to the ciphertext; it is not secret, only unique.
	return gcm.Seal(nonce, nonce, []byte(plaintext), aad), r.primary, nil
}

// Decrypt opens a ciphertext written under keyID. It fails if the key is not
// in the ring, the ciphertext has been altered, or aad differs from what it
// was sealed with.
func (r *KeyRing) Decrypt(ciphertext []byte, keyID string, aad []byte) (string, error) {
	gcm, err := r.gcm(keyID)
	if err != nil {
		return "", err
	}

	if len(ciphertext) < gcm.NonceSize() {
		return "", fmt.Errorf("ciphertext is too short to contain a nonce")
	}

	nonce, sealed := ciphertext[:gcm.NonceSize()], ciphertext[gcm.NonceSize():]
	plaintext, err := gcm.Open(nil, nonce, sealed, aad)
	if err != nil {
		return "", fmt.Errorf("failed to decrypt with key %q: %w", keyID, err)
	}
	return string(plaintext), nil
}

func (r *KeyRing) gcm(keyID string) (cipher.AEAD, error) {
	key, exists := r.keys[keyID]
	if !exists {
		return nil, fmt.Errorf("encryption key %q is not in the key ring", keyID)
	}

	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("failed to create cipher for key %q: %w", keyID, err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("failed to create GCM for key %q: %w", keyID, err)
	}
	return gcm, nil
}
