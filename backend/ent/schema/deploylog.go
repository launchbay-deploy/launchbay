package schema

import (
	"launchbay/internal/logchunk"

	"entgo.io/ent"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
	"github.com/google/uuid"
	"time"
)

// DeployLog holds the schema definition for the DeployLog entity.
// Each entry represents a 64KB chunk of log data for a deploy.
type DeployLog struct {
	ent.Schema
}

// Fields of the DeployLog.
func (DeployLog) Fields() []ent.Field {
	return []ent.Field{
		field.Int("id"),
		field.UUID("public_id", uuid.UUID{}).
			Default(uuid.New).
			Unique().
			Immutable(),
		field.Int("deploy_id").
			Comment("Internal ID of the deploy this log belongs to"),
		field.Int("chunk_sequence").
			Default(0).
			Comment("Sequence number for ordering chunks (0-indexed)"),
		field.Text("log_data").
			Comment("Log chunk text, up to 64KB: one \"[timestamp] line\" entry after another"),
		field.JSON("step_runs", []logchunk.StepRun{}).
			Optional().
			Comment("Which step produced each consecutive run of bytes in log_data; empty for chunks written before steps were recorded"),
		field.Time("created_at").
			Default(time.Now).
			Immutable(),
	}
}

// Edges of the DeployLog.
func (DeployLog) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("deploy", Deploy.Type).
			Ref("deploy_logs").
			Field("deploy_id").
			Required().
			Unique(),
	}
}

// Indexes of the DeployLog.
func (DeployLog) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("deploy_id", "chunk_sequence").
			Unique(),
		index.Fields("created_at"),
	}
}
