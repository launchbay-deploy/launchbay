package e2e

import (
	"context"
	"database/sql"
	"encoding/json"
	"testing"

	"launchbay/ent"
	"launchbay/internal/dbschema"

	entschema "entgo.io/ent/dialect/sql/schema"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// semverVersioningDB is a database as the previous version left it:
// applications still carry semver_versioning, and the migration that retires
// it has not run.
func semverVersioningDB(t *testing.T) (*sql.DB, *ent.Client, func(name string, semverVersioning bool, versionRequirements map[string]any, versions ...string) *ent.Application) {
	t.Helper()
	ctx := context.Background()
	db, client := migrationDB(t)

	for _, statement := range []string{
		`ALTER TABLE applications ADD COLUMN semver_versioning boolean NOT NULL DEFAULT true`,
		`DELETE FROM data_migrations WHERE id = '0004-semver-versioning-becomes-version-type'`,
	} {
		_, err := db.Exec(statement)
		require.NoError(t, err, statement)
	}

	org := CreateTestOrganization(t, client)
	group := client.ApplicationGroup.Create().SetPublicID(uuid.New()).SetName("Group").SetOrganizationID(org.ID).SaveX(ctx)
	dims := client.DimensionGroup.Create().SetPublicID(uuid.New()).SetName("dims").SetDescription("").
		SetConfig(map[string]interface{}{}).SetOrganizationID(org.ID).SaveX(ctx)

	create := func(name string, semverVersioning bool, versionRequirements map[string]any, versions ...string) *ent.Application {
		t.Helper()
		app := client.Application.Create().SetPublicID(uuid.New()).SetName(name).
			SetApplicationgroupID(group.ID).SetDimensiongroupID(dims.ID).SaveX(ctx)
		if versionRequirements != nil {
			app = app.Update().SetVersionRequirements(versionRequirements).SaveX(ctx)
		}
		_, err := db.Exec(`UPDATE applications SET semver_versioning = $1 WHERE id = $2`, semverVersioning, app.ID)
		require.NoError(t, err)
		for _, v := range versions {
			client.Version.Create().SetPublicID(uuid.New()).SetVersion(v).SetApplicationID(app.ID).SaveX(ctx)
		}
		return app
	}
	return db, client, create
}

// versionTypeOf reads an application's version type back as JSON, "" when it
// has none.
func versionTypeOf(t *testing.T, client *ent.Client, app *ent.Application) string {
	t.Helper()
	reqs := client.Application.GetX(context.Background(), app.ID).VersionRequirements
	vt, ok := reqs["version_type"]
	if !ok || vt == nil {
		return ""
	}
	b, err := json.Marshal(vt)
	require.NoError(t, err)
	return string(b)
}

// The version type is now the only switch for semver ordering. An application
// that was ordered by semver without a version type keeps its ordering when
// every version it has is valid semver, by getting that version type; one
// whose versions are not all semver could not have had a meaningful semver
// order, and is ordered by creation from now on.
func TestSemverVersioningBecomesTheVersionType(t *testing.T) {
	ctx := context.Background()
	db, client, create := semverVersioningDB(t)

	plain := create("plain", true, nil, "1.0.0", "1.1.0-rc.1", "1.10.0")
	prefixed := create("prefixed", true, nil, "v1.0.0", "v1.1.0")
	withMetadata := create("with-metadata", true, map[string]any{
		"version_metadata_requirements": []any{map[string]any{"key": "git_commit"}},
	}, "2.0.0")
	mixed := create("mixed", true, nil, "1.0.0", "nightly")
	mixedPrefix := create("mixed-prefix", true, nil, "1.0.0", "v1.1.0")
	empty := create("empty", true, nil)
	creationOrdered := create("creation-ordered", false, nil, "1.0.0")
	alreadySemver := create("already-semver", false, semverType("app-"), "app-1.0.0")

	require.NoError(t, dbschema.Migrate(ctx, client, entschema.WithDropColumn(true), entschema.WithDropIndex(true)))

	assert.JSONEq(t, `{"type":"semver"}`, versionTypeOf(t, client, plain))
	assert.JSONEq(t, `{"type":"semver","prefix":"v"}`, versionTypeOf(t, client, prefixed))
	assert.JSONEq(t, `{"type":"semver"}`, versionTypeOf(t, client, withMetadata))
	assert.Equal(t, []any{map[string]any{"key": "git_commit"}},
		client.Application.GetX(ctx, withMetadata.ID).VersionRequirements["version_metadata_requirements"],
		"the rest of the version requirements is kept")
	assert.Empty(t, versionTypeOf(t, client, mixed), "a version that is not semver keeps it creation-ordered")
	assert.Empty(t, versionTypeOf(t, client, mixedPrefix), "no one prefix fits every version")
	assert.Empty(t, versionTypeOf(t, client, empty), "with no versions there is nothing to carry over")
	assert.Empty(t, versionTypeOf(t, client, creationOrdered))
	assert.JSONEq(t, `{"type":"semver","prefix":"app-"}`, versionTypeOf(t, client, alreadySemver),
		"a version type is never taken away")

	assert.False(t, columnExists(t, db, "applications", "semver_versioning"), "the column is gone")
	assert.Contains(t, appliedDataMigrations(t, db), "0004-semver-versioning-becomes-version-type")
}
