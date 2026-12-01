package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"github.com/google/uuid"
)

// Satellite holds the schema definition for the Satellite entity.
type Satellite struct {
	ent.Schema
}

// Fields of the Satellite.
func (Satellite) Fields() []ent.Field {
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
		field.Bool("is_active").
			Default(false),
		field.Int("organization_id"),
		field.Int("instance_id").
			Optional().
			Nillable().
			Comment("ID of the API instance this satellite is currently connected to"),
		field.Time("first_seen").
			Optional().
			Nillable(),
		field.Time("last_seen").
			Optional().
			Nillable(),
		field.JSON("targets", map[string][]string{}).
			Optional().
			Comment("Key-value pairs with multiple values representing satellite targets"),
		field.JSON("capabilities", []string{}).
			Optional().
			Default([]string{}).
			Comment("List of job types this satellite can execute (e.g., docker, kubernetespod, argoworkflow)"),
	}
}

// Edges of the Satellite.
func (Satellite) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("organization", Organization.Type).
			Ref("satellites").
			Field("organization_id").
			Unique().
			Required(),
		edge.From("instance", Instance.Type).
			Ref("satellites").
			Field("instance_id").
			Unique(),
		edge.To("jobs", SatelliteJob.Type),
	}
}
