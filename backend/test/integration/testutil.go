package integration

import (
	"context"
	"launchbay/ent"
	// Registers the schema's defaults and hooks, such as an application's
	// name key. Every program that opens an ent client needs it.
	_ "launchbay/ent/runtime"
	"launchbay/internal/queue"
	"launchbay/test/testdb"
	"testing"

	_ "github.com/lib/pq"
)

// The migrated databases every test's SetupTestDatabases clones. TestMain sets
// them; they are declared here because this file is not a _test file and
// go build ./... compiles it on its own.
var (
	entTemplateDB   string
	riverTemplateDB string
)

// SetupTestDatabases creates temporary databases for both Ent and River,
// cloned from the package's migrated templates (see TestMain)
// Returns the Ent client and a cleanup function
func SetupTestDatabases(t *testing.T) (*ent.Client, func()) {
	t.Helper()

	entDBName := testdb.Clone(t, entTemplateDB, "launchbay_test_ent")
	riverDBName := testdb.Clone(t, riverTemplateDB, "launchbay_test_river")

	dropBoth := func() {
		_ = testdb.Drop(entDBName)
		_ = testdb.Drop(riverDBName)
	}

	client, err := ent.Open("postgres", testdb.ConnString(entDBName))
	if err != nil {
		dropBoth()
		t.Fatalf("failed to connect to Ent test database: %v", err)
	}

	// Initialize River client-only mode for job insertion
	ctx := context.Background()
	if err := queue.InitializeRiverClientOnly(ctx, testdb.ConnString(riverDBName)); err != nil {
		client.Close()
		dropBoth()
		t.Fatalf("failed to initialize River client: %v", err)
	}

	t.Logf("Created test databases: %s (Ent), %s (River)", entDBName, riverDBName)

	// Return cleanup function
	cleanup := func() {
		// Stop River workers if running
		queue.StopRiverWorkers(ctx)
		queue.CloseRiver()
		client.Close()

		if err := testdb.Drop(entDBName); err != nil {
			t.Errorf("failed to drop Ent test database: %v", err)
		}
		if err := testdb.Drop(riverDBName); err != nil {
			t.Errorf("failed to drop River test database: %v", err)
		}

		t.Logf("Cleaned up test databases: %s (Ent), %s (River)", entDBName, riverDBName)
	}

	return client, cleanup
}
