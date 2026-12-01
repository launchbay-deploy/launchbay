package schema

import (
	"errors"
	"strings"

	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"github.com/google/uuid"
)

// User holds the schema definition for the User entity.
type User struct {
	ent.Schema
}

// Fields of the User.
func (User) Fields() []ent.Field {
	return []ent.Field{
		field.Int("id").
			Unique().
			Immutable(),
		field.UUID("public_id", uuid.UUID{}).
			Default(uuid.New).
			Unique().
			Immutable(),
		field.String("name").
			NotEmpty(),
		field.String("username").
			NotEmpty().
			Unique(),
		// The email this person signs in with at the identity provider, used
		// for linking. Stored lowercased so uniqueness ignores case.
		field.String("email").
			Optional().
			Nillable().
			Unique().
			NotEmpty().
			Validate(func(s string) error {
				if s != strings.ToLower(strings.TrimSpace(s)) {
					return errors.New("email must be trimmed and lowercased")
				}
				return nil
			}),
		field.Int("organization_id"),
	}
}

// Edges of the User.
func (User) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("organization", Organization.Type).
			Ref("users").
			Field("organization_id").
			Required().
			Unique(),
		// Deleting a user (removing a member) takes what is theirs with them:
		// the ways they sign in, their role assignments and settings. What
		// they did or made for the organization stays, no longer naming them:
		// the deploys and rollouts they started, and the API keys they
		// created, which belong to the organization and keep working.
		edge.To("identities", UserIdentity.Type).
			Annotations(entsql.OnDelete(entsql.Cascade)),
		edge.To("created_api_keys", APIKey.Type).
			Annotations(entsql.OnDelete(entsql.SetNull)),
		edge.To("role_assignments", RoleAssignment.Type).
			Annotations(entsql.OnDelete(entsql.Cascade)),
		edge.To("created_deploys", Deploy.Type).
			Annotations(entsql.OnDelete(entsql.SetNull)),
		edge.To("created_rollouts", Rollout.Type).
			Annotations(entsql.OnDelete(entsql.SetNull)),
		edge.To("settings", UserSettings.Type).
			Annotations(entsql.OnDelete(entsql.Cascade)),
		// Deleting a user ends their grants.
		edge.To("grants", Grant.Type).
			Annotations(entsql.OnDelete(entsql.Cascade)),
		edge.To("authorization_requests", AuthorizationRequest.Type).
			Annotations(entsql.OnDelete(entsql.Cascade)),
	}
}
