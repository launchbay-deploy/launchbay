# River Queue Migration

This document describes the migration from NATS JetStream to River for job queue processing.

## Overview

The migration adopts a **hybrid approach**:
- **River** (Postgres-based): Handles deploy job processing (work queue pattern)
- **NATS** (Core pub/sub): Handles satellite broadcast messages (fan-out pattern)

## What Changed

### Architecture Changes

1. **Deploy Queue**: Moved from NATS JetStream to River
   - Jobs are inserted into River queue when deploys are created
   - River workers process deploy jobs from the queue
   - Transactional job insertion ensures deploys and jobs are created atomically

2. **Satellite Broadcasts**: Still uses NATS
   - Workers publish satellite messages via NATS broadcast
   - API instances subscribe to broadcasts and forward to WebSocket connections
   - No changes to this flow

### New Components

1. **River Database**: `launchbay_queue`
   - Separate Postgres database for River job tables
   - Uses same host/credentials as main database by default
   - Configurable via `RIVER_DB_*` environment variables

2. **River Migration Tool**: `cmd/river-migrate/main.go`
   - Sets up River schema in the queue database
   - Run `bin/river-migrate up` before starting services

3. **Deploy Worker**: `internal/queue/deploy_worker.go`
   - River worker implementation for processing deploy jobs
   - Replaces the old NATS-based `DeployHandler`

### Modified Files

- `internal/config/config.go` - Added River database configuration
- `internal/queue/river.go` - River client initialization and job insertion
- `internal/queue/deploy_worker.go` - River worker for deploy processing
- `internal/queue/nats.go` - Simplified to only handle broadcasts
- `internal/service/deploy.go` - Uses River for job insertion
- `cmd/worker/main.go` - Initializes River instead of NATS queue consumer
- `docker-compose.yml` - Added init script for River database
- `scripts/init-river-db.sh` - Creates River database on startup

## Setup Instructions

### 1. Database Setup

The River database is automatically created when using docker-compose:

```bash
docker-compose up -d postgres
```

For manual setup:
```bash
createdb -h localhost -U launchbay launchbay_queue
```

### 2. Run River Migrations

Before starting the worker, run migrations to create River tables:

```bash
# Build the migration tool
go build -o bin/river-migrate ./cmd/river-migrate

# Apply migrations
bin/river-migrate up
```

### 3. Start Services

```bash
# Start all services
docker-compose up -d

# Or run locally
go run ./cmd/api      # API server
go run ./cmd/worker   # Worker (processes River jobs)
```

## Configuration

### Environment Variables

```bash
# River Database Configuration (defaults to main DB settings)
RIVER_DB_HOST=localhost         # Defaults to DB_HOST
RIVER_DB_PORT=5432             # Defaults to DB_PORT
RIVER_DB_USER=launchbay        # Defaults to DB_USER
RIVER_DB_PASSWORD=launchbay    # Defaults to DB_PASSWORD
RIVER_DB_NAME=launchbay_queue  # Default: launchbay_queue
RIVER_DB_SSLMODE=disable       # Defaults to DB_SSLMODE

# NATS (still required for satellite broadcasts)
NATS_URL=nats://localhost:4222
```

## Migration Benefits

1. **Transactional Safety**: Deploy jobs are inserted atomically with deploy creation
2. **No Lost Jobs**: River guarantees job persistence and delivery
3. **Better Retries**: Configurable retry policies with exponential backoff
4. **Observability**: River UI available for monitoring jobs
5. **Simplified Infrastructure**: One less external service (NATS only for broadcasts)

## Monitoring

### River UI (Optional)

River provides a web UI for monitoring jobs. To enable:

```go
// In cmd/api/main.go or separate service
riverui.NewServer(riverClient)
```

### Job Statistics

Query job stats programmatically:

```go
stats, err := queue.GetDeployJobStats(ctx)
// Returns: Pending, Running, Completed, Failed counts
```

### Database Queries

```sql
-- View all jobs
SELECT * FROM river_job ORDER BY created_at DESC LIMIT 10;

-- View failed jobs
SELECT * FROM river_job WHERE state IN ('retryable', 'discarded');

-- View job statistics
SELECT state, COUNT(*) FROM river_job GROUP BY state;
```

## Rollback Plan

If needed, you can rollback to NATS:

1. Revert changes in git: `git revert <commit-hash>`
2. Redeploy services
3. NATS streams will be recreated automatically on startup

## Testing

### Test Deploy Job Flow

1. Create a deploy via API
2. Check River database for job:
   ```sql
   SELECT * FROM river_job WHERE kind = 'deploy';
   ```
3. Verify worker processes the job
4. Confirm satellite receives the broadcast message

### Load Testing

```bash
# Insert multiple jobs
for i in {1..100}; do
  curl -X POST http://localhost:8080/api/v1/organizations/{org-id}/deploys \
    -H "Content-Type: application/json" \
    -d '{...}'
done
```

## Troubleshooting

### Workers not processing jobs

1. Check River database connectivity:
   ```bash
   psql -h localhost -U launchbay launchbay_queue -c "SELECT COUNT(*) FROM river_job;"
   ```

2. Verify River tables exist:
   ```bash
   bin/river-migrate version
   ```

3. Check worker logs for errors

### Jobs stuck in pending

- Check worker is running: `ps aux | grep worker`
- Verify queue configuration in `river.go`
- Check database locks: `SELECT * FROM pg_locks;`

### NATS broadcast not working

- NATS is still required for satellite broadcasts
- Verify NATS server is running: `docker ps | grep nats`
- Check NATS connection in logs

## Future Improvements

Potential next steps:

1. **Eliminate NATS entirely** by using Postgres LISTEN/NOTIFY for broadcasts
2. **Enable River UI** for production monitoring
3. **Add more job types** (e.g., scheduled deploys, cleanup jobs)
4. **Implement job prioritization** based on organization tier
5. **Add job metrics** to Prometheus/Grafana

## References

- [River Documentation](https://riverqueue.com/docs)
- [River GitHub](https://github.com/riverqueue/river)
- [NATS Documentation](https://docs.nats.io/)
