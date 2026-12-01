package schema

import (
	"time"

	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
	"github.com/google/uuid"
)

// Grant holds the schema definition for the Grant entity.
//
// A user's consent for one connected app to act as them, limited by scopes and
// valid for one resource. A user holds at most one live grant per connected
// app: approving again revokes the earlier one and creates a new one.
type Grant struct {
	ent.Schema
}

// Fields of the Grant.
func (Grant) Fields() []ent.Field {
	return []ent.Field{
		field.Int("id").
			Unique().
			Immutable(),
		field.UUID("public_id", uuid.UUID{}).
			Default(uuid.New).
			Unique().
			Immutable(),
		field.Strings("scopes").
			Comment("the scopes the user granted: read, and optionally deploy"),
		field.String("resource").
			NotEmpty().
			Immutable().
			Comment("the resource the grant is valid for; today always the MCP server URL"),
		field.String("refresh_token_hash").
			Optional().
			Nillable().
			Unique().
			Sensitive().
			Comment("sha256 of the current refresh token, set when the code is exchanged"),
		field.Time("created_at").
			Default(time.Now).
			Immutable(),
		field.Time("last_used_at").
			Optional().
			Nillable(),
		field.Time("revoked_at").
			Optional().
			Nillable(),
		field.Int("user_id"),
		field.Int("organization_id"),
		field.Int("connected_app_id"),
	}
}

// Edges of the Grant.
func (Grant) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("user", User.Type).
			Ref("grants").
			Field("user_id").
			Required().
			Unique(),
		edge.From("organization", Organization.Type).
			Ref("grants").
			Field("organization_id").
			Required().
			Unique(),
		edge.From("connected_app", ConnectedApp.Type).
			Ref("grants").
			Field("connected_app_id").
			Required().
			Unique(),
		edge.To("authorization_requests", AuthorizationRequest.Type),
		// Deleting a grant (with its user, organization or connected app)
		// takes its rotated-away refresh tokens with it.
		edge.To("retired_refresh_tokens", RetiredRefreshToken.Type).
			Annotations(entsql.OnDelete(entsql.Cascade)),
	}
}

// Indexes of the Grant.
func (Grant) Indexes() []ent.Index {
	return []ent.Index{
		// One live grant per (user, connected app).
		index.Fields("user_id", "connected_app_id").
			Unique().
			Annotations(entsql.IndexWhere("revoked_at IS NULL")),
	}
}
