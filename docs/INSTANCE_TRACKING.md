# Instance Tracking Architecture

## System Overview

```
┌─────────────────────────────────────────────────────────────────┐
│                         PostgreSQL Database                      │
│                                                                   │
│  ┌────────────────────────────────────────────────────────┐    │
│  │                     instances table                     │    │
│  ├──────────┬─────────────────┬─────────────────────────┤    │
│  │    id    │     api_id      │       last_seen         │    │
│  ├──────────┼─────────────────┼─────────────────────────┤    │
│  │    1     │  api-server-01  │  2025-10-11 10:32:15   │    │
│  │    2     │  api-server-02  │  2025-10-11 10:32:18   │    │
│  │    3     │  api-server-03  │  2025-10-11 10:32:20   │    │
│  └──────────┴─────────────────┴─────────────────────────┘    │
└─────────────────────────────────────────────────────────────────┘
                           ▲
                           │ Updates every 5 seconds
                           │
        ┌──────────────────┼──────────────────┐
        │                  │                  │
        │                  │                  │
┌───────▼────────┐  ┌──────▼───────┐  ┌──────▼───────┐
│  API Instance  │  │ API Instance │  │ API Instance │
│      #1        │  │      #2      │  │      #3      │
│                │  │              │  │              │
│  ID: server-01 │  │ ID: server-02│  │ ID: server-03│
│                │  │              │  │              │
│  ┌──────────┐ │  │ ┌──────────┐ │  │ ┌──────────┐ │
│  │Heartbeat │ │  │ │Heartbeat │ │  │ │Heartbeat │ │
│  │(5s loop) │ │  │ │(5s loop) │ │  │ │(5s loop) │ │
│  └──────────┘ │  │ └──────────┘ │  │ └──────────┘ │
└────────────────┘  └──────────────┘  └──────────────┘
```

## Lifecycle

### 1. Startup

When an API instance starts:

```
API Instance Startup
        │
        ├─── Load Config (APIID from env or hostname)
        │
        ├─── Connect to Database
        │
        ├─── Run Migrations
        │
        ├─── Register Instance
        │    └─── INSERT or UPDATE instances table
        │         SET last_seen = NOW()
        │
        └─── Start Heartbeat Goroutine
             └─── Every 5 seconds:
                  UPDATE instances
                  SET last_seen = NOW()
                  WHERE api_id = ?
```

### 2. Runtime

```
┌─────────────────────────────────────────────────┐
│              API Instance Running                │
│                                                  │
│  Main Goroutine          Heartbeat Goroutine    │
│  ┌──────────────┐        ┌──────────────┐      │
│  │              │        │              │      │
│  │  Handle HTTP │        │  Wait 5s     │      │
│  │  Requests    │        │              │      │
│  │              │        │  Update DB   │      │
│  │              │        │              │      │
│  │              │        │  (loop)      │      │
│  └──────────────┘        └──────────────┘      │
└─────────────────────────────────────────────────┘
```

### 3. Shutdown

```
Shutdown Signal (SIGTERM/SIGINT)
        │
        ├─── Cancel Context
        │    └─── Stops heartbeat goroutine
        │
        ├─── Delete Instance from DB
        │    DELETE FROM instances
        │    WHERE api_id = ?
        │
        └─── Exit
```

## Monitoring Active Instances

### Query for Active Instances

```sql
-- All instances with recent heartbeats (< 30 seconds old)
SELECT
    api_id,
    last_seen,
    EXTRACT(EPOCH FROM (NOW() - last_seen)) as seconds_since_heartbeat
FROM instances
WHERE last_seen > NOW() - INTERVAL '30 seconds'
ORDER BY last_seen DESC;
```

### Detecting Failed Instances

```sql
-- Instances that might have crashed (no heartbeat in > 1 minute)
SELECT
    api_id,
    last_seen,
    EXTRACT(EPOCH FROM (NOW() - last_seen)) as seconds_since_heartbeat
FROM instances
WHERE last_seen < NOW() - INTERVAL '1 minute'
ORDER BY last_seen ASC;
```

## Configuration

### Environment Variable

```bash
# Set custom API ID
export API_ID="production-api-01"
./api

# Or use hostname (default)
./api  # Uses result of os.Hostname()
```

### Docker Compose Example

```yaml
services:
  api-1:
    image: launchbay-api
    environment:
      - API_ID=api-1

  api-2:
    image: launchbay-api
    environment:
      - API_ID=api-2

  api-3:
    image: launchbay-api
    environment:
      - API_ID=api-3
```

## Use Cases

### 1. Health Monitoring

Monitor which instances are healthy and responding:

```go
instances, err := instanceRepo.GetAll(ctx)
for _, instance := range instances {
    if time.Since(instance.LastSeen) > 30*time.Second {
        log.Printf("WARNING: Instance %s may be unhealthy (last seen: %v)",
            instance.APIID, instance.LastSeen)
    }
}
```

### 2. Load Distribution

Understand how many API instances are currently serving traffic:

```go
activeInstances, err := instanceRepo.GetAll(ctx)
count := 0
for _, inst := range activeInstances {
    if time.Since(inst.LastSeen) < 30*time.Second {
        count++
    }
}
log.Printf("Currently %d active API instances", count)
```

### 3. Debugging Satellite Connections

When debugging which API instance a satellite is connected to, you can correlate satellite connection logs with instance IDs to understand the distribution.

### 4. Stale Instance Cleanup

Future enhancement: Automatically clean up stale instances:

```go
// Cleanup job (run periodically)
staleInstances, _ := instanceRepo.GetAll(ctx)
for _, inst := range staleInstances {
    if time.Since(inst.LastSeen) > 5*time.Minute {
        log.Printf("Cleaning up stale instance: %s", inst.APIID)
        instanceRepo.Delete(ctx, inst.APIID)
    }
}
```

## Implementation Files

- **`internal/config/config.go`**: Configuration with APIID field
- **`ent/schema/instance.go`**: Database schema definition
- **`internal/repository/instance.go`**: Repository for instance operations
- **`cmd/api/main.go`**: Registration, heartbeat, and cleanup logic
- **`test/e2e/instance_test.go`**: Test coverage

## Benefits

1. **Visibility**: Always know which API instances are running
2. **Debugging**: Easier to debug distributed systems issues
3. **Monitoring**: Foundation for health checks and alerting
4. **Scaling**: Understand load distribution across instances
5. **Operations**: Identify instances that crashed or became unresponsive
