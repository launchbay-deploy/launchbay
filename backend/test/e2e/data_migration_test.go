package e2e

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"launchbay/ent"
	"launchbay/internal/dbschema"
	"launchbay/test/testdb"

	entschema "entgo.io/ent/dialect/sql/schema"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// migrationDB is a fresh clone of the migrated template, with a plain
// connection for looking at it and an ent client for migrating it.
func migrationDB(t *testing.T) (*sql.DB, *ent.Client) {
	t.Helper()
	dbName := testdb.Clone(t, templateDB, "launchbay_test")
	t.Cleanup(func() { _ = testdb.Drop(dbName) })

	db, err := sql.Open("postgres", testdb.ConnString(dbName))
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })

	client, err := ent.Open("postgres", testdb.ConnString(dbName))
	require.NoError(t, err)
	t.Cleanup(func() { _ = client.Close() })
	return db, client
}

func appliedDataMigrations(t *testing.T, db *sql.DB) []string {
	t.Helper()
	rows, err := db.Query(`SELECT id FROM data_migrations ORDER BY id`)
	require.NoError(t, err)
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		require.NoError(t, rows.Scan(&id))
		ids = append(ids, id)
	}
	require.NoError(t, rows.Err())
	return ids
}

func columnExists(t *testing.T, db *sql.DB, table, column string) bool {
	t.Helper()
	var exists bool
	require.NoError(t, db.QueryRow(
		`SELECT EXISTS (SELECT 1 FROM information_schema.columns WHERE table_name = $1 AND column_name = $2)`,
		table, column).Scan(&exists))
	return exists
}

func TestDataMigrations_RunOnceAndAreRecorded(t *testing.T) {
	ctx := context.Background()
	db, client := migrationDB(t)

	runs := 0
	migrations := []dbschema.DataMigration{{
		ID: "test-counts-its-runs",
		Run: func(ctx context.Context, tx dbschema.Tx) error {
			runs++
			_, err := tx.ExecContext(ctx, `CREATE TABLE ran_once (id int)`)
			return err
		},
	}}

	require.NoError(t, dbschema.RunDataMigrations(ctx, client, migrations))
	require.NoError(t, dbschema.RunDataMigrations(ctx, client, migrations), "the next start runs nothing")

	assert.Equal(t, 1, runs)
	assert.Contains(t, appliedDataMigrations(t, db), "test-counts-its-runs")
}

func TestDataMigrations_AFailureStopsAndLeavesTheDatabaseUnchanged(t *testing.T) {
	ctx := context.Background()
	db, client := migrationDB(t)
	before := appliedDataMigrations(t, db)

	laterRan := false
	migrations := []dbschema.DataMigration{
		{
			ID: "test-writes-then-fails",
			Run: func(ctx context.Context, tx dbschema.Tx) error {
				if _, err := tx.ExecContext(ctx, `CREATE TABLE half_done (id int)`); err != nil {
					return err
				}
				return errors.New("something about the data is wrong")
			},
		},
		{
			ID: "test-comes-after",
			Run: func(ctx context.Context, tx dbschema.Tx) error {
				laterRan = true
				return nil
			},
		},
	}

	err := dbschema.RunDataMigrations(ctx, client, migrations)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "test-writes-then-fails")
	assert.Contains(t, err.Error(), "something about the data is wrong")

	assert.False(t, laterRan, "nothing after a failed migration runs")
	assert.Equal(t, before, appliedDataMigrations(t, db), "the failed migration is not recorded")
	var exists bool
	require.NoError(t, db.QueryRow(`SELECT to_regclass('half_done') IS NOT NULL`).Scan(&exists))
	assert.False(t, exists, "what the failed migration wrote was rolled back")
}

// A failing data migration stops Migrate before the schema is touched.
func TestDataMigrations_RunBeforeTheSchemaIsBroughtUpToDate(t *testing.T) {
	ctx := context.Background()
	db, client := migrationDB(t)

	// A column the schema does not know, which a schema migration dropping
	// columns would remove.
	_, err := db.ExecContext(ctx, `ALTER TABLE secrets ADD COLUMN binding jsonb NOT NULL DEFAULT '{}'`)
	require.NoError(t, err)
	_, err = db.ExecContext(ctx, `DELETE FROM data_migrations`)
	require.NoError(t, err)

	org := CreateTestOrganization(t, client)
	insertLegacySecret(t, db, legacySecret{org: org.ID, name: "DB_PASSWORD", binding: `{"environment":["prod"]}`})

	require.Error(t, dbschema.Migrate(ctx, client, entschema.WithDropColumn(true), entschema.WithDropIndex(true)))
	assert.True(t, columnExists(t, db, "secrets", "binding"), "the schema was not migrated")
}

// legacySecret is a secret row as it was stored while secrets had a
// dimension binding. It goes in with SQL, since the schema no longer has the
// column.
type legacySecret struct {
	org, group, app int
	name, binding   string
}

func insertLegacySecret(t *testing.T, db *sql.DB, s legacySecret) {
	t.Helper()
	scope := "organization"
	var group, app any
	switch {
	case s.app != 0:
		scope, app = "application", s.app
	case s.group != 0:
		scope, group = "application_group", s.group
	}
	_, err := db.Exec(`INSERT INTO secrets
		(public_id, name, description, scope, backend, backend_type, backend_key, managed, verified, binding,
		 created_by, updated_by, created_at, updated_at, organization_id, application_group_id, application_id)
		VALUES ($1, $2, '', $3, 'database', 'database', 'key', true, true, $4, '', '', now(), now(), $5, $6, $7)`,
		uuid.New(), s.name, scope, s.binding, s.org, group, app)
	require.NoError(t, err)
}

// legacyBindingDB is a database as the previous version left it: secrets
// still carry a binding, and the migration that checks them has not run.
func legacyBindingDB(t *testing.T) (*sql.DB, *ent.Client, *legacyOwners) {
	t.Helper()
	ctx := context.Background()
	db, client := migrationDB(t)

	org := CreateTestOrganization(t, client)
	group := client.ApplicationGroup.Create().SetPublicID(uuid.New()).SetName("Payments").SetOrganizationID(org.ID).SaveX(ctx)
	dims := client.DimensionGroup.Create().SetPublicID(uuid.New()).SetName("dims").SetDescription("").
		SetConfig(map[string]interface{}{"dimensions": map[string][]string{"env": {"dev", "prod"}}}).
		SetOrganizationID(org.ID).SaveX(ctx)
	app := client.Application.Create().SetPublicID(uuid.New()).SetName("billing").
		SetApplicationgroupID(group.ID).SetDimensiongroupID(dims.ID).SaveX(ctx)

	// Roll the secrets table back: a binding column, and the non-unique
	// indexes names had while bindings let one name appear twice in a scope.
	for _, statement := range []string{
		`ALTER TABLE secrets ADD COLUMN binding jsonb NOT NULL DEFAULT '{}'`,
		`DROP INDEX secret_organization_scope_name, secret_application_group_scope_name, secret_application_scope_name`,
		`CREATE INDEX secret_organization_id_name ON secrets (organization_id, name)`,
		`CREATE INDEX secret_application_id_name ON secrets (application_id, name)`,
		`CREATE INDEX secret_application_group_id_name ON secrets (application_group_id, name)`,
		`DELETE FROM data_migrations`,
	} {
		_, err := db.Exec(statement)
		require.NoError(t, err, statement)
	}
	return db, client, &legacyOwners{org: org, appGroup: group, app: app}
}

type legacyOwners struct {
	org      *ent.Organization
	appGroup *ent.ApplicationGroup
	app      *ent.Application
}

func TestSecretBindingMigration_RefusesABindingNarrowerThanAllValues(t *testing.T) {
	ctx := context.Background()
	db, client, f := legacyBindingDB(t)

	insertLegacySecret(t, db, legacySecret{org: f.org.ID, app: f.app.ID, name: "DB_PASSWORD", binding: `{"env":["prod"]}`})
	insertLegacySecret(t, db, legacySecret{org: f.org.ID, name: "API_TOKEN", binding: `{"env":["dev","stag*"]}`})
	insertLegacySecret(t, db, legacySecret{org: f.org.ID, group: f.appGroup.ID, name: "EVERYWHERE", binding: `{}`})
	insertLegacySecret(t, db, legacySecret{org: f.org.ID, group: f.appGroup.ID, name: "STARRED", binding: `{"env":["*"]}`})

	err := dbschema.Migrate(ctx, client, entschema.WithDropColumn(true), entschema.WithDropIndex(true))
	require.Error(t, err)
	msg := err.Error()
	assert.Contains(t, msg, "DB_PASSWORD")
	assert.Contains(t, msg, `application "`+f.app.Name+`"`)
	assert.Contains(t, msg, "API_TOKEN")
	assert.Contains(t, msg, "organization")
	assert.Contains(t, msg, "target variable", "points at what replaces a binding")
	assert.NotContains(t, msg, "EVERYWHERE")
	assert.NotContains(t, msg, "STARRED")

	assert.True(t, columnExists(t, db, "secrets", "binding"), "nothing was changed")
	assert.Empty(t, appliedDataMigrations(t, db))
}

func TestSecretBindingMigration_RefusesTwoSecretsOfOneNameInOneScope(t *testing.T) {
	ctx := context.Background()
	db, client, f := legacyBindingDB(t)

	insertLegacySecret(t, db, legacySecret{org: f.org.ID, app: f.app.ID, name: "DB_PASSWORD", binding: `{}`})
	insertLegacySecret(t, db, legacySecret{org: f.org.ID, app: f.app.ID, name: "DB_PASSWORD", binding: `{"env":["*"]}`})
	insertLegacySecret(t, db, legacySecret{org: f.org.ID, name: "DB_PASSWORD", binding: `{}`})

	err := dbschema.Migrate(ctx, client, entschema.WithDropColumn(true), entschema.WithDropIndex(true))
	require.Error(t, err)
	assert.Contains(t, err.Error(), `DB_PASSWORD (application "billing" in organization "test-org") 2 times`)
	assert.NotContains(t, err.Error(), `(organization "test-org")`)
	assert.True(t, columnExists(t, db, "secrets", "binding"), "nothing was changed")
}

func TestSecretBindingMigration_ProceedsWhenEveryBindingIsAllValues(t *testing.T) {
	ctx := context.Background()
	db, client, f := legacyBindingDB(t)

	insertLegacySecret(t, db, legacySecret{org: f.org.ID, app: f.app.ID, name: "DB_PASSWORD", binding: `{}`})
	insertLegacySecret(t, db, legacySecret{org: f.org.ID, name: "DB_PASSWORD", binding: `{"env":["*"]}`})

	require.NoError(t, dbschema.Migrate(ctx, client, entschema.WithDropColumn(true), entschema.WithDropIndex(true)))

	assert.False(t, columnExists(t, db, "secrets", "binding"), "the binding column is gone")
	assert.NotEmpty(t, appliedDataMigrations(t, db))
	names := client.Secret.Query().AllX(ctx)
	assert.Len(t, names, 2, "the secrets themselves are kept")
	var unique int
	require.NoError(t, db.QueryRow(`SELECT count(*) FROM pg_indexes WHERE tablename = 'secrets' AND indexdef LIKE 'CREATE UNIQUE INDEX%name%'`).Scan(&unique))
	assert.Equal(t, 3, unique, "a name is unique within each kind of scope from now on")

	// And the next start does not check again.
	require.NoError(t, dbschema.Migrate(ctx, client, entschema.WithDropColumn(true), entschema.WithDropIndex(true)))
}

// A database created from scratch has no secrets table when data migrations
// run, since they run before the schema exists.
func TestDataMigrations_OnAnEmptyDatabase(t *testing.T) {
	ctx := context.Background()
	dbName := testdb.Clone(t, templateDB, "launchbay_test")
	t.Cleanup(func() { _ = testdb.Drop(dbName) })
	db, err := sql.Open("postgres", testdb.ConnString(dbName))
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	_, err = db.Exec(`DROP SCHEMA public CASCADE; CREATE SCHEMA public`)
	require.NoError(t, err)

	client, err := ent.Open("postgres", testdb.ConnString(dbName))
	require.NoError(t, err)
	t.Cleanup(func() { _ = client.Close() })

	require.NoError(t, dbschema.Migrate(ctx, client))
	assert.NotEmpty(t, appliedDataMigrations(t, db))
}

// flatStepSequence is a step sequence written for flat template variables.
func flatStepSequence(message string) map[string]interface{} {
	return map[string]interface{}{
		"type": "StepSequence/v1",
		"name": "deploy",
		"spec": map[string]interface{}{
			"deploy": map[string]interface{}{
				"hooks": map[string]interface{}{
					"execute": map[string]interface{}{
						"steps": []interface{}{
							map[string]interface{}{
								"name": "log",
								"type": "stdlib.log",
								"spec": map[string]interface{}{"message": message, "retries": float64(3)},
							},
						},
					},
				},
			},
		},
	}
}

func loggedMessage(definition map[string]interface{}) string {
	steps := definition["spec"].(map[string]interface{})["deploy"].(map[string]interface{})["hooks"].(map[string]interface{})["execute"].(map[string]interface{})["steps"].([]interface{})
	return steps[0].(map[string]interface{})["spec"].(map[string]interface{})["message"].(string)
}

const stepSequenceRewrite = "0002-namespaced-template-variables"

func TestStepSequenceRewriteMigration_RewritesEachApplicationForItsOwnDimensionsOnce(t *testing.T) {
	ctx := context.Background()
	db, client := migrationDB(t)

	org := CreateTestOrganization(t, client)
	group := client.ApplicationGroup.Create().SetPublicID(uuid.New()).SetName("group").SetOrganizationID(org.ID).SaveX(ctx)
	envRegion := client.DimensionGroup.Create().SetPublicID(uuid.New()).SetName("env-region").SetDescription("").
		SetConfig(map[string]interface{}{"dimensions": map[string][]string{"env": {"dev", "prod"}, "region": {"eu"}}}).
		SetOrganizationID(org.ID).SaveX(ctx)
	stage := client.DimensionGroup.Create().SetPublicID(uuid.New()).SetName("stage").SetDescription("").
		SetConfig(map[string]interface{}{"dimensions": map[string][]string{"stage": {"a"}}}).
		SetOrganizationID(org.ID).SaveX(ctx)

	message := "{{ env }} {{ region }} {{ stage }} {{ version }} {% if previous_version %}{{ deployed_by }}{% endif %} " +
		"{{ artifacts.app.url }} {{ vars.server }} {{ secrets.DB_PASSWORD }}"
	billing := client.Application.Create().SetPublicID(uuid.New()).SetName("billing").
		SetApplicationgroupID(group.ID).SetDimensiongroupID(envRegion.ID).
		SetStepSequenceDefinition(flatStepSequence(message)).SaveX(ctx)
	shipping := client.Application.Create().SetPublicID(uuid.New()).SetName("shipping").
		SetApplicationgroupID(group.ID).SetDimensiongroupID(stage.ID).
		SetStepSequenceDefinition(flatStepSequence(message)).SaveX(ctx)
	empty := client.Application.Create().SetPublicID(uuid.New()).SetName("empty").
		SetApplicationgroupID(group.ID).SetDimensiongroupID(stage.ID).SaveX(ctx)

	// A deploy keeps the step sequence and the flat variables it was created
	// with.
	version := client.Version.Create().SetPublicID(uuid.New()).SetVersion("1.0.0").SetApplicationID(billing.ID).SaveX(ctx)
	oldDeploy := client.Deploy.Create().SetPublicID(uuid.New()).SetStatus("running").
		SetTargets(map[string]string{"env": "prod", "region": "eu"}).
		SetVariables(map[string]any{"env": "prod", "region": "eu", "version": "1.0.0"}).
		SetStepSequenceDefinition(`{"message": "{{ env }}"}`).
		SetVersionID(version.ID).SetApplicationID(billing.ID).SaveX(ctx)

	_, err := db.ExecContext(ctx, `DELETE FROM data_migrations`)
	require.NoError(t, err)
	require.NoError(t, dbschema.Migrate(ctx, client))

	assert.Contains(t, appliedDataMigrations(t, db), stepSequenceRewrite)
	billingAfter := client.Application.GetX(ctx, billing.ID).StepSequenceDefinition
	assert.Equal(t,
		"{{ target.env }} {{ target.region }} {{ version.metadata.stage }} {{ version.name }} "+
			"{% if deploy.previous_version %}{{ deploy.deployed_by }}{% endif %} "+
			"{{ version.artifacts.app.url }} {{ vars.server }} {{ secrets.DB_PASSWORD }}",
		loggedMessage(billingAfter))
	assert.Equal(t,
		"{{ version.metadata.env }} {{ version.metadata.region }} {{ target.stage }} {{ version.name }} "+
			"{% if deploy.previous_version %}{{ deploy.deployed_by }}{% endif %} "+
			"{{ version.artifacts.app.url }} {{ vars.server }} {{ secrets.DB_PASSWORD }}",
		loggedMessage(client.Application.GetX(ctx, shipping.ID).StepSequenceDefinition))
	assert.Equal(t, float64(3), billingAfter["spec"].(map[string]interface{})["deploy"].(map[string]interface{})["hooks"].(map[string]interface{})["execute"].(map[string]interface{})["steps"].([]interface{})[0].(map[string]interface{})["spec"].(map[string]interface{})["retries"],
		"what is not a template is kept")
	assert.Nil(t, client.Application.GetX(ctx, empty.ID).StepSequenceDefinition)

	kept := client.Deploy.GetX(ctx, oldDeploy.ID)
	assert.Equal(t, `{"message": "{{ env }}"}`, kept.StepSequenceDefinition, "deploys are not touched")
	assert.Equal(t, map[string]any{"env": "prod", "region": "eu", "version": "1.0.0"}, kept.Variables)

	// Recorded, so the next start does not rewrite a flat name written since.
	client.Application.UpdateOneID(billing.ID).SetStepSequenceDefinition(flatStepSequence("{{ env }}")).SaveX(ctx)
	require.NoError(t, dbschema.Migrate(ctx, client))
	assert.Equal(t, "{{ env }}", loggedMessage(client.Application.GetX(ctx, billing.ID).StepSequenceDefinition))
}
