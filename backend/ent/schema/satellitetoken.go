package schema

import (
	"time"

	"entgo.io/ent"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
	"github.com/google/uuid"
)

// SatelliteToken holds the schema definition for short-lived tokens used for satellite WebSocket authentication.
// These tokens are issued via REST API (protected by API key) and used to authenticate WebSocket connections.
type SatelliteToken struct {
	ent.Schema
}

// Fields of the SatelliteToken.
func (SatelliteToken) Fields() []ent.Field {
	return []ent.Field{
		field.Int("id").
			Unique().
			Immutable(),
		field.UUID("token", uuid.UUID{}).
			Default(uuid.New).
			Unique().
			Immutable().
			Comment("The token value used for WebSocket authentication"),
		field.Time("created_at").
			Default(time.Now).
			Immutable(),
		field.Time("expires_at").
			Comment("Token expiration time (typically 5 seconds after creation)"),
		field.Bool("used").
			Default(false).
			Comment("Whether this token has been used to establish a connection"),
		field.Int("organization_id"),
	}
}

// Edges of the SatelliteToken.
func (SatelliteToken) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("organization", Organization.Type).
			Ref("satellite_tokens").
			Field("organization_id").
			Required().
			Unique(),
	}
}

// Indexes of the SatelliteToken.
func (SatelliteToken) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("token"),
		index.Fields("expires_at"),
	}
}
