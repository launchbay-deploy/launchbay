# Database Seeder

A utility to populate the LaunchBay database with test data for development purposes.

## What it does

The seeder performs the following operations:

1. **Clears the database** - Removes all existing data from all tables
2. **Seeds test data** including:
   - 1 Organization ("ACME Corporation")
   - 1 login user (`admin` / `launchbay` by default) and 1 satellite API key
   - 1 organization-level secret backend ("team-vault", type vault), the
     development Vault from `hacking/vault.sh`
   - 3 Dimension Groups with three, two and one dimension
   - 4 Application Groups holding 17 Applications between them
   - 5-9 Versions per application (21 for `ci-runners`), and a step sequence on each
   - A deploy history per application, with current versions recorded

What gets created is described in `catalog.go`. To change the shape of a
development environment, edit the tables there rather than the seeding code.

### Why the data looks the way it does

- **Three dimension groups.** The application page renders deploy targets as a
  grid whose columns are the last dimension, so one, two and three dimensions
  are three different layouts. All three need to exist locally.
- **Every deploy is terminal.** Nothing the seeder writes is picked up by a
  worker, so a `pending` or `running` row would sit in flight forever and the
  UI would show a deploy that never finishes. To see a live deploy, deploy
  something.
- **Not every target is deployed to, and not every target is up to date.** The
  deploy matrix has cells for current, behind, failed and never-deployed, and
  all four need data behind them. Two applications have versions but no deploys
  at all.
- **Three applications have a failed newest deploy** to one of their targets.
  A failure leaves that target on its previous version, which is why the
  current-version index still reads as a success there.
- **One application is far behind.** `ci-runners` is live on `1.0.0` on all
  three of its deployed targets, with twenty newer versions mixing releases and
  release candidates. That gives the Available upgrades panel a list long
  enough to be truncated, and version lists some pre-release tags.
- **Roughly a third of deploys have no user.** Those are API key deploys, which
  the UI distinguishes from a person's.

### Reproducibility

Versions, targets and deploy history are generated from a fixed random seed, so
running the seeder twice produces the same data. Public ids differ between runs;
names, counts and relationships do not. Set `SEED_RANDOM_SEED` to an integer for
a different but equally valid shape.

## Usage

### Build the seeder

```bash
go build -o bin/seeder ./cmd/seeder
```

### Run the seeder

With default database connection:
```bash
./bin/seeder
```

With custom database connection:
```bash
DB_HOST=localhost DB_PORT=5432 DB_USER=myuser DB_PASSWORD=mypass DB_NAME=launchbay ./bin/seeder
```

### Database Configuration

The seeder uses the same configuration system as the API. Configuration is loaded from environment variables:

| Variable | Default | Description |
|----------|---------|-------------|
| `DB_HOST` | `localhost` | Database host |
| `DB_PORT` | `5432` | Database port |
| `DB_USER` | `launchbay` | Database user |
| `DB_PASSWORD` | `launchbay` | Database password |
| `DB_NAME` | `launchbay` | Database name |
| `DB_SSLMODE` | `disable` | SSL mode |

### Seed Configuration

| Variable | Default | Description |
|----------|---------|-------------|
| `SEED_USERNAME` | `admin` | Username of the login account |
| `SEED_PASSWORD` | `launchbay` | Password of the login account |
| `SEED_USER_NAME` | `LaunchBay Admin` | Display name of the login account |
| `SEED_SATELLITE_NAME` | `dev-satellite` | Name of the satellite API key |
| `SEED_SATELLITE_API_KEY` | generated | Pins the satellite API key across re-seeds |
| `SEED_RANDOM_SEED` | `20260913` | Random seed for versions and deploy history |

Default connection string:
```
host=localhost port=5432 user=launchbay password=launchbay dbname=launchbay sslmode=disable
```

## Output

The seeder logs each group and application as it goes, then a summary:

```
Creating dimension groups...
  prod-dimensions: 3 dimension(s), 23 valid combinations
  regional: 2 dimension(s), 5 valid combinations
  environment-only: 1 dimension(s), 3 valid combinations
Creating application groups and applications...
  web-services/api-gateway: 8 versions, 13 deploys
  ...
=== Seeding Summary ===
Organization: ACME Corporation (<uuid>)
Satellite API key: launchbay_...
Dimension groups: 3
Application groups: 4
Applications: 17
Versions: 117
Deploys: 115 (all terminal - a seeded row is never picked up by a worker)
```

The satellite API key is printed once and never again; `SEED_SATELLITE_API_KEY` pins it
so a satellite's configuration survives a re-seed.

## Warning

⚠️ **This utility will DELETE ALL DATA in the database before seeding!** Only use it in development environments.

## Data Structure

```
Organization: acme-corp
├── Secret backend: team-vault (vault, decentralized)
├── Dimension Groups
│   ├── prod-dimensions    environment x region x tenant, 2 rules, 23 combinations
│   ├── regional           environment x region, 1 rule, 5 combinations
│   └── environment-only   environment, 3 combinations
└── Application Groups
    ├── web-services     api-gateway, auth-service, web-frontend, session-store
    ├── payments         payment-api, ledger, invoice-worker, fraud-detector, settlement
    ├── data-platform    event-bus, stream-processor, warehouse-sync
    └── internal-tools   admin-portal, feature-flags, status-page, oncall-bot, ci-runners
```

Each application has a step sequence, 5-9 versions (21 for `ci-runners`), and (except `settlement`
and `oncall-bot`) a deploy history across some of its valid deploy targets.

## Integration with API

After running the seeder, you can use the created UUIDs to interact with the API. The seeder outputs all public IDs that can be used in API calls.

For example:
```bash
# List applications
curl http://localhost:8080/organizations/{org_id}/application-groups/{app_group_id}/applications

# Get application details
curl http://localhost:8080/organizations/{org_id}/application-groups/{app_group_id}/applications/{app_id}
```
