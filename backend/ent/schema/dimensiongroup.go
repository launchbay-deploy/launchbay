package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"github.com/google/uuid"
)

// DimensionGroup holds the schema definition for the DimensionGroup entity.
type DimensionGroup struct {
	ent.Schema
}

// Fields of the DimensionGroup.
func (DimensionGroup) Fields() []ent.Field {
	return []ent.Field{
		field.Int("id").
			Unique().
			Immutable(),
		field.UUID("public_id", uuid.UUID{}).
			Default(uuid.New).
			Unique().
			Immutable(),
		field.String("name").
			NotEmpty(),
		field.String("description").
			Optional(),
		field.JSON("config", map[string]interface{}{}).
			SchemaType(map[string]string{
				dialect.Postgres: "jsonb",
			}),
		field.Int("organization_id"),
	}
}

// Edges of the DimensionGroup.
func (DimensionGroup) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("organization", Organization.Type).
			Ref("dimension_groups").
			Field("organization_id").
			Required().
			Unique(),
		edge.To("applications", Application.Type),
	}
}
