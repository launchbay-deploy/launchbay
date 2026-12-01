package e2e

import (
	"context"
	"launchbay/ent"
	// Registers the schema's defaults and hooks, such as an application's
	// name key. Every program that opens an ent client needs it.
	_ "launchbay/ent/runtime"
	"launchbay/internal/queue"
	"launchbay/internal/service"
	"launchbay/test/testdb"
	"testing"

	"github.com/google/uuid"
	_ "github.com/lib/pq"
)

// templateDB is the migrated database every test's SetupTestDB clones. TestMain
// sets it; it is declared here because this file is not a _test file and
// go build ./... compiles it on its own.
var templateDB string

// SetupTestDB creates a temporary database for testing, cloned from the
// package's migrated template (see TestMain)
func SetupTestDB(t *testing.T) (*ent.Client, func()) {
	t.Helper()

	dbName := testdb.Clone(t, templateDB, "launchbay_test")

	// The returned cleanup is the normal path, but some callers discard it and
	// a test that fails before its defer never reaches it. Closing and dropping
	// again when the test ends is a no-op if cleanup already ran.
	t.Cleanup(func() {
		queue.Close()
		_ = testdb.Drop(dbName)
	})

	client, err := ent.Open("postgres", testdb.ConnString(dbName))
	if err != nil {
		t.Fatalf("failed to connect to test database: %v", err)
	}

	// Initialize NATS for testing (connect to localhost NATS if available)
	// If NATS is not available, this will fail but we can make it optional for tests
	_ = queue.Initialize("nats://localhost:4222")

	// Return cleanup function
	cleanup := func() {
		queue.Close()
		client.Close()

		if err := testdb.Drop(dbName); err != nil {
			t.Errorf("failed to drop test database: %v", err)
		}
	}

	return client, cleanup
}

// CreateTestOrganization creates a test organization for auth purposes
func CreateTestOrganization(t *testing.T, client *ent.Client) *ent.Organization {
	t.Helper()

	org, err := client.Organization.Create().
		SetPublicID(uuid.New()).
		SetName("test-org").
		SetDisplayName("Test Organization").
		Save(context.Background())
	if err != nil {
		t.Fatalf("failed to create test organization: %v", err)
	}

	return org
}

// CreateTestUser creates a test user in the given organization for auth purposes
func CreateTestUser(t *testing.T, client *ent.Client, org *ent.Organization) *ent.User {
	t.Helper()

	user, err := client.User.Create().
		SetPublicID(uuid.New()).
		SetName("Test User").
		SetUsername("testuser").
		SetOrganizationID(org.ID).
		Save(context.Background())
	if err != nil {
		t.Fatalf("failed to create test user: %v", err)
	}

	return user
}

// testStepSequence is the step sequence every application created through the
// API starts with. An application made straight in the database needs one to
// be deployed.
func testStepSequence() map[string]interface{} {
	return service.ExampleStepSequence()
}
