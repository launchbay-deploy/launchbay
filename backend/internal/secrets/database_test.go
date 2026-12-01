package secrets

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeStore is an in-memory ValueStore, so the backend's behaviour can be
// tested without a database.
type fakeStore struct {
	rows map[string]StoredValue // keyed by org and backend key
}

func newFakeStore() *fakeStore { return &fakeStore{rows: map[string]StoredValue{}} }

func (f *fakeStore) id(orgID int, key string) string {
	return string(rune(orgID)) + "\x00" + key
}

func (f *fakeStore) Put(_ context.Context, orgID int, key string, ciphertext []byte, keyID string) error {
	f.rows[f.id(orgID, key)] = StoredValue{OrganizationID: orgID, Key: key, Ciphertext: ciphertext, KeyID: keyID}
	return nil
}

func (f *fakeStore) Get(_ context.Context, orgID int, key string) (StoredValue, error) {
	row, ok := f.rows[f.id(orgID, key)]
	if !ok {
		return StoredValue{}, ErrValueNotFound
	}
	return row, nil
}

func (f *fakeStore) Delete(_ context.Context, orgID int, key string) error {
	delete(f.rows, f.id(orgID, key))
	return nil
}

func (f *fakeStore) ListNotWrittenUnder(_ context.Context, keyID string) ([]StoredValue, error) {
	var stale []StoredValue
	for _, row := range f.rows {
		if row.KeyID != keyID {
			stale = append(stale, row)
		}
	}
	return stale, nil
}

func newTestBackend(t *testing.T, spec string) (*DatabaseBackend, *fakeStore) {
	t.Helper()
	ring, err := NewKeyRing(spec, "")
	require.NoError(t, err)
	store := newFakeStore()
	return NewDatabaseBackend(store, ring), store
}

func TestDatabaseBackend_WriteThenRead(t *testing.T) {
	backend, store := newTestBackend(t, "v1:"+testKey(t))
	ctx := context.Background()

	require.NoError(t, backend.Write(ctx, 1, "launchbay/acme/DB_PASSWORD/x", "hunter2"))

	value, err := backend.Read(ctx, 1, "launchbay/acme/DB_PASSWORD/x")
	require.NoError(t, err)
	assert.Equal(t, "hunter2", value)

	stored, err := store.Get(ctx, 1, "launchbay/acme/DB_PASSWORD/x")
	require.NoError(t, err)
	assert.NotContains(t, string(stored.Ciphertext), "hunter2", "the stored row must be ciphertext")
	assert.Equal(t, "v1", stored.KeyID, "the writing key id is recorded alongside")
}

func TestDatabaseBackend_OverwriteReplacesTheValue(t *testing.T) {
	backend, _ := newTestBackend(t, "v1:"+testKey(t))
	ctx := context.Background()

	require.NoError(t, backend.Write(ctx, 1, "k", "first"))
	require.NoError(t, backend.Write(ctx, 1, "k", "second"))

	value, err := backend.Read(ctx, 1, "k")
	require.NoError(t, err)
	assert.Equal(t, "second", value)
}

func TestDatabaseBackend_ValuesAreScopedToAnOrganization(t *testing.T) {
	backend, _ := newTestBackend(t, "v1:"+testKey(t))
	ctx := context.Background()

	require.NoError(t, backend.Write(ctx, 1, "same-key", "org-one"))
	require.NoError(t, backend.Write(ctx, 2, "same-key", "org-two"))

	first, err := backend.Read(ctx, 1, "same-key")
	require.NoError(t, err)
	second, err := backend.Read(ctx, 2, "same-key")
	require.NoError(t, err)

	assert.Equal(t, "org-one", first)
	assert.Equal(t, "org-two", second)
}

func TestDatabaseBackend_ReadReportsAMissingKey(t *testing.T) {
	backend, _ := newTestBackend(t, "v1:"+testKey(t))

	_, err := backend.Read(context.Background(), 1, "absent")
	assert.ErrorIs(t, err, ErrValueNotFound)
}

// TestDatabaseBackend_AValueDoesNotOpenAtAnotherAddress covers the address
// binding end to end: a row copied to another organization or another key is
// unreadable rather than readable as the wrong secret.
func TestDatabaseBackend_AValueDoesNotOpenAtAnotherAddress(t *testing.T) {
	backend, store := newTestBackend(t, "v1:"+testKey(t))
	ctx := context.Background()

	require.NoError(t, backend.Write(ctx, 1, "original", "hunter2"))
	stored, err := store.Get(ctx, 1, "original")
	require.NoError(t, err)

	require.NoError(t, store.Put(ctx, 1, "moved", stored.Ciphertext, stored.KeyID))
	_, err = backend.Read(ctx, 1, "moved")
	assert.Error(t, err, "the same ciphertext under another key must not open")

	require.NoError(t, store.Put(ctx, 2, "original", stored.Ciphertext, stored.KeyID))
	_, err = backend.Read(ctx, 2, "original")
	assert.Error(t, err, "nor under another organization")
}

func TestDatabaseBackend_DeleteRemovesTheValue(t *testing.T) {
	backend, _ := newTestBackend(t, "v1:"+testKey(t))
	ctx := context.Background()

	require.NoError(t, backend.Write(ctx, 1, "k", "v"))
	require.NoError(t, backend.Delete(ctx, 1, "k"))

	_, err := backend.Read(ctx, 1, "k")
	assert.ErrorIs(t, err, ErrValueNotFound)
	assert.NoError(t, backend.Delete(ctx, 1, "k"), "deleting an absent value is not an error")
}

// TestDatabaseBackend_RotateReencryptsUnderTheNewestKey is the reason the key
// id is stored per row: adding a key must not require a migration, and old
// ciphertext must keep reading until it is rewritten.
func TestDatabaseBackend_RotateReencryptsUnderTheNewestKey(t *testing.T) {
	old := testKey(t)
	backend, store := newTestBackend(t, "v1:"+old)
	ctx := context.Background()

	require.NoError(t, backend.Write(ctx, 1, "k", "hunter2"))

	rotated, _ := newTestBackend(t, "v1:"+old+",v2:"+testKey(t))
	rotated.store = store

	// Readable before the rewrite, under the old key.
	value, err := rotated.Read(ctx, 1, "k")
	require.NoError(t, err)
	assert.Equal(t, "hunter2", value)

	count, err := rotated.Rotate(ctx)
	require.NoError(t, err)
	assert.Equal(t, 1, count)

	stored, err := store.Get(ctx, 1, "k")
	require.NoError(t, err)
	assert.Equal(t, "v2", stored.KeyID, "the row is now written under the newest key")

	value, err = rotated.Read(ctx, 1, "k")
	require.NoError(t, err)
	assert.Equal(t, "hunter2", value, "and still reads back the same value")

	count, err = rotated.Rotate(ctx)
	require.NoError(t, err)
	assert.Equal(t, 0, count, "a second rotation has nothing left to do")
}

func TestDeriveBackendKey(t *testing.T) {
	secretID := uuid.MustParse("7c91a1f4-0000-0000-0000-000000000001")
	appID := uuid.MustParse("3f2a0000-0000-0000-0000-000000000002")
	groupID := uuid.MustParse("11110000-0000-0000-0000-000000000003")

	t.Run("application scope", func(t *testing.T) {
		key := DeriveBackendKey("acme", ScopeApplication, appID, "DB_PASSWORD", secretID)
		assert.Equal(t, "launchbay/acme/applications/"+appID.String()+"/DB_PASSWORD/"+secretID.String(), key)
	})

	t.Run("application group scope", func(t *testing.T) {
		key := DeriveBackendKey("acme", ScopeApplicationGroup, groupID, "DB_PASSWORD", secretID)
		assert.Equal(t, "launchbay/acme/application-groups/"+groupID.String()+"/DB_PASSWORD/"+secretID.String(), key)
	})

	t.Run("organization scope", func(t *testing.T) {
		key := DeriveBackendKey("acme", ScopeOrganization, uuid.Nil, "DB_PASSWORD", secretID)
		assert.Equal(t, "launchbay/acme/DB_PASSWORD/"+secretID.String(), key)
	})

	t.Run("two secrets sharing a name get different keys", func(t *testing.T) {
		other := uuid.MustParse("7c91a1f4-0000-0000-0000-000000000009")
		first := DeriveBackendKey("acme", ScopeApplication, appID, "DB_PASSWORD", secretID)
		second := DeriveBackendKey("acme", ScopeApplication, appID, "DB_PASSWORD", other)
		assert.NotEqual(t, first, second,
			"the same name may exist twice in a scope with disjoint bindings, so the key cannot be name-derived alone")
	})

	t.Run("the key says where the secret came from", func(t *testing.T) {
		key := DeriveBackendKey("acme", ScopeApplication, appID, "DB_PASSWORD", secretID)
		assert.True(t, strings.HasPrefix(key, "launchbay/acme/"))
		assert.Contains(t, key, "DB_PASSWORD")
	})
}
