package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"github.com/google/uuid"
)

// Connection holds the schema definition for the Connection entity.
type Connection struct {
	ent.Schema
}

// Fields of the Connection.
func (Connection) Fields() []ent.Field {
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
		field.Enum("type").
			Values("Github"),
		field.String("provider_id").
			NotEmpty().
			Comment("Provider-specific ID (e.g., GitHub installation ID)"),
		field.JSON("config", map[string]interface{}{}).
			Optional(),
		field.Int("organization_id"),
	}
}

// Edges of the Connection.
func (Connection) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("organization", Organization.Type).
			Ref("connections").
			Field("organization_id").
			Required().
			Unique(),
	}
}
