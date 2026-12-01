package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
	"time"
)

// LogLine holds the schema definition for the LogLine entity.
// LogLines are buffered entries that get written to DeployLog chunks when they reach 64KB.
type LogLine struct {
	ent.Schema
}

// Fields of the LogLine.
func (LogLine) Fields() []ent.Field {
	return []ent.Field{
		field.Int("id"),
		field.Int("deploy_id").
			Comment("Internal ID of the deploy this log line belongs to"),
		field.Int("deploy_step_id").
			Optional().
			Nillable().
			Comment("Internal ID of the step that produced this line; empty for output that belongs to the deploy itself"),
		field.Text("line").
			Comment("Single log line content"),
		field.Time("created_at").
			Default(time.Now).
			Immutable(),
	}
}

// Edges of the LogLine.
func (LogLine) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("deploy", Deploy.Type).
			Ref("log_lines").
			Field("deploy_id").
			Required().
			Unique(),
		edge.From("deploy_step", DeployStep.Type).
			Ref("log_lines").
			Field("deploy_step_id").
			Unique(),
	}
}

// Indexes of the LogLine.
func (LogLine) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("deploy_id", "created_at"),
	}
}
