package repository

import (
	"context"
	"database/sql"
	"fmt"
	"launchbay/ent"
	"launchbay/ent/deploylog"
	"launchbay/ent/logline"
	"launchbay/internal/logchunk"
)

// NewChunk is one chunk to be written by Compact.
type NewChunk struct {
	Sequence int
	Text     string
	StepRuns []logchunk.StepRun
}

// StoredLog is everything stored for a deploy's log at one moment: the
// compacted chunks in sequence order, and the lines still buffered after them
// in the order they were written.
type StoredLog struct {
	Chunks   []*ent.DeployLog
	Buffered []*ent.LogLine
}

// DeployLogRepository defines the interface for deploy log data access
type DeployLogRepository interface {
	Create(ctx context.Context, deployID int, chunkSequence int, logData string) (*ent.DeployLog, error)
	// Compact writes chunks and deletes the buffered lines they were made
	// from, together, so no reader ever sees a line in both places or in
	// neither.
	Compact(ctx context.Context, deployID int, chunks []NewChunk, lineIDs []int) error
	// ReadAll returns the chunks and the buffered lines as of one snapshot.
	ReadAll(ctx context.Context, deployID int) (*StoredLog, error)
	GetByDeployID(ctx context.Context, deployID int) ([]*ent.DeployLog, error)
	GetLastChunkSequence(ctx context.Context, deployID int) (int, error)
	DeleteByDeployID(ctx context.Context, deployID int) error
}

// deployLogRepository implements DeployLogRepository
type deployLogRepository struct {
	client *ent.Client
}

// NewDeployLogRepository creates a new deploy log repository
func NewDeployLogRepository(client *ent.Client) DeployLogRepository {
	return &deployLogRepository{
		client: client,
	}
}

// Create creates a new deploy log chunk
func (r *deployLogRepository) Create(ctx context.Context, deployID int, chunkSequence int, logData string) (*ent.DeployLog, error) {
	return r.client.DeployLog.Create().
		SetDeployID(deployID).
		SetChunkSequence(chunkSequence).
		SetLogData(logData).
		Save(ctx)
}

// GetByDeployID retrieves all deploy log chunks for a deploy, ordered by chunk sequence
func (r *deployLogRepository) GetByDeployID(ctx context.Context, deployID int) ([]*ent.DeployLog, error) {
	return r.client.DeployLog.Query().
		Where(deploylog.DeployID(deployID)).
		Order(ent.Asc(deploylog.FieldChunkSequence)).
		All(ctx)
}

// GetLastChunkSequence retrieves the sequence number of the last chunk for a deploy
// Returns -1 if no chunks exist
func (r *deployLogRepository) GetLastChunkSequence(ctx context.Context, deployID int) (int, error) {
	lastChunk, err := r.client.DeployLog.Query().
		Where(deploylog.DeployID(deployID)).
		Order(ent.Desc(deploylog.FieldChunkSequence)).
		First(ctx)

	if err != nil {
		if ent.IsNotFound(err) {
			return -1, nil
		}
		return -1, err
	}

	return lastChunk.ChunkSequence, nil
}

// DeleteByDeployID deletes all deploy log chunks for a deploy
func (r *deployLogRepository) DeleteByDeployID(ctx context.Context, deployID int) error {
	_, err := r.client.DeployLog.Delete().
		Where(deploylog.DeployID(deployID)).
		Exec(ctx)
	return err
}

// Compact writes chunks and deletes the buffered lines they came from in one
// transaction.
func (r *deployLogRepository) Compact(ctx context.Context, deployID int, chunks []NewChunk, lineIDs []int) error {
	tx, err := r.client.Tx(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	for _, chunk := range chunks {
		create := tx.DeployLog.Create().
			SetDeployID(deployID).
			SetChunkSequence(chunk.Sequence).
			SetLogData(chunk.Text)
		if len(chunk.StepRuns) > 0 {
			create.SetStepRuns(chunk.StepRuns)
		}
		if _, err := create.Save(ctx); err != nil {
			return fmt.Errorf("create chunk %d: %w", chunk.Sequence, err)
		}
	}
	if len(lineIDs) > 0 {
		if _, err := tx.LogLine.Delete().Where(logline.IDIn(lineIDs...)).Exec(ctx); err != nil {
			return fmt.Errorf("delete compacted lines: %w", err)
		}
	}
	return tx.Commit()
}

// ReadAll reads chunks and buffered lines inside one repeatable-read
// transaction. Compaction moves lines from the buffer into a chunk in a single
// transaction, so one snapshot holds each line exactly once.
func (r *deployLogRepository) ReadAll(ctx context.Context, deployID int) (*StoredLog, error) {
	tx, err := r.client.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	chunks, err := tx.DeployLog.Query().
		Where(deploylog.DeployID(deployID)).
		Order(ent.Asc(deploylog.FieldChunkSequence)).
		All(ctx)
	if err != nil {
		return nil, fmt.Errorf("read chunks: %w", err)
	}
	buffered, err := bufferedLines(ctx, tx.Client(), deployID)
	if err != nil {
		return nil, fmt.Errorf("read buffered lines: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return &StoredLog{Chunks: chunks, Buffered: buffered}, nil
}
