package jobs

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/riverqueue/river/rivertype"
)

type Enqueuer interface {
	Insert(context.Context, river.JobArgs, *river.InsertOpts) (*rivertype.JobInsertResult, error)
}
type Recurring struct {
	Pool      *pgxpool.Pool
	River     Enqueuer
	BatchSize int
}

func (r *Recurring) Sweep(ctx context.Context) error {
	limit := r.BatchSize
	if limit < 1 || limit > 1000 {
		limit = 100
	}
	rows, err := r.Pool.Query(ctx, `SELECT id,authorization_id FROM oauth_tokens WHERE automatic_refresh=true AND status='authorized' AND refresh_ciphertext IS NOT NULL AND next_refresh_at IS NOT NULL AND next_refresh_at<=now() ORDER BY next_refresh_at,id LIMIT $1`, limit)
	if err != nil {
		return err
	}
	type due struct{ id, generation uuid.UUID }
	items := []due{}
	for rows.Next() {
		var item due
		if err = rows.Scan(&item.id, &item.generation); err != nil {
			rows.Close()
			return err
		}
		items = append(items, item)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	for _, item := range items {
		if _, err = r.River.Insert(ctx, RefreshArgs{TokenID: item.id, AuthorizationID: item.generation}, nil); err != nil {
			return err
		}
	}
	_, err = r.Pool.Exec(ctx, `WITH expired AS (SELECT id FROM oauth_states WHERE expires_at<=now() ORDER BY expires_at,id LIMIT $1) DELETE FROM oauth_states WHERE id IN (SELECT id FROM expired)`, limit)
	if err != nil {
		return err
	}
	_, err = r.Pool.Exec(ctx, `WITH expired AS (SELECT id FROM extension_requests WHERE expires_at<=now() ORDER BY expires_at,id LIMIT $1) DELETE FROM extension_requests WHERE id IN (SELECT id FROM expired)`, limit)
	return err
}
func NewInsertClient(pool *pgxpool.Pool) (*river.Client[pgx.Tx], error) {
	return river.NewClient(riverpgxv5.New(pool), &river.Config{})
}
func RunRecurring(ctx context.Context, r *Recurring, interval time.Duration) error {
	if interval <= 0 {
		interval = time.Minute
	}
	if err := r.Sweep(ctx); err != nil {
		return err
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
			if err := r.Sweep(ctx); err != nil {
				return err
			}
		}
	}
}
