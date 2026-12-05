package main

import (
	"context"
	"encoding/hex"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/TadiwanasheGuchu/EdgeSync/internal/health"
	"github.com/TadiwanasheGuchu/EdgeSync/internal/syncapi"
	"github.com/TadiwanasheGuchu/EdgeSync/internal/telemetry"
	"github.com/TadiwanasheGuchu/EdgeSync/migrations"
	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/jackc/pgx/v5/pgxpool"
)

func run(ctx context.Context, logger *slog.Logger) error {
	shutdownTelemetry, err := telemetry.Start(ctx)
	if err != nil {
		return errors.New("invalid telemetry configuration")
	}
	defer func() {
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := shutdownTelemetry(shutdown); err != nil {
			logger.Warn("telemetry shutdown incomplete")
		}
	}()
	pool, err := pgxpool.New(ctx, "")
	if err != nil {
		return errors.New("invalid database configuration")
	}
	defer pool.Close()

	key, err := hex.DecodeString(os.Getenv("EDGESYNC_CHECKPOINT_KEY"))
	if err != nil || len(key) < 32 {
		return errors.New("EDGESYNC_CHECKPOINT_KEY must contain at least 32 hex-encoded bytes")
	}
	verify, err := adminVerifier(ctx)
	if err != nil {
		return err
	}
	probes := health.Handler(func(ctx context.Context) error { return migrations.Ready(ctx, pool) })
	mux := http.NewServeMux()
	mux.Handle("/health/", probes)
	mux.Handle("/v1/", syncapi.New(pool, key, verify, strings.Fields(os.Getenv("EDGESYNC_ALLOWED_ORIGINS")), logger).Handler())

	server := &http.Server{
		Addr:              ":8080",
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       20 * time.Second,
		MaxHeaderBytes:    16 << 10,
		IdleTimeout:       60 * time.Second,
	}
	listen := make(chan error, 1)
	go func() { listen <- server.ListenAndServe() }()
	logger.Info("API starting", "port", 8080)
	select {
	case err := <-listen:
		return err
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return server.Shutdown(shutdown)
	}
}

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stderr, nil))
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, logger); err != nil {
		logger.Error("API stopped", "error", err)
		os.Exit(1)
	}
}

func adminVerifier(ctx context.Context) (syncapi.VerifyAdmin, error) {
	issuer, audience := os.Getenv("EDGESYNC_OIDC_ISSUER"), os.Getenv("EDGESYNC_OIDC_AUDIENCE")
	if issuer == "" && audience == "" {
		return nil, nil
	}
	if issuer == "" || audience == "" {
		return nil, errors.New("OIDC issuer and audience must both be configured")
	}
	discovery, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	provider, err := oidc.NewProvider(discovery, issuer)
	if err != nil {
		return nil, errors.New("OIDC discovery failed")
	}
	verifier := provider.VerifierContext(ctx, &oidc.Config{ClientID: audience})
	return func(ctx context.Context, raw string) (syncapi.Identity, error) {
		token, err := verifier.Verify(ctx, raw)
		if err != nil {
			return syncapi.Identity{}, err
		}
		var claims struct {
			Type string `json:"typ"`
		}
		if err := token.Claims(&claims); err != nil || claims.Type != "Bearer" {
			return syncapi.Identity{}, errors.New("Keycloak bearer access token required")
		}
		return syncapi.Identity{Issuer: token.Issuer, Subject: token.Subject}, nil
	}, nil
}
