# Agent-Instance Tracking

## Overview

The LaunchBay system now tracks which API instance each agent is connected to. This provides visibility into agent distribution across multiple API servers and enables better debugging and monitoring.

## Architecture

```
┌────────────────────────────────────────────────────────────────┐
│                        PostgreSQL Database                      │
│                                                                  │
│  ┌────────────┐                     ┌────────────────────┐    │
│  │ instances  │                     │      agents        │    │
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
┌───────▼────────┐                                ┌──────────────▼───┐
│  API Instance  │                                │  Agent (Client)  │
│      #1        │◄──────WebSocket Connection─────┤                  │
│  ID: server-01 │                                │  Name: agent-01  │
│                │                                │  Targets: {...}  │
│  Connected:    │                                └──────────────────┘
│  - agent-01    │
│  - agent-03    │
└────────────────┘
```

## How It Works

### 1. Agent Connection

When an agent connects via WebSocket to an API instance:

1. **WebSocket Upgrade**: Agent establishes WebSocket connection
2. **Agent Registration**: Agent is created or retrieved from database
3. **Instance Association**: Agent's `instance_id` is set to the current API instance's database ID
4. **Active Status**: Agent's `is_active` flag is set to `true`

```go
// In AgentHandler.HandleWebSocket()
_, err = h.agentRepo.UpdateActiveStatusAndInstance(
    ctx,
    agent.PublicID,
    true,              // isActive = true
    &h.instanceID,     // Set instance_id
    org.ID
)
```

### 2. Agent Disconnection

When an agent disconnects:

1. **Connection Cleanup**: WebSocket connection is closed
2. **Instance Disassociation**: Agent's `instance_id` is cleared (set to NULL)
3. **Inactive Status**: Agent's `is_active` flag is set to `false`

```go
// In AgentHandler defer cleanup
_, err := h.agentRepo.UpdateActiveStatusAndInstance(
    context.Background(),
    agent.PublicID,
    false,   // isActive = false
    nil,     // Clear instance_id
    org.ID
)
```

### 3. Agent Reconnection

When an agent reconnects (potentially to a different API instance):

- The `instance_id` is automatically updated to the new instance
- This handles failover scenarios where agents reconnect to a different API server

## Database Schema

### Agents Table

| Field         | Type      | Description                                          |
|---------------|-----------|------------------------------------------------------|
| id            | int       | Internal auto-incrementing ID                        |
| public_id     | uuid      | Public UUID exposed in API                           |
| name          | string    | Agent name                                           |
| is_active     | boolean   | Whether agent is currently connected                 |
| instance_id   | int (FK)  | Foreign key to instances table (nullable)            |
| organization_id| int (FK) | Foreign key to organizations table                   |
| first_seen    | timestamp | When agent first connected                           |
| last_seen     | timestamp | Last time agent was seen                             |
| targets       | jsonb     | Target key-value pairs                               |

### Relationship

- **One-to-Many**: One instance can have many agents
- **Optional**: An agent may not be connected to any instance (when offline)
- **Foreign Key**: `agents.instance_id` → `instances.id`

## Query Examples

### Find all agents on a specific instance

```sql
SELECT a.name, a.public_id, a.is_active
FROM satellites a
WHERE a.instance_id = (
    SELECT id FROM instances WHERE api_id = 'api-server-01'
);
```

### Find which instance an agent is connected to

```sql
SELECT
    a.name as agent_name,
    i.api_id as instance_id,
    i.last_seen as instance_last_seen
FROM satellites a
LEFT JOIN instances i ON a.instance_id = i.id
WHERE a.public_id = 'agent-uuid-here';
```

### Agent distribution across instances

```sql
SELECT
    i.api_id,
    COUNT(a.id) as agent_count
FROM instances i
LEFT JOIN satellites a ON a.instance_id = i.id AND a.is_active = true
GROUP BY i.id, i.api_id
ORDER BY agent_count DESC;
```

### Find orphaned agents (active but instance gone)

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
// Update agent active status and instance association
func (r *agentRepository) UpdateActiveStatusAndInstance(
    ctx context.Context,
    publicID uuid.UUID,
    isActive bool,
    instanceID *int,  // Pointer allows nil for clearing
    organizationID int
) (*ent.Agent, error)
```

**Examples:**

```go
// Connect agent to instance
instanceID := 123
agent, err := agentRepo.UpdateActiveStatusAndInstance(
    ctx,
    agentPublicID,
    true,        // Active
    &instanceID, // Set instance
    orgID
)

// Disconnect agent from instance
agent, err := agentRepo.UpdateActiveStatusAndInstance(
    ctx,
    agentPublicID,
    false, // Inactive
    nil,   // Clear instance
    orgID
)
```

### Testing

The test suite covers all scenarios:

```bash
go test ./test/e2e -run TestAgentInstanceRelationship -v
```

Tests include:
- Agent connected to instance
- Agent moves between instances
- Agent disconnects from instance
- Query agents by instance

## Use Cases

### 1. Load Balancing Visibility

See how agents are distributed across API instances:

```go
// For each instance, count connected agents
instances, _ := instanceRepo.GetAll(ctx)
for _, inst := range instances {
    agents, _ := client.Agent.Query().
        Where(agent.InstanceIDEQ(inst.ID)).
        Where(agent.IsActiveEQ(true)).
        Count(ctx)
    log.Printf("Instance %s: %d agents", inst.APIID, agents)
}
```

### 2. Debugging Agent Connectivity

When debugging why an agent isn't receiving messages:

```sql
-- Check which instance the agent is connected to
SELECT
    a.name,
    a.is_active,
    i.api_id as connected_to,
    i.last_seen as instance_last_heartbeat
FROM satellites a
LEFT JOIN instances i ON a.instance_id = i.id
WHERE a.name = 'problematic-agent';
```

### 3. Instance Shutdown Coordination

Before shutting down an API instance, check if it has connected agents:

```go
connectedAgents, err := client.Agent.Query().
    Where(agent.InstanceIDEQ(instanceID)).
    Where(agent.IsActiveEQ(true)).
    All(ctx)

if len(connectedAgents) > 0 {
    log.Printf("Warning: %d agents still connected", len(connectedAgents))
    // Optionally notify agents to reconnect elsewhere
}
```

### 4. Monitoring Dashboards

Build dashboards showing:
- Number of agents per instance
- Agent distribution over time
- Instance health correlated with agent connections

## Migration Notes

When upgrading an existing system:

1. **Database Migration**: Run `go generate ./ent` to add the `instance_id` column
2. **Existing Agents**: All existing agents will have `instance_id = NULL`
3. **Auto-Update**: As agents reconnect, their `instance_id` will be automatically set
4. **No Downtime**: The system gracefully handles NULL `instance_id`

## Implementation Files

- **`ent/schema/satellite.go`**: Added `instance_id` field and edge to Instance
- **`ent/schema/instance.go`**: Added edge to Agent
- **`internal/repository/satellite.go`**: Added `UpdateActiveStatusAndInstance()` method
- **`internal/handler/satellite.go`**: Updated to set/clear instance on connect/disconnect
- **`cmd/api/main.go`**: Pass instance ID to agent handler
- **`test/e2e/agent_instance_test.go`**: Comprehensive test suite

## Future Enhancements

1. **Auto-reconnect to healthy instances**: If an instance becomes unhealthy, automatically disconnect agents
2. **Load-based routing**: Direct new agent connections to instances with fewer agents
3. **Agent migration**: Move agents between instances without disconnection
4. **Metrics**: Expose Prometheus metrics for agent distribution
5. **Alerts**: Alert when agent distribution is unbalanced
