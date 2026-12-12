package jobs

import (
	"context"
	"encoding/json"
	"os"
	"sync"
	"testing"

	"github.com/ezenki-hq/deploy-commander-oauth/internal/storage"
	"github.com/google/uuid"
)

func TestConcurrentSweepsInsertOneRefreshJobWithOnlyIdentifiers(t *testing.T) {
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
	client, err := NewInsertClient(store.Pool())
	if err != nil {
		t.Fatal(err)
	}
	tokenID, generation := uuid.New(), uuid.New()
	_, err = store.Pool().Exec(ctx, `INSERT INTO oauth_tokens(id,authorization_id,user_id,calling_manager_id,token_name,access_ciphertext,refresh_ciphertext,refresh_config_ciphertext,token_type,granted_scopes,automatic_refresh,next_refresh_at,status,callback_url,created_at,updated_at) VALUES($1,$2,$3,$4,$5,'access','refresh','config','Bearer','[]',true,now()-interval '1 minute','authorized','https://oauth.example/callback',now(),now())`, tokenID, generation, "job-user-"+uuid.NewString(), uuid.New(), "provider")
	if err != nil {
		t.Fatal(err)
	}
	recurring := &Recurring{Pool: store.Pool(), River: client, BatchSize: 10}
	var wg sync.WaitGroup
	errs := make(chan error, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); errs <- recurring.Sweep(ctx) }()
	}
	wg.Wait()
	close(errs)
	for e := range errs {
		if e != nil {
			t.Fatal(e)
		}
	}
	var count int
	var raw []byte
	if err = store.Pool().QueryRow(ctx, `SELECT count(*),min(args::text) FROM river_job WHERE kind=$1 AND args->>'token_id'=$2`, (RefreshArgs{}).Kind(), tokenID.String()).Scan(&count, &raw); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("active refresh jobs=%d want one", count)
	}
	var args map[string]json.RawMessage
	if err = json.Unmarshal(raw, &args); err != nil {
		t.Fatal(err)
	}
	if len(args) != 2 || args["token_id"] == nil || args["authorization_id"] == nil {
		t.Fatalf("job args contain unexpected data: %s", raw)
	}
}

func TestRefreshArgsAreOnlyRecordIdentifiers(t *testing.T) {
	args := RefreshArgs{TokenID: uuid.New(), AuthorizationID: uuid.New()}
	raw, err := json.Marshal(args)
	if err != nil {
		t.Fatal(err)
	}
	var object map[string]json.RawMessage
	if err = json.Unmarshal(raw, &object); err != nil {
		t.Fatal(err)
	}
	if len(object) != 2 || object["token_id"] == nil || object["authorization_id"] == nil {
		t.Fatalf("unexpected serialized args %s", raw)
	}
}
