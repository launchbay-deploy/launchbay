# Satellite-Instance Tracking

## Overview

The LaunchBay system now tracks which API instance each satellite is connected to. This provides visibility into satellite distribution across multiple API servers and enables better debugging and monitoring.

## Architecture

```
┌────────────────────────────────────────────────────────────────┐
│                        PostgreSQL Database                      │
│                                                                  │
│  ┌────────────┐                     ┌────────────────────┐    │
│  │ instances  │                     │     satellites     │    │
│  ├────────────┤                     ├────────────────────┤    │
│  │ id         │◄────────────────────┤ instance_id (FK)   │    │
│  │ api_id     │                     │ public_id          │    │
│  │ last_seen  │                     │ name               │    │
│  └────────────┘                     │ is_active          │    │
│                                     │ organization_id    │    │
│                                     └────────────────────┘    │
└──────────────────────────────────────────────────────────────────┘
                      ▲                          ▲
                      │                          │
        ┌─────────────┴──────────────────────────┴─────────────┐
        │                                                        │
        │                                                        │
┌───────▼────────┐                                ┌──────────────▼───────┐
│  API Instance  │                                │  Satellite (Client)  │
│      #1        │◄──────WebSocket Connection─────┤                      │
│  ID: server-01 │                                │  Name: satellite-01  │
│                │                                │  Targets: {...}      │
│  Connected:    │                                └──────────────────────┘
│  - satellite-01│
│  - satellite-03│
└────────────────┘
```

## How It Works

### 1. Satellite Connection

When a satellite connects via WebSocket to an API instance:

1. **WebSocket Upgrade**: Satellite establishes WebSocket connection
2. **Satellite Registration**: Satellite is created or retrieved from database
3. **Instance Association**: Satellite's `instance_id` is set to the current API instance's database ID
4. **Active Status**: Satellite's `is_active` flag is set to `true`

```go
// In SatelliteHandler.HandleWebSocket()
_, err = h.satelliteRepo.UpdateActiveStatusAndInstance(
    ctx,
    satellite.PublicID,
    true,              // isActive = true
    &h.instanceID,     // Set instance_id
    org.ID
)
```

### 2. Satellite Disconnection

When a satellite disconnects:

1. **Connection Cleanup**: WebSocket connection is closed
2. **Instance Disassociation**: Satellite's `instance_id` is cleared (set to NULL)
3. **Inactive Status**: Satellite's `is_active` flag is set to `false`

```go
// In SatelliteHandler defer cleanup
_, err := h.satelliteRepo.UpdateActiveStatusAndInstance(
    context.Background(),
    satellite.PublicID,
    false,   // isActive = false
    nil,     // Clear instance_id
    org.ID
)
```

### 3. Satellite Reconnection

When a satellite reconnects (potentially to a different API instance):

- The `instance_id` is automatically updated to the new instance
- This handles failover scenarios where satellites reconnect to a different API server

## Database Schema

### Satellites Table

| Field         | Type      | Description                                          |
|---------------|-----------|------------------------------------------------------|
| id            | int       | Internal auto-incrementing ID                        |
| public_id     | uuid      | Public UUID exposed in API                           |
| name          | string    | Satellite name                                           |
| is_active     | boolean   | Whether satellite is currently connected                 |
| instance_id   | int (FK)  | Foreign key to instances table (nullable)            |
| organization_id| int (FK) | Foreign key to organizations table                   |
| first_seen    | timestamp | When satellite first connected                           |
| last_seen     | timestamp | Last time satellite was seen                             |
| targets       | jsonb     | Target key-value pairs                               |

### Relationship

- **One-to-Many**: One instance can have many satellites
- **Optional**: A satellite may not be connected to any instance (when offline)
- **Foreign Key**: `satellites.instance_id` → `instances.id`

## Query Examples

### Find all satellites on a specific instance

```sql
SELECT a.name, a.public_id, a.is_active
FROM satellites a
WHERE a.instance_id = (
    SELECT id FROM instances WHERE api_id = 'api-server-01'
);
```

### Find which instance a satellite is connected to

```sql
SELECT
    a.name as satellite_name,
    i.api_id as instance_id,
    i.last_seen as instance_last_seen
FROM satellites a
LEFT JOIN instances i ON a.instance_id = i.id
WHERE a.public_id = 'satellite-uuid-here';
```

### Satellite distribution across instances

```sql
SELECT
    i.api_id,
    COUNT(a.id) as satellite_count
FROM instances i
LEFT JOIN satellites a ON a.instance_id = i.id AND a.is_active = true
GROUP BY i.id, i.api_id
ORDER BY satellite_count DESC;
```

### Find orphaned satellites (active but instance gone)

```sql
SELECT
    a.name,
    a.public_id,
    a.last_seen
FROM satellites a
WHERE a.is_active = true
  AND a.instance_id IS NOT NULL
  AND NOT EXISTS (
      SELECT 1 FROM instances i
      WHERE i.id = a.instance_id
  );
```

## Code Usage

### Repository Method

```go
// Update satellite active status and instance association
func (r *satelliteRepository) UpdateActiveStatusAndInstance(
    ctx context.Context,
    publicID uuid.UUID,
    isActive bool,
    instanceID *int,  // Pointer allows nil for clearing
    organizationID int
) (*ent.Satellite, error)
```

**Examples:**

```go
// Connect satellite to instance
instanceID := 123
satellite, err := satelliteRepo.UpdateActiveStatusAndInstance(
    ctx,
    satellitePublicID,
    true,        // Active
    &instanceID, // Set instance
    orgID
)

// Disconnect satellite from instance
satellite, err := satelliteRepo.UpdateActiveStatusAndInstance(
    ctx,
    satellitePublicID,
    false, // Inactive
    nil,   // Clear instance
    orgID
)
```

### Testing

The test suite covers all scenarios:

```bash
go test ./test/e2e -run TestSatelliteInstanceRelationship -v
```

Tests include:
- Satellite connected to instance
- Satellite moves between instances
- Satellite disconnects from instance
- Query satellites by instance

## Use Cases

### 1. Load Balancing Visibility

See how satellites are distributed across API instances:

```go
// For each instance, count connected satellites
instances, _ := instanceRepo.GetAll(ctx)
for _, inst := range instances {
    satellites, _ := client.Satellite.Query().
        Where(satellite.InstanceIDEQ(inst.ID)).
        Where(satellite.IsActiveEQ(true)).
        Count(ctx)
    log.Printf("Instance %s: %d satellites", inst.APIID, satellites)
}
```

### 2. Debugging Satellite Connectivity

When debugging why a satellite isn't receiving messages:

```sql
-- Check which instance the satellite is connected to
SELECT
    a.name,
    a.is_active,
    i.api_id as connected_to,
    i.last_seen as instance_last_heartbeat
FROM satellites a
LEFT JOIN instances i ON a.instance_id = i.id
WHERE a.name = 'problematic-satellite';
```

### 3. Instance Shutdown Coordination

Before shutting down an API instance, check if it has connected satellites:

```go
connectedSatellites, err := client.Satellite.Query().
    Where(satellite.InstanceIDEQ(instanceID)).
    Where(satellite.IsActiveEQ(true)).
    All(ctx)

if len(connectedSatellites) > 0 {
    log.Printf("Warning: %d satellites still connected", len(connectedSatellites))
    // Optionally notify satellites to reconnect elsewhere
}
```

### 4. Monitoring Dashboards

Build dashboards showing:
- Number of satellites per instance
- Satellite distribution over time
- Instance health correlated with satellite connections

## Migration Notes

When upgrading an existing system:

1. **Database Migration**: Run `go generate ./ent` to add the `instance_id` column
2. **Existing Satellites**: All existing satellites will have `instance_id = NULL`
3. **Auto-Update**: As satellites reconnect, their `instance_id` will be automatically set
4. **No Downtime**: The system gracefully handles NULL `instance_id`

## Implementation Files

- **`ent/schema/satellite.go`**: Added `instance_id` field and edge to Instance
- **`ent/schema/instance.go`**: Added edge to Satellite
- **`internal/repository/satellite.go`**: Added `UpdateActiveStatusAndInstance()` method
- **`internal/handler/satellite.go`**: Updated to set/clear instance on connect/disconnect
- **`cmd/api/main.go`**: Pass instance ID to satellite handler
- **`test/e2e/satellite_instance_test.go`**: Comprehensive test suite

## Future Enhancements

1. **Auto-reconnect to healthy instances**: If an instance becomes unhealthy, automatically disconnect satellites
2. **Load-based routing**: Direct new satellite connections to instances with fewer satellites
3. **Satellite migration**: Move satellites between instances without disconnection
4. **Metrics**: Expose Prometheus metrics for satellite distribution
5. **Alerts**: Alert when satellite distribution is unbalanced
