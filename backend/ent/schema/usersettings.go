package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"github.com/google/uuid"
)

// UserSettings holds the schema definition for the UserSettings entity.
type UserSettings struct {
	ent.Schema
}

// Fields of the UserSettings.
func (UserSettings) Fields() []ent.Field {
	return []ent.Field{
		field.Int("id").
			Unique().
			Immutable(),
		field.UUID("public_id", uuid.UUID{}).
			Default(uuid.New).
			Unique().
			Immutable(),
		field.Enum("date_format").
			Values("browser", "iso8601", "us", "eu", "dot", "friendly").
			Default("browser"),
		field.Enum("clock_format").
			Values("browser", "24h", "12h").
			Default("browser"),
		field.Enum("timezone").
			Values("browser", "utc", "offset").
			Default("browser"),
		field.Int("timezone_offset_hours").
			Default(0),
		// "system" follows the operating system; the frontend resolves it.
		field.Enum("theme").
			Values("system", "light", "dark").
			Default("system"),
		field.String("default_location").
			Optional().
			Nillable(),
		field.Int("user_id").
			Unique(),
		field.Int("organization_id"),
	}
}

// Edges of the UserSettings.
func (UserSettings) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("user", User.Type).
			Ref("settings").
			Field("user_id").
			Required().
			Unique(),
		edge.From("organization", Organization.Type).
			Ref("user_settings").
			Field("organization_id").
			Required().
			Unique(),
	}
}
