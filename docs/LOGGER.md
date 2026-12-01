# Logger Package

Shared structured logging package for all LaunchBay services (API, Worker, Satellite).

## Features

- **Structured logging** using Go's standard `log/slog`
- **JSON or Text format** configurable via environment
- **Service identification** - automatically tags logs with service name
- **Multiple log levels** - debug, info, warn, error
- **Centralized configuration** - single initialization point

## Usage

### 1. Initialize in main()

```go
import (
    "launchbay/internal/buildinfo"
    "launchbay/internal/config"
    "launchbay/internal/logger"
)

func main() {
    // Load config
    cfg, err := config.Load()
    if err != nil {
        logger.Error("failed to load configuration", "error", err)
        panic(err)
    }

    // Initialize logger
    logger.Initialize(logger.Config{
        Level:   cfg.LogLevel,   // "debug", "info", "warn", "error"
        Format:  cfg.LogFormat,  // "json" or "text"
        Service: "api",          // or "worker", "satellite", etc.
    })

    logger.Info("Service starting", "version", buildinfo.Version(cfg.APIVersion))
}
```

### 2. Use throughout your application

```go
import "launchbay/internal/logger"

// Simple logging
logger.Info("Server started", "address", ":8080")
logger.Error("Failed to connect", "error", err)
logger.Debug("Processing request", "request_id", reqID)
logger.Warn("Rate limit approaching", "current", 95, "max", 100)

// With additional context
log := logger.With("user_id", userID, "org_id", orgID)
log.Info("User action", "action", "login")

// Context-aware logging
log := logger.WithContext(ctx)
log.Info("Processing deploy", "deploy_id", deployID)
```

## Configuration

Configure via environment variables:

```bash
# Log level (debug, info, warn, error)
export LOG_LEVEL=info

# Log format (json, text)
export LOG_FORMAT=json
```

### Development vs Production

**Development** (human-readable):
```bash
export LOG_LEVEL=debug
export LOG_FORMAT=text
```

**Production** (machine-parseable):
```bash
export LOG_LEVEL=info
export LOG_FORMAT=json
```

## Log Levels

- **debug** - Detailed debugging information (not shown in production)
- **info** - General informational messages
- **warn** - Warning messages for potentially harmful situations
- **error** - Error messages for serious problems

## Structured Logging

Always use key-value pairs for context:

```go
// Good ✅
logger.Info("Deploy created",
    "deploy_id", dep.ID,
    "version", ver.Version,
    "targets", targets,
)

// Bad ❌
logger.Info(fmt.Sprintf("Deploy %s created for version %s", dep.ID, ver.Version))
```

Benefits:
- **Searchable** - Easy to query logs by specific fields
- **Parseable** - JSON format works with log aggregation tools
- **Consistent** - Structured format across all services

## Examples

### API Service
```go
logger.Initialize(logger.Config{
    Level:   "info",
    Format:  "json",
    Service: "api",
})

logger.Info("API instance registered", "instance_id", cfg.APIID)
logger.Debug("Registered route", "method", "GET", "route", "/api/deploys")
```

### Worker Service
```go
logger.Initialize(logger.Config{
    Level:   "info",
    Format:  "json",
    Service: "worker",
})

logger.Info("Processing deploy message", "deploy_id", deployID)
logger.Error("Deploy failed", "error", err, "deploy_id", deployID)
```

### Satellite Service
```go
logger.Initialize(logger.Config{
    Level:   "debug",
    Format:  "text",
    Service: "satellite",
})

logger.Info("Satellite connected", "satellite_id", satelliteID)
logger.Debug("Heartbeat sent", "satellite_id", satelliteID)
```

## Output Examples

### JSON Format (Production)
```json
{"time":"2025-01-15T10:30:00Z","level":"INFO","msg":"Deploy created","service":"api","deploy_id":"550e8400-e29b-41d4-a716-446655440000","version":"1.0.0"}
{"time":"2025-01-15T10:30:01Z","level":"ERROR","msg":"Database error","service":"api","error":"connection timeout"}
```

### Text Format (Development)
```
2025-01-15T10:30:00Z INFO Deploy created service=api deploy_id=550e8400-e29b-41d4-a716-446655440000 version=1.0.0
2025-01-15T10:30:01Z ERROR Database error service=api error="connection timeout"
```
