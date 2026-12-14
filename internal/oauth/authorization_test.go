package oauth

import (
	"context"
	"encoding/base64"
	"errors"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ezenki-hq/deploy-commander-oauth/internal/secure"
	"github.com/ezenki-hq/deploy-commander-oauth/internal/storage"
	"github.com/google/uuid"
	"golang.org/x/oauth2"
)

func TestAuthorizationInputDoesNotRequireOrValidateLegacyReturnURL(t *testing.T) {
	in := AuthorizationInput{
		TokenName:                  "calendar",
		ClientID:                   "client",
		AuthorizationURL:           "https://provider.example/authorize",
		TokenURL:                   "https://provider.example/token",
		ClientAuthenticationMethod: ClientNone,
	}
	if err := validateInput(in); err != nil {
		t.Fatalf("return_url should be optional: %v", err)
	}
	in.ReturnURL = "not-a-url"
	if err := validateInput(in); err != nil {
		t.Fatalf("legacy return_url should be ignored: %v", err)
	}
}

func TestLegacyEncryptedFlowJSONStillDecodes(t *testing.T) {
	identity := Identity{UserID: "legacy-human", CallingManagerID: uuid.New(), TokenName: "provider"}
	attemptID := uuid.New()
	key := []byte("0123456789abcdef0123456789abcdef")
	legacyFlow := []byte(`{"provider":{"client_id":"client"},"return_url":"https://consumer.example/complete","callback_url":"https://oauth.example/return","binding":"binding"}`)
	ciphertext, err := secure.Seal(key, secure.Identity{Owner: identity.UserID, ManagerID: identity.CallingManagerID, Generation: attemptID, Field: "flow"}, legacyFlow)
	if err != nil {
		t.Fatal(err)
	}
	service := &AuthorizationService{EncryptionKey: key}
	var flow flowData
	if err := service.open(identity, attemptID, "flow", ciphertext, &flow); err != nil {
		t.Fatal(err)
	}
	if flow.CallbackURL != "https://oauth.example/return" || flow.Binding != "binding" {
		t.Fatalf("legacy flow was not preserved: %+v", flow)
	}
}

func TestAuthorizationFlowAndCancellationPreserveExistingToken(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	ctx := context.Background()
	store, err := storage.Open(ctx, storage.Config{DatabaseURL: dsn})
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if err = store.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	key := make([]byte, 32)
	for i := range key {
		key[i] = byte(i + 1)
	}
	identity := Identity{UserID: "flow-user-" + uuid.NewString(), CallingManagerID: uuid.New(), TokenName: "provider"}
	service := &AuthorizationService{Store: store, EncryptionKey: key, PublicOrigin: "https://oauth.example.test", StateTTL: 15 * time.Minute, ExchangeProvider: func(_ context.Context, _ ProviderConfig, redirect, code, verifier string) (*oauth2.Token, error) {
		if redirect == "" || code != "code" || verifier == "" {
			t.Fatalf("exchange inputs redirect=%q code=%q verifier=%q", redirect, code, verifier)
		}
		return &oauth2.Token{AccessToken: "access-secret", RefreshToken: "refresh-secret", TokenType: "Bearer", Expiry: time.Now().Add(time.Hour)}, nil
	}}
	in := AuthorizationInput{TokenName: identity.TokenName, ClientID: "client", ClientSecret: "secret", AuthorizationURL: "https://provider.example.test/authorize", TokenURL: "https://provider.example.test/token", Issuer: "https://issuer.example.test", Scopes: []string{"read"}, ClientAuthenticationMethod: ClientSecretBasic, ReturnURL: "https://consumer.example.test/complete", AutomaticRefresh: true}
	oldID := uuid.New()
	if err = store.CreateAuthorizedToken(ctx, identity, storage.TokenFixture{AuthorizationID: oldID, AccessCiphertext: []byte("old-cipher"), RefreshCiphertext: []byte("old-refresh"), RefreshConfigCiphertext: []byte("old-config"), CallbackURL: "https://oauth.example.test/old"}); err != nil {
		t.Fatal(err)
	}
	stableID, _ := store.Token(ctx, identity)
	start, err := service.Initiate(ctx, identity, in)
	if err != nil {
		t.Fatal(err)
	}
	launch := start.AuthorizationURL[strings.LastIndex(start.AuthorizationURL, "/")+1:]
	providerURL, cookieName, cookieValue, err := service.Start(ctx, launch)
	if err != nil {
		t.Fatal(err)
	}
	provider, err := url.Parse(providerURL)
	if err != nil {
		t.Fatal(err)
	}
	state := provider.Query().Get("state")
	binding := start.CallbackURL[strings.LastIndex(start.CallbackURL, "/")+1:]
	if _, err = service.Callback(ctx, "wrong-binding", state, cookieValue, "code", "", in.Issuer); err != ErrNotFound {
		t.Fatalf("callback binding mismatch error=%v", err)
	}
	if _, err = service.Callback(ctx, binding, state, "wrong-browser-cookie", "code", "", in.Issuer); err != ErrAlreadyHandled {
		t.Fatalf("browser binding mismatch error=%v", err)
	}
	if _, err = service.Callback(ctx, binding, state, cookieValue, "code", "", "https://wrong-issuer.example.test"); err != ErrNotFound {
		t.Fatalf("issuer mismatch error=%v", err)
	}
	result, err := service.Callback(ctx, binding, state, cookieValue, "code", "", in.Issuer)
	if err != nil {
		t.Fatal(err)
	}
	if result.Status != "succeeded" || result.AuthorizationID != start.AuthorizationID {
		t.Fatalf("callback result=%+v", result)
	}
	rowID, err := store.Token(ctx, identity)
	if err != nil || rowID != stableID {
		t.Fatalf("token row changed: id=%s want=%s err=%v", rowID, stableID, err)
	}
	var authID uuid.UUID
	var access, refresh []byte
	var callback string
	var next *time.Time
	if err = store.Pool().QueryRow(ctx, `SELECT authorization_id,access_ciphertext,refresh_ciphertext,callback_url,next_refresh_at FROM oauth_tokens WHERE id=$1`, rowID).Scan(&authID, &access, &refresh, &callback, &next); err != nil {
		t.Fatal(err)
	}
	if authID != start.AuthorizationID || callback != start.CallbackURL || next == nil {
		t.Fatalf("authorization finalization mismatch: %s %s %v", authID, callback, next)
	}
	if _, err = service.Callback(ctx, binding, state, cookieValue, "code", "", ""); err == nil {
		t.Fatal("accepted replayed callback")
	}
	if strings.Contains(string(access), "access-secret") || strings.Contains(string(refresh), "refresh-secret") {
		t.Fatal("OAuth credentials stored in plaintext")
	}
	// A new cancelled attempt must preserve this just-authorized generation.
	second, err := service.Initiate(ctx, identity, in)
	if err != nil {
		t.Fatal(err)
	}
	if second.CallbackURL != start.CallbackURL {
		t.Fatal("callback URL changed between attempts for the same provider configuration")
	}
	secondLaunch := second.AuthorizationURL[strings.LastIndex(second.AuthorizationURL, "/")+1:]
	secondProvider, _, secondCookie, err := service.Start(ctx, secondLaunch)
	if err != nil {
		t.Fatal(err)
	}
	if err = service.CancelOwned(ctx, Identity{UserID: identity.UserID, CallingManagerID: identity.CallingManagerID}, second.AuthorizationID); err != nil {
		t.Fatal(err)
	}
	if err = service.CancelOwned(ctx, Identity{UserID: identity.UserID, CallingManagerID: identity.CallingManagerID}, second.AuthorizationID); err != nil {
		t.Fatalf("repeat cancellation should be idempotent: %v", err)
	}
	secondAuth, _ := url.Parse(secondProvider)
	if _, err = service.Callback(ctx, second.CallbackURL[strings.LastIndex(second.CallbackURL, "/")+1:], secondAuth.Query().Get("state"), secondCookie, "code", "", ""); err != ErrAlreadyHandled {
		t.Fatalf("late callback after cancel error=%v", err)
	}
	after, _ := store.Token(ctx, identity)
	if after != stableID {
		t.Fatal("cancellation removed the current token")
	}
	third, err := service.Initiate(ctx, identity, in)
	if err != nil {
		t.Fatal(err)
	}
	thirdLaunch := third.AuthorizationURL[strings.LastIndex(third.AuthorizationURL, "/")+1:]
	thirdProvider, thirdCookieName, thirdCookie, err := service.Start(ctx, thirdLaunch)
	if err != nil {
		t.Fatal(err)
	}
	thirdURL, _ := url.Parse(thirdProvider)
	thirdState := thirdURL.Query().Get("state")
	thirdBinding := third.CallbackURL[strings.LastIndex(third.CallbackURL, "/")+1:]
	if result, callbackErr := service.Callback(ctx, thirdBinding, thirdState, thirdCookie, "", "access_denied", in.Issuer); callbackErr != nil || result.Status != "denied" {
		t.Fatalf("denied callback result=%+v err=%v", result, callbackErr)
	}
	after, _ = store.Token(ctx, identity)
	if after != stableID {
		t.Fatal("provider denial removed the existing token")
	}
	service.ExchangeProvider = func(context.Context, ProviderConfig, string, string, string) (*oauth2.Token, error) {
		return nil, errors.New("raw provider diagnostic must stay private")
	}
	fourth, err := service.Initiate(ctx, identity, in)
	if err != nil {
		t.Fatal(err)
	}
	fourthLaunch := fourth.AuthorizationURL[strings.LastIndex(fourth.AuthorizationURL, "/")+1:]
	fourthProvider, _, fourthCookie, err := service.Start(ctx, fourthLaunch)
	if err != nil {
		t.Fatal(err)
	}
	fourthURL, _ := url.Parse(fourthProvider)
	fourthBinding := fourth.CallbackURL[strings.LastIndex(fourth.CallbackURL, "/")+1:]
	failedAttempt, exchangeErr := service.Callback(ctx, fourthBinding, fourthURL.Query().Get("state"), fourthCookie, "failed-code", "", in.Issuer)
	if exchangeErr == nil || failedAttempt.Status != "failed" || failedAttempt.AuthorizationID != fourth.AuthorizationID {
		t.Fatalf("exchange failure result=%+v error=%v", failedAttempt, exchangeErr)
	}
	storedAttempt, err := service.Attempt(ctx, identity.UserID, identity.CallingManagerID, fourth.AuthorizationID)
	if err != nil || storedAttempt.Status != "failed" {
		t.Fatalf("settled exchange failure status=%+v err=%v", storedAttempt, err)
	}
	after, _ = store.Token(ctx, identity)
	if after != stableID {
		t.Fatal("exchange failure replaced the current token")
	}
	_ = thirdCookieName
	_ = cookieName
	if _, err = base64.RawURLEncoding.DecodeString(launch); err != nil {
		t.Fatal(err)
	}
}

func TestOAuthStateExpiresBeforeLaunch(t *testing.T) {
	_, service := lifecycleFixture(t)
	identity := Identity{UserID: "expiry-" + uuid.NewString(), CallingManagerID: uuid.New(), TokenName: "provider"}
	in := AuthorizationInput{TokenName: identity.TokenName, ClientID: "client", ClientSecret: "secret", AuthorizationURL: "https://provider.example/authorize", TokenURL: "https://provider.example/token", ClientAuthenticationMethod: ClientSecretBasic, ReturnURL: "https://consumer.example/return"}
	service.StateTTL = time.Minute
	base := time.Now().UTC()
	service.Now = func() time.Time { return base }
	start, err := service.Initiate(context.Background(), identity, in)
	if err != nil {
		t.Fatal(err)
	}
	launch := start.AuthorizationURL[strings.LastIndex(start.AuthorizationURL, "/")+1:]
	base = base.Add(2 * time.Minute)
	if _, _, _, err = service.Start(context.Background(), launch); err != ErrExpired {
		t.Fatalf("launch expiry error = %v", err)
	}
}

func TestConcurrentAuthorizationAttemptsExposeOnlyCurrentAttemptAsPending(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	ctx := context.Background()
	store, err := storage.Open(ctx, storage.Config{DatabaseURL: dsn})
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if err := store.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	identity := Identity{UserID: "concurrent-attempt-" + uuid.NewString(), CallingManagerID: uuid.New(), TokenName: "provider"}
	service := &AuthorizationService{Store: store, EncryptionKey: make([]byte, 32), PublicOrigin: "https://oauth.example.test", StateTTL: 5 * time.Minute}
	in := AuthorizationInput{TokenName: identity.TokenName, ClientID: "client", AuthorizationURL: "https://provider.example/authorize", TokenURL: "https://provider.example/token", ClientAuthenticationMethod: ClientNone}
	starts := make(chan AuthorizationStart, 2)
	errs := make(chan error, 2)
	var wg sync.WaitGroup
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			start, err := service.Initiate(ctx, identity, in)
			starts <- start
			errs <- err
		}()
	}
	wg.Wait()
	close(starts)
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	pending, superseded := 0, 0
	for start := range starts {
		attempt, err := service.Attempt(ctx, identity.UserID, identity.CallingManagerID, start.AuthorizationID)
		if err != nil {
			t.Fatal(err)
		}
		switch attempt.Status {
		case "pending":
			pending++
		case "superseded":
			superseded++
		default:
			t.Fatalf("concurrent attempt %s has unexpected status %q", start.AuthorizationID, attempt.Status)
		}
	}
	if pending != 1 || superseded != 1 {
		t.Fatalf("concurrent attempt statuses: pending=%d superseded=%d", pending, superseded)
	}
}
