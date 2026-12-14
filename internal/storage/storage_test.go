package storage

import (
	"context"
	"crypto/rand"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

func TestMigrateIsIdempotentAndPreservesOAuthRows(t *testing.T) {
	config := testConfig(t)
	store, err := Open(context.Background(), config)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	if err := store.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	identity := Identity{
		UserID:           "human-123",
		CallingManagerID: uuid.New(),
		TokenName:        "github",
	}
	if err := store.CreateAuthorizedToken(context.Background(), identity, TokenFixture{
		AuthorizationID:         uuid.New(),
		AccessCiphertext:        []byte("access-ciphertext"),
		RefreshCiphertext:       []byte("refresh-ciphertext"),
		RefreshConfigCiphertext: []byte("config-ciphertext"),
		CallbackURL:             "https://oauth.invalid/callback",
	}); err != nil {
		t.Fatal(err)
	}

	if err := store.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Token(context.Background(), identity); err != nil {
		t.Fatalf("migration did not preserve token: %v", err)
	}
}

func TestMigratePreservesPopulatedAuthorizationStateAndAcceptsDeniedPhase(t *testing.T) {
	store := openMigratedStore(t)
	ctx := context.Background()
	id, managerID := uuid.New(), uuid.New()
	identity := Identity{UserID: "migration-human-" + uuid.NewString(), CallingManagerID: managerID, TokenName: "provider"}
	_, err := store.pool.Exec(ctx, `INSERT INTO oauth_states(id,user_id,calling_manager_id,token_name,phase,callback_url,expires_at,created_at,updated_at) VALUES($1,$2,$3,$4,'failed','https://oauth.invalid/callback',$5,now(),now())`, id, identity.UserID, managerID, identity.TokenName, time.Now().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Migrate(ctx); err != nil {
		t.Fatalf("repeat migration with a populated state table: %v", err)
	}
	var phase string
	if err := store.pool.QueryRow(ctx, `SELECT phase FROM oauth_states WHERE id=$1`, id).Scan(&phase); err != nil || phase != "failed" {
		t.Fatalf("existing authorization state was not preserved: phase=%q err=%v", phase, err)
	}
	deniedID := uuid.New()
	if _, err := store.pool.Exec(ctx, `INSERT INTO oauth_states(id,user_id,calling_manager_id,token_name,phase,callback_url,expires_at,created_at,updated_at) VALUES($1,$2,$3,$4,'denied','https://oauth.invalid/callback',$5,now(),now())`, deniedID, identity.UserID, managerID, identity.TokenName, time.Now().Add(time.Hour)); err != nil {
		t.Fatalf("new denied phase was rejected after migration: %v", err)
	}
}

func TestTokenIdentityAndPartialIndexes(t *testing.T) {
	store := openMigratedStore(t)
	ctx := context.Background()
	identity := Identity{
		UserID:           "human-123",
		CallingManagerID: uuid.New(),
		TokenName:        "github",
	}
	fixture := TokenFixture{
		AuthorizationID:         uuid.New(),
		AccessCiphertext:        []byte("access"),
		RefreshCiphertext:       []byte("refresh"),
		RefreshConfigCiphertext: []byte("config"),
		CallbackURL:             "https://oauth.invalid/callback",
	}
	if err := store.CreateAuthorizedToken(ctx, identity, fixture); err != nil {
		t.Fatal(err)
	}
	originalID, err := store.Token(ctx, identity)
	if err != nil {
		t.Fatal(err)
	}
	fixture.AuthorizationID = uuid.New()
	fixture.AccessCiphertext = []byte("replacement-access")
	if err := store.CreateAuthorizedToken(ctx, identity, fixture); err != nil {
		t.Fatalf("replacement authorization: %v", err)
	}
	replacedID, err := store.Token(ctx, identity)
	if err != nil || replacedID != originalID {
		t.Fatalf("replacement changed stable token ID: before=%s after=%s err=%v", originalID, replacedID, err)
	}
	var authID uuid.UUID
	if err := store.pool.QueryRow(ctx, "SELECT authorization_id FROM oauth_tokens WHERE id=$1", replacedID).Scan(&authID); err != nil || authID != fixture.AuthorizationID {
		t.Fatalf("authorization generation=%s err=%v", authID, err)
	}
	_, err = store.pool.Exec(ctx, `INSERT INTO oauth_tokens(id,authorization_id,user_id,calling_manager_id,token_name,access_ciphertext,refresh_config_ciphertext,token_type,granted_scopes,automatic_refresh,status,callback_url,created_at,updated_at) VALUES($1,$2,$3,$4,$5,'x','x','Bearer','[]',false,'authorized','https://oauth.invalid/callback',now(),now())`, uuid.New(), uuid.New(), identity.UserID, identity.CallingManagerID, identity.TokenName)
	if !IsUniqueViolation(err) {
		t.Fatalf("duplicate identity error = %v, want unique violation", err)
	}
	if err := store.ValidateSchemaIndexes(ctx); err != nil {
		t.Fatal(err)
	}
}

func TestStateConstraintsAndIndexPredicates(t *testing.T) {
	store := openMigratedStore(t)
	ctx := context.Background()
	var launchIndex, stateIndex, dueIndex string
	if err := store.pool.QueryRow(ctx, `SELECT indexdef FROM pg_indexes WHERE indexname='oauthstate_launch_digest'`).Scan(&launchIndex); err != nil {
		t.Fatal(err)
	}
	if err := store.pool.QueryRow(ctx, `SELECT indexdef FROM pg_indexes WHERE indexname='oauthstate_state_digest'`).Scan(&stateIndex); err != nil {
		t.Fatal(err)
	}
	if err := store.pool.QueryRow(ctx, `SELECT indexdef FROM pg_indexes WHERE indexname='oauthtoken_next_refresh_at_id'`).Scan(&dueIndex); err != nil {
		t.Fatal(err)
	}
	for name, def := range map[string]string{"launch digest": launchIndex, "state digest": stateIndex} {
		if !strings.Contains(def, "UNIQUE") {
			t.Fatalf("%s index is not unique: %s", name, def)
		}
	}
	for _, required := range []string{"automatic_refresh = true", "status", "next_refresh_at IS NOT NULL"} {
		if !strings.Contains(dueIndex, required) {
			t.Fatalf("refresh index missing predicate %q: %s", required, dueIndex)
		}
	}
	managerID := uuid.New()
	stateID, launch, stateDigest := uuid.New(), make([]byte, 32), make([]byte, 32)
	if _, err := rand.Read(launch); err != nil {
		t.Fatal(err)
	}
	if _, err := rand.Read(stateDigest); err != nil {
		t.Fatal(err)
	}
	insert := `INSERT INTO oauth_states(id,user_id,calling_manager_id,token_name,phase,launch_digest,state_digest,callback_url,expires_at,created_at,updated_at) VALUES($1,'person', $2, 'provider','browser_bound',$3,$4,'https://oauth.invalid/callback',now()+interval '15 minutes',now(),now())`
	if _, err := store.pool.Exec(ctx, insert, stateID, managerID, launch, stateDigest); err != nil {
		t.Fatal(err)
	}
	otherState := make([]byte, 32)
	if _, err := rand.Read(otherState); err != nil {
		t.Fatal(err)
	}
	if _, err := store.pool.Exec(ctx, insert, uuid.New(), managerID, []byte("short"), otherState); err == nil {
		t.Fatal("accepted digest with invalid length")
	}
	otherLaunch := make([]byte, 32)
	if _, err := rand.Read(otherLaunch); err != nil {
		t.Fatal(err)
	}
	if _, err := store.pool.Exec(ctx, insert, uuid.New(), managerID, otherLaunch, stateDigest); !IsUniqueViolation(err) {
		t.Fatalf("duplicate state digest error = %v", err)
	}
	if _, err := rand.Read(otherState); err != nil {
		t.Fatal(err)
	}
	if _, err := rand.Read(otherLaunch); err != nil {
		t.Fatal(err)
	}
	if _, err := store.pool.Exec(ctx, insert, uuid.New(), managerID, otherLaunch, otherState); !IsUniqueViolation(err) {
		t.Fatalf("duplicate active attempt error = %v", err)
	}
}

func TestExtensionReplayClaimIsAtomic(t *testing.T) {
	store := openMigratedStore(t)
	ctx := context.Background()
	requestID := uuid.New()
	claimedAt := time.Now().UTC()
	if err := store.ClaimExtensionRequest(ctx, requestID, claimedAt, claimedAt.Add(2*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if err := store.ClaimExtensionRequest(ctx, requestID, claimedAt, claimedAt.Add(2*time.Minute)); !IsUniqueViolation(err) {
		t.Fatalf("replay claim error = %v, want unique violation", err)
	}
}

func testConfig(t *testing.T) Config {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	return Config{DatabaseURL: url}
}

func openMigratedStore(t *testing.T) *Store {
	t.Helper()
	store, err := Open(context.Background(), testConfig(t))
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(store.Close)
	return store
}

var _ = pgx.ErrNoRows
