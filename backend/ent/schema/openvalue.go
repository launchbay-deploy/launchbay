package schema

import (
	"time"

	"entgo.io/ent"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
	"github.com/google/uuid"
)

// OpenValue holds the schema definition for the OpenValue entity.
//
// One value of an open dimension that has been deployed to for an
// application. It comes into being, active, when the first deploy to it is
// created, whatever that deploy's outcome. Open values belong to the
// application, not the dimension group: two applications sharing a group each
// have their own. See "Open Value" in the backend glossary and
// adr/dimension-types/dimension-types.md.
type OpenValue struct {
	ent.Schema
}

// Fields of the OpenValue.
func (OpenValue) Fields() []ent.Field {
	return []ent.Field{
		field.Int("id").
			Unique().
			Immutable(),
		field.UUID("public_id", uuid.UUID{}).
			Default(uuid.New).
			Unique().
			Immutable(),
		field.Int("organization_id").
			Immutable(),
		field.Int("application_id").
			Immutable(),
		field.String("dimension").
			NotEmpty().
			Immutable().
			Comment("The open dimension this is a value of"),
		field.String("value").
			NotEmpty().
			Immutable(),
		field.Enum("status").
			Values("active", "retired").
			Default("active"),
		field.Time("created_at").
			Default(time.Now).
			Immutable().
			Comment("When the first deploy to the value was created"),
		field.Time("updated_at").
			Default(time.Now).
			UpdateDefault(time.Now),
	}
}

// Edges of the OpenValue.
func (OpenValue) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("organization", Organization.Type).
			Ref("open_values").
			Field("organization_id").
			Required().
			Immutable().
			Unique(),
		edge.From("application", Application.Type).
			Ref("open_values").
			Field("application_id").
			Required().
			Immutable().
			Unique(),
	}
}

// Indexes of the OpenValue.
func (OpenValue) Indexes() []ent.Index {
	return []ent.Index{
		// One row per value, per open dimension, per application.
		index.Fields("application_id", "dimension", "value").
			Unique(),
	}
}
