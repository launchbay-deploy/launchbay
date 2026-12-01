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

// Version holds the schema definition for the Version entity.
type Version struct {
	ent.Schema
}

// Fields of the Version.
func (Version) Fields() []ent.Field {
	return []ent.Field{
		field.Int("id").
			Unique().
			Immutable(),
		field.UUID("public_id", uuid.UUID{}).
			Default(uuid.New).
			Unique().
			Immutable(),
		field.String("version"),
		field.Bool("draft").
			Default(false).
			Comment("If true, version is in draft mode and bypasses validation"),
		field.Time("created_at").Default(time.Now),
		field.JSON("metadata", map[string]interface{}{}).Default(map[string]interface{}{}),
	}
}

// Edges of the Version.
func (Version) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("application", Application.Type).
			Ref("versions").
			Unique(),
		edge.To("deploys", Deploy.Type),
		// Deleting a version keeps the rollouts that deployed it; they just no
		// longer name it.
		edge.To("rollouts", Rollout.Type).
			Annotations(entsql.OnDelete(entsql.SetNull)),
		edge.To("current_for_dimensions", ApplicationCurrentVersion.Type),
		edge.To("artifacts", Artifact.Type),
	}
}

// Indexes of the Version.
func (Version) Indexes() []ent.Index {
	return []ent.Index{
		// Ensure version string is unique per application
		index.Fields("version").
			Edges("application").
			Unique(),
		// Listing an application's versions, and counting them, reads this
		// instead of the whole table; sorting one application's versions is
		// cheap. Not (application, created_at): Ent puts an index's fields
		// before its edges, and created_at first cannot narrow by application.
		index.Edges("application"),
	}
}
