package syncapi

import (
	"compress/gzip"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	maxBody       = 1 << 20
	maxDocument   = 16 << 10
	maxPage       = 50
	maxScopeRows  = 10000
	maxScopeBytes = 32 << 20
)

type Identity struct{ Issuer, Subject string }
type VerifyAdmin func(context.Context, string) (Identity, error)

type Server struct {
	pool    *pgxpool.Pool
	key     []byte
	admin   VerifyAdmin
	logger  *slog.Logger
	origins []string
	sockets chan struct{}
}

func New(pool *pgxpool.Pool, key []byte, admin VerifyAdmin, origins []string, logger *slog.Logger) *Server {
	return &Server{pool: pool, key: slices.Clone(key), admin: admin, origins: slices.Clone(origins), logger: logger, sockets: make(chan struct{}, 128)}
}

type apiError struct {
	status int
	code   string
}

func (e apiError) Error() string { return e.code }

var (
	badRequest       = apiError{400, "invalid_request"}
	unauthenticated  = apiError{401, "invalid_credentials"}
	forbidden        = apiError{403, "insufficient_grant"}
	notFound         = apiError{404, "not_found"}
	grantChanged     = apiError{409, "grant_changed"}
	snapshotRequired = apiError{409, "snapshot_required"}
	snapshotExpired  = apiError{410, "snapshot_expired"}
	tooLarge         = apiError{413, "limit_exceeded"}
	throttled        = apiError{429, "rate_limited"}
)

type endpoint func(http.ResponseWriter, *http.Request) (any, error)

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/devices/enroll", s.wrap(s.enroll))
	mux.HandleFunc("GET /v1/sync/scopes", s.wrap(s.scopes))
	mux.HandleFunc("POST /v1/sync/push", s.wrap(s.push))
	mux.HandleFunc("POST /v1/sync/pull", s.wrap(s.pull))
	mux.HandleFunc("POST /v1/sync/snapshots", s.wrap(s.snapshot))
	mux.HandleFunc("GET /v1/sync/snapshots/{id}", s.wrap(s.snapshotPage))
	mux.HandleFunc("POST /v1/sync/notification-tickets", s.wrap(s.notificationTicket))
	mux.HandleFunc("GET /v1/sync/notifications", s.notifications)
	mux.HandleFunc("POST /v1/admin/tenants/{tenantId}/enrollments", s.wrap(s.issueEnrollment))
	mux.HandleFunc("POST /v1/admin/tenants/{tenantId}/devices/{id}/rotate", s.wrap(s.rotate))
	mux.HandleFunc("POST /v1/admin/tenants/{tenantId}/devices/{id}/revoke", s.wrap(s.revoke))
	mux.HandleFunc("PUT /v1/admin/tenants/{tenantId}/devices/{id}/grants/{scopeId}", s.wrap(s.setGrant))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Add("Vary", "Origin")
		if origin := r.Header.Get("Origin"); origin != "" && slices.Contains(s.origins, origin) {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type")
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, OPTIONS")
			if r.Method == http.MethodOptions {
				w.WriteHeader(http.StatusNoContent)
				return
			}
		}
		mux.ServeHTTP(w, r)
	})
}

func (s *Server) wrap(handler endpoint) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
		defer cancel()
		result, err := handler(w, r.WithContext(ctx))
		if err != nil {
			s.writeError(w, err)
			return
		}
		body, err := json.Marshal(result)
		if err != nil || len(body) > maxBody {
			s.writeError(w, errors.New("invalid server response"))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Add("Vary", "Accept-Encoding")
		if acceptsGzip(r.Header.Get("Accept-Encoding")) && len(body) >= 1024 {
			w.Header().Set("Content-Encoding", "gzip")
			compressed := gzip.NewWriter(w)
			_, _ = compressed.Write(body)
			_ = compressed.Close()
			return
		}
		_, _ = w.Write(body)
	}
}

func acceptsGzip(header string) bool {
	for part := range strings.SplitSeq(header, ",") {
		coding, parameter, _ := strings.Cut(strings.TrimSpace(part), ";")
		if strings.EqualFold(strings.TrimSpace(coding), "gzip") {
			switch strings.TrimSpace(parameter) {
			case "", "q=1", "q=1.0":
				return true
			}
		}
	}
	return false
}

func (s *Server) writeError(w http.ResponseWriter, err error) {
	var response apiError
	id := uuid.NewString()
	if !errors.As(err, &response) {
		response = apiError{503, "temporarily_unavailable"}
		var pgError *pgconn.PgError
		if errors.As(err, &pgError) {
			s.logger.Error("sync database request failed", "request_id", id, "sqlstate", pgError.Code)
		} else {
			s.logger.Error("sync request failed", "request_id", id)
		}
	}
	if response.status == 429 {
		w.Header().Set("Retry-After", "60")
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(response.status)
	_ = json.NewEncoder(w).Encode(map[string]string{"code": response.code, "message": http.StatusText(response.status), "requestId": id})
}

func decode(w http.ResponseWriter, r *http.Request, dest any) error {
	if value := r.Header.Get("Content-Encoding"); value != "" && value != "identity" {
		return apiError{415, "unsupported_encoding"}
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBody))
	if err != nil {
		var limit *http.MaxBytesError
		if errors.As(err, &limit) {
			return tooLarge
		}
		return badRequest
	}
	if !validJSON(body) {
		return badRequest
	}
	decoder := json.NewDecoder(strings.NewReader(string(body)))
	decoder.DisallowUnknownFields()
	if decoder.Decode(dest) != nil {
		return badRequest
	}
	return nil
}

func bearer(r *http.Request) string {
	value, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok {
		return ""
	}
	return value
}

func secret() string {
	var value [32]byte
	rand.Read(value[:])
	return base64.RawURLEncoding.EncodeToString(value[:])
}

func digest(value string) []byte {
	hash := sha256.Sum256([]byte(value))
	return hash[:]
}

func parseSecret(value string) bool {
	decoded, err := base64.RawURLEncoding.Strict().DecodeString(value)
	return err == nil && len(decoded) == 32
}

func validID(id uuid.UUID) bool { return id != uuid.Nil }

func readTx[T any](ctx context.Context, s *Server, tenant uuid.UUID, options pgx.TxOptions, fn func(pgx.Tx) (T, error)) (T, error) {
	var result T
	err := pgx.BeginTxFunc(ctx, s.pool, options, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SELECT set_config('edgesync.tenant_id', $1, true)", tenant.String()); err != nil {
			return err
		}
		var err error
		result, err = fn(tx)
		return err
	})
	return result, err
}

func lockTenant(ctx context.Context, tx pgx.Tx, tenant uuid.UUID) error {
	var head int64
	err := tx.QueryRow(ctx, "SELECT head FROM edgesync.tenant_sync_state WHERE tenant_id=$1 FOR UPDATE", tenant).Scan(&head)
	if errors.Is(err, pgx.ErrNoRows) {
		return unauthenticated
	}
	return err
}

func audit(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, actor, action, target, outcome, correlation string) error {
	_, err := tx.Exec(ctx, `INSERT INTO edgesync.audit_events
		(tenant_id,event_id,actor,action,target,outcome,correlation_id)
		VALUES ($1,$2,$3,$4,$5,$6,$7)`, tenant, uuid.New(), actor, action, target, outcome, correlation)
	return err
}
