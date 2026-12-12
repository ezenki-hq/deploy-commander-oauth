package oauth

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ezenki-hq/deploy-commander-oauth/internal/secure"
	"github.com/ezenki-hq/deploy-commander-oauth/internal/storage"
	"github.com/google/uuid"
	"golang.org/x/oauth2"
)

func TestRefreshRotationOmissionAndConcurrentOnDemandCalls(t *testing.T) {
	store, service := lifecycleFixture(t)
	id := Identity{UserID: "lifecycle-" + uuid.NewString(), CallingManagerID: uuid.New(), TokenName: "api"}
	generation := uuid.New()
	tokenID := insertLifecycleToken(t, store, service, id, generation, false, time.Now().Add(-time.Minute), "old-refresh", "")
	var calls atomic.Int32
	service.RefreshProvider = func(context.Context, ProviderConfig, *oauth2.Token) (*oauth2.Token, error) {
		calls.Add(1)
		time.Sleep(40 * time.Millisecond)
		return &oauth2.Token{AccessToken: "new-access", TokenType: "Bearer", Expiry: time.Now().Add(time.Hour)}, nil
	}
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			value, err := service.GetToken(context.Background(), id, id.TokenName)
			if err == nil && value.(AccessToken).AccessToken != "new-access" {
				err = errors.New("unexpected access token")
			}
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	if calls.Load() != 1 {
		t.Fatalf("refresh calls=%d, want one", calls.Load())
	}
	var access, refresh []byte
	var scopes []byte
	var next *time.Time
	if err := store.Pool().QueryRow(context.Background(), `SELECT access_ciphertext,refresh_ciphertext,granted_scopes,next_refresh_at FROM oauth_tokens WHERE id=$1`, tokenID).Scan(&access, &refresh, &scopes, &next); err != nil {
		t.Fatal(err)
	}
	plain, err := service.openSecret(id, generation, "access", access)
	if err != nil || string(plain) != "new-access" {
		t.Fatalf("access=%q err=%v", plain, err)
	}
	plain, err = service.openSecret(id, generation, "refresh", refresh)
	if err != nil || string(plain) != "old-refresh" {
		t.Fatalf("omitted refresh token was not preserved: %q err=%v", plain, err)
	}
	if next != nil {
		t.Fatal("automatic refresh disabled but a background refresh was scheduled")
	}
	var granted []string
	if err = json.Unmarshal(scopes, &granted); err != nil || len(granted) != 2 || granted[0] != "read" {
		t.Fatalf("scopes not preserved: %v err=%v", granted, err)
	}
}

func TestManagerAuthorizationListSpansCallersAndIsUserScoped(t *testing.T) {
	store, service := lifecycleFixture(t)
	ctx := context.Background()
	user := "manager-list-" + uuid.NewString()
	for _, item := range []struct {
		caller uuid.UUID
		name   string
	}{{uuid.New(), "alpha"}, {uuid.New(), "beta"}} {
		if err := store.CreateAuthorizedToken(ctx, Identity{UserID: user, CallingManagerID: item.caller, TokenName: item.name}, storage.TokenFixture{AuthorizationID: uuid.New(), AccessCiphertext: []byte("secret-ciphertext"), RefreshConfigCiphertext: []byte("encrypted-config"), CallbackURL: "https://oauth.example.test/oauth/callback/return/v1-test"}); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.CreateAuthorizedToken(ctx, Identity{UserID: "other-human", CallingManagerID: uuid.New(), TokenName: "hidden"}, storage.TokenFixture{AuthorizationID: uuid.New(), AccessCiphertext: []byte("other-secret"), RefreshConfigCiphertext: []byte("encrypted-config"), CallbackURL: "https://oauth.example.test/oauth/callback/return/v1-test"}); err != nil {
		t.Fatal(err)
	}
	page, err := service.ListUserAuthorizations(ctx, user, 1, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 1 || page.NextCursor == nil {
		t.Fatalf("first page: %#v", page)
	}
	second, err := service.ListUserAuthorizations(ctx, user, 1, *page.NextCursor)
	if err != nil {
		t.Fatal(err)
	}
	if len(second.Items) != 1 || second.NextCursor != nil || second.Items[0].CallingManagerID == page.Items[0].CallingManagerID {
		t.Fatalf("second page: %#v", second)
	}
	b, err := json.Marshal(AuthorizationPage{Items: append(page.Items, second.Items...)})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "secret-ciphertext") || strings.Contains(string(b), "other-human") {
		t.Fatalf("summary exposed sensitive or foreign data: %s", b)
	}
}

func TestManagerRemovalRejectsStaleAuthorizationGeneration(t *testing.T) {
	store, service := lifecycleFixture(t)
	id := Identity{UserID: "generation-" + uuid.NewString(), CallingManagerID: uuid.New(), TokenName: "service"}
	current := uuid.New()
	insertLifecycleToken(t, store, service, id, current, false, time.Now().Add(time.Hour), "refresh", "")
	if _, err := service.RemoveTokenGeneration(context.Background(), id, uuid.New()); !errors.Is(err, ErrNotFound) {
		t.Fatalf("stale removal error = %v", err)
	}
	var retained uuid.UUID
	if err := store.Pool().QueryRow(context.Background(), `SELECT authorization_id FROM oauth_tokens WHERE user_id=$1 AND calling_manager_id=$2 AND token_name=$3`, id.UserID, id.CallingManagerID, id.TokenName).Scan(&retained); err != nil {
		t.Fatal(err)
	}
	if retained != current {
		t.Fatalf("stale delete removed current generation %s", retained)
	}
}

func TestRefreshTokenRotationReplacesEncryptedCredential(t *testing.T) {
	store, service := lifecycleFixture(t)
	id := Identity{UserID: "rotation-" + uuid.NewString(), CallingManagerID: uuid.New(), TokenName: "api"}
	generation := uuid.New()
	insertLifecycleToken(t, store, service, id, generation, false, time.Now().Add(-time.Minute), "old-refresh", "")
	service.RefreshProvider = func(context.Context, ProviderConfig, *oauth2.Token) (*oauth2.Token, error) {
		return &oauth2.Token{AccessToken: "new", RefreshToken: "rotated-refresh", Expiry: time.Now().Add(time.Hour)}, nil
	}
	if _, err := service.GetToken(context.Background(), id, id.TokenName); err != nil {
		t.Fatal(err)
	}
	var ciphertext []byte
	if err := store.Pool().QueryRow(context.Background(), `SELECT refresh_ciphertext FROM oauth_tokens WHERE authorization_id=$1`, generation).Scan(&ciphertext); err != nil {
		t.Fatal(err)
	}
	plain, err := service.openSecret(id, generation, "refresh", ciphertext)
	if err != nil || string(plain) != "rotated-refresh" {
		t.Fatalf("rotated refresh token=%q err=%v", plain, err)
	}
}

func TestRefreshPermanentAndTransientFailuresAreSanitized(t *testing.T) {
	store, service := lifecycleFixture(t)
	id := Identity{UserID: "failure-" + uuid.NewString(), CallingManagerID: uuid.New(), TokenName: "api"}
	generation := uuid.New()
	insertLifecycleToken(t, store, service, id, generation, true, time.Now().Add(-time.Minute), "refresh", "")
	service.RefreshProvider = func(context.Context, ProviderConfig, *oauth2.Token) (*oauth2.Token, error) {
		return nil, &oauth2.RetrieveError{ErrorCode: "invalid_grant", ErrorDescription: "sensitive provider response"}
	}
	if _, err := service.GetToken(context.Background(), id, id.TokenName); !errors.Is(err, ErrReauthorizationRequired) {
		t.Fatalf("permanent refresh error=%v", err)
	}
	var status, lastError string
	var next *time.Time
	if err := store.Pool().QueryRow(context.Background(), `SELECT status,last_refresh_error,next_refresh_at FROM oauth_tokens WHERE authorization_id=$1`, generation).Scan(&status, &lastError, &next); err != nil {
		t.Fatal(err)
	}
	if status != "reauthorization_required" || lastError != "invalid_grant" || next != nil {
		t.Fatalf("permanent error state %s %s %v", status, lastError, next)
	}
	id2 := Identity{UserID: "retry-" + uuid.NewString(), CallingManagerID: uuid.New(), TokenName: "api"}
	gen2 := uuid.New()
	tokenID := insertLifecycleToken(t, store, service, id2, gen2, true, time.Now().Add(-time.Minute), "refresh", "")
	service.RefreshProvider = func(context.Context, ProviderConfig, *oauth2.Token) (*oauth2.Token, error) {
		return nil, &oauth2.RetrieveError{Response: &http.Response{StatusCode: 503}}
	}
	if _, err := service.GetToken(context.Background(), id2, id2.TokenName); !errors.Is(err, ErrRefreshRetryable) {
		t.Fatalf("transient refresh error=%v", err)
	}
	if err := store.Pool().QueryRow(context.Background(), `SELECT last_refresh_error,next_refresh_at FROM oauth_tokens WHERE id=$1`, tokenID).Scan(&lastError, &next); err != nil {
		t.Fatal(err)
	}
	if lastError != "provider_unavailable" || next == nil || !next.After(time.Now()) {
		t.Fatalf("transient retry state %s %v", lastError, next)
	}
}

func TestScheduledAndOnDemandRefreshShareIdentityLock(t *testing.T) {
	store, service := lifecycleFixture(t)
	id := Identity{UserID: "racer-" + uuid.NewString(), CallingManagerID: uuid.New(), TokenName: "api"}
	generation := uuid.New()
	tokenID := insertLifecycleToken(t, store, service, id, generation, true, time.Now().Add(-time.Minute), "refresh", "")
	var calls atomic.Int32
	service.RefreshProvider = func(context.Context, ProviderConfig, *oauth2.Token) (*oauth2.Token, error) {
		calls.Add(1)
		time.Sleep(40 * time.Millisecond)
		return &oauth2.Token{AccessToken: "refreshed", RefreshToken: "rotated", Expiry: time.Now().Add(time.Hour)}, nil
	}
	var wg sync.WaitGroup
	wg.Add(2)
	go func() { defer wg.Done(); _, _ = service.GetToken(context.Background(), id, id.TokenName) }()
	go func() { defer wg.Done(); _, _ = service.RefreshByID(context.Background(), tokenID, generation) }()
	wg.Wait()
	if calls.Load() != 1 {
		t.Fatalf("scheduled and on-demand refresh calls=%d", calls.Load())
	}
}

func TestRemovalInvalidatesPendingStateAndObsoleteRefreshIsNoop(t *testing.T) {
	store, service := lifecycleFixture(t)
	id := Identity{UserID: "remove-" + uuid.NewString(), CallingManagerID: uuid.New(), TokenName: "api"}
	generation := uuid.New()
	tokenID := insertLifecycleToken(t, store, service, id, generation, true, time.Now().Add(-time.Minute), "refresh", "")
	in := AuthorizationInput{TokenName: id.TokenName, ClientID: "client", ClientSecret: "secret", AuthorizationURL: "https://provider.example/authorize", TokenURL: "https://provider.example/token", ClientAuthenticationMethod: ClientSecretBasic, ReturnURL: "https://consumer.example/return"}
	service.AllowedReturnURLs = []string{in.ReturnURL}
	if _, err := service.Initiate(context.Background(), id, in); err != nil {
		t.Fatal(err)
	}
	result, err := service.RemoveToken(context.Background(), id, id.TokenName)
	if err != nil {
		t.Fatal(err)
	}
	removed := result.(RemovalResult)
	if !removed.Removed || !removed.PendingAuthorizationCancelled || removed.Revocation != "unsupported" {
		t.Fatalf("removal result=%+v", removed)
	}
	if _, err = service.RefreshByID(context.Background(), tokenID, generation); err != nil {
		t.Fatal(err)
	}
	if _, err = store.Token(context.Background(), id); err == nil {
		t.Fatal("removed token remains")
	}
	id2 := Identity{UserID: "revoke-" + uuid.NewString(), CallingManagerID: uuid.New(), TokenName: "api"}
	gen2 := uuid.New()
	insertLifecycleToken(t, store, service, id2, gen2, false, time.Now().Add(time.Hour), "refresh", "https://127.0.0.1/revoke")
	revoke, err := service.RemoveToken(context.Background(), id2, id2.TokenName)
	if err != nil {
		t.Fatal(err)
	}
	result2 := revoke.(RemovalResult)
	if !result2.Removed || result2.Revocation != "unavailable" {
		t.Fatalf("provider revocation failure did not preserve local removal: %+v", result2)
	}
}

func lifecycleFixture(t *testing.T) (*storage.Store, *AuthorizationService) {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	ctx := context.Background()
	store, err := storage.Open(ctx, storage.Config{DatabaseURL: dsn})
	if err != nil {
		t.Fatal(err)
	}
	if err = store.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	key := make([]byte, 32)
	for i := range key {
		key[i] = byte(i + 3)
	}
	service := &AuthorizationService{Store: store, EncryptionKey: key, PublicOrigin: "https://oauth.example", AllowedReturnURLs: []string{"https://consumer.example/return"}}
	t.Cleanup(store.Close)
	return store, service
}
func insertLifecycleToken(t *testing.T, store *storage.Store, service *AuthorizationService, id Identity, generation uuid.UUID, automatic bool, expiry time.Time, refreshToken, revocation string) uuid.UUID {
	t.Helper()
	tokenID := uuid.New()
	sealed := func(field, value string) []byte {
		b, err := secure.Seal(service.EncryptionKey, secure.Identity{Owner: id.UserID, ManagerID: id.CallingManagerID, Generation: generation, Field: field}, []byte(value))
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	config := refreshConfiguration{ClientID: "client", ClientSecret: "secret", TokenURL: "https://provider.example/token", RevocationURL: revocation, Authentication: ClientSecretBasic, Scopes: []string{"read", "write"}}
	configJSON, _ := json.Marshal(config)
	configCipher, err := secure.Seal(service.EncryptionKey, secure.Identity{Owner: id.UserID, ManagerID: id.CallingManagerID, Generation: generation, Field: "refresh_config"}, configJSON)
	if err != nil {
		t.Fatal(err)
	}
	var next any
	if automatic {
		next = expiry
	}
	_, err = store.Pool().Exec(context.Background(), `INSERT INTO oauth_tokens(id,authorization_id,user_id,calling_manager_id,token_name,access_ciphertext,refresh_ciphertext,refresh_config_ciphertext,token_type,granted_scopes,expires_at,automatic_refresh,next_refresh_at,status,callback_url,created_at,updated_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8,'Bearer','["read","write"]',$9,$10,$11,'authorized','https://oauth.example/callback',now(),now())`, tokenID, generation, id.UserID, id.CallingManagerID, id.TokenName, sealed("access", "old-access"), sealed("refresh", refreshToken), configCipher, expiry, automatic, next)
	if err != nil {
		t.Fatalf("insert token: %v", err)
	}
	return tokenID
}
