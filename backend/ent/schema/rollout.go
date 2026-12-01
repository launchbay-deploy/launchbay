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

// Rollout holds the schema definition for the Rollout entity.
//
// One request to take one version of one application to several deploy
// targets, in an order its creator gives. It names its deploy targets when it
// is created; each deploy comes into being when its turn comes. See "Rollout"
// in the backend glossary and adr/rollouts/rollouts.md.
type Rollout struct {
	ent.Schema
}

// Fields of the Rollout.
func (Rollout) Fields() []ent.Field {
	return []ent.Field{
		field.Int("id").
			Unique().
			Immutable(),
		field.UUID("public_id", uuid.UUID{}).
			Default(uuid.New).
			Unique().
			Immutable(),
		field.Int("organization_id").
			Immutable(),
		field.Int("application_id").
			Immutable(),
		field.Int("version_id").
			Optional().
			Nillable().
			Comment("The version being rolled out; nil once that version is deleted"),
		field.Enum("mode").
			Values("all_at_once", "one_at_a_time").
			Immutable(),
		field.Enum("on_failure").
			Values("stop", "continue").
			Immutable().
			Comment("What the rollout does when a deploy target's deploy does not succeed"),
		field.Enum("status").
			Values("running", "stopping", "stopped", "succeeded", "failed").
			Default("running"),
		field.Time("created_at").
			Default(time.Now).
			Immutable(),
		field.Time("finished").
			Optional().
			Nillable(),
		field.String("ended_reason").
			Optional().
			Comment("Why a rollout that did not succeed ended, and at which deploy target"),
		field.String("stopped_by").
			Optional().
			Comment("Who told the rollout to stop, as shown: a user's name, or an API key's prefix"),
		field.String("force_reason").
			Optional().
			Nillable().
			Comment("The reason every deploy of the rollout is forced with; nil when the rollout does not force"),
		field.Enum("created_by_kind").
			Values("user", "api_key").
			Immutable().
			Comment("Whether a user or an API key created the rollout; its deploys are created as the same"),
		field.Int("created_by_user_id").
			Optional().
			Nillable().
			Comment("User who created the rollout (nil for an API key, or once the user is deleted)"),
		field.Int("connected_app_id").
			Optional().
			Nillable().
			Comment("Connected app the user created the rollout through, when made under a grant"),
		field.String("api_key_prefix").
			Optional().
			Comment("Prefix of the API key that created the rollout, when no user did"),
	}
}

// Edges of the Rollout.
func (Rollout) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("organization", Organization.Type).
			Ref("rollouts").
			Field("organization_id").
			Required().
			Immutable().
			Unique(),
		edge.From("application", Application.Type).
			Ref("rollouts").
			Field("application_id").
			Required().
			Immutable().
			Unique(),
		edge.From("version", Version.Type).
			Ref("rollouts").
			Field("version_id").
			Unique(),
		edge.From("created_by", User.Type).
			Ref("created_rollouts").
			Field("created_by_user_id").
			Unique(),
		edge.From("connected_app", ConnectedApp.Type).
			Ref("rollouts").
			Field("connected_app_id").
			Unique(),
		edge.To("targets", RolloutTarget.Type).
			Annotations(entsql.OnDelete(entsql.Cascade)),
	}
}

// Indexes of the Rollout.
func (Rollout) Indexes() []ent.Index {
	return []ent.Index{
		// The worker asks for the rollouts that have not ended.
		index.Fields("status"),
		index.Fields("application_id", "created_at"),
	}
}
