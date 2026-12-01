package main

import (
	"context"
	"fmt"
	"launchbay/ent"
	"launchbay/ent/organization"
	// Registers the schema's defaults and hooks, such as an application's
	// name key. Every program that opens an ent client needs it.
	_ "launchbay/ent/runtime"
	"launchbay/ent/user"
	"launchbay/internal/config"
	"launchbay/internal/dbschema"
	"launchbay/internal/service"
	"log"
	"os"

	"entgo.io/ent/dialect"
	_ "github.com/lib/pq"
	"github.com/spf13/cobra"
)

// Options describe the organization and first user to create.
type Options struct {
	OrgName        string
	OrgDisplayName string // defaults to OrgName
	UserName       string
	Email          string
	Username       string // defaults to Email
}

func main() {
	var opts Options

	rootCmd := &cobra.Command{
		Use:   "init",
		Short: "Initialize LaunchBay with the first organization and user",
		Long: "Creates the initial organization and a user with the given email. The user has no identity yet: " +
			"on an installation that signs in through an identity provider, their first sign-in links one by that email.",
		RunE: func(cmd *cobra.Command, args []string) error {
			return runInit(opts)
		},
		// A failed run is not a usage mistake; print only the error.
		SilenceUsage: true,
	}

	rootCmd.Flags().StringVar(&opts.OrgName, "org-name", "", "Organization name (required)")
	rootCmd.Flags().StringVar(&opts.OrgDisplayName, "org-display-name", "", "Organization display name (defaults to org-name if not provided)")
	rootCmd.Flags().StringVar(&opts.UserName, "user-name", "", "User display name (required)")
	rootCmd.Flags().StringVar(&opts.Email, "email", "", "Email the user signs in with at the identity provider (required)")
	rootCmd.Flags().StringVar(&opts.Username, "username", "", "Username (defaults to the email)")

	rootCmd.MarkFlagRequired("org-name")
	rootCmd.MarkFlagRequired("user-name")
	rootCmd.MarkFlagRequired("email")

	if err := rootCmd.Execute(); err != nil {
		os.Exit(1)
	}
}

func runInit(opts Options) error {
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("failed to load configuration: %w", err)
	}

	client, err := ent.Open(dialect.Postgres, cfg.ConnectionString())
	if err != nil {
		return fmt.Errorf("failed opening connection to postgres: %w", err)
	}
	defer client.Close()

	// The API may never have run against this database yet.
	ctx := context.Background()
	if err := dbschema.Migrate(ctx, client); err != nil {
		return fmt.Errorf("failed to migrate the database: %w", err)
	}

	if err := Init(ctx, client, opts); err != nil {
		return fmt.Errorf("initialization failed: %w", err)
	}

	log.Println("Initialization completed successfully!")
	return nil
}

// Init creates the organization and its first user, all or nothing.
func Init(ctx context.Context, client *ent.Client, opts Options) error {
	email, err := service.ParseEmail(opts.Email)
	if err != nil {
		return err
	}
	displayName := opts.OrgDisplayName
	if displayName == "" {
		displayName = opts.OrgName
	}
	username := opts.Username
	if username == "" {
		username = email
	}

	tx, err := client.Tx(ctx)
	if err != nil {
		return fmt.Errorf("failed to start transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	existing, err := tx.User.Query().Where(user.Email(email)).WithOrganization().Only(ctx)
	switch {
	case err == nil:
		return fmt.Errorf("a user with the email %s already exists (user %s in organization %s); nothing was created",
			email, existing.PublicID, existing.Edges.Organization.Name)
	case !ent.IsNotFound(err):
		return err
	}
	if taken, err := tx.User.Query().Where(user.Username(username)).Exist(ctx); err != nil {
		return err
	} else if taken {
		return fmt.Errorf("a user with the username %s already exists; pass a different --username. Nothing was created", username)
	}
	if taken, err := tx.Organization.Query().Where(organization.Name(opts.OrgName)).Exist(ctx); err != nil {
		return err
	} else if taken {
		return fmt.Errorf("an organization named %s already exists; nothing was created", opts.OrgName)
	}

	log.Println("Creating organization...")
	org, err := tx.Organization.Create().
		SetName(opts.OrgName).
		SetDisplayName(displayName).
		Save(ctx)
	if err != nil {
		return fmt.Errorf("failed to create organization: %w", err)
	}

	log.Println("Creating user...")
	created, err := tx.User.Create().
		SetName(opts.UserName).
		SetUsername(username).
		SetEmail(email).
		SetOrganizationID(org.ID).
		Save(ctx)
	if err != nil {
		return fmt.Errorf("failed to create user: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("failed to commit: %w", err)
	}

	log.Println("\n=== Initialization Summary ===")
	log.Printf("Organization: %s (%s)", org.DisplayName, org.PublicID)
	log.Printf("User: %s <%s> (@%s) (%s)", created.Name, email, created.Username, created.PublicID)
	log.Println("The user has no identity yet; their first sign-in through the identity provider links one by email.")

	return nil
}
