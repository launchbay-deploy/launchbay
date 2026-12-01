package schema

import (
	"time"

	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"github.com/google/uuid"
)

// ConnectedApp holds the schema definition for the ConnectedApp entity.
//
// A program that registered itself through OAuth Dynamic Client Registration,
// such as Claude Desktop or Claude Code. Its public_id is the OAuth client_id.
//
// Unlike every other entity it has no organization: registration is open and
// happens before any user is involved, so a connected app belongs to the
// installation. The organization comes in with the grant a user makes to it.
type ConnectedApp struct {
	ent.Schema
}

// Fields of the ConnectedApp.
func (ConnectedApp) Fields() []ent.Field {
	return []ent.Field{
		field.Int("id").
			Unique().
			Immutable(),
		field.UUID("public_id", uuid.UUID{}).
			Default(uuid.New).
			Unique().
			Immutable().
			Comment("the OAuth client_id"),
		field.String("name").
			NotEmpty().
			Comment("the client_name it registered with, shown on the consent screen"),
		field.Strings("redirect_uris").
			Comment("the exact redirect URIs an authorization request may use"),
		field.Time("created_at").
			Default(time.Now).
			Immutable(),
	}
}

// Edges of the ConnectedApp.
func (ConnectedApp) Edges() []ent.Edge {
	return []ent.Edge{
		edge.To("grants", Grant.Type).
			Annotations(entsql.OnDelete(entsql.Cascade)),
		edge.To("authorization_requests", AuthorizationRequest.Type).
			Annotations(entsql.OnDelete(entsql.Cascade)),
		edge.To("deploys", Deploy.Type).
			Annotations(entsql.OnDelete(entsql.SetNull)),
		edge.To("rollouts", Rollout.Type).
			Annotations(entsql.OnDelete(entsql.SetNull)),
	}
}
