package main

import (
	"context"
	"encoding/json"
	"fmt"
	"launchbay/ent"
	// Registers the schema's defaults and hooks, such as an application's
	// name key. Every program that opens an ent client needs it.
	_ "launchbay/ent/runtime"
	"launchbay/internal/auth"
	"launchbay/internal/config"
	"launchbay/internal/dbschema"
	"launchbay/internal/logic"
	"launchbay/internal/repository"
	"launchbay/internal/secretref"
	"log"
	"math/rand"
	"os"
	"strconv"

	"entgo.io/ent/dialect"
	"github.com/google/uuid"
	_ "github.com/lib/pq"
)

func main() {
	// Load configuration
	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("failed to load configuration: %v", err)
	}

	// Open connection to the database
	client, err := ent.Open(dialect.Postgres, cfg.ConnectionString())
	if err != nil {
		log.Fatalf("failed opening connection to postgres: %v", err)
	}
	defer client.Close()

	ctx := context.Background()

	// Run migrations
	log.Println("Running database migrations...")
	if err := dbschema.Migrate(ctx, client); err != nil {
		log.Fatalf("failed creating schema resources: %v", err)
	}
	log.Println("Migrations completed successfully")

	// Run the seeder
	if err := Seed(ctx, client); err != nil {
		log.Fatalf("failed seeding database: %v", err)
	}

	log.Println("Database seeded successfully!")
}

// Seed populates the database with test data
func Seed(ctx context.Context, client *ent.Client) error {
	log.Println("Starting database seeding...")

	// Step 1: Clear all existing data
	log.Println("Clearing existing data...")
	if err := ClearDatabase(ctx, client); err != nil {
		return fmt.Errorf("failed to clear database: %w", err)
	}
	log.Println("Database cleared successfully")

	// Step 2: Create organization
	log.Println("Creating organization...")
	org, err := client.Organization.Create().
		SetName("acme-corp").
		SetDisplayName("ACME Corporation").
		Save(ctx)
	if err != nil {
		return fmt.Errorf("failed to create organization: %w", err)
	}
	log.Printf("Created organization: %s (ID: %s)", org.DisplayName, org.PublicID)

	// Step 2a: Declare the organization's own Vault backend.
	//
	// The development Vault is the organization's to declare, not the
	// operator's: nothing in server configuration mentions it, which is what
	// hacking/vault.sh demonstrates. An organization's own backend is always
	// decentralized, so this row is the whole of it — the satellite holds the
	// Vault token, and this process never reads the store.
	log.Println("Declaring the organization's Vault backend...")
	vaultBackend, err := client.OrganizationBackend.Create().
		SetPublicID(uuid.New()).
		SetName("team-vault").
		SetType(secretref.VaultBackendType).
		SetDescription("The development Vault. See hacking/vault.sh.").
		SetCreatedBy("seeder").
		SetOrganizationID(org.ID).
		Save(ctx)
	if err != nil {
		return fmt.Errorf("failed to declare the organization's Vault backend: %w", err)
	}
	log.Printf("Declared secret backend: %s (satellite settings SATELLITE_%s_VAULT_*)",
		vaultBackend.Name, secretref.BackendEnvPrefix(vaultBackend.Name))

	// Step 2b: Create a login user.
	//
	// The API's own username/password auth (POST /auth/login) works without any
	// external identity provider, but nothing previously created an account to
	// use it with. Credentials are overridable so this is not a fixed password
	// baked into every environment that runs the seeder.
	log.Println("Creating login user...")
	user, err := seedUser(ctx, client, org.ID)
	if err != nil {
		return fmt.Errorf("failed to create login user: %w", err)
	}

	// Step 3: Dimension groups, application groups, applications, versions and
	// deploy history.
	//
	// What gets created is described in catalog.go. The random source is seeded
	// with a constant so that re-seeding a development environment produces the
	// same data: ids change, but the shape does not, which is what makes a
	// screenshot or a bug report from one environment mean anything in another.
	rng := rand.New(rand.NewSource(seedValue()))

	log.Println("Creating dimension groups...")
	dimGroups := make(map[string]*ent.DimensionGroup, len(dimensionGroups))
	dimConfigs := make(map[string]*logic.DimensionConfig, len(dimensionGroups))
	for _, spec := range dimensionGroups {
		configMap, err := configToMap(spec.config)
		if err != nil {
			return fmt.Errorf("failed to convert dimension config %s: %w", spec.name, err)
		}
		dg, err := client.DimensionGroup.Create().
			SetName(spec.name).
			SetDescription(spec.description).
			SetOrganizationID(org.ID).
			SetConfig(configMap).
			Save(ctx)
		if err != nil {
			return fmt.Errorf("failed to create dimension group %s: %w", spec.name, err)
		}
		dimGroups[spec.name] = dg
		dimConfigs[spec.name] = spec.config

		combinations := len(logic.NewDimensionValidatorFromConfig(spec.config).GetAllValidCombinations())
		log.Printf("  %s: %d dimension(s), %d valid combinations", dg.Name, len(spec.config.Dimensions), combinations)
	}

	log.Println("Creating application groups and applications...")
	var totalApps, totalVersions, totalDeploys int
	for _, groupSpec := range applicationGroups {
		group, err := client.ApplicationGroup.Create().
			SetName(groupSpec.name).
			SetOrganizationID(org.ID).
			Save(ctx)
		if err != nil {
			return fmt.Errorf("failed to create application group %s: %w", groupSpec.name, err)
		}

		for _, appSpec := range groupSpec.apps {
			dimGroup, ok := dimGroups[appSpec.dimensionGroup]
			if !ok {
				return fmt.Errorf("application %s names unknown dimension group %s", appSpec.name, appSpec.dimensionGroup)
			}
			deploys, err := seedApplication(ctx, client, rng, appSpec, group, dimGroup, dimConfigs[appSpec.dimensionGroup], user)
			if err != nil {
				return err
			}
			totalApps++
			totalVersions += appSpec.versions
			totalDeploys += deploys
			log.Printf("  %s/%s: %d versions, %d deploys", group.Name, appSpec.name, appSpec.versions, deploys)
		}
	}

	// Step 9: An API key for a satellite to authenticate with.
	log.Println("Creating satellite API key...")
	satelliteKey, err := seedSatelliteAPIKey(ctx, client, org.ID)
	if err != nil {
		return fmt.Errorf("failed to create satellite API key: %w", err)
	}

	log.Println("\n=== Seeding Summary ===")
	log.Printf("Organization: %s (%s)", org.DisplayName, org.PublicID)
	log.Printf("Satellite API key: %s", satelliteKey)
	log.Printf("Dimension groups: %d", len(dimensionGroups))
	log.Printf("Application groups: %d", len(applicationGroups))
	log.Printf("Applications: %d", totalApps)
	log.Printf("Versions: %d", totalVersions)
	log.Printf("Deploys: %d (all terminal - a seeded row is never picked up by a worker)", totalDeploys)

	return nil
}

// seedUser creates a user that can sign in with a password.
//
// This mirrors what AuthService.Register does - hash, create user, create a
// "password" identity - rather than writing rows directly, so the seeded
// account authenticates through exactly the same path as a registered one.
func seedUser(ctx context.Context, client *ent.Client, orgID int) (*ent.User, error) {
	username := envOr("SEED_USERNAME", "admin")
	password := envOr("SEED_PASSWORD", "launchbay")
	name := envOr("SEED_USER_NAME", "LaunchBay Admin")

	passwordHash, err := auth.HashPassword(password)
	if err != nil {
		return nil, fmt.Errorf("failed to hash password: %w", err)
	}

	userRepo := repository.NewUserRepository(client)
	identityRepo := repository.NewUserIdentityRepository(client)

	user, err := userRepo.Create(ctx, name, username, nil, orgID)
	if err != nil {
		return nil, fmt.Errorf("failed to create user: %w", err)
	}

	if _, err := identityRepo.Create(ctx, user.ID, "password", username, passwordHash, nil); err != nil {
		return nil, fmt.Errorf("failed to create user identity: %w", err)
	}

	log.Printf("Created login user: %s (sign in with username %q)", name, username)
	return user, nil
}

// seedValue is the random seed the catalog is generated from.
//
// Fixed by default so that two developers running the seeder see the same
// applications, versions and deploy history. SEED_RANDOM_SEED varies it when a
// different but equally valid shape of data is wanted.
func seedValue() int64 {
	if raw := os.Getenv("SEED_RANDOM_SEED"); raw != "" {
		if n, err := strconv.ParseInt(raw, 10, 64); err == nil {
			return n
		}
		log.Printf("SEED_RANDOM_SEED=%q is not a number; using the default seed", raw)
	}
	return 20260913
}

// seedSatelliteAPIKey creates the key a satellite authenticates with, and returns it.
//
// This is the only moment the key exists in readable form: the row holds a
// bcrypt hash, and no endpoint will ever show it again. SEED_SATELLITE_API_KEY
// pins it so that a development environment can carry the same value in an
// satellite's configuration and survive a re-seed; without it a random one is
// generated and printed, which is what the real create endpoint does.
func seedSatelliteAPIKey(ctx context.Context, client *ent.Client, orgID int) (string, error) {
	key := os.Getenv("SEED_SATELLITE_API_KEY")

	var prefix, hash string
	var err error
	if key == "" {
		key, prefix, hash, err = auth.GenerateAPIKey()
		if err != nil {
			return "", fmt.Errorf("failed to generate API key: %w", err)
		}
	} else {
		if prefix, err = auth.ExtractKeyPrefix(key); err != nil {
			return "", fmt.Errorf("SEED_SATELLITE_API_KEY is not a LaunchBay API key: %w", err)
		}
		if hash, err = auth.HashAPIKey(key); err != nil {
			return "", fmt.Errorf("failed to hash SEED_SATELLITE_API_KEY: %w", err)
		}
	}

	if _, err := client.APIKey.Create().
		SetName(envOr("SEED_SATELLITE_NAME", "dev-satellite")).
		SetKeyHash(hash).
		SetKeyPrefix(prefix).
		SetOrganizationID(orgID).
		Save(ctx); err != nil {
		return "", err
	}
	return key, nil
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

// ClearDatabase removes all data from the database
// ClearDatabase removes all seeded data.
//
// The order below is maintained by hand and is not checked by anything: a new
// entity with a required FK will not break this until someone re-seeds a
// database that already has rows in it. If you add a schema with a required
// edge, add its delete here, above whatever it points at.
func ClearDatabase(ctx context.Context, client *ent.Client) error {
	// Delete in order to respect foreign key constraints
	// Start with entities that have no dependents

	// Current-version index: required FKs to application, version and deploy,
	// so it blocks all three.
	if _, err := client.ApplicationCurrentVersion.Delete().Exec(ctx); err != nil {
		return fmt.Errorf("failed to delete current versions: %w", err)
	}

	// Artifacts hold a required FK to a version, so they block the delete below.
	if _, err := client.Artifact.Delete().Exec(ctx); err != nil {
		return fmt.Errorf("failed to delete artifacts: %w", err)
	}

	// Delete Releases (has FK to Application)
	if _, err := client.Version.Delete().Exec(ctx); err != nil {
		return fmt.Errorf("failed to delete releases: %w", err)
	}

	// Secrets hold required FKs to the organization and optional ones to an
	// application group and an application, so they block all three. Their
	// values are keyed by backend key rather than by secret, and hold their
	// own organization FK, so both tables go here.
	if _, err := client.Secret.Delete().Exec(ctx); err != nil {
		return fmt.Errorf("failed to delete secrets: %w", err)
	}
	if _, err := client.SecretValue.Delete().Exec(ctx); err != nil {
		return fmt.Errorf("failed to delete secret values: %w", err)
	}

	// The backends an organization declared for itself. Secrets name their
	// backend by name rather than by a foreign key, so these are not blocked
	// by the deletes above; they still have to go before the organization.
	if _, err := client.OrganizationBackend.Delete().Exec(ctx); err != nil {
		return fmt.Errorf("failed to delete organization secret backends: %w", err)
	}

	// Delete Applications (has FK to ApplicationGroup and DimensionGroup)
	if _, err := client.Application.Delete().Exec(ctx); err != nil {
		return fmt.Errorf("failed to delete applications: %w", err)
	}

	// Delete ApplicationGroups (has FK to Organization)
	if _, err := client.ApplicationGroup.Delete().Exec(ctx); err != nil {
		return fmt.Errorf("failed to delete application groups: %w", err)
	}

	// Delete DimensionGroups (has FK to Organization)
	if _, err := client.DimensionGroup.Delete().Exec(ctx); err != nil {
		return fmt.Errorf("failed to delete dimension groups: %w", err)
	}

	// Everything that points at a User has to go first. user_identities and
	// user_settings both hold a *required* user FK, so they block the delete
	// below rather than being nulled out.
	if _, err := client.RoleAssignment.Delete().Exec(ctx); err != nil {
		return fmt.Errorf("failed to delete role assignments: %w", err)
	}

	if _, err := client.Role.Delete().Exec(ctx); err != nil {
		return fmt.Errorf("failed to delete roles: %w", err)
	}

	if _, err := client.APIKey.Delete().Exec(ctx); err != nil {
		return fmt.Errorf("failed to delete api keys: %w", err)
	}

	if _, err := client.UserSettings.Delete().Exec(ctx); err != nil {
		return fmt.Errorf("failed to delete user settings: %w", err)
	}

	if _, err := client.UserIdentity.Delete().Exec(ctx); err != nil {
		return fmt.Errorf("failed to delete user identities: %w", err)
	}

	// Delete Users (has FK to Organization)
	if _, err := client.User.Delete().Exec(ctx); err != nil {
		return fmt.Errorf("failed to delete users: %w", err)
	}

	// Delete SatelliteJobs (has FK to Satellite)
	if _, err := client.SatelliteJob.Delete().Exec(ctx); err != nil {
		return fmt.Errorf("failed to delete satellite jobs: %w", err)
	}

	// Delete DeploySteps
	if _, err := client.DeployStep.Delete().Exec(ctx); err != nil {
		return fmt.Errorf("failed to delete DeployStep"+
			": %w", err)
	}

	// Deploy logs and log lines both hold a required FK to a deploy. Neither is
	// ever written by the seeder, but a development database that has actually
	// run a deploy has rows in both, and they block the delete below.
	if _, err := client.DeployLog.Delete().Exec(ctx); err != nil {
		return fmt.Errorf("failed to delete deploy logs: %w", err)
	}
	if _, err := client.LogLine.Delete().Exec(ctx); err != nil {
		return fmt.Errorf("failed to delete log lines: %w", err)
	}

	// Delete Deploys (has FK to Application and Release)
	if _, err := client.Deploy.Delete().Exec(ctx); err != nil {
		return fmt.Errorf("failed to delete deploys: %w", err)
	}

	// Delete Satellites (has FK to Organization and Instance)
	if _, err := client.Satellite.Delete().Exec(ctx); err != nil {
		return fmt.Errorf("failed to delete satellites: %w", err)
	}

	// Instances are deliberately left alone. A row there is not seed data: it
	// is a running API process, registered once at startup and remembered by
	// that process for as long as it lives. Deleting one leaves the API
	// holding an id that no longer exists, and every satellite that connects
	// afterwards is refused by the foreign key with a message about
	// "satellites_instances_satellites" that says nothing about the cause.
	//
	// Satellites above point at instances, so they still have to go first.

	// Finally delete Organizations (top-level entity)
	if _, err := client.StepTypeRegistry.Delete().Exec(ctx); err != nil {
		return fmt.Errorf("failed to delete StepTypeRegistry: %w", err)
	}

	// Finally delete Organizations (top-level entity)
	if _, err := client.Organization.Delete().Exec(ctx); err != nil {
		return fmt.Errorf("failed to delete organizations: %w", err)
	}

	return nil
}

// configToMap converts a DimensionConfig to a map for JSON storage
func configToMap(config *logic.DimensionConfig) (map[string]interface{}, error) {
	if config == nil {
		return make(map[string]interface{}), nil
	}

	data, err := json.Marshal(config)
	if err != nil {
		return nil, err
	}

	var result map[string]interface{}
	if err := json.Unmarshal(data, &result); err != nil {
		return nil, err
	}

	return result, nil
}
