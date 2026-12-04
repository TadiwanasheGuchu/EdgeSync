package main

import (
	"context"
	"log/slog"
	"os"
	"time"

	"github.com/TadiwanasheGuchu/EdgeSync/migrations"
	"github.com/jackc/pgx/v5"
)

func run(ctx context.Context) error {
	conn, err := pgx.Connect(ctx, "")
	if err != nil {
		return err
	}
	defer conn.Close(context.Background())
	return migrations.Apply(ctx, conn)
}

func main() {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	logger := slog.New(slog.NewJSONHandler(os.Stderr, nil))
	if err := run(ctx); err != nil {
		logger.Error("database migration failed", "error", err)
		os.Exit(1)
	}
	logger.Info("database schema is current")
}
