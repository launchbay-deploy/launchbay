package schema

import (
	"context"
	"strings"

	gen "launchbay/ent"
	"launchbay/ent/hook"
	"launchbay/internal/targetvar"

	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
	"github.com/google/uuid"
)

// Application holds the schema definition for the Application entity.
type Application struct {
	ent.Schema
}

// Fields of the Application.
func (Application) Fields() []ent.Field {
	return []ent.Field{
		field.Int("id").
			Unique().
			Immutable(),
		field.UUID("public_id", uuid.UUID{}).
			Default(uuid.New).
			Unique().
			Immutable(),
		field.String("name"),
		// Optional only so the column can be added to a table that already
		// has rows; the migration fills those in, and a hook sets it on every
		// write after that.
		field.String("name_key").
			Optional().
			Comment("The name as it is compared for uniqueness: trimmed and lowercased. Set by a hook; never written directly."),
		field.Int("dimension_group_id"),
		field.JSON("step_sequence_definition", map[string]interface{}{}).
			Optional().
			Comment("JSON structure defining the step sequence for deploy/undeploy operations"),
		field.JSON("version_requirements", map[string]interface{}{}).
			Optional().
			Comment("JSON structure defining requirements for version creation (version type and metadata requirements). A semver version type also makes the application order its versions by semver; without one they are ordered by creation."),
		field.String("shading_key").
			Optional().
			Nillable().
			Comment("The Shading Key: the version metadata key whose value the release tree shades versions by. One of the keys the version requirements declare; nil for no shading."),
		field.String("linkage_key").
			Optional().
			Nillable().
			Comment("The Linkage Key: the version metadata key whose equal values mark two versions as the same build, which the release tree links. One of the keys the version requirements declare; nil for no linkage."),
		field.String("info_url_key").
			Optional().
			Nillable().
			Comment("The Info URL Key: the version metadata key whose value, an http or https address, has more about a version. Free text, not tied to the version requirements; nil for none."),
		field.Bool("allow_forced_deploys").
			Default(false).
			Comment("Whether a deploy may be forced past the deployment requirements, with a reason; off by default"),
		field.JSON("deployment_requirements", map[string]interface{}{}).
			Optional().
			Comment("JSON structure defining requirements for deploying versions to dimension combinations"),
		field.JSON("target_variables", []targetvar.TargetVariable{}).
			Optional().
			Comment("The application's target variables: named values whose value depends on the deploy target. Replaced as one document."),
	}
}

// Edges of the Application.
func (Application) Edges() []ent.Edge {
	return []ent.Edge{
		edge.To("secrets", Secret.Type),
		edge.From("applicationgroup", ApplicationGroup.Type).
			Ref("applications").
			// setting the edge to unique, ensure
			// that a car can have only one owner.
			Unique(),
		edge.From("dimensiongroup", DimensionGroup.Type).
			Ref("applications").
			Field("dimension_group_id").
			Required().
			Unique(),
		edge.To("versions", Version.Type),
		edge.To("deploys", Deploy.Type),
		edge.To("current_versions", ApplicationCurrentVersion.Type),
		edge.To("open_values", OpenValue.Type).
			Annotations(entsql.OnDelete(entsql.Cascade)),
		edge.To("rollouts", Rollout.Type).
			Annotations(entsql.OnDelete(entsql.Cascade)),
		edge.To("deploy_freezes", DeployFreeze.Type).
			Annotations(entsql.OnDelete(entsql.Cascade)),
	}
}

// Indexes of the Application.
func (Application) Indexes() []ent.Index {
	return []ent.Index{
		// Names are unique within an application group ignoring case,
		// because applications are also looked up by name ignoring case.
		index.Fields("name_key").
			Edges("applicationgroup").
			Unique(),
	}
}

// Hooks of the Application.
func (Application) Hooks() []ent.Hook {
	return []ent.Hook{
		// name_key follows name on every write, whoever does the writing, so
		// the unique index on it holds for the seeder and tests as much as
		// for the API.
		hook.On(func(next ent.Mutator) ent.Mutator {
			return hook.ApplicationFunc(func(ctx context.Context, m *gen.ApplicationMutation) (ent.Value, error) {
				if name, ok := m.Name(); ok {
					m.SetNameKey(ApplicationNameKey(name))
				}
				return next.Mutate(ctx, m)
			})
		}, ent.OpCreate|ent.OpUpdate|ent.OpUpdateOne),
	}
}

// ApplicationNameKey is how an application's name is compared for
// uniqueness: trimmed and lowercased.
func ApplicationNameKey(name string) string {
	return strings.ToLower(strings.TrimSpace(name))
}
