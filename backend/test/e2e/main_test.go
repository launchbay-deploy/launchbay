package e2e

import (
	"context"
	"fmt"
	"launchbay/ent"
	"launchbay/internal/dbschema"
	"launchbay/test/testdb"
	"log"
	"os"
	"testing"
)

func TestMain(m *testing.M) {
	var err error
	templateDB, err = testdb.NewTemplate("launchbay_test", func(ctx context.Context, connStr string) error {
		client, err := ent.Open("postgres", connStr)
		if err != nil {
			return fmt.Errorf("failed to connect: %w", err)
		}
		defer client.Close()

		return dbschema.Migrate(ctx, client)
	})
	if err != nil {
		log.Fatalf("e2e: %v", err)
	}

	code := m.Run()

	if err := testdb.Drop(templateDB); err != nil {
		log.Printf("e2e: %v", err)
	}

	os.Exit(code)
}
