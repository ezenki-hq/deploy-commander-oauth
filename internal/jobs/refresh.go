package jobs

import (
	"context"
	"errors"
	"time"

	oauthmanager "github.com/ezenki-hq/deploy-commander-oauth/internal/oauth"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
)

type RefreshArgs struct {
	TokenID         uuid.UUID `json:"token_id"`
	AuthorizationID uuid.UUID `json:"authorization_id"`
}

func (RefreshArgs) Kind() string { return "oauth_token_refresh" }
func (RefreshArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{UniqueOpts: river.UniqueOpts{ByArgs: true}}
}

type RefreshWorker struct {
	river.WorkerDefaults[RefreshArgs]
	Service *oauthmanager.AuthorizationService
}

func (w *RefreshWorker) NextRetry(job *river.Job[RefreshArgs]) time.Time {
	return time.Now().Add(time.Minute)
}

func (w *RefreshWorker) Work(ctx context.Context, job *river.Job[RefreshArgs]) error {
	outcome, err := w.Service.RefreshByID(ctx, job.Args.TokenID, job.Args.AuthorizationID)
	if err != nil {
		return err
	}
	if outcome.Retry {
		return errors.New("OAuth token refresh should be retried")
	}
	return nil
}

func NewWorkerClient(pool *pgxpool.Pool, service *oauthmanager.AuthorizationService) (*river.Client[pgx.Tx], error) {
	workers := river.NewWorkers()
	river.AddWorker(workers, &RefreshWorker{Service: service})
	return river.NewClient(riverpgxv5.New(pool), &river.Config{Workers: workers, Queues: map[string]river.QueueConfig{river.QueueDefault: {MaxWorkers: 10}}, JobTimeout: 10 * time.Second})
}
func StartWorker(ctx context.Context, client *river.Client[pgx.Tx]) error { return client.Start(ctx) }
