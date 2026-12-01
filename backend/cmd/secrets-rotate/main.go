// Command secrets-rotate re-encrypts stored secret values under the newest key
// in the configured key ring.
//
// Rotating an encryption key is additive: append a new key to
// SECRETS_ENCRYPTION_KEYS and it immediately becomes the one new writes use,
// while values written under older keys keep reading. This command finishes
// the job by rewriting those older values, after which the retired keys can be
// dropped from the ring.
//
// It is safe to run repeatedly and while the API is serving: each value is
// read with the key it was written under and rewritten under the newest one.
package main

import (
	"context"
	"fmt"
	"os"

	"launchbay/ent"
	// Registers the schema's defaults and hooks, such as an application's
	// name key. Every program that opens an ent client needs it.
	_ "launchbay/ent/runtime"
	"launchbay/internal/config"
	"launchbay/internal/repository"
	"launchbay/internal/secrets"

	"entgo.io/ent/dialect"
	_ "github.com/lib/pq"
	"github.com/spf13/cobra"
)

func main() {
	rootCmd := &cobra.Command{
		Use:   "secrets-rotate",
		Short: "Re-encrypt stored secret values under the newest encryption key",
		Long: "Reads every secret value not already written under the primary key in " +
			"SECRETS_ENCRYPTION_KEYS and rewrites it under that key. Safe to run " +
			"repeatedly and while the API is serving.",
		RunE: runRotate,
	}

	if err := rootCmd.Execute(); err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
}

func runRotate(cmd *cobra.Command, args []string) error {
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("failed to load configuration: %w", err)
	}

	ring, err := secrets.NewKeyRing(cfg.SecretsEncryptionKeys, cfg.SecretsEncryptionPrimaryKeyID)
	if err != nil {
		return fmt.Errorf("SECRETS_ENCRYPTION_KEYS is missing or invalid: %w", err)
	}

	client, err := ent.Open(dialect.Postgres, cfg.ConnectionString())
	if err != nil {
		return fmt.Errorf("failed opening connection to postgres: %w", err)
	}
	defer client.Close()

	backend := secrets.NewDatabaseBackend(repository.NewSecretValueRepository(client), ring)

	rewritten, err := backend.Rotate(context.Background())
	if err != nil {
		return fmt.Errorf("rotation stopped after %d values: %w", rewritten, err)
	}

	fmt.Printf("Re-encrypted %d secret values under key %q.\n", rewritten, ring.PrimaryKeyID())
	if rewritten > 0 {
		fmt.Println("Retired keys can now be removed from SECRETS_ENCRYPTION_KEYS.")
	}
	return nil
}
