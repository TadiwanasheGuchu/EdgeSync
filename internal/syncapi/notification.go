package syncapi

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/coder/websocket"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

func (s *Server) notificationTicket(_ http.ResponseWriter, r *http.Request) (any, error) {
	d, err := parseDevice(r)
	if err != nil {
		return nil, err
	}
	ctx := r.Context()
	return readTx(ctx, s, d.tenant, pgx.TxOptions{}, func(tx pgx.Tx) (any, error) {
		if err := lockTenant(ctx, tx, d.tenant); err != nil {
			return nil, err
		}
		if err := checkDevice(ctx, tx, d); err != nil {
			return nil, err
		}
		if err := compact(ctx, tx, d.tenant); err != nil {
			return nil, err
		}
		var count int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM edgesync.notification_tickets
			WHERE tenant_id=$1 AND device_id=$2 AND expires_at>clock_timestamp()`, d.tenant, d.id).Scan(&count); err != nil {
			return nil, err
		}
		if count >= 8 {
			return nil, throttled
		}
		raw := secret()
		var expiry time.Time
		err := tx.QueryRow(ctx, `INSERT INTO edgesync.notification_tickets VALUES ($1,$2,$3,$4,clock_timestamp()+interval '30 seconds')
			RETURNING expires_at`, d.tenant, d.id, digest(raw), d.hash).Scan(&expiry)
		return map[string]any{"ticket": d.tenant.String() + "." + raw, "expiresAt": expiry}, err
	})
}

type notificationState struct {
	head   int64
	grants string
}

func notificationView(ctx context.Context, tx pgx.Tx, d device) (notificationState, error) {
	var state notificationState
	if err := checkDevice(ctx, tx, d); err != nil {
		return state, err
	}
	err := tx.QueryRow(ctx, `SELECT
		COALESCE(max((SELECT max(c.sequence) FROM edgesync.changes c WHERE
			c.tenant_id=g.tenant_id AND c.scope_id=g.scope_id AND g.can_read)),0),
		COALESCE(string_agg(g.scope_id::text||':'||g.epoch::text,',' ORDER BY g.scope_id),'')
		FROM edgesync.scope_grants g WHERE tenant_id=$1 AND device_id=$2`, d.tenant, d.id).Scan(&state.head, &state.grants)
	return state, err
}

func (s *Server) notifications(w http.ResponseWriter, r *http.Request) {
	origin := r.Header.Get("Origin")
	if origin != "" && !slices.Contains(s.origins, origin) {
		s.writeError(w, forbidden)
		return
	}
	if !strings.EqualFold(r.Header.Get("Upgrade"), "websocket") {
		s.writeError(w, badRequest)
		return
	}
	tenantText, raw, found := strings.Cut(r.URL.Query().Get("ticket"), ".")
	tenant, err := uuid.Parse(tenantText)
	if !found || err != nil || !validID(tenant) || !parseSecret(raw) {
		s.writeError(w, unauthenticated)
		return
	}
	select {
	case s.sockets <- struct{}{}:
		defer func() { <-s.sockets }()
	default:
		s.writeError(w, throttled)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	d, err := readTx(ctx, s, tenant, pgx.TxOptions{}, func(tx pgx.Tx) (device, error) {
		d := device{tenant: tenant}
		err := tx.QueryRow(ctx, `DELETE FROM edgesync.notification_tickets
			WHERE tenant_id=$1 AND ticket_hash=$2 AND expires_at>clock_timestamp() RETURNING device_id,credential_hash`,
			tenant, digest(raw)).Scan(&d.id, &d.hash)
		if errors.Is(err, pgx.ErrNoRows) {
			return d, unauthenticated
		}
		if err != nil {
			return d, err
		}
		return d, checkDevice(ctx, tx, d)
	})
	cancel()
	if err != nil {
		s.writeError(w, err)
		return
	}

	// Origin is matched above against the exact operator-configured allowlist.
	socket, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
	if err != nil {
		return
	}
	defer socket.CloseNow()
	monitor := socket.CloseRead(r.Context())
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	var previous notificationState
	first := true
	for {
		ctx, cancel := context.WithTimeout(monitor, time.Second)
		state, err := readTx(ctx, s, d.tenant, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) (notificationState, error) {
			return notificationView(ctx, tx, d)
		})
		cancel()
		if err != nil {
			_ = socket.Close(websocket.StatusPolicyViolation, "session unavailable")
			return
		}
		if first || state != previous {
			data := []byte(`{"type":"change"}`)
			if !first && state.grants != previous.grants {
				data = []byte(`{"type":"access_refresh"}`)
			}
			ctx, cancel := context.WithTimeout(monitor, time.Second)
			err := socket.Write(ctx, websocket.MessageText, data)
			cancel()
			if err != nil {
				return
			}
			previous, first = state, false
		}
		select {
		case <-monitor.Done():
			return
		case <-ticker.C:
		}
	}
}
