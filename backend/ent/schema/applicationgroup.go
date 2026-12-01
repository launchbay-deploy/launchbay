package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
	"github.com/google/uuid"
)

// ApplicationGroup holds the schema definition for the ApplicationGroup entity.
type ApplicationGroup struct {
	ent.Schema
}

// Fields of the ApplicationGroup.
func (ApplicationGroup) Fields() []ent.Field {
	return []ent.Field{
		field.Int("id").
			Unique().
			Immutable(),
		field.UUID("public_id", uuid.UUID{}).
			Default(uuid.New).
			Unique().
			Immutable(),
		field.String("name"),
		field.Int("organization_id"),
	}
}

// Edges of the ApplicationGroup.
func (ApplicationGroup) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("organization", Organization.Type).
			Ref("applicationgroups").
			Field("organization_id").
			Required().
			Unique(),
		edge.To("applications", Application.Type),
		edge.To("secrets", Secret.Type),
	}
}

// Indexes of the ApplicationGroup.
func (ApplicationGroup) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("name").
			Edges("organization").
			Unique(),
	}
}
