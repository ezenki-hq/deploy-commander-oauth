package main

import (
	"context"
	"fmt"
	"os"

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
		err = store.Migrate(context.Background())
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "storage initialization failed:", err)
		os.Exit(1)
	}
	select {}
}
