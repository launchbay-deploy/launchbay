package deploy_logger

import (
	"context"
	"fmt"
	"launchbay/ent"
	"launchbay/ent/enttest"
	"launchbay/internal/repository"
	"testing"

	"github.com/google/uuid"
	_ "github.com/mattn/go-sqlite3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func setupTestLogger(t *testing.T) (*ent.Client, *ent.Deploy, *DeployLogger) {
	// Create an in-memory SQLite database for testing
	client := enttest.Open(t, "sqlite3", "file:ent?mode=memory&cache=shared&_fk=1")

	ctx := context.Background()

	// Create a test deploy
	deploy, err := client.Deploy.Create().
		SetStatus("running").
		SetTargets(map[string]string{"env": "test"}).
		Save(ctx)
	require.NoError(t, err)

	// Create repositories
	deployRepo := repository.NewDeployRepository(client)
	deployLogRepo := repository.NewDeployLogRepository(client)
	logLineRepo := repository.NewLogLineRepository(client)

	// Create logger (pass nil for publishFunc in tests)
	logger := NewDeployLogger(deploy.ID, deploy.PublicID, deployRepo, deployLogRepo, logLineRepo, nil)

	return client, deploy, logger
}

func TestDeployLogger_WriteLine(t *testing.T) {
	client, _, logger := setupTestLogger(t)
	defer client.Close()

	ctx := context.Background()

	// Write a single line
	err := logger.WriteLine(ctx, "This is a test log line")
	require.NoError(t, err)

	// Verify the line was written
	lines, err := client.LogLine.Query().All(ctx)
	require.NoError(t, err)
	assert.Len(t, lines, 1)
	assert.Equal(t, "This is a test log line\n", lines[0].Line)
}

func TestDeployLogger_WriteLines(t *testing.T) {
	client, _, logger := setupTestLogger(t)
	defer client.Close()

	ctx := context.Background()

	// Write multiple lines
	lines := []string{
		"Line 1",
		"Line 2",
		"Line 3",
	}
	err := logger.WriteLines(ctx, lines)
	require.NoError(t, err)

	// Verify the lines were written
	logLines, err := client.LogLine.Query().All(ctx)
	require.NoError(t, err)
	assert.Len(t, logLines, 3)
}

func TestDeployLogger_Flush(t *testing.T) {
	client, _, logger := setupTestLogger(t)
	defer client.Close()

	ctx := context.Background()

	// Write some lines
	err := logger.WriteLines(ctx, []string{
		"Line 1",
		"Line 2",
		"Line 3",
	})
	require.NoError(t, err)

	// Verify lines exist before flush
	logLines, err := client.LogLine.Query().All(ctx)
	require.NoError(t, err)
	assert.Len(t, logLines, 3)

	// Flush the logs
	err = logger.Flush(ctx)
	require.NoError(t, err)

	// Verify lines were moved to chunks
	logLines, err = client.LogLine.Query().All(ctx)
	require.NoError(t, err)
	assert.Len(t, logLines, 0, "Log lines should be deleted after flush")

	chunks, err := client.DeployLog.Query().All(ctx)
	require.NoError(t, err)
	assert.Len(t, chunks, 1, "Should have one chunk")
	assert.Equal(t, 0, chunks[0].ChunkSequence)

	// Verify each line has a timestamp prefix in RFC3339 format
	// Format: [2006-01-02T15:04:05Z07:00] Line content
	logData := chunks[0].LogData
	assert.Contains(t, logData, "] Line 1\n", "Should contain Line 1 with timestamp")
	assert.Contains(t, logData, "] Line 2\n", "Should contain Line 2 with timestamp")
	assert.Contains(t, logData, "] Line 3\n", "Should contain Line 3 with timestamp")
	assert.Contains(t, logData, "[", "Should have timestamp brackets")
}

func TestDeployLogger_AutoFlush(t *testing.T) {
	client, _, logger := setupTestLogger(t)
	defer client.Close()

	ctx := context.Background()

	// Write enough data to trigger auto-flush (> 90% of 64KB)
	largeLog := make([]byte, 60*1024) // 60KB
	for i := range largeLog {
		largeLog[i] = 'A'
	}

	err := logger.WriteLine(ctx, string(largeLog))
	require.NoError(t, err)

	// Verify auto-flush happened
	logLines, err := client.LogLine.Query().All(ctx)
	require.NoError(t, err)
	assert.Len(t, logLines, 0, "Should have auto-flushed")

	chunks, err := client.DeployLog.Query().All(ctx)
	require.NoError(t, err)
	assert.Len(t, chunks, 1, "Should have one chunk from auto-flush")
}

func TestDeployLogger_MultipleChunks(t *testing.T) {
	client, _, logger := setupTestLogger(t)
	defer client.Close()

	ctx := context.Background()

	// Create two lines that together exceed 64KB to force multiple chunks
	largeLog1 := make([]byte, 64*1024)
	for i := range largeLog1 {
		largeLog1[i] = 'A'
	}
	largeLog2 := make([]byte, 64*1024)
	for i := range largeLog2 {
		largeLog2[i] = 'B'
	}

	err := logger.WriteLines(ctx, []string{string(largeLog1), string(largeLog2)})
	require.NoError(t, err)

	// Flush explicitly
	err = logger.Flush(ctx)
	require.NoError(t, err)

	// Verify we have multiple chunks
	chunks, err := client.DeployLog.Query().Order(ent.Asc("chunk_sequence")).All(ctx)
	require.NoError(t, err)
	assert.Equal(t, 2, len(chunks), "Should have two chunks for 128KB data")

	// Verify chunks are in sequence
	for i, chunk := range chunks {
		assert.Equal(t, i, chunk.ChunkSequence)
	}

	// Verify total size (including timestamps, approximately 30 bytes each)
	totalSize := 0
	for _, chunk := range chunks {
		totalSize += len(chunk.LogData)
	}
	// Expected: 2 * 64KB + 2 newlines + 2 timestamps (~30 bytes each) = ~128KB + 62 bytes
	assert.Greater(t, totalSize, 2*64*1024, "Total size should be larger than 128KB due to timestamps")
	assert.Less(t, totalSize, 2*64*1024+100, "Total size should not be much larger than 128KB")
}

func TestDeployLogger_GetLogs(t *testing.T) {
	client, _, logger := setupTestLogger(t)
	defer client.Close()

	ctx := context.Background()

	// Write and flush some logs
	lines := []string{
		"First log line",
		"Second log line",
		"Third log line",
	}
	err := logger.WriteLines(ctx, lines)
	require.NoError(t, err)

	err = logger.Flush(ctx)
	require.NoError(t, err)

	// Write more logs without flushing
	err = logger.WriteLine(ctx, "Fourth log line")
	require.NoError(t, err)

	// Get all logs (should include both flushed and unflushed)
	allLogs, err := logger.GetLogs(ctx)
	require.NoError(t, err)

	// Verify each line is present with timestamp
	assert.Contains(t, allLogs, "] First log line\n", "Should contain first line with timestamp")
	assert.Contains(t, allLogs, "] Second log line\n", "Should contain second line with timestamp")
	assert.Contains(t, allLogs, "] Third log line\n", "Should contain third line with timestamp")
	assert.Contains(t, allLogs, "] Fourth log line\n", "Should contain fourth line with timestamp")
	assert.Contains(t, allLogs, "[", "Should have timestamp brackets")
}

func TestDeployLogger_GetLogsStream(t *testing.T) {
	client, _, logger := setupTestLogger(t)
	defer client.Close()

	ctx := context.Background()

	// Write and flush some logs
	err := logger.WriteLines(ctx, []string{
		"Chunk 1 Line 1",
		"Chunk 1 Line 2",
	})
	require.NoError(t, err)
	err = logger.Flush(ctx)
	require.NoError(t, err)

	// Write more and flush again
	err = logger.WriteLines(ctx, []string{
		"Chunk 2 Line 1",
		"Chunk 2 Line 2",
	})
	require.NoError(t, err)
	err = logger.Flush(ctx)
	require.NoError(t, err)

	// Stream the logs
	var result string
	err = logger.GetLogsStream(ctx, func(chunk string) error {
		result += chunk
		return nil
	})
	require.NoError(t, err)

	// Verify each line is present with timestamp
	assert.Contains(t, result, "] Chunk 1 Line 1\n", "Should contain Chunk 1 Line 1 with timestamp")
	assert.Contains(t, result, "] Chunk 1 Line 2\n", "Should contain Chunk 1 Line 2 with timestamp")
	assert.Contains(t, result, "] Chunk 2 Line 1\n", "Should contain Chunk 2 Line 1 with timestamp")
	assert.Contains(t, result, "] Chunk 2 Line 2\n", "Should contain Chunk 2 Line 2 with timestamp")
	assert.Contains(t, result, "[", "Should have timestamp brackets")
}

func TestDeployLogger_NewByPublicID(t *testing.T) {
	client := enttest.Open(t, "sqlite3", "file:ent?mode=memory&cache=shared&_fk=1")
	defer client.Close()

	ctx := context.Background()

	deploy, err := client.Deploy.Create().
		SetStatus("running").
		SetTargets(map[string]string{"env": "test"}).
		Save(ctx)
	require.NoError(t, err)

	// Create repositories
	deployRepo := repository.NewDeployRepository(client)
	deployLogRepo := repository.NewDeployLogRepository(client)
	logLineRepo := repository.NewLogLineRepository(client)

	// Create logger using public ID
	logger, err := NewDeployLoggerByPublicID(ctx, deploy.PublicID, deployRepo, deployLogRepo, logLineRepo, nil)
	require.NoError(t, err)
	assert.NotNil(t, logger)
	assert.Equal(t, deploy.ID, logger.deployID)

	// Verify it works
	err = logger.WriteLine(ctx, "Test line")
	require.NoError(t, err)

	logs, err := logger.GetLogs(ctx)
	require.NoError(t, err)
	assert.Contains(t, logs, "] Test line\n", "Should contain test line with timestamp")
	assert.Contains(t, logs, "[", "Should have timestamp brackets")
}

// Example usage demonstration
func ExampleDeployLogger() {
	// This example shows how to use the DeployLogger in your code

	// Assume you have repositories and a deploy ID
	var deployRepo repository.DeployRepository
	var deployLogRepo repository.DeployLogRepository
	var logLineRepo repository.LogLineRepository
	var deployID int
	var deployPublicID uuid.UUID
	ctx := context.Background()

	// Create a logger for the deploy
	logger := NewDeployLogger(deployID, deployPublicID, deployRepo, deployLogRepo, logLineRepo, nil)

	// Write individual log lines
	_ = logger.WriteLine(ctx, "Starting deployment...")
	_ = logger.WriteLine(ctx, "Pulling Docker image...")
	_ = logger.WriteLine(ctx, "Starting container...")

	// Or write multiple lines at once
	_ = logger.WriteLines(ctx, []string{
		"Container started successfully",
		"Running health checks...",
		"Health checks passed",
	})

	// Logs are automatically flushed when they reach ~58KB
	// But you should explicitly flush when the deploy completes
	_ = logger.Flush(ctx)

	// Retrieve all logs
	allLogs, _ := logger.GetLogs(ctx)
	fmt.Println(allLogs)

	// Or stream logs for large deployments
	_ = logger.GetLogsStream(ctx, func(chunk string) error {
		fmt.Print(chunk)
		return nil
	})
}
