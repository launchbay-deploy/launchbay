package e2e

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"launchbay/ent"
	"launchbay/ent/deploy"
	"launchbay/internal/dbschema"
	"launchbay/test/testdb"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestAgentTablesBecomeSatellites migrates a database from before the agent
// was renamed to the satellite (#43): its satellites, their jobs and their
// tokens are kept, under the new names, and nothing named after agents is
// left behind.
func TestAgentTablesBecomeSatellites(t *testing.T) {
	ctx := context.Background()

	dbName := testdb.Clone(t, templateDB, "launchbay_test")
	t.Cleanup(func() { _ = testdb.Drop(dbName) })

	db, err := sql.Open("postgres", testdb.ConnString(dbName))
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })

	client, err := ent.Open("postgres", testdb.ConnString(dbName))
	require.NoError(t, err)
	t.Cleanup(func() { _ = client.Close() })

	org := CreateTestOrganization(t, client)
	dims := client.DimensionGroup.Create().SetPublicID(uuid.New()).SetName("dims").SetOrganizationID(org.ID).
		SetConfig(map[string]interface{}{"dimensions": map[string]interface{}{"environment": []string{"dev"}}}).SaveX(ctx)
	group := client.ApplicationGroup.Create().SetPublicID(uuid.New()).SetName("group").SetOrganizationID(org.ID).SaveX(ctx)
	app := client.Application.Create().SetPublicID(uuid.New()).SetName("app").SetApplicationgroupID(group.ID).
		SetDimensiongroupID(dims.ID).SetStepSequenceDefinition(testStepSequence()).SaveX(ctx)
	ver := client.Version.Create().SetPublicID(uuid.New()).SetVersion("1.0.0").SetApplicationID(app.ID).SaveX(ctx)
	dep := client.Deploy.Create().SetApplicationID(app.ID).SetVersionID(ver.ID).
		SetStatus(deploy.StatusSuccess).SetTargets(map[string]string{"environment": "dev"}).SaveX(ctx)
	satellite := client.Satellite.Create().SetPublicID(uuid.New()).SetName("cluster-1").SetIsActive(true).
		SetTargets(map[string][]string{}).SetLastSeen(time.Now()).SetOrganizationID(org.ID).SaveX(ctx)
	job := client.SatelliteJob.Create().SetPublicID(uuid.New()).SetSatelliteID(satellite.ID).
		SetDeployID(dep.ID).SetOrganizationID(org.ID).SetStatus("completed").SaveX(ctx)
	token := client.SatelliteToken.Create().SetToken(uuid.New()).SetExpiresAt(time.Now().Add(time.Hour)).
		SetOrganizationID(org.ID).SaveX(ctx)

	// Roll the database back to the names it had before the rename, keeping
	// the rows, and forget that the rename ever ran.
	for _, stmt := range []string{
		`ALTER TABLE satellites RENAME TO agents`,
		`ALTER TABLE satellite_jobs RENAME TO agent_jobs`,
		`ALTER TABLE satellite_tokens RENAME TO agent_tokens`,
		`ALTER TABLE agent_jobs RENAME COLUMN satellite_id TO agent_id`,
		`DELETE FROM data_migrations WHERE id = '0003-agent-tables-become-satellites'`,
	} {
		_, err := db.ExecContext(ctx, stmt)
		require.NoError(t, err, stmt)
	}
	renameObjects(t, db, "satellite", "agent")
	require.NotEmpty(t, objectsNamedAfter(t, db, "agent"), "the rollback should have restored the agent names")

	require.NoError(t, dbschema.Migrate(ctx, client))

	assert.Empty(t, objectsNamedAfter(t, db, "agent"), "nothing is named after agents any more")

	gotSatellite, err := client.Satellite.Get(ctx, satellite.ID)
	require.NoError(t, err)
	assert.Equal(t, "cluster-1", gotSatellite.Name)

	gotJob, err := client.SatelliteJob.Get(ctx, job.ID)
	require.NoError(t, err)
	assert.Equal(t, satellite.ID, gotJob.SatelliteID, "the job still points at its satellite")

	_, err = client.SatelliteToken.Get(ctx, token.ID)
	require.NoError(t, err)

	t.Run("a job cannot point at a satellite that does not exist", func(t *testing.T) {
		_, err := client.SatelliteJob.Create().SetPublicID(uuid.New()).SetSatelliteID(satellite.ID + 1000).
			SetDeployID(dep.ID).SetOrganizationID(org.ID).SetStatus("completed").Save(ctx)
		assert.Error(t, err, "the foreign key survived the rename")
	})

	t.Run("running it again changes nothing", func(t *testing.T) {
		require.NoError(t, dbschema.Migrate(ctx, client))
		_, err := client.Satellite.Get(ctx, satellite.ID)
		require.NoError(t, err)
	})
}

// objectsNamedAfter lists the tables, columns, constraints, indexes and
// sequences in the current schema whose names contain word.
func objectsNamedAfter(t *testing.T, db *sql.DB, word string) []string {
	t.Helper()
	rows, err := db.Query(`
		SELECT c.relname FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
		WHERE n.nspname = current_schema() AND c.relname LIKE '%' || $1 || '%'
		UNION ALL
		SELECT con.conname FROM pg_constraint con JOIN pg_namespace n ON n.oid = con.connamespace
		WHERE n.nspname = current_schema() AND con.conname LIKE '%' || $1 || '%'
		UNION ALL
		SELECT table_name || '.' || column_name FROM information_schema.columns
		WHERE table_schema = current_schema() AND column_name LIKE '%' || $1 || '%'`, word)
	require.NoError(t, err)
	defer rows.Close()
	var names []string
	for rows.Next() {
		var name string
		require.NoError(t, rows.Scan(&name))
		names = append(names, name)
	}
	require.NoError(t, rows.Err())
	return names
}

// renameObjects renames every constraint, index and sequence whose name
// contains from, replacing it with to.
func renameObjects(t *testing.T, db *sql.DB, from, to string) {
	t.Helper()
	for _, query := range []string{
		`SELECT 'ALTER TABLE ' || quote_ident(t.relname) || ' RENAME CONSTRAINT ' || quote_ident(c.conname) || ' TO ' || quote_ident(replace(c.conname, $1, $2))
		FROM pg_constraint c JOIN pg_class t ON t.oid = c.conrelid JOIN pg_namespace n ON n.oid = t.relnamespace
		WHERE n.nspname = current_schema() AND c.conname LIKE '%' || $1 || '%'`,
		`SELECT CASE c.relkind WHEN 'S' THEN 'ALTER SEQUENCE ' ELSE 'ALTER INDEX ' END || quote_ident(c.relname) || ' RENAME TO ' || quote_ident(replace(c.relname, $1, $2))
		FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
		WHERE n.nspname = current_schema() AND c.relkind IN ('i', 'S') AND c.relname LIKE '%' || $1 || '%'`,
	} {
		rows, err := db.Query(query, from, to)
		require.NoError(t, err)
		var stmts []string
		for rows.Next() {
			var stmt string
			require.NoError(t, rows.Scan(&stmt))
			stmts = append(stmts, stmt)
		}
		require.NoError(t, rows.Err())
		rows.Close()
		for _, stmt := range stmts {
			_, err := db.Exec(stmt)
			require.NoError(t, err, stmt)
		}
	}
}
