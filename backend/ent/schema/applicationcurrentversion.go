package schema

import (
	"time"

	"entgo.io/ent"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// ApplicationCurrentVersion holds the schema definition for tracking the current
// deployed version for each dimension combination of an application.
type ApplicationCurrentVersion struct {
	ent.Schema
}

// Fields of the ApplicationCurrentVersion.
func (ApplicationCurrentVersion) Fields() []ent.Field {
	return []ent.Field{
		field.Int("id").
			Unique().
			Immutable(),
		field.Int("application_id"),
		field.JSON("dimension_combination", map[string]string{}).
			Comment("The dimension combination for which this version is current, e.g., {\"env\":\"prod\",\"region\":\"us\"}"),
		field.Int("current_version_id").
			Comment("The current version ID for this dimension combination"),
		field.Int("current_deploy_id").
			Comment("The deploy ID that made this version current"),
		field.Time("updated_at").
			Default(time.Now).
			UpdateDefault(time.Now).
			Comment("Timestamp when this current version was last updated"),
		field.Time("created_at").
			Default(time.Now).
			Immutable().
			Comment("Timestamp when this current version tracking was created"),
	}
}

// Edges of the ApplicationCurrentVersion.
func (ApplicationCurrentVersion) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("application", Application.Type).
			Ref("current_versions").
			Field("application_id").
			Required().
			Unique(),
		edge.From("version", Version.Type).
			Ref("current_for_dimensions").
			Field("current_version_id").
			Required().
			Unique(),
		edge.From("deploy", Deploy.Type).
			Ref("current_for_dimensions").
			Field("current_deploy_id").
			Required().
			Unique(),
	}
}

// Indexes of the ApplicationCurrentVersion.
func (ApplicationCurrentVersion) Indexes() []ent.Index {
	return []ent.Index{
		// Ensure only one current version per application and dimension combination
		index.Fields("application_id", "dimension_combination").
			Unique(),
	}
}
