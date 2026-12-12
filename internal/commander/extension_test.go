package commander

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
)

type replayMemory struct {
	mu  sync.Mutex
	ids map[uuid.UUID]bool
}

func (r *replayMemory) ClaimExtensionRequest(_ context.Context, id uuid.UUID, _, _ time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.ids[id] {
		return ErrReplayed
	}
	r.ids[id] = true
	return nil
}
func TestVerifyExtensionAuthenticatesExactBytesAndClaimsOnce(t *testing.T) {
	key := []byte("signing-key")
	manager := uuid.New()
	request := uuid.New()
	env := map[string]any{"extension_manager_id": manager, "calling_manager_id": uuid.New(), "user": map[string]any{"id": "human"}, "metadata": map[string]any{"operation": "list_tokens"}, "request_id": request, "issued_at": time.Now().UTC().Format(time.RFC3339Nano)}
	raw, _ := json.Marshal(env)
	sig := signature(key, raw)
	replay := &replayMemory{ids: map[uuid.UUID]bool{}}
	verify := func(body []byte, s string) (*VerifiedExtension, error) {
		return VerifyExtension(context.Background(), body, s, Config{SigningKey: key, ExtensionManagerID: manager, Replay: replay, Now: time.Now})
	}
	if _, err := verify(raw, sig); err != nil {
		t.Fatal(err)
	}
	if _, err := verify(raw, sig); err == nil {
		t.Fatal("accepted duplicate request id")
	}
	if _, err := verify(append(raw, ' '), sig); err == nil {
		t.Fatal("accepted signature over different bytes")
	}
	wrong := uuid.New()
	env["extension_manager_id"] = wrong
	changed, _ := json.Marshal(env)
	if _, err := VerifyExtension(context.Background(), changed, signature(key, changed), Config{SigningKey: key, ExtensionManagerID: manager, Replay: &replayMemory{ids: map[uuid.UUID]bool{}}}); err == nil {
		t.Fatal("accepted wrong recipient")
	}
}

func TestVerifyExtensionRejectsMissingUserBadTimesOversizeAndMetadataIdentity(t *testing.T) {
	key := []byte("key")
	manager := uuid.New()
	now := time.Now().UTC()
	replay := func() *replayMemory { return &replayMemory{ids: map[uuid.UUID]bool{}} }
	makeBody := func(user any, issued time.Time, metadata map[string]any) []byte {
		m := map[string]any{"extension_manager_id": manager, "calling_manager_id": uuid.New(), "user": user, "metadata": metadata, "request_id": uuid.New(), "issued_at": issued.Format(time.RFC3339Nano)}
		b, _ := json.Marshal(m)
		return b
	}
	verify := func(body []byte) (*VerifiedExtension, error) {
		return VerifyExtension(context.Background(), body, signature(key, body), Config{SigningKey: key, ExtensionManagerID: manager, Replay: replay(), Now: func() time.Time { return now }})
	}
	if _, err := verify(makeBody(nil, now, map[string]any{"operation": "list_tokens"})); err != ErrHumanIdentityRequired {
		t.Fatalf("missing user error=%v", err)
	}
	for _, issued := range []time.Time{now.Add(-time.Minute - time.Second), now.Add(time.Minute + time.Second)} {
		if _, err := verify(makeBody(map[string]string{"id": "person"}, issued, map[string]any{"operation": "list_tokens"})); err == nil {
			t.Fatal("accepted timestamp outside window")
		}
	}
	if _, err := verify(make([]byte, MaxExtensionBody+1)); err == nil {
		t.Fatal("accepted oversized body")
	}
	if _, err := verify(makeBody(map[string]string{"id": "person"}, now, map[string]any{"operation": "get_token", "user_id": "forged"})); err == nil {
		t.Fatal("accepted identity override in metadata")
	}
}

func TestConcurrentDuplicateRequestClaimsOnlyOnce(t *testing.T) {
	key := []byte("key")
	manager := uuid.New()
	request := uuid.New()
	body, _ := json.Marshal(map[string]any{"extension_manager_id": manager, "calling_manager_id": uuid.New(), "user": map[string]string{"id": "human"}, "metadata": map[string]string{"operation": "list_tokens"}, "request_id": request, "issued_at": time.Now().UTC()})
	sig := signature(key, body)
	replay := &replayMemory{ids: map[uuid.UUID]bool{}}
	var wg sync.WaitGroup
	var mu sync.Mutex
	success := 0
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := VerifyExtension(context.Background(), body, sig, Config{SigningKey: key, ExtensionManagerID: manager, Replay: replay}); err == nil {
				mu.Lock()
				success++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if success != 1 {
		t.Fatalf("accepted %d copies of the same request", success)
	}
}
func signature(key, body []byte) string {
	mac := hmac.New(sha256.New, key)
	mac.Write(body)
	return "sha256=" + hex.EncodeToString(mac.Sum(nil))
}
