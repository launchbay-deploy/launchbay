package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// RolloutTarget holds the schema definition for the RolloutTarget entity.
//
// One deploy target of a rollout, at its place in the rollout's order, and
// what became of it: nothing yet, a deploy, or a refusal.
type RolloutTarget struct {
	ent.Schema
}

// Fields of the RolloutTarget.
func (RolloutTarget) Fields() []ent.Field {
	return []ent.Field{
		field.Int("id").
			Unique().
			Immutable(),
		field.Int("rollout_id").
			Immutable(),
		field.Int("position").
			Immutable().
			NonNegative().
			Comment("Place in the rollout's order, from zero"),
		field.JSON("targets", map[string]string{}).
			Immutable().
			Comment("The deploy target: a value on every dimension that applies to it"),
		field.Bool("started").
			Default(false).
			Comment("Set with the creation of this target's deploy, in the same transaction, and never cleared: the deploy may later be deleted, and the target must not then be deployed to again"),
		field.String("lock_key").
			Optional().
			Nillable().
			Unique().
			Comment("The application and deploy target, while the rollout has the target locked; nil once it is released. Unique, so no two rollouts can lock one deploy target"),
		field.String("refused_reason").
			Optional().
			Comment("Why this target's deploy was refused when its turn came"),
	}
}

// Edges of the RolloutTarget.
func (RolloutTarget) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("rollout", Rollout.Type).
			Ref("targets").
			Field("rollout_id").
			Required().
			Immutable().
			Unique(),
		// Deleting a rollout keeps its deploys; they just no longer name it.
		edge.To("deploy", Deploy.Type).
			Unique().
			Annotations(entsql.OnDelete(entsql.SetNull)),
	}
}

// Indexes of the RolloutTarget.
func (RolloutTarget) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("rollout_id", "position").Unique(),
	}
}
