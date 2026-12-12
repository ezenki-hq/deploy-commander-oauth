package schema

import (
	"time"

	"entgo.io/ent"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
	"github.com/google/uuid"
)

// ExtensionRequest prevents replay of signed extension requests.
type ExtensionRequest struct{ ent.Schema }

func (ExtensionRequest) Fields() []ent.Field {
	return []ent.Field{field.UUID("id", uuid.UUID{}), field.Time("created_at").Default(time.Now).Immutable(), field.Time("expires_at")}
}
func (ExtensionRequest) Indexes() []ent.Index { return []ent.Index{index.Fields("expires_at", "id")} }
