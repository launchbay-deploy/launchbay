# Deploy Logging System

The deploy logging system provides an efficient way to store and retrieve deployment logs with automatic chunking into 64KB blocks.

## Overview

The system consists of three main components:

1. **`deploy_logs` table**: Stores 64KB chunks of log data
2. **`log_lines` table**: Temporary buffer for individual log lines
3. **`DeployLogger` service**: High-level API that manages the complexity

## Database Schema

### DeployLog Table
- `id`: Internal auto-increment ID
- `public_id`: UUID for public API access
- `deploy_id`: Foreign key to the deploy
- `chunk_sequence`: Sequence number for ordering chunks (0-indexed)
- `log_data`: Text field containing up to 64KB of log data, one `[timestamp] line` entry after another. This is what the deploy-log websocket streams.
- `step_runs`: JSON list of `{step_id, bytes}` runs saying which step wrote each consecutive range of `log_data` (no `step_id` means the deploy itself). Empty on chunks written before steps were recorded; those belong to the deploy.
- `created_at`: Timestamp

### LogLine Table
- `id`: Internal auto-increment ID
- `deploy_id`: Foreign key to the deploy
- `deploy_step_id`: The step that wrote the line, or null for output that belongs to the deploy itself
- `line`: Text field containing a single log line
- `created_at`: Timestamp

## How It Works

1. **Writing Logs**: When you write log lines, they are stored in the `log_lines` table
2. **Automatic Flushing**: When buffered lines reach 90% of 64KB (~58KB), they are automatically flushed to the `deploy_logs` table
3. **Chunking**: If flushing produces more than 64KB of data, it's automatically split into multiple chunks
4. **Manual Flushing**: You should call `Flush()` when a deploy completes to ensure all logs are persisted
5. **Step attribution**: `SetStep(stepID)` attributes every line the logger writes from then on to that step. The execute-step worker sets it once the step is loaded; the satellite handler sets it from the satellite job's step.
6. **Compaction is atomic**: a flush writes its chunks and deletes the lines they hold in one transaction.
7. **Reading Logs**: Logs can be retrieved as a single string or streamed chunk-by-chunk for memory efficiency. Over REST, `GET /api/v1/organizations/{org_id}/application-groups/{app_group_id}/applications/{application_id}/deploys/{deploy_id}/logs` returns the lines with their step and timestamp, optionally filtered by `step_id` and limited by `tail` (default 1000, max 10000). It reads chunks and buffered lines from one snapshot, so a running deploy's output so far comes back with nothing twice and nothing missing. The reading logic is `service.DeployLogService`.

## Usage

### Basic Usage

```go
import (
    "context"
    "launchbay/ent"
    "launchbay/internal/service"
)

func deploymentExample(client *ent.Client, deployID int) {
    ctx := context.Background()

    // Create a logger for the deploy
    logger := service.NewDeployLogger(client, deployID)

    // Write individual log lines
    logger.WriteLine(ctx, "Starting deployment...")
    logger.WriteLine(ctx, "Pulling Docker image...")

    // Write multiple lines at once (more efficient)
    logger.WriteLines(ctx, []string{
        "Container started successfully",
        "Running health checks...",
        "Health checks passed",
    })

    // Flush when deployment completes
    logger.Flush(ctx)
}
```

### Creating a Logger by Public ID

```go
func exampleWithPublicID(client *ent.Client, deployPublicID uuid.UUID) error {
    ctx := context.Background()

    logger, err := service.NewDeployLoggerByPublicID(ctx, client, deployPublicID)
    if err != nil {
        return err
    }

    logger.WriteLine(ctx, "Deployment started")
    // ...
    return logger.Flush(ctx)
}
```

### Retrieving Logs

#### Get All Logs as a String

```go
func getLogs(logger *service.DeployLogger) (string, error) {
    ctx := context.Background()

    // Retrieves all logs (both flushed and unflushed)
    allLogs, err := logger.GetLogs(ctx)
    if err != nil {
        return "", err
    }

    return allLogs, nil
}
```

#### Stream Logs for Large Deployments

```go
func streamLogs(logger *service.DeployLogger, writer io.Writer) error {
    ctx := context.Background()

    // Stream logs chunk by chunk to avoid loading everything into memory
    return logger.GetLogsStream(ctx, func(chunk string) error {
        _, err := writer.Write([]byte(chunk))
        return err
    })
}
```

## Performance Considerations

### Automatic Flushing

The logger automatically flushes when buffered data reaches 90% of 64KB (~58KB). This:
- Prevents chunks from exceeding 64KB due to a single large line
- Reduces database write overhead by batching writes
- Ensures logs are persisted regularly

### Batch Writes

Use `WriteLines()` instead of multiple `WriteLine()` calls for better performance:

```go
// Good - single database transaction
logger.WriteLines(ctx, []string{
    "Line 1",
    "Line 2",
    "Line 3",
})

// Less efficient - three database transactions
logger.WriteLine(ctx, "Line 1")
logger.WriteLine(ctx, "Line 2")
logger.WriteLine(ctx, "Line 3")
```

### Streaming for Large Logs

For deployments with large log files, use `GetLogsStream()` to avoid loading everything into memory:

```go
// For large logs - streams chunk by chunk
logger.GetLogsStream(ctx, func(chunk string) error {
    // Process chunk
    return nil
})

// For small logs - loads everything into memory
allLogs, _ := logger.GetLogs(ctx)
```

## Thread Safety

The `DeployLogger` uses a mutex internally to ensure thread-safe writes. Multiple goroutines can safely write to the same logger:

```go
logger := service.NewDeployLogger(client, deployID)

// Safe to call from multiple goroutines
go logger.WriteLine(ctx, "Log from goroutine 1")
go logger.WriteLine(ctx, "Log from goroutine 2")
```

## Best Practices

1. **Always Flush on Completion**: Call `Flush()` when a deployment completes to ensure all logs are persisted

```go
defer logger.Flush(ctx)
```

2. **Use Batch Writes**: When writing multiple lines, use `WriteLines()` for better performance

3. **Stream Large Logs**: Use `GetLogsStream()` when retrieving logs for deployments with large outputs

4. **Handle Errors**: Always check and handle errors from logging operations

```go
if err := logger.WriteLine(ctx, "Log line"); err != nil {
    // Handle error - maybe log to application logger
    log.Printf("Failed to write deploy log: %v", err)
}
```

5. **One Logger Per Deploy**: Create a single `DeployLogger` instance per deploy and reuse it throughout the deployment process

## Example: Integration with Deploy Execution

```go
type DeployExecutor struct {
    client *ent.Client
    logger *service.DeployLogger
}

func (e *DeployExecutor) Execute(ctx context.Context, deployID int) error {
    // Create logger at the start
    e.logger = service.NewDeployLogger(e.client, deployID)
    defer e.logger.Flush(ctx)

    // Log throughout the deployment
    e.logger.WriteLine(ctx, "Starting deployment execution")

    if err := e.runPreHooks(ctx); err != nil {
        e.logger.WriteLine(ctx, fmt.Sprintf("Pre-hooks failed: %v", err))
        return err
    }

    if err := e.runDeployment(ctx); err != nil {
        e.logger.WriteLine(ctx, fmt.Sprintf("Deployment failed: %v", err))
        return err
    }

    if err := e.runPostHooks(ctx); err != nil {
        e.logger.WriteLine(ctx, fmt.Sprintf("Post-hooks failed: %v", err))
        return err
    }

    e.logger.WriteLine(ctx, "Deployment completed successfully")
    return nil
}

func (e *DeployExecutor) runStep(ctx context.Context, step string, output string) {
    // Log step execution
    e.logger.WriteLines(ctx, []string{
        fmt.Sprintf("Executing step: %s", step),
        output,
    })
}
```

## Database Migrations

When deploying this feature, ensure you run the Ent migrations to create the new tables:

```bash
# Generate Ent code
go generate ./ent

# Create migration (if using Atlas/automatic migrations)
# The tables will be created automatically when the application starts
# if you're using Ent's automatic migration feature
```

## Monitoring and Maintenance

### Check Log Storage Size

```sql
-- Check total storage used by deploy logs
SELECT
    deploy_id,
    COUNT(*) as chunk_count,
    SUM(LENGTH(log_data)) as total_bytes,
    SUM(LENGTH(log_data)) / 1024 / 1024 as total_mb
FROM deploy_logs
GROUP BY deploy_id
ORDER BY total_bytes DESC;
```

### Clean Up Old Logs

Consider implementing a cleanup job for old deployments:

```go
func CleanupOldDeployLogs(ctx context.Context, client *ent.Client, olderThan time.Time) error {
    // Delete log lines for old deploys
    _, err := client.LogLine.Delete().
        Where(logline.CreatedAtLT(olderThan)).
        Exec(ctx)
    if err != nil {
        return err
    }

    // Delete deploy log chunks for old deploys
    _, err = client.DeployLog.Delete().
        Where(deploylog.CreatedAtLT(olderThan)).
        Exec(ctx)

    return err
}
```

## Troubleshooting

### Logs Not Appearing

1. Check if `Flush()` was called - unflushed logs remain in `log_lines` table
2. Verify the deploy ID is correct
3. Check for errors returned from write operations

### Performance Issues

1. Use `WriteLines()` instead of multiple `WriteLine()` calls
2. Check if auto-flush threshold needs adjustment (default 90% of 64KB)
3. Consider increasing database connection pool size for high-throughput scenarios

### Memory Issues

1. Use `GetLogsStream()` instead of `GetLogs()` for large deployments
2. Ensure `Flush()` is being called to move data from `log_lines` to `deploy_logs`
