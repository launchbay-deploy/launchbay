package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// Instance holds the schema definition for the Instance entity.
// Represents a running API instance for tracking and monitoring.
type Instance struct {
	ent.Schema
}

// Fields of the Instance.
func (Instance) Fields() []ent.Field {
	return []ent.Field{
		field.Int("id").
			Unique().
			Immutable(),
		field.String("api_id").
			NotEmpty().
			Unique().
			Comment("Unique identifier for this API instance (hostname or custom ID)"),
		field.Time("last_seen").
			Comment("Last time this instance sent a heartbeat"),
	}
}

// Edges of the Instance.
func (Instance) Edges() []ent.Edge {
	return []ent.Edge{
		edge.To("satellites", Satellite.Type),
	}
}

// Indexes of the Instance.
func (Instance) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("api_id").Unique(),
	}
}
