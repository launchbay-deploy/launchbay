package dbschema

import (
	"context"
	"database/sql"
	"fmt"

	"launchbay/ent"
)

// A DataMigration is a named change to the data that runs once per database.
//
// Data migrations run before the schema is brought up to date, so one can
// still read a column the schema is about to drop. That is also why they
// speak SQL rather than ent: the ent client describes the schema this build
// wants, not the one the database has yet. And on a database created from
// scratch they run before any table exists, so a migration must treat a
// missing table or column as "nothing to do".
//
// A data change that belongs to one schema change and can only be recognised
// by it (filling in a column the same migration adds) is an apply hook in
// dbschema.go instead. A data migration is for a check or change that must
// run exactly once, whatever the schema diff looks like.
//
// To add one, append it to dataMigrations. Never reorder, rename or remove an
// entry that has shipped: the ID is what records that it ran.
type DataMigration struct {
	// ID names the migration in the data_migrations table. It must be unique
	// and must never change once released.
	ID string
	// Run makes the change inside the migration's transaction. Returning an
	// error rolls back everything it did and stops startup.
	Run func(ctx context.Context, tx Tx) error
}

// Tx is what a data migration may do: plain SQL, inside its transaction.
type Tx interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

// dataMigrations is every data migration, in the order they run.
var dataMigrations = []DataMigration{
	secretBindingsAreAllValues,
	stepSequencesUseNamespaces,
	agentTablesBecomeSatellites,
	semverVersioningBecomesVersionType,
}

// dataMigrationsLock is the Postgres advisory lock key that serialises data
// migrations when several processes start against one database at once. Its
// value only has to be unlikely to collide with any other advisory lock.
const dataMigrationsLock int64 = 0x6c62_646d // "lbdm"

// RunDataMigrations runs each migration that has not run yet on this
// database, in order, each in its own transaction together with the record
// that it ran. The first failure stops the run: that migration's changes are
// rolled back, it is not recorded, and nothing after it runs.
//
// Migrate calls this with the built-in list; it is exported so tests can run
// a list of their own.
func RunDataMigrations(ctx context.Context, client *ent.Client, migrations []DataMigration) error {
	for _, migration := range migrations {
		if err := runDataMigration(ctx, client, migration); err != nil {
			return fmt.Errorf("data migration %s: %w", migration.ID, err)
		}
	}
	return nil
}

func runDataMigration(ctx context.Context, client *ent.Client, migration DataMigration) (err error) {
	tx, err := client.Tx(ctx)
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			_ = tx.Rollback()
		}
	}()

	// Held until this transaction ends. A second process waits here, then
	// finds the migration recorded and skips it.
	if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock($1)`, dataMigrationsLock); err != nil {
		return fmt.Errorf("take the data migration lock: %w", err)
	}

	// Created under the lock, since two processes creating it at once can
	// collide even with IF NOT EXISTS.
	if _, err := tx.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS data_migrations (
		id text PRIMARY KEY,
		applied_at timestamptz NOT NULL DEFAULT now()
	)`); err != nil {
		return fmt.Errorf("create the data_migrations table: %w", err)
	}

	applied, err := isApplied(ctx, tx, migration.ID)
	if err != nil {
		return err
	}
	if applied {
		return tx.Commit()
	}

	if err := migration.Run(ctx, tx); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO data_migrations (id) VALUES ($1)`, migration.ID); err != nil {
		return fmt.Errorf("record that it ran: %w", err)
	}
	return tx.Commit()
}

func isApplied(ctx context.Context, tx Tx, id string) (bool, error) {
	rows, err := tx.QueryContext(ctx, `SELECT 1 FROM data_migrations WHERE id = $1`, id)
	if err != nil {
		return false, fmt.Errorf("check whether it ran: %w", err)
	}
	defer rows.Close()
	return rows.Next(), rows.Err()
}

// columnExists reports whether a table in the current schema has a column.
// A table that does not exist has no columns.
func columnExists(ctx context.Context, tx Tx, table, column string) (bool, error) {
	rows, err := tx.QueryContext(ctx, `SELECT 1 FROM information_schema.columns
		WHERE table_schema = current_schema() AND table_name = $1 AND column_name = $2`, table, column)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	return rows.Next(), rows.Err()
}
