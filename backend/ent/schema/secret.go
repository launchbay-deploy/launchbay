package schema

import (
	"time"

	"entgo.io/ent"
	entsql "entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
	"github.com/google/uuid"
)

// Secret holds the schema definition for the Secret entity.
//
// A Secret is a named, opaque value owned by a scope, which a deploy step can
// reference by name. The row never holds the value: it records where the value
// lives (a backend and a key within it). Which deploy target gets which secret
// is a target variable's job, not the secret's. See backend/CONTEXT.md,
// adr/secrets/satellite-side-resolution.md and
// adr/target-variables/one-variable-model.md.
//
// The three scope columns are all present even though only application scope is
// writable today: resolution walks application, then application group, then
// organization, and the walk is the next thing to be built.
type Secret struct {
	ent.Schema
}

// Fields of the Secret.
func (Secret) Fields() []ent.Field {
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
			Comment("reference name, uppercase env-var style, unique per scope"),
		field.String("description").
			Default("").
			Comment("what the secret is for; never the value"),
		field.Enum("scope").
			Values("organization", "application_group", "application").
			Comment("which of the owning columns below is set"),
		field.String("backend").
			NotEmpty().
			Comment("name of the installation-level backend holding the value"),
		field.String("backend_type").
			Default("database").
			Comment("type of that backend, which chooses the resolver a satellite uses; recorded here so the worker need not hold the backend configuration"),
		field.String("backend_key").
			NotEmpty().
			Comment("address of the value within that backend; never the value"),
		field.Bool("managed").
			Default(true).
			Comment("true when Launchbay wrote the value (created), false when an existing key was registered"),
		field.Bool("verified").
			Default(true).
			Comment("whether the key was confirmed to hold a value when it was registered; always true for a created secret"),
		field.String("created_by").
			Default("").
			Comment("username of the user who created the secret"),
		field.String("updated_by").
			Default("").
			Comment("username of the user who last changed the secret or its value"),
		field.Time("created_at").
			Default(time.Now).
			Immutable(),
		field.Time("updated_at").
			Default(time.Now).
			UpdateDefault(time.Now),
		field.Int("organization_id"),
		field.Int("application_group_id").
			Optional().
			Nillable().
			Comment("set when scope is application_group"),
		field.Int("application_id").
			Optional().
			Nillable().
			Comment("set when scope is application"),
	}
}

// Edges of the Secret.
func (Secret) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("organization", Organization.Type).
			Ref("secrets").
			Field("organization_id").
			Required().
			Unique(),
		edge.From("applicationgroup", ApplicationGroup.Type).
			Ref("secrets").
			Field("application_group_id").
			Unique(),
		edge.From("application", Application.Type).
			Ref("secrets").
			Field("application_id").
			Unique(),
	}
}

// Indexes of the Secret.
//
// Within one scope a name is unique. Exactly one owner column is set for a
// scope (organization_id is always set, so the organization index is limited
// to organization-scoped rows), and each index covers its own scope's rows.
func (Secret) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("organization_id", "name").
			Unique().
			Annotations(entsql.IndexWhere("scope = 'organization'")).
			StorageKey("secret_organization_scope_name"),
		index.Fields("application_group_id", "name").
			Unique().
			Annotations(entsql.IndexWhere("scope = 'application_group'")).
			StorageKey("secret_application_group_scope_name"),
		index.Fields("application_id", "name").
			Unique().
			Annotations(entsql.IndexWhere("scope = 'application'")).
			StorageKey("secret_application_scope_name"),
	}
}
