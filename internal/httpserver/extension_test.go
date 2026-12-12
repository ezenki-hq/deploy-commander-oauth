package httpserver

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/ezenki-hq/deploy-commander-oauth/internal/commander"
	"github.com/ezenki-hq/deploy-commander-oauth/internal/oauth"
	"github.com/google/uuid"
)

type fakeTokens struct{ got oauth.Identity }

func (f *fakeTokens) GetToken(_ context.Context, id oauth.Identity, _ string) (any, error) {
	f.got = id
	return map[string]any{"access_token": "access"}, nil
}
func (f *fakeTokens) GetTokenStatus(context.Context, oauth.Identity, string) (any, error) {
	return nil, nil
}
func (f *fakeTokens) ListTokens(context.Context, oauth.Identity, int, string) (any, error) {
	return nil, nil
}
func (f *fakeTokens) RemoveToken(context.Context, oauth.Identity, string) (any, error) {
	return nil, nil
}

type testReplay struct{ ids map[uuid.UUID]bool }

func (r testReplay) ClaimExtensionRequest(_ context.Context, id uuid.UUID, _, _ time.Time) error {
	if r.ids[id] {
		return commander.ErrReplayed
	}
	r.ids[id] = true
	return nil
}
func TestExtensionHandlerUsesOnlySignedIdentity(t *testing.T) {
	key := []byte("shared-key")
	managerID, callerID := uuid.New(), uuid.New()
	tokens := &fakeTokens{}
	handler := &ExtensionHandler{Tokens: tokens, Verification: commander.Config{SigningKey: key, ExtensionManagerID: managerID, Replay: testReplay{ids: map[uuid.UUID]bool{}}}}
	body, _ := json.Marshal(map[string]any{"extension_manager_id": managerID, "calling_manager_id": callerID, "user": map[string]string{"id": "Human.Exact"}, "metadata": map[string]any{"operation": "get_token", "token_name": "cloud"}, "request_id": uuid.New(), "issued_at": time.Now().UTC()})
	mac := hmac.New(sha256.New, key)
	mac.Write(body)
	signature := "sha256=" + hex.EncodeToString(mac.Sum(nil))
	req := httptest.NewRequest("POST", "/commander/extensions/oauth", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	req.Header.Set("X-Commander-Extension-Signature", signature)
	res := httptest.NewRecorder()
	handler.ServeHTTP(res, req)
	if res.Code != 200 {
		t.Fatalf("status=%d body=%s", res.Code, res.Body.String())
	}
	if tokens.got.UserID != "Human.Exact" || tokens.got.CallingManagerID != callerID || tokens.got.TokenName != "cloud" {
		t.Fatalf("dispatch identity=%+v", tokens.got)
	}
}
func TestExtensionMetadataCannotOverrideIdentityAndIsStrict(t *testing.T) {
	metadata := map[string]json.RawMessage{"operation": json.RawMessage(`"get_token"`), "token_name": json.RawMessage(`"x"`), "user_id": json.RawMessage(`"forged"`)}
	var req struct {
		Name string `json:"token_name"`
	}
	if err := decodeMetadata(metadata, &req); err == nil {
		t.Fatal("accepted unknown identity field")
	}
}
