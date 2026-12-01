package deploy_logger

import (
	"context"
	"encoding/json"
	"fmt"
	"launchbay/ent"
	"launchbay/internal/logchunk"
	"launchbay/internal/repository"
	"strings"
	"sync"

	"github.com/google/uuid"
)

const (
	// MaxChunkSize is the maximum size of a log chunk in bytes (64KB)
	MaxChunkSize = 64 * 1024
	// FlushThreshold is the percentage of MaxChunkSize at which we flush (90% = ~58KB)
	FlushThreshold = 0.9
)

// PublishFunc is a function type for publishing messages to NATS
type PublishFunc func(subject string, data []byte) error

// DeployLogger provides a simple interface for writing deploy logs
// It handles the complexity of buffering lines and chunking them into 64KB blocks
type DeployLogger struct {
	deployID       int
	deployPublicID uuid.UUID
	deployRepo     repository.DeployRepository
	deployLogRepo  repository.DeployLogRepository
	logLineRepo    repository.LogLineRepository
	publishFunc    PublishFunc // Optional function for publishing log updates to NATS
	stepID         *int        // Internal ID of the step now writing, nil for the deploy itself
	mu             sync.Mutex
}

// SetStep attributes every line written from now on to the step with this
// internal ID. Until it is called, lines belong to the deploy itself.
func (dl *DeployLogger) SetStep(stepID int) {
	dl.mu.Lock()
	defer dl.mu.Unlock()
	dl.stepID = &stepID
}

// NewDeployLogger creates a new deploy logger instance for a specific deploy
func NewDeployLogger(deployID int, deployPublicID uuid.UUID, deployRepo repository.DeployRepository, deployLogRepo repository.DeployLogRepository, logLineRepo repository.LogLineRepository, publishFunc PublishFunc) *DeployLogger {
	return &DeployLogger{
		deployID:       deployID,
		deployPublicID: deployPublicID,
		deployRepo:     deployRepo,
		deployLogRepo:  deployLogRepo,
		logLineRepo:    logLineRepo,
		publishFunc:    publishFunc,
	}
}

// NewDeployLoggerByPublicID creates a new deploy logger using the deploy's public ID
func NewDeployLoggerByPublicID(ctx context.Context, deployPublicID uuid.UUID, deployRepo repository.DeployRepository, deployLogRepo repository.DeployLogRepository, logLineRepo repository.LogLineRepository, publishFunc PublishFunc) (*DeployLogger, error) {
	d, err := deployRepo.GetByPublicIDOnly(ctx, deployPublicID)
	if err != nil {
		return nil, fmt.Errorf("failed to find deploy: %w", err)
	}

	return &DeployLogger{
		deployID:       d.ID,
		deployPublicID: d.PublicID,
		deployRepo:     deployRepo,
		deployLogRepo:  deployLogRepo,
		logLineRepo:    logLineRepo,
		publishFunc:    publishFunc,
	}, nil
}

// WriteLine writes a single line to the deploy log
// The line will be buffered and automatically flushed when the buffer reaches the threshold
func (dl *DeployLogger) WriteLine(ctx context.Context, line string) error {
	dl.mu.Lock()
	defer dl.mu.Unlock()

	// Add newline if not present
	if !strings.HasSuffix(line, "\n") {
		line += "\n"
	}

	// Create the log line
	_, err := dl.logLineRepo.Create(ctx, dl.deployID, dl.stepID, line)
	if err != nil {
		return fmt.Errorf("failed to write log line: %w", err)
	}

	// Check if we should flush
	shouldFlush, err := dl.shouldFlush(ctx)
	if err != nil {
		return fmt.Errorf("failed to check flush threshold: %w", err)
	}

	if shouldFlush {
		return dl.flushUnlocked(ctx)
	}

	return nil
}

// WriteLines writes multiple lines to the deploy log at once
func (dl *DeployLogger) WriteLines(ctx context.Context, lines []string) error {
	dl.mu.Lock()
	defer dl.mu.Unlock()

	// Ensure all lines have newlines
	normalizedLines := make([]string, len(lines))
	for i, line := range lines {
		if !strings.HasSuffix(line, "\n") {
			normalizedLines[i] = line + "\n"
		} else {
			normalizedLines[i] = line
		}
	}

	// Batch create all lines
	_, err := dl.logLineRepo.CreateBulk(ctx, dl.deployID, dl.stepID, normalizedLines)
	if err != nil {
		return fmt.Errorf("failed to write log lines: %w", err)
	}

	// Check if we should flush
	shouldFlush, err := dl.shouldFlush(ctx)
	if err != nil {
		return fmt.Errorf("failed to check flush threshold: %w", err)
	}

	if shouldFlush {
		return dl.flushUnlocked(ctx)
	}

	return nil
}

// Flush forces all buffered log lines to be written to a chunk
// This should be called when the deploy completes to ensure all logs are persisted
func (dl *DeployLogger) Flush(ctx context.Context) error {
	dl.mu.Lock()
	defer dl.mu.Unlock()

	return dl.flushUnlocked(ctx)
}

// shouldFlush checks if the buffered log lines exceed the flush threshold
func (dl *DeployLogger) shouldFlush(ctx context.Context) (bool, error) {
	totalSize, err := dl.logLineRepo.GetTotalSize(ctx, dl.deployID)
	if err != nil {
		return false, err
	}

	return float64(totalSize) >= float64(MaxChunkSize)*FlushThreshold, nil
}

// flushUnlocked writes all buffered log lines to a chunk and clears the buffer
// Must be called with dl.mu held
func (dl *DeployLogger) flushUnlocked(ctx context.Context) error {
	// Get all log lines for this deploy, ordered by creation time
	lines, err := dl.logLineRepo.GetByDeployID(ctx, dl.deployID)
	if err != nil {
		return fmt.Errorf("failed to query log lines: %w", err)
	}

	if len(lines) == 0 {
		return nil // Nothing to flush
	}

	// Get the next chunk sequence number
	lastSequence, err := dl.deployLogRepo.GetLastChunkSequence(ctx, dl.deployID)
	if err != nil {
		return fmt.Errorf("failed to get last chunk sequence: %w", err)
	}

	nextSequence := 0
	if lastSequence >= 0 {
		nextSequence = lastSequence + 1
	}

	// Combine all lines into chunks of up to MaxChunkSize. Each line is
	// prefixed with its timestamp, and each chunk records which step wrote
	// which of its bytes.
	var chunks []repository.NewChunk
	var current logchunk.Builder
	lineIDs := make([]int, 0, len(lines))

	for _, line := range lines {
		entry := entryFor(line)
		size := len(logchunk.Format(entry))

		// If adding this line would exceed MaxChunkSize, close the current chunk
		if current.Len() > 0 && current.Len()+size > MaxChunkSize {
			chunks = append(chunks, repository.NewChunk{Sequence: nextSequence, Text: current.Text(), StepRuns: current.Runs()})
			nextSequence++
			current.Reset()
		}

		current.Add(entry)
		lineIDs = append(lineIDs, line.ID)
	}

	if current.Len() > 0 {
		chunks = append(chunks, repository.NewChunk{Sequence: nextSequence, Text: current.Text(), StepRuns: current.Runs()})
	}

	// Write the chunks and remove the lines they hold in one go, so a reader
	// never sees a line twice or not at all.
	if err := dl.deployLogRepo.Compact(ctx, dl.deployID, chunks, lineIDs); err != nil {
		return fmt.Errorf("failed to compact deploy log: %w", err)
	}

	for _, chunk := range chunks {
		dl.publishChunk(chunk.Text, chunk.Sequence)
	}

	return nil
}

func entryFor(line *ent.LogLine) logchunk.Entry {
	return logchunk.Entry{Time: line.CreatedAt, StepID: line.DeployStepID, Line: line.Line}
}

// publishChunk publishes a written chunk to NATS for real-time streaming
func (dl *DeployLogger) publishChunk(data string, sequence int) {
	if dl.publishFunc == nil {
		return
	}
	message := map[string]interface{}{
		"type":           "chunk",
		"chunk_sequence": sequence,
		"log_data":       data,
	}
	messageBytes, err := json.Marshal(message)
	if err != nil {
		// Log but don't fail - the chunk is already persisted
		fmt.Printf("Failed to marshal log message for NATS: %v\n", err)
		return
	}

	topic := fmt.Sprintf("deploy.%s.log", dl.deployPublicID.String())
	if err := dl.publishFunc(topic, messageBytes); err != nil {
		// Log but don't fail - the chunk is already persisted
		fmt.Printf("Failed to publish log to NATS: %v\n", err)
	}
}

// GetLogs retrieves all log chunks for a deploy in order
func (dl *DeployLogger) GetLogs(ctx context.Context) (string, error) {
	chunks, err := dl.deployLogRepo.GetByDeployID(ctx, dl.deployID)
	if err != nil {
		return "", fmt.Errorf("failed to query deploy logs: %w", err)
	}

	// Also get any unflushed lines
	lines, err := dl.logLineRepo.GetByDeployID(ctx, dl.deployID)
	if err != nil {
		return "", fmt.Errorf("failed to query unflushed log lines: %w", err)
	}

	var result strings.Builder
	for _, chunk := range chunks {
		result.WriteString(chunk.LogData)
	}
	// Add timestamps to unflushed lines
	for _, line := range lines {
		result.WriteString(logchunk.Format(entryFor(line)))
	}

	return result.String(), nil
}

// GetLogsStream retrieves log chunks as a stream, calling the callback for each chunk
// This is useful for large log files to avoid loading everything into memory
func (dl *DeployLogger) GetLogsStream(ctx context.Context, callback func(chunk string) error) error {
	// Stream the chunks
	chunks, err := dl.deployLogRepo.GetByDeployID(ctx, dl.deployID)
	if err != nil {
		return fmt.Errorf("failed to query deploy logs: %w", err)
	}

	for _, chunk := range chunks {
		if err := callback(chunk.LogData); err != nil {
			return err
		}
	}

	// Also stream any unflushed lines
	lines, err := dl.logLineRepo.GetByDeployID(ctx, dl.deployID)
	if err != nil {
		return fmt.Errorf("failed to query unflushed log lines: %w", err)
	}

	if len(lines) > 0 {
		var buffer strings.Builder
		// Add timestamps to unflushed lines
		for _, line := range lines {
			buffer.WriteString(logchunk.Format(entryFor(line)))
		}
		if err := callback(buffer.String()); err != nil {
			return err
		}
	}

	return nil
}
