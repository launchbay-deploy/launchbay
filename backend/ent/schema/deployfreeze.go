package schema

import (
	"time"

	"entgo.io/ent"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
	"github.com/google/uuid"
)

// DeployFreeze holds the schema definition for the DeployFreeze entity.
//
// While it exists, nothing can be deployed to the application's deploy
// targets it covers. It is lifted by deleting it, and never edited, so who
// froze what and why is always what was true when it was created. See "Deploy
// Freeze" in the backend glossary.
type DeployFreeze struct {
	ent.Schema
}

// Fields of the DeployFreeze.
func (DeployFreeze) Fields() []ent.Field {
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
		field.JSON("dimensions", map[string][]string{}).
			Immutable().
			Comment("The deploy targets it covers, as a deployment rule's match names them: values of one dimension are alternatives, and every dimension named must match. Empty for every deploy target"),
		field.String("reason").
			NotEmpty().
			Immutable(),
		field.String("created_by").
			Immutable().
			Comment("Who created it, as it is shown: a username, or an API key's prefix"),
		field.Time("created_at").
			Default(time.Now).
			Immutable(),
	}
}

// Edges of the DeployFreeze.
func (DeployFreeze) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("organization", Organization.Type).
			Ref("deploy_freezes").
			Field("organization_id").
			Required().
			Immutable().
			Unique(),
		edge.From("application", Application.Type).
			Ref("deploy_freezes").
			Field("application_id").
			Required().
			Immutable().
			Unique(),
	}
}

// Indexes of the DeployFreeze.
func (DeployFreeze) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("application_id"),
	}
}
