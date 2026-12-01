package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"github.com/google/uuid"
)

// Agent holds the schema definition for the Agent entity.
type Agent struct {
	ent.Schema
}

// Fields of the Agent.
func (Agent) Fields() []ent.Field {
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
			Comment("ID of the API instance this agent is currently connected to"),
		field.Time("first_seen").
			Optional().
			Nillable(),
		field.Time("last_seen").
			Optional().
			Nillable(),
		field.JSON("targets", map[string][]string{}).
			Optional().
			Comment("Key-value pairs with multiple values representing agent targets"),
		field.JSON("capabilities", []string{}).
			Optional().
			Default([]string{}).
			Comment("List of job types this agent can execute (e.g., docker, kubernetespod, argoworkflow)"),
	}
}

// Edges of the Agent.
func (Agent) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("organization", Organization.Type).
			Ref("agents").
			Field("organization_id").
			Unique().
			Required(),
		edge.From("instance", Instance.Type).
			Ref("agents").
			Field("instance_id").
			Unique(),
		edge.To("jobs", AgentJob.Type),
	}
}
