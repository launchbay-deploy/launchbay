package e2e

import (
	"context"
	"database/sql"
	"launchbay/ent"
	"launchbay/internal/dbschema"
	"launchbay/test/testdb"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestUserEmailBackfill migrates a database from before users had an email,
// and checks that email-shaped usernames are copied into the new column.
func TestUserEmailBackfill(t *testing.T) {
	ctx := context.Background()

	dbName := testdb.Clone(t, templateDB, "launchbay_test")
	t.Cleanup(func() { _ = testdb.Drop(dbName) })

	db, err := sql.Open("postgres", testdb.ConnString(dbName))
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })

	client, err := ent.Open("postgres", testdb.ConnString(dbName))
	require.NoError(t, err)
	t.Cleanup(func() { _ = client.Close() })

	// Roll the schema back to before the column existed.
	_, err = db.ExecContext(ctx, `ALTER TABLE users DROP COLUMN email`)
	require.NoError(t, err)

	org := CreateTestOrganization(t, client)
	createUser := func(username string) *ent.User {
		t.Helper()
		u, err := client.User.Create().
			SetName(username).
			SetUsername(username).
			SetOrganizationID(org.ID).
			Save(ctx)
		require.NoError(t, err)
		return u
	}

	// Two usernames that differ only by case. Linking used to compare the
	// token's email to the username exactly, and the IdP sends it lowercased,
	// so the already-lowercase one keeps the email even though it is newer.
	aliceMixed := createUser("Alice@Example.com")
	alice := createUser("alice@example.com")
	// Two that differ only by case, neither lowercase: the oldest wins.
	dave := createUser("Dave@Example.com")
	daveAgain := createUser("DAVE@example.com")
	bob := createUser("bob")
	carol := createUser("carol@example.com")
	spaced := createUser("not an@email.example")
	nonASCII := createUser("Émile@example.com")

	require.NoError(t, dbschema.Migrate(ctx, client))

	emailOf := func(u *ent.User) *string {
		t.Helper()
		reloaded, err := client.User.Get(ctx, u.ID)
		require.NoError(t, err)
		return reloaded.Email
	}

	if e := emailOf(alice); assert.NotNil(t, e) {
		assert.Equal(t, "alice@example.com", *e)
	}
	assert.Nil(t, emailOf(aliceMixed), "the other user with the same email, ignoring case, is left empty")
	if e := emailOf(dave); assert.NotNil(t, e) {
		assert.Equal(t, "dave@example.com", *e)
	}
	assert.Nil(t, emailOf(daveAgain))
	assert.Nil(t, emailOf(bob), "a username that is not an email is not copied")
	if e := emailOf(carol); assert.NotNil(t, e) {
		assert.Equal(t, "carol@example.com", *e)
	}
	assert.Nil(t, emailOf(spaced))
	assert.Nil(t, emailOf(nonASCII), "Postgres and Go may lowercase non-ASCII letters differently")

	t.Run("runs only in the migration that adds the column", func(t *testing.T) {
		require.NoError(t, client.User.UpdateOne(carol).ClearEmail().Exec(ctx))

		require.NoError(t, dbschema.Migrate(ctx, client))

		assert.Nil(t, emailOf(carol), "a cleared email is not filled in again on the next start")
	})
}
