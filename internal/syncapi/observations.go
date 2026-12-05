package syncapi

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

func (s *Server) inspect(r *http.Request, work adminWork) (any, error) {
	if s.admin == nil || bearer(r) == "" {
		return nil, unauthenticated
	}
	ctx := r.Context()
	identity, err := s.admin(ctx, bearer(r))
	if err != nil || identity.Issuer == "" || identity.Subject == "" {
		return nil, unauthenticated
	}
	tenant, err := uuid.Parse(r.PathValue("tenantId"))
	if err != nil || !validID(tenant) {
		return nil, badRequest
	}
	return readTx(ctx, s, tenant, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) (any, error) {
		var allowed bool
		err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT FROM edgesync.memberships
			WHERE tenant_id=$1 AND issuer=$2 AND subject=$3 AND role IN ('tenant_admin','auditor'))`,
			tenant, identity.Issuer, identity.Subject).Scan(&allowed)
		if err != nil {
			return nil, err
		}
		if !allowed {
			return nil, forbidden
		}
		return work(ctx, tx, tenant, identity)
	})
}

type deviceSummary struct {
	ID       uuid.UUID  `json:"deviceId"`
	Subject  string     `json:"subject"`
	State    string     `json:"state"`
	Expires  time.Time  `json:"expiresAt"`
	LastSeen *time.Time `json:"lastSeenAt"`
}

const deviceColumns = `d.device_id,d.subject,CASE
	WHEN d.revoked_at IS NOT NULL THEN 'revoked'
	WHEN d.credential_expires_at<=now() THEN 'expired' ELSE 'active' END,
	d.credential_expires_at,d.last_seen_at`

func (s *Server) operatorPage(r *http.Request, kind string, tenant uuid.UUID, identity Identity, filters string) (cursor, error) {
	d := device{tenant: tenant, id: uuid.NewSHA1(uuid.NameSpaceOID, []byte(strconv.Quote(identity.Issuer)+strconv.Quote(identity.Subject)))}
	binding := uuid.NewSHA1(uuid.NameSpaceURL, []byte(filters))
	raw := r.URL.Query().Get("cursor")
	if raw == "" {
		return cursor{Kind: kind, Tenant: tenant, Device: d.id, Scope: binding}, nil
	}
	token, err := s.decodeCursor(raw, kind, d)
	if err != nil || token.Scope != binding {
		return cursor{}, badRequest
	}
	return token, nil
}

func (s *Server) adminDevices(_ http.ResponseWriter, r *http.Request) (any, error) {
	query := r.URL.Query()
	state, rawScope := query.Get("state"), query.Get("scopeId")
	if state != "" && state != "revoked" && state != "expired" && state != "active" {
		return nil, badRequest
	}
	var scope *uuid.UUID
	if rawScope != "" {
		id, err := uuid.Parse(rawScope)
		if err != nil || !validID(id) {
			return nil, badRequest
		}
		scope = &id
	}
	return s.inspect(r, func(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, id Identity) (any, error) {
		page, err := s.operatorPage(r, "admin_devices", tenant, id, state+"|"+rawScope)
		if err != nil {
			return nil, err
		}
		rows, err := tx.Query(ctx, `SELECT `+deviceColumns+` FROM edgesync.devices d WHERE tenant_id=$1 AND device_id>$2
			AND ($3='' OR $3=CASE WHEN d.revoked_at IS NOT NULL THEN 'revoked'
			WHEN d.credential_expires_at<=now() THEN 'expired' ELSE 'active' END)
			AND ($4::uuid IS NULL OR EXISTS(SELECT FROM edgesync.scope_grants g WHERE
				g.tenant_id=d.tenant_id AND g.device_id=d.device_id AND g.scope_id=$4 AND g.can_read))
			ORDER BY device_id LIMIT $5`, tenant, page.After, state, scope, maxPage+1)
		if err != nil {
			return nil, err
		}
		items, err := pgx.CollectRows(rows, pgx.RowToStructByPos[deviceSummary])
		if err != nil {
			return nil, err
		}
		next := ""
		if len(items) > maxPage {
			items = items[:maxPage]
			page.After = items[len(items)-1].ID
			next = s.sign(page)
		}
		return map[string]any{"devices": items, "nextCursor": next}, nil
	})
}

type grantSummary struct {
	Scope      uuid.UUID `json:"scopeId"`
	Collection string    `json:"collection"`
	Partition  string    `json:"partition"`
	Epoch      string    `json:"grantEpoch"`
	Read       bool      `json:"canRead"`
	Write      bool      `json:"canWrite"`
}

func (s *Server) adminDevice(_ http.ResponseWriter, r *http.Request) (any, error) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil || !validID(id) {
		return nil, badRequest
	}
	return s.inspect(r, func(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, _ Identity) (any, error) {
		var device deviceSummary
		err := tx.QueryRow(ctx, `SELECT `+deviceColumns+` FROM edgesync.devices d WHERE tenant_id=$1 AND device_id=$2`, tenant, id).
			Scan(&device.ID, &device.Subject, &device.State, &device.Expires, &device.LastSeen)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, notFound
		}
		if err != nil {
			return nil, err
		}
		rows, err := tx.Query(ctx, `SELECT g.scope_id,c.collection,c.partition,g.epoch::text,g.can_read,g.can_write
			FROM edgesync.scope_grants g JOIN edgesync.scopes c USING(tenant_id,scope_id)
			WHERE g.tenant_id=$1 AND g.device_id=$2 ORDER BY c.collection,c.partition LIMIT 501`, tenant, id)
		if err != nil {
			return nil, err
		}
		grants, err := pgx.CollectRows(rows, pgx.RowToStructByPos[grantSummary])
		if err != nil {
			return nil, err
		}
		if len(grants) > 500 {
			return nil, tooLarge
		}
		return map[string]any{"device": device, "grants": grants}, nil
	})
}

func (s *Server) adminScopes(_ http.ResponseWriter, r *http.Request) (any, error) {
	type item struct {
		ID         uuid.UUID `json:"scopeId"`
		Collection string    `json:"collection"`
		Partition  string    `json:"partition"`
	}
	return s.inspect(r, func(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, id Identity) (any, error) {
		page, err := s.operatorPage(r, "admin_scopes", tenant, id, "")
		if err != nil {
			return nil, err
		}
		rows, err := tx.Query(ctx, `SELECT scope_id,collection,partition FROM edgesync.scopes WHERE tenant_id=$1
			AND scope_id>$2 ORDER BY scope_id LIMIT $3`, tenant, page.After, maxPage+1)
		if err != nil {
			return nil, err
		}
		items, err := pgx.CollectRows(rows, pgx.RowToStructByPos[item])
		if err != nil {
			return nil, err
		}
		next := ""
		if len(items) > maxPage {
			items = items[:maxPage]
			page.After = items[len(items)-1].ID
			next = s.sign(page)
		}
		return map[string]any{"scopes": items, "nextCursor": next}, nil
	})
}

type auditItem struct {
	ID          uuid.UUID `json:"eventId"`
	Actor       string    `json:"actor"`
	Action      string    `json:"action"`
	Target      string    `json:"target"`
	Outcome     string    `json:"outcome"`
	Correlation string    `json:"correlationId"`
	Time        time.Time `json:"recordedAt"`
}

func (s *Server) adminAudit(_ http.ResponseWriter, r *http.Request) (any, error) {
	query := r.URL.Query()
	from, fromErr := time.Parse(time.RFC3339, query.Get("from"))
	to, toErr := time.Parse(time.RFC3339, query.Get("to"))
	who, action := query.Get("actor"), query.Get("action")
	if fromErr != nil || toErr != nil || !to.After(from) || to.Sub(from) > 31*24*time.Hour ||
		len(who) > 512 || len(action) > 80 || strings.ContainsRune(who, 0) || strings.ContainsRune(action, 0) {
		return nil, badRequest
	}
	return s.inspect(r, func(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, id Identity) (any, error) {
		page, err := s.operatorPage(r, "admin_audit", tenant, id,
			strconv.FormatInt(from.UnixNano(), 10)+"|"+strconv.FormatInt(to.UnixNano(), 10)+"|"+strconv.Quote(who)+strconv.Quote(action))
		if err != nil {
			return nil, err
		}
		var previous *time.Time
		if page.After != uuid.Nil {
			stamp := time.UnixMicro(page.Position)
			previous = &stamp
		}
		rows, err := tx.Query(ctx, `SELECT event_id,actor,action,target,outcome,correlation_id,recorded_at
			FROM edgesync.audit_events WHERE tenant_id=$1 AND recorded_at >= $2 AND recorded_at < $3
			AND ($4='' OR actor=$4) AND ($5='' OR action=$5)
			AND ($6::timestamptz IS NULL OR (recorded_at,event_id)<($6,$7))
			ORDER BY recorded_at DESC,event_id DESC LIMIT $8`, tenant, from, to, who, action, previous, page.After, maxPage+1)
		if err != nil {
			return nil, err
		}
		items, err := pgx.CollectRows(rows, pgx.RowToStructByPos[auditItem])
		if err != nil {
			return nil, err
		}
		next := ""
		if len(items) > maxPage {
			items = items[:maxPage]
			last := items[len(items)-1]
			page.Position = last.Time.UnixMicro()
			page.After = last.ID
			next = s.sign(page)
		}
		return map[string]any{"events": items, "nextCursor": next}, nil
	})
}

func (s *Server) adminHealth(_ http.ResponseWriter, r *http.Request) (any, error) {
	hours, err := strconv.Atoi(r.URL.Query().Get("hours"))
	if err != nil || hours < 1 || hours > 168 {
		return nil, badRequest
	}
	type bucket struct {
		At        time.Time `json:"at"`
		Applied   int64     `json:"applied"`
		Conflicts int64     `json:"conflicts"`
	}
	return s.inspect(r, func(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, _ Identity) (any, error) {
		var now time.Time
		if err := tx.QueryRow(ctx, `SELECT now()`).Scan(&now); err != nil {
			return nil, err
		}
		rows, err := tx.Query(ctx, `SELECT date_bin(interval '1 hour',recorded_at,timestamptz '2000-01-01 UTC'),
			count(*) FILTER(WHERE outcome='applied'),count(*) FILTER(WHERE outcome='conflict')
			FROM edgesync.audit_events WHERE tenant_id=$1 AND recorded_at>=$2 AND recorded_at<$3
			AND action IN ('sync.create','sync.update','sync.delete') GROUP BY 1 ORDER BY 1`,
			tenant, now.Add(-time.Duration(hours)*time.Hour), now)
		if err != nil {
			return nil, err
		}
		buckets, err := pgx.CollectRows(rows, pgx.RowToStructByPos[bucket])
		if err != nil {
			return nil, err
		}
		head, floor, err := bounds(ctx, tx, tenant)
		if err != nil {
			return nil, err
		}
		return map[string]any{"sampledAt": now, "hours": hours, "head": strconv.FormatInt(head, 10),
			"retentionFloor": strconv.FormatInt(floor, 10), "buckets": buckets}, nil
	})
}
