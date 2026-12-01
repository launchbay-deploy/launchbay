package main

import (
	"context"
	"fmt"
	"launchbay/internal/config"
	"log"
	"os"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/riverqueue/river/rivermigrate"
)

func main() {
	// Load configuration
	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("Failed to load configuration: %v", err)
	}

	ctx := context.Background()

	// Connect to River database
	pool, err := pgxpool.New(ctx, cfg.RiverConnectionString())
	if err != nil {
		log.Fatalf("Failed to connect to River database: %v", err)
	}
	defer pool.Close()

	// Create migrator
	migrator, err := rivermigrate.New(riverpgxv5.New(pool), nil)
	if err != nil {
		log.Fatalf("Failed to create migrator: %v", err)
	}

	// Get command from args
	if len(os.Args) < 2 {
		fmt.Println("Usage: river-migrate [up|down|version]")
		fmt.Println("  up      - Apply all pending migrations")
		fmt.Println("  down    - Rollback the last migration")
		fmt.Println("  version - Show current migration version")
		os.Exit(1)
	}

	command := os.Args[1]

	switch command {
	case "up":
		// Migrate up to the latest version
		res, err := migrator.Migrate(ctx, rivermigrate.DirectionUp, &rivermigrate.MigrateOpts{})
		if err != nil {
			log.Fatalf("Failed to migrate up: %v", err)
		}
		fmt.Printf("Migration complete. Version: %d\n", res.Versions[len(res.Versions)-1].Version)

	case "down":
		// Migrate down one version
		res, err := migrator.Migrate(ctx, rivermigrate.DirectionDown, &rivermigrate.MigrateOpts{
			MaxSteps: 1,
		})
		if err != nil {
			log.Fatalf("Failed to migrate down: %v", err)
		}
		if len(res.Versions) > 0 {
			fmt.Printf("Migrated down to version: %d\n", res.Versions[len(res.Versions)-1].Version)
		} else {
			fmt.Println("No migrations to rollback")
		}

	case "version":
		// Get current version
		versions := migrator.AllVersions()
		if len(versions) > 0 {
			fmt.Printf("Latest version: %d\n", versions[len(versions)-1].Version)
		} else {
			fmt.Println("No migrations applied")
		}

	default:
		fmt.Printf("Unknown command: %s\n", command)
		fmt.Println("Usage: river-migrate [up|down|version]")
		os.Exit(1)
	}
}
