package schema

import (
	"time"

	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
	"github.com/google/uuid"
)

// OAuthState stores a short-lived, single-use authorization attempt.
type OAuthState struct{ ent.Schema }

func (OAuthState) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("id", uuid.UUID{}).Default(uuid.New),
		field.String("user_id").NotEmpty().MaxLen(255),
		field.UUID("calling_manager_id", uuid.UUID{}),
		field.String("token_name").NotEmpty().MaxLen(128),
		field.Enum("phase").Values("pending", "browser_bound", "exchanging", "succeeded", "denied", "failed", "cancelled", "superseded").Default("pending"),
		field.Bytes("launch_digest").Optional().Nillable(),
		field.Bytes("state_digest").Optional().Nillable(),
		field.Bytes("browser_digest").Optional().Nillable(),
		field.String("callback_url").NotEmpty(),
		field.Bytes("flow_ciphertext").Optional().Nillable(),
		field.Time("expires_at"), field.Time("claimed_at").Optional().Nillable(),
		field.Time("created_at").Default(time.Now).Immutable(), field.Time("updated_at").Default(time.Now).UpdateDefault(time.Now),
	}
}
func (OAuthState) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("launch_digest").Unique().Annotations(entsql.IndexWhere("launch_digest IS NOT NULL")),
		index.Fields("state_digest").Unique().Annotations(entsql.IndexWhere("state_digest IS NOT NULL")),
		index.Fields("user_id", "calling_manager_id", "token_name").Unique().Annotations(entsql.IndexWhere("phase IN ('pending', 'browser_bound', 'exchanging')")),
		index.Fields("expires_at", "id"),
	}
}
func (OAuthState) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Checks(map[string]string{
		"oauth_state_digest_lengths": "(launch_digest IS NULL OR octet_length(launch_digest) = 32) AND (state_digest IS NULL OR octet_length(state_digest) = 32) AND (browser_digest IS NULL OR octet_length(browser_digest) = 32)",
		"oauth_state_identity_bytes": "octet_length(user_id) BETWEEN 1 AND 255 AND octet_length(token_name) BETWEEN 1 AND 128",
	})}
}
