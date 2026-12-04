package migrations

import (
	"context"
	"embed"
	"fmt"
	"io/fs"
	"sort"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

//go:embed *.sql
var source embed.FS

func filenames() ([]string, error) {
	names, err := fs.Glob(source, "*.sql")
	sort.Strings(names)
	return names, err
}

func Apply(ctx context.Context, conn *pgx.Conn) error {
	names, err := filenames()
	if err != nil {
		return err
	}
	return pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(20739001);
			CREATE SCHEMA IF NOT EXISTS edgesync;
			CREATE TABLE IF NOT EXISTS edgesync.schema_migrations (name text PRIMARY KEY);
			GRANT USAGE ON SCHEMA edgesync TO edgesync_runtime;
			GRANT SELECT ON edgesync.schema_migrations TO edgesync_runtime;`); err != nil {
			return err
		}
		for _, name := range names {
			var applied bool
			err := tx.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM edgesync.schema_migrations WHERE name = $1)", name).Scan(&applied)
			if err != nil {
				return err
			}
			if applied {
				continue
			}
			sql, err := source.ReadFile(name)
			if err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, string(sql)); err != nil {
				return fmt.Errorf("apply %s: %w", name, err)
			}
			if _, err := tx.Exec(ctx, "INSERT INTO edgesync.schema_migrations (name) VALUES ($1)", name); err != nil {
				return err
			}
		}
		return nil
	})
}

func Ready(ctx context.Context, pool *pgxpool.Pool) error {
	names, err := filenames()
	if err != nil {
		return err
	}
	var installed string
	if err := pool.QueryRow(ctx, "SELECT COALESCE(string_agg(name, ',' ORDER BY name), '') FROM edgesync.schema_migrations").Scan(&installed); err != nil {
		return err
	}
	if installed != strings.Join(names, ",") {
		return fmt.Errorf("schema version mismatch")
	}
	return nil
}
