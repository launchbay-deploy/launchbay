package schema

import (
	"time"

	"entgo.io/ent"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
	"github.com/google/uuid"
)

// UserIdentity holds the schema definition for the UserIdentity entity.
// Stores authentication credentials for users (supports multiple auth methods per user).
type UserIdentity struct {
	ent.Schema
}

// Fields of the UserIdentity.
func (UserIdentity) Fields() []ent.Field {
	return []ent.Field{
		field.Int("id").
			Unique().
			Immutable(),
		field.UUID("public_id", uuid.UUID{}).
			Default(uuid.New).
			Unique().
			Immutable(),
		field.String("provider").
			NotEmpty().
			Comment("password, or oidc for an identity at the identity provider"),
		field.String("issuer").
			Default("").
			Comment("the identity provider's issuer for oidc identities, empty otherwise"),
		field.String("provider_user_id").
			NotEmpty().
			Comment("username for password, the subject at the issuer for oidc"),
		field.String("password_hash").
			Optional().
			Sensitive().
			Comment("bcrypt hash for password provider"),
		field.JSON("metadata", map[string]interface{}{}).
			Optional().
			Comment("provider-specific metadata"),
		field.Time("created_at").
			Default(time.Now).
			Immutable(),
		field.Time("last_used_at").
			Optional(),
		field.Int("user_id"),
	}
}

// Edges of the UserIdentity.
func (UserIdentity) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("user", User.Type).
			Ref("identities").
			Field("user_id").
			Required().
			Unique(),
	}
}

// Indexes of the UserIdentity.
func (UserIdentity) Indexes() []ent.Index {
	return []ent.Index{
		// An OIDC identity is keyed on (issuer, subject); the issuer is empty
		// for password identities, so their usernames stay unique.
		index.Fields("provider", "issuer", "provider_user_id").Unique(),
	}
}
