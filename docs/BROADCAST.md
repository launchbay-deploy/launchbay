# NATS Broadcast System for Agent Communication

## Overview

This system allows workers to send messages to agents via WebSocket connections, even when multiple API instances are running. The broadcast pattern ensures that all API instances receive the message, and each instance forwards it to any agents connected to it.

## Architecture

```
Worker → NATS (agent.broadcast) → All API Instances → Connected Agents
```

### Key Components

1. **Worker**: Publishes messages that need to be sent to agents
2. **NATS Broadcast Subject** (`agent.broadcast`): All API instances subscribe to this
3. **API Instances**: Each receives broadcast messages and forwards to locally connected agents
4. **Agents**: Connected via WebSocket to one of the API instances

## How It Works

### 1. Queue vs Broadcast

- **Queue Subscription** (`ConsumeQueue`): Uses NATS queue groups. Only ONE consumer receives each message. Used for work distribution (e.g., worker processing).

- **Broadcast Subscription** (`SubscribeBroadcast`): Regular NATS subscription without queue groups. ALL subscribers receive each message. Used for broadcasting to all API instances.

### 2. Sending Messages to Agents

From a worker or any component with NATS access:

```go
import "launchbay/internal/queue"

// Send to a specific agent (by agent public ID)
err := queue.PublishBroadcastToAgent(ctx, "agent-uuid-here", map[string]interface{}{
    "type": "deploy_job",
    "job_id": "job-123",
    "deploy_id": "deploy-456",
    // ... other fields
})

// Broadcast to ALL connected agents (empty agentID)
err := queue.PublishBroadcastToAgent(ctx, "", map[string]interface{}{
    "type": "ping",
})
```

### 3. Message Format

The broadcast message format is:

```json
{
  "agent_id": "uuid-or-empty",
  "message": {
    // The actual message to forward to the agent
    "type": "deploy_job",
    "job_id": "...",
    // ... other fields
  }
}
```

- If `agent_id` is specified: Only that specific agent receives the message
- If `agent_id` is empty: All connected agents receive the message

### 4. API Instance Behavior

Each API instance:
1. Subscribes to `agent.broadcast` subject on startup
2. Receives all broadcast messages
3. Checks if the target agent is connected to this instance
4. If yes, forwards the message via WebSocket
5. If no, silently ignores (another instance will handle it)

## Usage Examples

### Example 1: Worker sends deploy job to agent

```go
// In worker after processing a deploy
agentID := "uuid-of-target-agent"
message := map[string]interface{}{
    "type": "deploy_job",
    "job_id": jobID,
    "deploy_id": deployID,
    "targets": targets,
    "version": version,
    "oci_url": ociURL,
    "script": script,
}

if err := queue.PublishBroadcastToAgent(ctx, agentID, message); err != nil {
    log.Printf("Failed to send deploy job to agent: %v", err)
}
```

### Example 2: Broadcast ping to all agents

```go
// Health check: ping all agents
message := map[string]string{
    "type": "ping",
}

if err := queue.PublishBroadcastToAgent(ctx, "", message); err != nil {
    log.Printf("Failed to broadcast ping: %v", err)
}
```

## Scaling Considerations

- **Multiple Workers**: Workers can publish to the broadcast subject. All API instances receive the message.
- **Multiple API Instances**: Each API instance independently subscribes and handles messages for its connected agents.
- **Agent Reconnection**: If an agent reconnects to a different API instance, messages will be routed to the new instance.

## Future Enhancements

- Add message acknowledgment (agent confirms receipt)
- Add retry logic for failed message delivery
- Use NATS JetStream for persistent messages
- Add message expiration/TTL
