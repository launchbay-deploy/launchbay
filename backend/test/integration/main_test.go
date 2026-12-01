package integration

import (
	"context"
	"fmt"
	"launchbay/ent"
	"launchbay/internal/dbschema"
	"launchbay/test/testdb"
	"log"
	"os"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/riverqueue/river/rivermigrate"
)

func TestMain(m *testing.M) {
	var err error
	entTemplateDB, err = testdb.NewTemplate("launchbay_test_ent", func(ctx context.Context, connStr string) error {
		client, err := ent.Open("postgres", connStr)
		if err != nil {
			return fmt.Errorf("failed to connect: %w", err)
		}
		defer client.Close()

		return dbschema.Migrate(ctx, client)
	})
	if err != nil {
		log.Fatalf("integration: %v", err)
	}

	// Migrated with its own pool rather than through the queue package, whose
	// River pool is a package global the tests themselves set up and close.
	riverTemplateDB, err = testdb.NewTemplate("launchbay_test_river", func(ctx context.Context, connStr string) error {
		pool, err := pgxpool.New(ctx, connStr)
		if err != nil {
			return fmt.Errorf("failed to connect: %w", err)
		}
		defer pool.Close()

		migrator, err := rivermigrate.New(riverpgxv5.New(pool), nil)
		if err != nil {
			return fmt.Errorf("failed to create River migrator: %w", err)
		}
		_, err = migrator.Migrate(ctx, rivermigrate.DirectionUp, &rivermigrate.MigrateOpts{})
		return err
	})
	if err != nil {
		_ = testdb.Drop(entTemplateDB)
		log.Fatalf("integration: %v", err)
	}

	code := m.Run()

	for _, name := range []string{entTemplateDB, riverTemplateDB} {
		if err := testdb.Drop(name); err != nil {
			log.Printf("integration: %v", err)
		}
	}

	os.Exit(code)
}
