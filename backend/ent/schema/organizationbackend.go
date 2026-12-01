package schema

import (
	"time"

	"entgo.io/ent"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
	"github.com/google/uuid"
)

// OrganizationBackend holds the schema definition for a secret backend an
// organization declares for itself, rather than one an operator configures for
// the whole installation.
//
// It is a name and a type and nothing else. Every organization-level backend is
// decentralized, so Launchbay holds no credentials for it and never opens a
// client: a satellite reads the store, using settings it finds under the
// backend's own name. See backend/CONTEXT.md and
// adr/secrets/satellite-side-resolution.md.
type OrganizationBackend struct {
	ent.Schema
}

// Fields of the OrganizationBackend.
//
// Name and type are immutable. A secret records its backend by name, so
// renaming one orphans every secret that points at it; the way to change
// either is to delete and recreate.
func (OrganizationBackend) Fields() []ent.Field {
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
			Immutable().
			Comment("how secrets refer to this backend, and what a satellite's settings for it are named after"),
		field.String("type").
			NotEmpty().
			Immutable().
			Comment("the backend type, which chooses the resolver a satellite uses"),
		field.String("description").
			Default("").
			Comment("what this store is for"),
		field.String("created_by").
			Default(""),
		field.Time("created_at").
			Default(time.Now).
			Immutable(),
		field.Int("organization_id").
			Immutable(),
	}
}

// Edges of the OrganizationBackend.
func (OrganizationBackend) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("organization", Organization.Type).
			Ref("organization_backends").
			Field("organization_id").
			Required().
			Unique().
			Immutable(),
	}
}

// Indexes of the OrganizationBackend.
//
// A name is unique within an organization. It must also not collide with an
// installation-level backend, or with another name that shares its environment
// prefix, and neither of those is expressible here: both are checked in the
// service, where the configured backends are known.
func (OrganizationBackend) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("organization_id", "name").Unique(),
	}
}
