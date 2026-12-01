# API Instance Tracking

## Overview

The LaunchBay API now tracks all running instances in the database. This provides visibility into which API servers are currently running and when they were last seen.

## How It Works

### 1. Instance Registration

When an API server starts up:
1. It generates or reads an API ID from the environment variable `API_ID`
2. If `API_ID` is not set, it defaults to the machine's hostname
3. It registers itself in the `instances` table with the current timestamp
4. If an instance with the same API ID already exists, it updates the timestamp

### 2. Heartbeat

Every 5 seconds, the API server updates its `last_seen` timestamp in the database. This allows monitoring of which instances are actively running.

### 3. Cleanup

When an API server shuts down gracefully (e.g., receives SIGTERM or SIGINT), it removes its entry from the `instances` table.

## Configuration

Set the API ID via environment variable:

```bash
export API_ID="api-server-01"
./api
```

Or let it default to the hostname:

```bash
./api
# Will use hostname (e.g., "MacBook-Pro.local")
```

## Database Schema

The `instances` table contains:

| Field     | Type      | Description                                    |
|-----------|-----------|------------------------------------------------|
| id        | int       | Auto-incrementing primary key                  |
| api_id    | string    | Unique identifier for the API instance         |
| last_seen | timestamp | Last time this instance sent a heartbeat       |

## Use Cases

### 1. Monitoring Running Instances

Query the database to see all active API instances:

```sql
SELECT api_id, last_seen
FROM instances
ORDER BY last_seen DESC;
```

### 2. Detecting Stale Instances

Find instances that haven't sent a heartbeat in the last minute (potential crashes or network issues):

```sql
SELECT api_id, last_seen
FROM instances
WHERE last_seen < NOW() - INTERVAL '1 minute';
```

### 3. Load Distribution Visibility

See how many API instances are currently running:

```sql
SELECT COUNT(*) as active_instances
FROM instances
WHERE last_seen > NOW() - INTERVAL '1 minute';
```

## Implementation Details

### Files Changed

1. **`internal/config/config.go`**
   - Added `APIID` field with automatic hostname fallback

2. **`ent/schema/instance.go`**
   - New Ent schema for the instances table

3. **`internal/repository/instance.go`**
   - Repository for instance CRUD operations
   - `Register()`: Create or update instance
   - `UpdateHeartbeat()`: Update last_seen timestamp
   - `GetByAPIID()`: Retrieve specific instance
   - `GetAll()`: List all instances
   - `Delete()`: Remove instance (cleanup on shutdown)

4. **`cmd/api/main.go`**
   - Instance registration on startup
   - Heartbeat goroutine (5-second interval)
   - Cleanup on shutdown

## Future Enhancements

- Add HTTP endpoint to list all active instances
- Add metrics (CPU, memory, connection count) to instances
- Implement automatic cleanup of stale instances (e.g., > 1 minute old)
- Add instance version/build information
- Track when satellite connections are distributed across instances
