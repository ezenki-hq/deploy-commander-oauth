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

// OAuthToken is the current authorization for one caller/user/name tuple.
type OAuthToken struct{ ent.Schema }

func (OAuthToken) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("id", uuid.UUID{}).Default(uuid.New), field.UUID("authorization_id", uuid.UUID{}).Unique(),
		field.String("user_id").NotEmpty().MaxLen(255), field.UUID("calling_manager_id", uuid.UUID{}), field.String("token_name").NotEmpty().MaxLen(128),
		field.Bytes("access_ciphertext"), field.Bytes("refresh_ciphertext").Optional().Nillable(), field.Bytes("refresh_config_ciphertext"),
		field.String("token_type").Default("Bearer"), field.JSON("granted_scopes", []string{}).Default([]string{}),
		field.Time("expires_at").Optional().Nillable(), field.Bool("automatic_refresh").Default(false), field.Time("next_refresh_at").Optional().Nillable(),
		field.Enum("status").Values("authorized", "reauthorization_required").Default("authorized"), field.Time("last_refresh_at").Optional().Nillable(),
		field.Enum("last_refresh_error").Values("network_error", "rate_limited", "provider_unavailable", "invalid_grant", "invalid_client", "invalid_response", "missing_refresh_token").Optional().Nillable(),
		field.String("callback_url").NotEmpty(), field.Time("created_at").Default(time.Now).Immutable(), field.Time("updated_at").Default(time.Now).UpdateDefault(time.Now),
	}
}
func (OAuthToken) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("user_id", "calling_manager_id", "token_name").Unique(),
		index.Fields("next_refresh_at", "id").Annotations(entsql.IndexWhere("automatic_refresh = true AND status = 'authorized' AND next_refresh_at IS NOT NULL")),
	}
}
func (OAuthToken) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Checks(map[string]string{
		"oauth_token_refresh_schedule_requires_credentials": "next_refresh_at IS NULL OR refresh_ciphertext IS NOT NULL",
		"oauth_token_granted_scopes_array":                  "jsonb_typeof(granted_scopes) = 'array'",
		"oauth_token_identity_bytes":                        "octet_length(user_id) BETWEEN 1 AND 255 AND octet_length(token_name) BETWEEN 1 AND 128",
	})}
}
