package schema

import (
	entsql "entgo.io/ent/dialect/entsql"
	"time"

	"entgo.io/ent"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"github.com/google/uuid"
)

// APIKey holds the schema definition for the APIKey entity.
// API keys for programmatic access, scoped to organizations.
type APIKey struct {
	ent.Schema
}

// Fields of the APIKey.
func (APIKey) Fields() []ent.Field {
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
			Comment("user-friendly name for the key"),
		field.String("key_hash").
			NotEmpty().
			Unique().
			Sensitive().
			Comment("bcrypt hash of the API key"),
		field.String("key_prefix").
			NotEmpty().
			Comment("first 8 chars of key for identification"),
		field.Bool("is_active").
			Default(true),
		field.Time("created_at").
			Default(time.Now).
			Immutable(),
		field.Time("last_used_at").
			Optional(),
		field.Time("expires_at").
			Optional().
			Comment("optional expiration time"),
		field.Int("organization_id"),
		field.Int("created_by_user_id").
			Optional(),
	}
}

// Edges of the APIKey.
func (APIKey) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("organization", Organization.Type).
			Ref("api_keys").
			Field("organization_id").
			Required().
			Unique(),
		edge.From("created_by", User.Type).
			Ref("created_api_keys").
			Field("created_by_user_id").
			Unique(),
		// A deleted key's role assignments go with it.
		edge.To("role_assignments", RoleAssignment.Type).
			Annotations(entsql.OnDelete(entsql.Cascade)),
	}
}
