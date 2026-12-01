package repository

import (
	"context"
	"launchbay/ent"
	"launchbay/ent/logline"
)

// LogLineRepository defines the interface for log line data access
type LogLineRepository interface {
	// Create buffers one line. stepID is the internal ID of the step that
	// wrote it, or nil for output that belongs to the deploy itself.
	Create(ctx context.Context, deployID int, stepID *int, line string) (*ent.LogLine, error)
	CreateBulk(ctx context.Context, deployID int, stepID *int, lines []string) ([]*ent.LogLine, error)
	GetByDeployID(ctx context.Context, deployID int) ([]*ent.LogLine, error)
	DeleteByIDs(ctx context.Context, ids []int) error
	DeleteByDeployID(ctx context.Context, deployID int) error
	GetTotalSize(ctx context.Context, deployID int) (int, error)
}

// logLineRepository implements LogLineRepository
type logLineRepository struct {
	client *ent.Client
}

// NewLogLineRepository creates a new log line repository
func NewLogLineRepository(client *ent.Client) LogLineRepository {
	return &logLineRepository{
		client: client,
	}
}

// Create creates a new log line
func (r *logLineRepository) Create(ctx context.Context, deployID int, stepID *int, line string) (*ent.LogLine, error) {
	return r.client.LogLine.Create().
		SetDeployID(deployID).
		SetNillableDeployStepID(stepID).
		SetLine(line).
		Save(ctx)
}

// CreateBulk creates multiple log lines in a single transaction
func (r *logLineRepository) CreateBulk(ctx context.Context, deployID int, stepID *int, lines []string) ([]*ent.LogLine, error) {
	bulk := make([]*ent.LogLineCreate, 0, len(lines))
	for _, line := range lines {
		bulk = append(bulk, r.client.LogLine.Create().
			SetDeployID(deployID).
			SetNillableDeployStepID(stepID).
			SetLine(line))
	}
	return r.client.LogLine.CreateBulk(bulk...).Save(ctx)
}

// GetByDeployID retrieves all log lines for a deploy in the order they were
// written
func (r *logLineRepository) GetByDeployID(ctx context.Context, deployID int) ([]*ent.LogLine, error) {
	return bufferedLines(ctx, r.client, deployID)
}

// bufferedLines is the one ordering of a deploy's buffered lines, shared by
// compaction and by reading, so both see the lines in the same order. Lines
// written in one batch share a timestamp; the ID breaks the tie.
func bufferedLines(ctx context.Context, client *ent.Client, deployID int) ([]*ent.LogLine, error) {
	return client.LogLine.Query().
		Where(logline.DeployID(deployID)).
		Order(ent.Asc(logline.FieldCreatedAt), ent.Asc(logline.FieldID)).
		All(ctx)
}

// DeleteByIDs deletes log lines by their IDs
func (r *logLineRepository) DeleteByIDs(ctx context.Context, ids []int) error {
	_, err := r.client.LogLine.Delete().
		Where(logline.IDIn(ids...)).
		Exec(ctx)
	return err
}

// DeleteByDeployID deletes all log lines for a deploy
func (r *logLineRepository) DeleteByDeployID(ctx context.Context, deployID int) error {
	_, err := r.client.LogLine.Delete().
		Where(logline.DeployID(deployID)).
		Exec(ctx)
	return err
}

// GetTotalSize returns the total size in bytes of all log lines for a deploy
// This includes the timestamp prefix that will be added when flushing to chunks
func (r *logLineRepository) GetTotalSize(ctx context.Context, deployID int) (int, error) {
	lines, err := r.GetByDeployID(ctx, deployID)
	if err != nil {
		return 0, err
	}

	totalSize := 0
	for _, line := range lines {
		// Account for timestamp prefix: "[2006-01-02T15:04:05Z07:00] " = 30 bytes
		// Plus the actual line content
		totalSize += 30 + len(line.Line)
	}

	return totalSize, nil
}
