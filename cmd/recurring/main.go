package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/ezenki-hq/deploy-commander-oauth/internal/jobs"

	"github.com/ezenki-hq/deploy-commander-oauth/internal/storage"
)

func main() {
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		fmt.Fprintln(os.Stderr, "DATABASE_URL is required")
		os.Exit(2)
	}
	store, err := storage.Open(context.Background(), storage.Config{DatabaseURL: dsn})
	if err == nil {
		defer store.Close()
		ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
		defer stop()
		client, e := jobs.NewInsertClient(store.Pool())
		if e != nil {
			err = e
		} else {
			interval := time.Minute
			if raw := os.Getenv("OAUTH_RECURRING_INTERVAL"); raw != "" {
				if parsed, parseErr := time.ParseDuration(raw); parseErr != nil || parsed < time.Second {
					err = fmt.Errorf("OAUTH_RECURRING_INTERVAL is invalid")
				} else {
					interval = parsed
				}
			}
			if err == nil {
				err = jobs.RunRecurring(ctx, &jobs.Recurring{Pool: store.Pool(), River: client, BatchSize: 100}, interval)
			}
		}
	}
	if err != nil {
		if errors.Is(err, context.Canceled) {
			return
		}
		fmt.Fprintln(os.Stderr, "storage initialization failed:", err)
		os.Exit(1)
	}
}
