package schema

import (
	"time"

	"entgo.io/ent"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
	"github.com/google/uuid"
)

// Artifact holds the schema definition for the Artifact entity.
type Artifact struct {
	ent.Schema
}

// Fields of the Artifact.
func (Artifact) Fields() []ent.Field {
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
			Comment("Name of the artifact file"),
		field.Int64("size").
			Positive().
			Comment("Size of the artifact in bytes"),
		field.String("checksum").
			NotEmpty().
			Comment("SHA256 checksum of the artifact"),
		field.Enum("status").
			Values("pending", "ready", "failed").
			Default("pending").
			Comment("Upload status of the artifact"),
		field.String("storage_path").
			Optional().
			Comment("Path to the artifact in cloud storage"),
		field.Time("created_at").
			Default(time.Now).
			Immutable(),
		field.Time("updated_at").
			Default(time.Now).
			UpdateDefault(time.Now),
		field.Int("version_id"),
	}
}

// Edges of the Artifact.
func (Artifact) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("version", Version.Type).
			Ref("artifacts").
			Field("version_id").
			Required().
			Unique(),
	}
}

// Indexes of the Artifact.
func (Artifact) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("version_id", "name").
			Unique(),
	}
}
