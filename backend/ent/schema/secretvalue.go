package schema

import (
	"time"

	"entgo.io/ent"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// SecretValue holds the schema definition for the SecretValue entity.
//
// This is the storage of the built-in database backend, not part of the Secret
// record itself: a Secret says which backend and key holds its value, and for
// the database backend that value is a row here. A secret in any other backend
// has no row, which is what keeps "the record never holds the value" true.
//
// Ciphertext is AES-256-GCM under a key from the configured key ring. The key
// id is stored alongside so a rotation can add a key and re-encrypt in the
// background rather than migrate.
type SecretValue struct {
	ent.Schema
}

// Fields of the SecretValue.
func (SecretValue) Fields() []ent.Field {
	return []ent.Field{
		field.Int("id").
			Unique().
			Immutable(),
		field.String("backend_key").
			NotEmpty().
			Comment("address of this value within the database backend"),
		field.Bytes("ciphertext").
			Sensitive().
			Comment("AES-256-GCM sealed value, nonce prefixed"),
		field.String("key_id").
			NotEmpty().
			Comment("id of the key ring entry the ciphertext was written under"),
		field.Time("created_at").
			Default(time.Now).
			Immutable(),
		field.Time("updated_at").
			Default(time.Now).
			UpdateDefault(time.Now),
		field.Int("organization_id"),
	}
}

// Edges of the SecretValue.
func (SecretValue) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("organization", Organization.Type).
			Ref("secretvalues").
			Field("organization_id").
			Required().
			Unique(),
	}
}

// Indexes of the SecretValue.
func (SecretValue) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("organization_id", "backend_key").
			Unique(),
	}
}
