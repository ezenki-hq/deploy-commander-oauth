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

func (f *fakeTokens) GetToken(_ context.Context, id oauth.Identity, name string) (any, error) {
	f.got = id
	f.got.TokenName = name
	return map[string]any{"access_token": "access"}, nil
}
func (f *fakeTokens) GetTokenStatus(_ context.Context, id oauth.Identity, name string) (any, error) {
	f.got = id
	f.got.TokenName = name
	return map[string]any{"token_name": name, "status": "authorized"}, nil
}
func (f *fakeTokens) ListTokens(_ context.Context, id oauth.Identity, _ int, _ string) (any, error) {
	f.got = id
	return map[string]any{"items": []any{}, "next_cursor": nil}, nil
}
func (f *fakeTokens) RemoveToken(_ context.Context, id oauth.Identity, name string) (any, error) {
	f.got = id
	f.got.TokenName = name
	return map[string]any{"removed": true, "pending_authorization_cancelled": false, "revocation": "unsupported"}, nil
}

func TestExtensionHandlerDispatchesEachTokenLifecycleCommand(t *testing.T) {
	tokens := &fakeTokens{}
	h := &ExtensionHandler{Tokens: tokens}
	identity := oauth.Identity{UserID: "verified-human", CallingManagerID: uuid.New()}
	for _, operation := range []string{"get_token", "get_token_status", "remove_token", "list_tokens"} {
		t.Run(operation, func(t *testing.T) {
			metadata := map[string]json.RawMessage{"operation": json.RawMessage(`"` + operation + `"`)}
			if operation == "list_tokens" {
				metadata["limit"] = json.RawMessage(`25`)
				metadata["cursor"] = json.RawMessage(`"cursor"`)
			} else {
				metadata["token_name"] = json.RawMessage(`"deploy-key"`)
			}
			body, status, err := h.dispatch(context.Background(), identity, metadata)
			if err != nil || status != 200 || body == nil {
				t.Fatalf("dispatch result status=%d body=%v err=%v", status, body, err)
			}
			if tokens.got.UserID != identity.UserID || tokens.got.CallingManagerID != identity.CallingManagerID {
				t.Fatalf("command identity changed: %+v", tokens.got)
			}
			if operation != "list_tokens" && tokens.got.TokenName != "deploy-key" {
				t.Fatalf("token name=%q", tokens.got.TokenName)
			}
		})
	}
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
