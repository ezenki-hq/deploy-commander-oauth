package commander

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
)

const MaxExtensionBody = 1 << 20

var ErrReplayed = errors.New("extension request replayed")
var ErrInvalidExtension = errors.New("invalid extension request")
var ErrHumanIdentityRequired = errors.New("verified human identity required")
var ErrReplayUnavailable = errors.New("replay protection unavailable")

type ReplayClaimer interface {
	ClaimExtensionRequest(context.Context, uuid.UUID, time.Time, time.Time) error
}
type Config struct {
	SigningKey         []byte
	ExtensionManagerID uuid.UUID
	Replay             ReplayClaimer
	Now                func() time.Time
}
type VerifiedExtension struct {
	ExtensionManagerID uuid.UUID                  `json:"extension_manager_id"`
	CallingManagerID   uuid.UUID                  `json:"calling_manager_id"`
	User               User                       `json:"user"`
	Metadata           map[string]json.RawMessage `json:"metadata"`
	RequestID          uuid.UUID                  `json:"request_id"`
	IssuedAt           time.Time                  `json:"issued_at"`
}
type User struct {
	ID string `json:"id"`
}

func VerifyExtension(ctx context.Context, raw []byte, signature string, cfg Config) (*VerifiedExtension, error) {
	if len(raw) > MaxExtensionBody || len(raw) == 0 || len(cfg.SigningKey) == 0 || cfg.ExtensionManagerID == uuid.Nil || cfg.Replay == nil {
		return nil, ErrInvalidExtension
	}
	parts := strings.Split(signature, "=")
	if len(parts) != 2 || parts[0] != "sha256" {
		return nil, ErrInvalidExtension
	}
	given, err := hex.DecodeString(parts[1])
	if err != nil || len(given) != sha256.Size {
		return nil, ErrInvalidExtension
	}
	mac := hmac.New(sha256.New, cfg.SigningKey)
	_, _ = mac.Write(raw)
	if !hmac.Equal(given, mac.Sum(nil)) {
		return nil, ErrInvalidExtension
	}
	var env VerifiedExtension
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&env); err != nil {
		return nil, ErrInvalidExtension
	}
	if env.ExtensionManagerID != cfg.ExtensionManagerID || env.CallingManagerID == uuid.Nil || env.RequestID == uuid.Nil || env.Metadata == nil {
		return nil, ErrInvalidExtension
	}
	for key := range env.Metadata {
		if key == "user" || key == "user_id" || key == "calling_manager_id" || key == "extension_manager_id" {
			return nil, ErrInvalidExtension
		}
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	now := cfg.Now().UTC()
	env.IssuedAt = env.IssuedAt.UTC()
	if env.IssuedAt.IsZero() || env.IssuedAt.Before(now.Add(-60*time.Second)) || env.IssuedAt.After(now.Add(60*time.Second)) {
		return nil, ErrInvalidExtension
	}
	if err := cfg.Replay.ClaimExtensionRequest(ctx, env.RequestID, now, now.Add(2*time.Minute)); err != nil {
		if errors.Is(err, ErrReplayed) {
			return nil, ErrReplayed
		}
		var sqlErr interface{ SQLState() string }
		if errors.As(err, &sqlErr) && sqlErr.SQLState() == "23505" {
			return nil, ErrReplayed
		}
		return nil, fmt.Errorf("%w", ErrReplayUnavailable)
	}
	if env.User.ID == "" || len(env.User.ID) > 255 || !utf8.ValidString(env.User.ID) || strings.ContainsRune(env.User.ID, 0) {
		return nil, ErrHumanIdentityRequired
	}
	return &env, nil
}
