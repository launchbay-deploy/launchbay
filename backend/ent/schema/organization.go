package schema

import (
	"regexp"

	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"github.com/google/uuid"
)

// Organization holds the schema definition for the Organization entity.
type Organization struct {
	ent.Schema
}

// Fields of the Organization.
func (Organization) Fields() []ent.Field {
	return []ent.Field{
		field.Int("id").
			Unique().
			Immutable(),
		field.UUID("public_id", uuid.UUID{}).
			Default(uuid.New).
			Unique().
			Immutable(),
		// The organization's slug. It appears in frontend URLs, so it is globally
		// unique, restricted to URL-safe characters, and immutable once set.
		//
		// Immutability is what makes it safe to address organizations by name:
		// a rename would break every link ever shared. Renaming is done through
		// display_name, which carries the human-readable label.
		//
		// The pattern forbids leading, trailing and consecutive hyphens. The
		// 63-character ceiling is the DNS label limit, which keeps a
		// per-organization subdomain possible later without a second migration.
		field.String("name").
			NotEmpty().
			MinLen(2).
			MaxLen(63).
			Match(regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)).
			Unique().
			Immutable(),
		field.String("display_name").
			NotEmpty(),
	}
}

// Edges of the Organization.
func (Organization) Edges() []ent.Edge {
	return []ent.Edge{
		edge.To("users", User.Type),
		edge.To("dimension_groups", DimensionGroup.Type),
		edge.To("applicationgroups", ApplicationGroup.Type),
		edge.To("secrets", Secret.Type),
		edge.To("secretvalues", SecretValue.Type),
		edge.To("satellites", Satellite.Type),
		edge.To("open_values", OpenValue.Type).
			Annotations(entsql.OnDelete(entsql.Cascade)),
		edge.To("rollouts", Rollout.Type).
			Annotations(entsql.OnDelete(entsql.Cascade)),
		edge.To("deploy_freezes", DeployFreeze.Type).
			Annotations(entsql.OnDelete(entsql.Cascade)),
		edge.To("satellite_jobs", SatelliteJob.Type),
		edge.To("connections", Connection.Type),
		edge.To("step_type_registries", StepTypeRegistry.Type),
		edge.To("api_keys", APIKey.Type),
		edge.To("organization_backends", OrganizationBackend.Type),
		edge.To("roles", Role.Type),
		edge.To("role_assignments", RoleAssignment.Type),
		edge.To("satellite_tokens", SatelliteToken.Type),
		edge.To("user_settings", UserSettings.Type),
		edge.To("grants", Grant.Type).
			Annotations(entsql.OnDelete(entsql.Cascade)),
		edge.To("authorization_requests", AuthorizationRequest.Type).
			Annotations(entsql.OnDelete(entsql.Cascade)),
		edge.To("retired_refresh_tokens", RetiredRefreshToken.Type).
			Annotations(entsql.OnDelete(entsql.Cascade)),
	}
}
