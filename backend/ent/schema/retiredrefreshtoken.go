package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// RetiredRefreshToken holds the schema definition for the RetiredRefreshToken
// entity.
//
// A refresh token a grant has already rotated away from. It can never be used
// again; it is kept only so that presenting it is recognised as reuse, which
// means the token leaked, and the whole grant is revoked.
type RetiredRefreshToken struct {
	ent.Schema
}

// Fields of the RetiredRefreshToken.
func (RetiredRefreshToken) Fields() []ent.Field {
	return []ent.Field{
		field.Int("id").
			Unique().
			Immutable(),
		field.String("token_hash").
			Unique().
			Immutable().
			Sensitive().
			Comment("sha256 of the rotated-away refresh token"),
		field.Time("retired_at").
			Immutable(),
		field.Int("grant_id").
			Immutable(),
		field.Int("organization_id").
			Immutable(),
	}
}

// Edges of the RetiredRefreshToken.
func (RetiredRefreshToken) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("grant", Grant.Type).
			Ref("retired_refresh_tokens").
			Field("grant_id").
			Required().
			Immutable().
			Unique(),
		edge.From("organization", Organization.Type).
			Ref("retired_refresh_tokens").
			Field("organization_id").
			Required().
			Immutable().
			Unique(),
	}
}

// Indexes of the RetiredRefreshToken.
func (RetiredRefreshToken) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("retired_at"),
	}
}
