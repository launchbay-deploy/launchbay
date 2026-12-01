package schema

import (
	"time"

	"entgo.io/ent"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"github.com/google/uuid"
)

// AuthorizationRequest holds the schema definition for the AuthorizationRequest entity.
//
// One run of the OAuth authorization-code flow: a connected app asked for
// access at /oauth/authorize and the user is sent to the consent screen with
// this request's public_id. Approving it creates a grant and an authorization
// code, which the connected app exchanges once for tokens.
//
// The organization is unknown until a user decides, so it is set then.
type AuthorizationRequest struct {
	ent.Schema
}

// Fields of the AuthorizationRequest.
func (AuthorizationRequest) Fields() []ent.Field {
	return []ent.Field{
		field.Int("id").
			Unique().
			Immutable(),
		field.UUID("public_id", uuid.UUID{}).
			Default(uuid.New).
			Unique().
			Immutable(),
		field.String("redirect_uri").
			NotEmpty().
			Immutable(),
		field.Strings("scopes").
			Immutable().
			Comment("the scopes the connected app asked for"),
		field.String("state").
			Default("").
			Immutable(),
		field.String("code_challenge").
			NotEmpty().
			Immutable().
			Comment("PKCE S256 code challenge"),
		field.String("resource").
			NotEmpty().
			Immutable(),
		field.Time("created_at").
			Default(time.Now).
			Immutable(),
		field.Time("expires_at").
			Comment("when the user must have decided by"),
		field.Time("decided_at").
			Optional().
			Nillable(),
		field.String("code_hash").
			Optional().
			Nillable().
			Unique().
			Sensitive().
			Comment("sha256 of the authorization code, set on approval"),
		field.Time("code_expires_at").
			Optional().
			Nillable(),
		field.Time("code_used_at").
			Optional().
			Nillable(),
		field.Int("connected_app_id"),
		field.Int("organization_id").
			Optional().
			Nillable(),
		field.Int("user_id").
			Optional().
			Nillable(),
		field.Int("grant_id").
			Optional().
			Nillable(),
	}
}

// Edges of the AuthorizationRequest.
func (AuthorizationRequest) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("connected_app", ConnectedApp.Type).
			Ref("authorization_requests").
			Field("connected_app_id").
			Required().
			Unique(),
		edge.From("organization", Organization.Type).
			Ref("authorization_requests").
			Field("organization_id").
			Unique(),
		edge.From("user", User.Type).
			Ref("authorization_requests").
			Field("user_id").
			Unique(),
		edge.From("grant", Grant.Type).
			Ref("authorization_requests").
			Field("grant_id").
			Unique(),
	}
}
