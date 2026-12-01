package schema

import (
	"launchbay/internal/secretref"
	"time"

	"entgo.io/ent"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
	"github.com/google/uuid"
)

// Deploy holds the schema definition for the Deploy entity.
type Deploy struct {
	ent.Schema
}

// Fields of the Deploy.
func (Deploy) Fields() []ent.Field {
	return []ent.Field{
		field.Int("id").
			Unique().
			Immutable(),
		field.UUID("public_id", uuid.UUID{}).
			Default(uuid.New).
			Unique().
			Immutable(),
		field.Enum("status").
			Values("pending", "accepted", "running", "success", "failure", "cancelling", "cancelled").
			Default("pending"),
		field.Time("started").Default(time.Now),
		field.Time("finished").Optional(),
		field.JSON("targets", map[string]string{}).Comment("Key-value pairs representing deployment targets"),
		field.JSON("secret_references", []secretref.DeployReference{}).
			Optional().
			Comment("secrets the step sequence referenced, resolved when the deploy was created: name, winning secret, scope, backend and placeholder token; never a value or key"),
		field.JSON("variables", map[string]any{}).
			Optional().
			Comment("Template variables available during step execution (initialized from targets)"),
		field.Text("step_sequence_definition").
			Optional().
			Comment("JSON copy of the step sequence at deploy time"),
		field.JSON("hook_statuses", map[string]string{}).
			Optional().
			Comment("Status of each hook: {pre: pending, execute: running, post: success, onFailure: skipped}"),
		field.String("current_hook").
			Optional().
			Comment("Currently executing hook name"),
		field.Int("current_step_index").
			Default(0).
			Comment("Index of currently executing step within hook"),
		field.Int("created_by_user_id").
			Optional().
			Nillable().
			Comment("User who initiated the deploy (nil for API key deploys)"),
		field.String("forced_reason").
			Optional().
			Nillable().
			Comment("Why the deploy was forced past its deployment requirements; nil unless it was"),
		field.JSON("forced_deployment_rules", []string{}).
			Optional().
			Comment("Names of the deployment rules a forced deploy broke"),
		field.String("forced_by").
			Optional().
			Comment("Who forced the deploy, as shown: a user's name, or an API key's prefix"),
		field.Int("connected_app_id").
			Optional().
			Nillable().
			Comment("Connected app the user started the deploy through, when made under a grant (nil otherwise)"),
		field.Int("rollout_target_id").
			Optional().
			Nillable().
			Unique().
			Comment("The rollout's deploy target this deploy was created for; nil for a deploy made on its own"),
	}
}

// Edges of the Deploy.
func (Deploy) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("application", Application.Type).
			Ref("deploys").
			Unique(),
		edge.From("version", Version.Type).
			Ref("deploys").
			Unique(),
		edge.From("created_by", User.Type).
			Ref("created_deploys").
			Field("created_by_user_id").
			Unique(),
		// Deleting the connected app keeps its deploys; they just no longer
		// name it.
		edge.From("connected_app", ConnectedApp.Type).
			Ref("deploys").
			Field("connected_app_id").
			Unique(),
		edge.From("rollout_target", RolloutTarget.Type).
			Ref("deploy").
			Field("rollout_target_id").
			Unique(),
		edge.To("satellite_jobs", SatelliteJob.Type),
		edge.To("steps", DeployStep.Type),
		edge.To("current_for_dimensions", ApplicationCurrentVersion.Type),
		edge.To("deploy_logs", DeployLog.Type),
		edge.To("log_lines", LogLine.Type),
	}
}

// Indexes of the Deploy.
func (Deploy) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("started"),
		index.Fields("status"),
	}
}
