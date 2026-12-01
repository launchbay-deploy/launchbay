package schema

import (
	"time"

	"entgo.io/ent"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
	"github.com/google/uuid"
)

// DeployStep holds the schema definition for the DeployStep entity.
type DeployStep struct {
	ent.Schema
}

// Fields of the DeployStep.
func (DeployStep) Fields() []ent.Field {
	return []ent.Field{
		field.Int("id").
			Unique().
			Immutable(),
		field.UUID("public_id", uuid.UUID{}).
			Default(uuid.New).
			Unique().
			Immutable(),
		field.String("hook_name").
			Comment("Hook this step belongs to: pre, execute, post, onFailure"),
		field.Int("step_index").
			Comment("Order within hook"),
		field.String("step_name").
			Optional().
			Comment("Optional step name for logging and identification"),
		field.String("step_type").
			Comment("Type: stdlib.wait, stdlib.log, custom.foo"),
		field.JSON("step_config", map[string]interface{}{}).
			Comment("Step configuration/parameters"),
		field.Enum("status").
			Values("pending", "running", "success", "failure", "skipped").
			Default("pending"),
		field.Text("output").
			Optional().
			Comment("Logged output from step execution"),
		field.Time("started_at").
			Optional(),
		field.Time("completed_at").
			Optional(),
		field.String("error_message").
			Optional(),
		field.String("external_id").
			Optional().
			Comment("External tracking ID (e.g., GitHub Actions run ID)"),
		field.Time("created_at").
			Default(time.Now).
			Immutable(),
	}
}

// Edges of the DeployStep.
func (DeployStep) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("deploy", Deploy.Type).
			Ref("steps").
			Unique().
			Required(),
		edge.To("satellite_jobs", SatelliteJob.Type),
		edge.To("log_lines", LogLine.Type),
	}
}

// Indexes of the DeployStep.
func (DeployStep) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("hook_name", "step_index"),
		index.Fields("status"),
	}
}
