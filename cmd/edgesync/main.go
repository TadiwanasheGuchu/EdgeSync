package main

import (
	"context"
	"fmt"
	"github.com/TadiwanasheGuchu/EdgeSync/internal/syncapi"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"net/http"
	"os"
	"strings"
	"time"
)

func run(args []string) error {
	if len(args) > 0 && args[0] == "admin" {
		return admin(args[1:])
	}
	if len(args) > 0 && args[0] == "bootstrap" {
		return bootstrap(args[1:])
	}
	if len(args) != 3 || args[0] != "health" {
		return fmt.Errorf("usage: edgesync health <liveness|readiness> <base-url>")
	}
	paths := map[string]string{"liveness": "/health/live", "readiness": "/health/ready"}
	path, ok := paths[args[1]]
	if !ok {
		return fmt.Errorf("unknown health probe")
	}
	client := &http.Client{Timeout: 2 * time.Second}
	response, err := client.Get(strings.TrimRight(args[2], "/") + path)
	if err != nil {
		return fmt.Errorf("health probe could not connect")
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("health probe returned HTTP %d", response.StatusCode)
	}
	return nil
}

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func bootstrap(args []string) error {
	if len(args) != 7 {
		return fmt.Errorf("usage: edgesync bootstrap <tenant-id> <name> <scope-id> <collection> <partition> <issuer> <admin-subject>")
	}
	tenant, err := uuid.Parse(args[0])
	scope, scopeErr := uuid.Parse(args[2])
	if err != nil || scopeErr != nil {
		return fmt.Errorf("tenant and scope IDs must be UUIDs")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	pool, err := pgxpool.New(ctx, "")
	if err != nil {
		return fmt.Errorf("invalid database configuration")
	}
	defer pool.Close()
	err = syncapi.Bootstrap(ctx, pool, syncapi.BootstrapConfig{
		Tenant: tenant, Scope: scope, Name: args[1], Collection: args[3], Partition: args[4],
		Admin: syncapi.Identity{Issuer: args[5], Subject: args[6]},
	})
	if err != nil {
		return fmt.Errorf("bootstrap failed: %w", err)
	}
	return nil
}
