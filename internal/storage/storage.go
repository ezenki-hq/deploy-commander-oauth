package storage

import (
	"context"
	"database/sql"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/fnv"
	"time"

	entsql "entgo.io/ent/dialect/sql"
	"github.com/ezenki-hq/deploy-commander-oauth/ent"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/riverqueue/river/rivermigrate"
)

type Config struct{ DatabaseURL string }
type Identity struct {
	UserID           string
	CallingManagerID uuid.UUID
	TokenName        string
}
type TokenFixture struct {
	AuthorizationID                                              uuid.UUID
	AccessCiphertext, RefreshCiphertext, RefreshConfigCiphertext []byte
	CallbackURL                                                  string
}
type Store struct {
	pool   *pgxpool.Pool
	client *ent.Client
}

func Open(ctx context.Context, cfg Config) (*Store, error) {
	if cfg.DatabaseURL == "" {
		return nil, errors.New("database URL is required")
	}
	pool, err := pgxpool.New(ctx, cfg.DatabaseURL)
	if err != nil {
		return nil, fmt.Errorf("connect postgres: %w", err)
	}
	db, err := sql.Open("pgx", cfg.DatabaseURL)
	if err != nil {
		pool.Close()
		return nil, fmt.Errorf("open ent database: %w", err)
	}
	client := ent.NewClient(ent.Driver(entsql.OpenDB("postgres", db)))
	return &Store{pool: pool, client: client}, nil
}

var _ = stdlib.GetDefaultDriver

func (s *Store) Close()              { _ = s.client.Close(); s.pool.Close() }
func (s *Store) Client() *ent.Client { return s.client }
func (s *Store) Pool() *pgxpool.Pool { return s.pool }
func (s *Store) Migrate(ctx context.Context) error {
	conn, err := s.pool.Acquire(ctx)
	if err != nil {
		return err
	}
	defer conn.Release()
	if _, err = conn.Exec(ctx, "SELECT pg_advisory_lock($1)", int64(0x4f415554484d)); err != nil {
		return err
	}
	defer conn.Exec(context.Background(), "SELECT pg_advisory_unlock($1)", int64(0x4f415554484d))
	if err = s.client.Schema.Create(ctx); err != nil {
		return fmt.Errorf("migrate ent schema: %w", err)
	}
	if _, err = conn.Exec(ctx, `CREATE TABLE IF NOT EXISTS oauth_schema_migrations (version bigint PRIMARY KEY, applied_at timestamptz NOT NULL DEFAULT now())`); err != nil {
		return fmt.Errorf("create schema migration history: %w", err)
	}
	if _, err = conn.Exec(ctx, `INSERT INTO oauth_schema_migrations(version) VALUES (1) ON CONFLICT DO NOTHING`); err != nil {
		return fmt.Errorf("record schema migration: %w", err)
	}
	migrator, err := rivermigrate.New(riverpgxv5.New(s.pool), nil)
	if err != nil {
		return err
	}
	if _, err = migrator.Migrate(ctx, rivermigrate.DirectionUp, nil); err != nil {
		return fmt.Errorf("migrate river schema: %w", err)
	}
	return nil
}

// WithIdentityLock serializes authorization mutations for one exact identity across replicas.
func (s *Store) WithIdentityLock(ctx context.Context, id Identity, fn func(pgx.Tx) error) error {
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if err := advisoryIdentity(ctx, tx, id); err != nil {
		return err
	}
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
func (s *Store) CreateAuthorizedToken(ctx context.Context, id Identity, fixture TokenFixture) error {
	_, err := s.pool.Exec(ctx, `INSERT INTO oauth_tokens (id, authorization_id, user_id, calling_manager_id, token_name, access_ciphertext, refresh_ciphertext, refresh_config_ciphertext, token_type, granted_scopes, automatic_refresh, status, callback_url, created_at, updated_at) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,'Bearer','[]',false,'authorized',$9,now(),now()) ON CONFLICT (user_id, calling_manager_id, token_name) DO UPDATE SET authorization_id=EXCLUDED.authorization_id, access_ciphertext=EXCLUDED.access_ciphertext, refresh_ciphertext=EXCLUDED.refresh_ciphertext, refresh_config_ciphertext=EXCLUDED.refresh_config_ciphertext, token_type=EXCLUDED.token_type, granted_scopes=EXCLUDED.granted_scopes, automatic_refresh=EXCLUDED.automatic_refresh, next_refresh_at=NULL, status='authorized', last_refresh_at=NULL, last_refresh_error=NULL, callback_url=EXCLUDED.callback_url, updated_at=now()`, uuid.New(), fixture.AuthorizationID, id.UserID, id.CallingManagerID, id.TokenName, fixture.AccessCiphertext, nullableBytes(fixture.RefreshCiphertext), fixture.RefreshConfigCiphertext, fixture.CallbackURL)
	return err
}
func nullableBytes(b []byte) any {
	if len(b) == 0 {
		return nil
	}
	return b
}
func (s *Store) Token(ctx context.Context, id Identity) (uuid.UUID, error) {
	var tokenID uuid.UUID
	err := s.pool.QueryRow(ctx, "SELECT id FROM oauth_tokens WHERE user_id=$1 AND calling_manager_id=$2 AND token_name=$3", id.UserID, id.CallingManagerID, id.TokenName).Scan(&tokenID)
	return tokenID, err
}
func (s *Store) ClaimExtensionRequest(ctx context.Context, id uuid.UUID, created, expires time.Time) error {
	_, err := s.pool.Exec(ctx, "INSERT INTO extension_requests(id,created_at,expires_at) VALUES($1,$2,$3)", id, created, expires)
	return err
}
func (s *Store) ValidateSchemaIndexes(ctx context.Context) error {
	var count int
	err := s.pool.QueryRow(ctx, `SELECT count(*) FROM pg_indexes WHERE schemaname=current_schema() AND ((tablename='oauth_tokens' AND indexname IN ('oauthtoken_user_id_calling_manager_id_token_name','oauthtoken_next_refresh_at_id')) OR (tablename='oauth_states' AND indexname IN ('oauthstate_launch_digest','oauthstate_state_digest','oauthstate_user_id_calling_manager_id_token_name','oauthstate_expires_at_id')))`).Scan(&count)
	if err != nil {
		return err
	}
	if count < 6 {
		return fmt.Errorf("expected OAuth indexes, found %d", count)
	}
	return nil
}
func IsUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}
func advisoryIdentity(ctx context.Context, tx pgx.Tx, id Identity) error {
	hash := fnv.New64a()
	write := func(b []byte) {
		var n [4]byte
		binary.BigEndian.PutUint32(n[:], uint32(len(b)))
		_, _ = hash.Write(n[:])
		_, _ = hash.Write(b)
	}
	write([]byte(id.UserID))
	write(id.CallingManagerID[:])
	write([]byte(id.TokenName))
	_, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock($1)", int64(hash.Sum64()))
	return err
}
