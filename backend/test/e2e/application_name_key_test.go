package e2e

import (
	"context"
	"database/sql"
	"launchbay/ent"
	"launchbay/internal/dbschema"
	"launchbay/test/testdb"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The unique index on the name key holds for every writer, not only the API:
// the schema hook sets the key whoever saves the application.
func TestApplicationNameKey_UniqueIgnoringCaseForAnyWriter(t *testing.T) {
	f := setupReassignFixture(t)
	ctx := context.Background()

	create := func(groupID int, name string) error {
		_, err := f.client.Application.Create().
			SetPublicID(uuid.New()).SetName(name).
			SetApplicationgroupID(groupID).SetDimensiongroupID(f.withProv.ID).
			Save(ctx)
		return err
	}

	err := create(f.appGroup.ID, "  SIBLING ")
	assert.True(t, ent.IsConstraintError(err), "a name differing only by case and whitespace is refused by the database: %v", err)

	other := f.client.ApplicationGroup.Create().
		SetPublicID(uuid.New()).SetName("Other").SetOrganizationID(f.org.ID).SaveX(ctx)
	assert.NoError(t, create(other.ID, "sibling"), "another group may use the same name")

	// Renaming keeps the key in step.
	renamed := f.client.Application.UpdateOneID(f.app.ID).SetName("Billing").SaveX(ctx)
	assert.Equal(t, "billing", renamed.NameKey)
	assert.True(t, ent.IsConstraintError(create(f.appGroup.ID, "BILLING")))
}

// TestApplicationNameKeyBackfill migrates a database from before applications
// had a name key.
func TestApplicationNameKeyBackfill(t *testing.T) {
	ctx := context.Background()

	setup := func(t *testing.T, names ...string) (*sql.DB, *ent.Client, int) {
		t.Helper()
		dbName := testdb.Clone(t, templateDB, "launchbay_test")
		t.Cleanup(func() { _ = testdb.Drop(dbName) })

		db, err := sql.Open("postgres", testdb.ConnString(dbName))
		require.NoError(t, err)
		t.Cleanup(func() { _ = db.Close() })
		client, err := ent.Open("postgres", testdb.ConnString(dbName))
		require.NoError(t, err)
		t.Cleanup(func() { _ = client.Close() })

		org := CreateTestOrganization(t, client)
		group := client.ApplicationGroup.Create().SetPublicID(uuid.New()).SetName("Group").SetOrganizationID(org.ID).SaveX(ctx)
		dims := client.DimensionGroup.Create().SetPublicID(uuid.New()).SetName("dims").SetDescription("").
			SetConfig(map[string]interface{}{}).SetOrganizationID(org.ID).SaveX(ctx)

		// Roll the schema back to before the column existed, with the
		// index it replaced. Rows go in with SQL, since the hook would
		// write a column that is not there.
		_, err = db.ExecContext(ctx, `ALTER TABLE applications DROP COLUMN name_key`)
		require.NoError(t, err)
		_, err = db.ExecContext(ctx, `CREATE UNIQUE INDEX application_name_application_group_applications ON applications (name, application_group_applications)`)
		require.NoError(t, err)
		for _, name := range names {
			_, err = db.ExecContext(ctx,
				`INSERT INTO applications (public_id, name, application_group_applications, dimension_group_id, semver_versioning) VALUES ($1, $2, $3, $4, true)`,
				uuid.New(), name, group.ID, dims.ID)
			require.NoError(t, err)
		}
		return db, client, group.ID
	}

	t.Run("fills in the key", func(t *testing.T) {
		_, client, _ := setup(t, "Billing", " Payments ")
		require.NoError(t, dbschema.Migrate(ctx, client))

		keys := map[string]string{}
		for _, app := range client.Application.Query().AllX(ctx) {
			keys[app.Name] = app.NameKey
		}
		assert.Equal(t, map[string]string{"Billing": "billing", " Payments ": "payments"}, keys)
	})

	t.Run("refuses names that differ only by case, naming them", func(t *testing.T) {
		db, client, _ := setup(t, "Billing", "billing", "Other")
		err := dbschema.Migrate(ctx, client)
		require.Error(t, err)
		assert.Contains(t, err.Error(), `"Billing"`)
		assert.Contains(t, err.Error(), `"billing"`)
		assert.NotContains(t, err.Error(), `"Other"`)

		// Nothing was changed: the column is still missing.
		var exists bool
		require.NoError(t, db.QueryRowContext(ctx,
			`SELECT EXISTS (SELECT 1 FROM information_schema.columns WHERE table_name = 'applications' AND column_name = 'name_key')`).Scan(&exists))
		assert.False(t, exists)
	})
}
