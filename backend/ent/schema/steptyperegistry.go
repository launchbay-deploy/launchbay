package schema

import (
	"time"

	"entgo.io/ent"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
	"github.com/google/uuid"
)

// StepTypeRegistry holds the schema definition for the StepTypeRegistry entity.
type StepTypeRegistry struct {
	ent.Schema
}

// Fields of the StepTypeRegistry.
func (StepTypeRegistry) Fields() []ent.Field {
	return []ent.Field{
		field.Int("id").
			Unique().
			Immutable(),
		field.UUID("public_id", uuid.UUID{}).
			Default(uuid.New).
			Unique().
			Immutable(),
		field.String("name").
			NotEmpty().
			Comment("Step type name (e.g., custom.deploy-to-aws)"),
		field.String("version").
			NotEmpty().
			Comment("Version (e.g., v1, 1.0.0)"),
		field.JSON("input_definition", []map[string]interface{}{}).
			Comment("Array of input definitions with name, type, required, default"),
		field.String("type").
			NotEmpty().
			Comment("Step type implementation (e.g., RunDockerContainerV1)"),
		field.JSON("spec", map[string]interface{}{}).
			Comment("Type-specific configuration"),
		field.Time("created_at").
			Default(time.Now).
			Immutable(),
		field.Time("updated_at").
			Default(time.Now).
			UpdateDefault(time.Now),
	}
}

// Edges of the StepTypeRegistry.
func (StepTypeRegistry) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("organization", Organization.Type).
			Ref("step_type_registries").
			Unique().
			Required(),
	}
}

// Indexes of the StepTypeRegistry.
func (StepTypeRegistry) Indexes() []ent.Index {
	return []ent.Index{
		// Unique constraint on (organization, name, version)
		index.Fields("name", "version").
			Edges("organization").
			Unique(),
		// Index for name lookups
		index.Fields("name"),
	}
}
