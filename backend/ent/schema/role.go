package schema

import (
	"time"

	"entgo.io/ent"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"github.com/google/uuid"
)

// Role holds the schema definition for the Role entity.
// Defines roles that can be assigned at different scopes.
type Role struct {
	ent.Schema
}

// Fields of the Role.
func (Role) Fields() []ent.Field {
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
			Comment("role name: admin, developer, viewer, deployer, etc."),
		field.String("description").
			Optional(),
		field.Enum("scope_type").
			Values("organization", "application_group", "application").
			Comment("scope at which this role can be assigned"),
		field.Time("created_at").
			Default(time.Now).
			Immutable(),
		field.Int("organization_id"),
	}
}

// Edges of the Role.
func (Role) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("organization", Organization.Type).
			Ref("roles").
			Field("organization_id").
			Required().
			Unique(),
		edge.To("permissions", Permission.Type),
		edge.To("role_assignments", RoleAssignment.Type),
	}
}
