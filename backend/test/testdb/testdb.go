// Package testdb creates the throwaway Postgres databases the e2e and
// integration tests run against.
//
// Migrating a fresh database for every test dominated those packages' run
// time, so each package migrates a template once in its TestMain and every
// test clones it. Postgres copies a template at the file level, which takes a
// fraction of the time the migration does.
package testdb

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"testing"
	"time"

	_ "github.com/lib/pq"
)

// The credentials the local docker-compose Postgres and the CI service
// container both use.
const (
	postgresHost     = "localhost"
	postgresUser     = "launchbay"
	postgresPassword = "launchbay"
)

// postgresPort is 5432, unless TEST_POSTGRES_PORT says the local Postgres
// listens elsewhere (docker compose's POSTGRES_PORT).
func postgresPort() string {
	if port := os.Getenv("TEST_POSTGRES_PORT"); port != "" {
		return port
	}
	return "5432"
}

// ConnString returns a lib/pq connection string for the named database.
func ConnString(dbName string) string {
	return fmt.Sprintf("host=%s port=%s user=%s password=%s dbname=%s sslmode=disable",
		postgresHost, postgresPort(), postgresUser, postgresPassword, dbName)
}

// NewTemplate creates a database named after prefix and runs migrate against
// its connection string. migrate must close every connection it opens:
// Postgres refuses to clone a database that anyone is connected to.
func NewTemplate(prefix string, migrate func(ctx context.Context, connStr string) error) (string, error) {
	name := fmt.Sprintf("%s_template_%d", prefix, time.Now().UnixNano())
	if err := exec(fmt.Sprintf("CREATE DATABASE %s", name)); err != nil {
		return "", fmt.Errorf("failed to create template database %s: %w", name, err)
	}

	if err := migrate(context.Background(), ConnString(name)); err != nil {
		_ = Drop(name)
		return "", fmt.Errorf("failed to migrate template database %s: %w", name, err)
	}

	return name, nil
}

// Clone creates a database named after prefix as a copy of template, and
// returns its name. The caller drops it with Drop.
func Clone(t testing.TB, template, prefix string) string {
	t.Helper()

	name := fmt.Sprintf("%s_%d", prefix, time.Now().UnixNano())
	if err := exec(fmt.Sprintf("CREATE DATABASE %s TEMPLATE %s", name, template)); err != nil {
		t.Fatalf("failed to clone %s into %s: %v", template, name, err)
	}

	return name
}

// Drop terminates any connections to the named database and drops it.
func Drop(name string) error {
	db, err := sql.Open("postgres", ConnString("postgres"))
	if err != nil {
		return fmt.Errorf("failed to connect to postgres: %w", err)
	}
	defer db.Close()

	_, _ = db.Exec(`
		SELECT pg_terminate_backend(pid)
		FROM pg_stat_activity
		WHERE datname = $1 AND pid <> pg_backend_pid()
	`, name)

	if _, err := db.Exec(fmt.Sprintf("DROP DATABASE IF EXISTS %s", name)); err != nil {
		return fmt.Errorf("failed to drop database %s: %w", name, err)
	}

	return nil
}

// exec runs a statement against the maintenance database. CREATE and DROP
// DATABASE cannot run inside a transaction or against the database they name.
func exec(statement string) error {
	db, err := sql.Open("postgres", ConnString("postgres"))
	if err != nil {
		return fmt.Errorf("failed to connect to postgres: %w", err)
	}
	defer db.Close()

	_, err = db.Exec(statement)
	return err
}
