package main

import (
	"context"
	"fmt"
	"launchbay/ent"
	"launchbay/ent/organization"
	"launchbay/ent/user"
	"launchbay/internal/dbschema"
	"launchbay/test/testdb"
	"log"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var templateDB string

func TestMain(m *testing.M) {
	var err error
	templateDB, err = testdb.NewTemplate("launchbay_test_init", func(ctx context.Context, connStr string) error {
		client, err := ent.Open("postgres", connStr)
		if err != nil {
			return fmt.Errorf("failed to connect: %w", err)
		}
		defer client.Close()
		return dbschema.Migrate(ctx, client)
	})
	if err != nil {
		log.Fatalf("init: %v", err)
	}

	code := m.Run()
	_ = testdb.Drop(templateDB)
	os.Exit(code)
}

func newClient(t *testing.T) *ent.Client {
	t.Helper()
	name := testdb.Clone(t, templateDB, "launchbay_test_init")
	t.Cleanup(func() { _ = testdb.Drop(name) })

	client, err := ent.Open("postgres", testdb.ConnString(name))
	require.NoError(t, err)
	t.Cleanup(func() { _ = client.Close() })
	return client
}

func TestInit(t *testing.T) {
	ctx := context.Background()

	t.Run("creates the organization and a user with the email and no identities", func(t *testing.T) {
		client := newClient(t)

		require.NoError(t, Init(ctx, client, Options{
			OrgName:  "acme",
			UserName: "Alice",
			Email:    " Alice@Example.com ",
		}))

		org, err := client.Organization.Query().Where(organization.Name("acme")).Only(ctx)
		require.NoError(t, err)
		assert.Equal(t, "acme", org.DisplayName, "the display name defaults to the name")

		u, err := client.User.Query().Where(user.OrganizationID(org.ID)).Only(ctx)
		require.NoError(t, err)
		require.NotNil(t, u.Email)
		assert.Equal(t, "alice@example.com", *u.Email)
		assert.Equal(t, "alice@example.com", u.Username, "the username defaults to the email")
		assert.Equal(t, "Alice", u.Name)

		identities, err := u.QueryIdentities().Count(ctx)
		require.NoError(t, err)
		assert.Zero(t, identities, "the first OIDC sign-in links the identity")
	})

	t.Run("takes a username of its own", func(t *testing.T) {
		client := newClient(t)

		require.NoError(t, Init(ctx, client, Options{
			OrgName: "acme", UserName: "Alice", Email: "alice@example.com", Username: "alice",
		}))

		u, err := client.User.Query().Only(ctx)
		require.NoError(t, err)
		assert.Equal(t, "alice", u.Username)
	})

	t.Run("refuses an email that is already in use, and creates nothing", func(t *testing.T) {
		client := newClient(t)
		require.NoError(t, Init(ctx, client, Options{OrgName: "acme", UserName: "Alice", Email: "alice@example.com"}))

		err := Init(ctx, client, Options{OrgName: "globex", UserName: "Alice", Email: "ALICE@example.com"})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "alice@example.com")
		assert.Contains(t, err.Error(), "already")

		orgs, err := client.Organization.Query().Count(ctx)
		require.NoError(t, err)
		assert.Equal(t, 1, orgs, "the second run created no organization")
	})

	t.Run("refuses an organization name that is already in use", func(t *testing.T) {
		client := newClient(t)
		require.NoError(t, Init(ctx, client, Options{OrgName: "acme", UserName: "Alice", Email: "alice@example.com"}))

		err := Init(ctx, client, Options{OrgName: "acme", UserName: "Bob", Email: "bob@example.com"})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "acme")

		users, err := client.User.Query().Count(ctx)
		require.NoError(t, err)
		assert.Equal(t, 1, users)
	})

	t.Run("refuses a username that is already in use", func(t *testing.T) {
		client := newClient(t)
		require.NoError(t, Init(ctx, client, Options{OrgName: "acme", UserName: "Alice", Email: "alice@example.com"}))

		// The username defaults to the email, which another user may have as a
		// username without having it as their email.
		err := Init(ctx, client, Options{OrgName: "globex", UserName: "Other", Email: "other@example.com", Username: "alice@example.com"})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "username alice@example.com")

		orgs, err := client.Organization.Query().Count(ctx)
		require.NoError(t, err)
		assert.Equal(t, 1, orgs)
	})

	t.Run("refuses something that is not an email address", func(t *testing.T) {
		client := newClient(t)

		err := Init(ctx, client, Options{OrgName: "acme", UserName: "Alice", Email: "alice"})
		require.Error(t, err)

		orgs, err := client.Organization.Query().Count(ctx)
		require.NoError(t, err)
		assert.Zero(t, orgs)
	})
}
