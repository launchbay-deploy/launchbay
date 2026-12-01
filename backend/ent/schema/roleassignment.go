package schema

import (
	"time"

	"entgo.io/ent"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"github.com/google/uuid"
)

// RoleAssignment holds the schema definition for the RoleAssignment entity.
// Assigns roles to users or API keys at specific scopes.
type RoleAssignment struct {
	ent.Schema
}

// Fields of the RoleAssignment.
func (RoleAssignment) Fields() []ent.Field {
	return []ent.Field{
		field.Int("id").
			Unique().
			Immutable(),
		field.UUID("public_id", uuid.UUID{}).
			Default(uuid.New).
			Unique().
			Immutable(),
		field.Enum("assignee_type").
			Values("user", "api_key").
			Comment("type of entity assigned the role"),
		field.String("scope_id").
			Optional().
			Comment("public_id of org/app_group/app, null for org-level"),
		field.Time("created_at").
			Default(time.Now).
			Immutable(),
		field.Int("role_id"),
		field.Int("user_id").
			Optional(),
		field.Int("api_key_id").
			Optional(),
		field.Int("organization_id"),
	}
}

// Edges of the RoleAssignment.
func (RoleAssignment) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("role", Role.Type).
			Ref("role_assignments").
			Field("role_id").
			Required().
			Unique(),
		edge.From("user", User.Type).
			Ref("role_assignments").
			Field("user_id").
			Unique(),
		edge.From("api_key", APIKey.Type).
			Ref("role_assignments").
			Field("api_key_id").
			Unique(),
		edge.From("organization", Organization.Type).
			Ref("role_assignments").
			Field("organization_id").
			Required().
			Unique(),
	}
}
