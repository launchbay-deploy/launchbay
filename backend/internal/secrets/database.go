package secrets

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
)

// Scope is which of organization, application group or application owns a
// secret. Resolution walks them from narrowest to widest.
type Scope string

const (
	ScopeOrganization     Scope = "organization"
	ScopeApplicationGroup Scope = "application_group"
	ScopeApplication      Scope = "application"
)

// ErrValueNotFound reports that a backend holds no value at a key.
var ErrValueNotFound = errors.New("secret value not found")

// StoredValue is one row of the database backend's storage.
type StoredValue struct {
	OrganizationID int
	Key            string
	Ciphertext     []byte
	KeyID          string
}

// ValueStore is the persistence the database backend needs. It is declared
// here, and narrowly, so the backend's behaviour can be tested without a
// database and so this package does not depend on the repository layer.
type ValueStore interface {
	Put(ctx context.Context, orgID int, key string, ciphertext []byte, keyID string) error
	Get(ctx context.Context, orgID int, key string) (StoredValue, error)
	Delete(ctx context.Context, orgID int, key string) error
	// ListNotWrittenUnder returns every stored value whose ciphertext was
	// written under a key other than keyID, across all organizations.
	ListNotWrittenUnder(ctx context.Context, keyID string) ([]StoredValue, error)
}

// DatabaseBackend is the built-in secret backend: values live in Launchbay's
// own database, encrypted under the configured key ring.
type DatabaseBackend struct {
	store ValueStore
	ring  *KeyRing
}

// NewDatabaseBackend returns a backend over a store and a key ring.
func NewDatabaseBackend(store ValueStore, ring *KeyRing) *DatabaseBackend {
	return &DatabaseBackend{store: store, ring: ring}
}

// Write seals a value and stores it at key, replacing anything already there.
func (b *DatabaseBackend) Write(ctx context.Context, orgID int, key, value string) error {
	ciphertext, keyID, err := b.ring.Encrypt(value, valueAAD(orgID, key))
	if err != nil {
		return fmt.Errorf("failed to encrypt secret value: %w", err)
	}
	return b.store.Put(ctx, orgID, key, ciphertext, keyID)
}

// Read opens the value stored at key. It returns ErrValueNotFound when the key
// holds nothing.
func (b *DatabaseBackend) Read(ctx context.Context, orgID int, key string) (string, error) {
	stored, err := b.store.Get(ctx, orgID, key)
	if err != nil {
		return "", err
	}
	return b.ring.Decrypt(stored.Ciphertext, stored.KeyID, valueAAD(orgID, key))
}

// Exists reports whether key holds a value, without opening it. It is what
// makes the built-in backend verifiable: a registered key is checked before
// the secret is accepted.
func (b *DatabaseBackend) Exists(ctx context.Context, orgID int, key string) (bool, error) {
	_, err := b.store.Get(ctx, orgID, key)
	if errors.Is(err, ErrValueNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

// Delete removes the value at key. Deleting a key that holds nothing succeeds.
func (b *DatabaseBackend) Delete(ctx context.Context, orgID int, key string) error {
	return b.store.Delete(ctx, orgID, key)
}

// Rotate re-encrypts every value not already written under the primary key and
// returns how many were rewritten. It is safe to run repeatedly and while the
// system is serving: each value is read with the key it was written under and
// rewritten under the newest one.
func (b *DatabaseBackend) Rotate(ctx context.Context) (int, error) {
	stale, err := b.store.ListNotWrittenUnder(ctx, b.ring.PrimaryKeyID())
	if err != nil {
		return 0, err
	}

	rewritten := 0
	for _, row := range stale {
		plaintext, err := b.ring.Decrypt(row.Ciphertext, row.KeyID, valueAAD(row.OrganizationID, row.Key))
		if err != nil {
			return rewritten, fmt.Errorf("failed to decrypt %q for rotation: %w", row.Key, err)
		}
		if err := b.Write(ctx, row.OrganizationID, row.Key, plaintext); err != nil {
			return rewritten, fmt.Errorf("failed to rewrite %q during rotation: %w", row.Key, err)
		}
		rewritten++
	}
	return rewritten, nil
}

// valueAAD is the address a ciphertext was sealed for. Authenticating it means
// a stored row only opens where it was written: moving ciphertext to another
// organization or another key makes it undecryptable rather than readable.
func valueAAD(orgID int, key string) []byte {
	return fmt.Appendf(nil, "%d\x00%s", orgID, key)
}

// DerivedKeyPrefix is the namespace Launchbay writes created secrets into. A
// key under it belongs to the secret that owns it, so registering one is
// refused: it would point one secret at another's value.
const DerivedKeyPrefix = "launchbay/"

// DeriveBackendKey is the address Launchbay writes a created secret to.
//
// The shape is fixed and documented so an operator can find a value in the
// backend: an organization prefix, the owning scope, the secret's name, and
// the secret's id. The id keeps the key unique even when a secret is deleted
// and another of the same name is created in its place.
//
//	launchbay/<org>/applications/<application id>/<NAME>/<secret id>
//	launchbay/<org>/application-groups/<group id>/<NAME>/<secret id>
//	launchbay/<org>/<NAME>/<secret id>
func DeriveBackendKey(orgName string, scope Scope, scopeID uuid.UUID, name string, secretID uuid.UUID) string {
	switch scope {
	case ScopeApplication:
		return fmt.Sprintf("%s%s/applications/%s/%s/%s", DerivedKeyPrefix, orgName, scopeID, name, secretID)
	case ScopeApplicationGroup:
		return fmt.Sprintf("%s%s/application-groups/%s/%s/%s", DerivedKeyPrefix, orgName, scopeID, name, secretID)
	default:
		return fmt.Sprintf("%s%s/%s/%s", DerivedKeyPrefix, orgName, name, secretID)
	}
}
