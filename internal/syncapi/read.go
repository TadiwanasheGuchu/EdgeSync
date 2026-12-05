package syncapi

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

type cursor struct {
	Version  int       `json:"v"`
	Kind     string    `json:"kind"`
	Tenant   uuid.UUID `json:"tenant"`
	Device   uuid.UUID `json:"device"`
	Scope    uuid.UUID `json:"scope"`
	Epoch    string    `json:"epoch"`
	Position int64     `json:"position"`
	Session  uuid.UUID `json:"session,omitempty"`
	After    uuid.UUID `json:"after,omitempty"`
}

const checkpointBytes = 65

func (s *Server) sign(token cursor) string {
	token.Version = 1
	body, _ := json.Marshal(token)
	return s.signCursorBody(body)
}

func (s *Server) signCursorBody(body []byte) string {
	mac := hmac.New(sha256.New, s.key)
	mac.Write(body)
	return base64.RawURLEncoding.EncodeToString(body) + "." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func (s *Server) decodeCursor(value, kind string, d device) (cursor, error) {
	var token cursor
	if len(value) > 2048 {
		return token, badRequest
	}
	raw, signature, ok := strings.Cut(value, ".")
	body, bodyErr := base64.RawURLEncoding.Strict().DecodeString(raw)
	tag, tagErr := base64.RawURLEncoding.Strict().DecodeString(signature)
	if !ok || bodyErr != nil || tagErr != nil {
		return token, badRequest
	}
	mac := hmac.New(sha256.New, s.key)
	mac.Write(body)
	if !hmac.Equal(tag, mac.Sum(nil)) {
		return cursor{}, badRequest
	}
	if len(body) == checkpointBytes && body[0] == 2 {
		position := int64(binary.BigEndian.Uint64(body[49:57]))
		epoch := int64(binary.BigEndian.Uint64(body[57:65]))
		if position < 0 || epoch <= 0 {
			return cursor{}, badRequest
		}
		token = cursor{Version: 1, Kind: "checkpoint", Tenant: uuid.UUID(body[1:17]),
			Device: uuid.UUID(body[17:33]), Scope: uuid.UUID(body[33:49]),
			Position: position, Epoch: strconv.FormatInt(epoch, 10)}
	} else if json.Unmarshal(body, &token) != nil {
		return cursor{}, badRequest
	}
	if token.Version != 1 || token.Kind != kind || token.Tenant != d.tenant || token.Device != d.id {
		return cursor{}, badRequest
	}
	return token, nil
}

func (s *Server) checkpoint(d device, scope scopeRequest, position int64) string {
	// The first byte identifies the compact checkpoint format. Other cursor types
	// still use JSON, and older signed JSON checkpoints remain readable.
	body := make([]byte, checkpointBytes)
	body[0] = 2
	copy(body[1:17], d.tenant[:])
	copy(body[17:33], d.id[:])
	copy(body[33:49], scope.Scope[:])
	epoch, _ := strconv.ParseUint(scope.Epoch, 10, 63) // The grant epoch was validated before signing.
	binary.BigEndian.PutUint64(body[49:57], uint64(position))
	binary.BigEndian.PutUint64(body[57:65], epoch)
	return s.signCursorBody(body)
}

type pullRequest struct {
	scopeRequest
	Checkpoint string `json:"checkpoint"`
	Limit      *int   `json:"limit,omitempty"`
}

type change struct {
	Sequence string          `json:"sequence"`
	Record   uuid.UUID       `json:"recordId"`
	Revision string          `json:"revision"`
	Kind     string          `json:"kind"`
	Document json.RawMessage `json:"document,omitempty"`
}

func limits(limit *int) (int, error) {
	if limit == nil {
		return maxPage, nil
	}
	if *limit < 1 {
		return 0, badRequest
	}
	if *limit > maxPage {
		return 0, tooLarge
	}
	return *limit, nil
}

func bounds(ctx context.Context, tx pgx.Tx, tenant uuid.UUID) (head, floor int64, err error) {
	err = tx.QueryRow(ctx, `SELECT head,retention_floor FROM edgesync.tenant_sync_state WHERE tenant_id=$1`, tenant).Scan(&head, &floor)
	return
}

func (s *Server) pull(w http.ResponseWriter, r *http.Request) (any, error) {
	d, err := parseDevice(r)
	if err != nil {
		return nil, err
	}
	var request pullRequest
	if err := decode(w, r, &request); err != nil {
		return nil, err
	}
	if !request.valid() {
		return nil, badRequest
	}
	limit, err := limits(request.Limit)
	if err != nil {
		return nil, err
	}
	token, err := s.decodeCursor(request.Checkpoint, "checkpoint", d)
	if err != nil || token.Scope != request.Scope {
		return nil, badRequest
	}
	ctx := r.Context()
	if err := s.maintain(ctx, d); err != nil {
		return nil, err
	}
	return readTx(ctx, s, d.tenant, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) (any, error) {
		if err := authorizeScope(ctx, tx, d, request.scopeRequest, false); err != nil {
			return nil, err
		}
		if token.Epoch != request.Epoch {
			return nil, grantChanged
		}
		head, floor, err := bounds(ctx, tx, d.tenant)
		if err != nil {
			return nil, err
		}
		if token.Position < floor || token.Position > head {
			return nil, snapshotRequired
		}
		lag.Record(ctx, head-token.Position)
		rows, err := tx.Query(ctx, `SELECT sequence,sequence::text,record_id,revision::text,kind,document
			FROM edgesync.changes WHERE tenant_id=$1 AND scope_id=$2 AND sequence>$3 AND sequence<=$4
			ORDER BY changes.sequence LIMIT $5`, d.tenant, request.Scope, token.Position, head, limit+1)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		changes := []change{}
		last := head
		hasMore := false
		size := 0
		for rows.Next() {
			var item change
			var position int64
			if err := rows.Scan(&position, &item.Sequence, &item.Record, &item.Revision, &item.Kind, &item.Document); err != nil {
				return nil, err
			}
			encoded, err := json.Marshal(item)
			if err != nil {
				return nil, err
			}
			size += len(encoded) + 1
			if len(changes) == limit || size > maxBody-4096 {
				hasMore = true
				break
			}
			changes = append(changes, item)
			last = position
		}
		if err := rows.Err(); err != nil {
			return nil, err
		}
		if !hasMore {
			last = head
		}
		return map[string]any{"changes": changes, "checkpoint": s.checkpoint(d, request.scopeRequest, last), "hasMore": hasMore}, nil
	})
}

func (s *Server) snapshot(w http.ResponseWriter, r *http.Request) (any, error) {
	d, err := parseDevice(r)
	if err != nil {
		return nil, err
	}
	var request scopeRequest
	if err := decode(w, r, &request); err != nil {
		return nil, err
	}
	if !request.valid() {
		return nil, badRequest
	}
	ctx := r.Context()
	if err := s.maintain(ctx, d); err != nil {
		return nil, err
	}
	return readTx(ctx, s, d.tenant, pgx.TxOptions{IsoLevel: pgx.RepeatableRead}, func(tx pgx.Tx) (any, error) {
		if err := authorizeScope(ctx, tx, d, request, false); err != nil {
			return nil, err
		}
		// Updating the device serializes snapshot allocation for repeatable-read callers.
		if _, err := tx.Exec(ctx, `UPDATE edgesync.devices SET last_seen_at=clock_timestamp()
			WHERE tenant_id=$1 AND device_id=$2`, d.tenant, d.id); err != nil {
			return nil, err
		}
		var sessions int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM edgesync.snapshot_sessions
			WHERE tenant_id=$1 AND device_id=$2 AND expires_at>clock_timestamp()`, d.tenant, d.id).Scan(&sessions); err != nil {
			return nil, err
		}
		if sessions >= 8 {
			return nil, throttled
		}
		head, _, err := bounds(ctx, tx, d.tenant)
		if err != nil {
			return nil, err
		}
		var bounded bool
		if err := tx.QueryRow(ctx, `SELECT count(*) <= $3 AND COALESCE(sum(octet_length(document::text)),0) <= $4
			FROM edgesync.records WHERE tenant_id=$1 AND scope_id=$2 AND document IS NOT NULL`,
			d.tenant, request.Scope, maxScopeRows, maxScopeBytes).Scan(&bounded); err != nil {
			return nil, err
		}
		if !bounded {
			return nil, tooLarge
		}
		id := uuid.New()
		var expiry time.Time
		if err := tx.QueryRow(ctx, `INSERT INTO edgesync.snapshot_sessions
			(tenant_id,snapshot_id,device_id,scope_id,grant_epoch,watermark,expires_at)
			VALUES ($1,$2,$3,$4,$5::text::bigint,$6,clock_timestamp()+interval '15 minutes') RETURNING expires_at`,
			d.tenant, id, d.id, request.Scope, request.Epoch, head).Scan(&expiry); err != nil {
			return nil, err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO edgesync.snapshot_items
			(tenant_id,snapshot_id,scope_id,record_id,revision,document)
			SELECT tenant_id,$3,scope_id,record_id,revision,document FROM edgesync.records
			WHERE tenant_id=$1 AND scope_id=$2 AND document IS NOT NULL`, d.tenant, request.Scope, id); err != nil {
			return nil, err
		}
		return map[string]any{"snapshotId": id, "expiresAt": expiry}, nil
	})
}

type snapshotItem struct {
	Record   uuid.UUID       `json:"recordId"`
	Revision string          `json:"revision"`
	Document json.RawMessage `json:"document"`
}

func (s *Server) snapshotPage(_ http.ResponseWriter, r *http.Request) (any, error) {
	d, err := parseDevice(r)
	if err != nil {
		return nil, err
	}
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil || !validID(id) {
		return nil, badRequest
	}
	var continuation *cursor
	if raw := r.URL.Query().Get("pageToken"); raw != "" {
		token, err := s.decodeCursor(raw, "snapshot", d)
		if err != nil || token.Session != id {
			return nil, badRequest
		}
		continuation = &token
	}
	ctx := r.Context()
	return readTx(ctx, s, d.tenant, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) (any, error) {
		if err := checkDevice(ctx, tx, d); err != nil {
			return nil, err
		}
		var scope scopeRequest
		var head int64
		var expired bool
		err := tx.QueryRow(ctx, `SELECT scope_id,grant_epoch::text,watermark,expires_at<=clock_timestamp()
			FROM edgesync.snapshot_sessions WHERE tenant_id=$1 AND device_id=$2 AND snapshot_id=$3`, d.tenant, d.id, id).Scan(&scope.Scope, &scope.Epoch, &head, &expired)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, snapshotExpired
		}
		if err != nil {
			return nil, err
		}
		if err := authorizeScope(ctx, tx, d, scope, false); err != nil {
			return nil, err
		}
		_, floor, err := bounds(ctx, tx, d.tenant)
		if err != nil {
			return nil, err
		}
		if expired || head < floor {
			return nil, snapshotExpired
		}
		var after uuid.UUID
		if continuation != nil {
			if continuation.Scope != scope.Scope || continuation.Epoch != scope.Epoch || continuation.Position != head {
				return nil, badRequest
			}
			after = continuation.After
		}
		rows, err := tx.Query(ctx, `SELECT record_id,revision::text,document FROM edgesync.snapshot_items
			WHERE tenant_id=$1 AND snapshot_id=$2 AND scope_id=$3 AND record_id>$4 ORDER BY record_id LIMIT $5`,
			d.tenant, id, scope.Scope, after, maxPage+1)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		items := []snapshotItem{}
		hasMore := false
		size := 0
		for rows.Next() {
			var item snapshotItem
			if err := rows.Scan(&item.Record, &item.Revision, &item.Document); err != nil {
				return nil, err
			}
			encoded, err := json.Marshal(item)
			if err != nil {
				return nil, err
			}
			size += len(encoded) + 1
			if len(items) == maxPage || size > maxBody-4096 {
				hasMore = true
				break
			}
			items = append(items, item)
			after = item.Record
		}
		if err := rows.Err(); err != nil {
			return nil, err
		}
		result := map[string]any{"items": items}
		if hasMore {
			result["nextPageToken"] = s.sign(cursor{Kind: "snapshot", Tenant: d.tenant, Device: d.id, Scope: scope.Scope, Epoch: scope.Epoch, Position: head, Session: id, After: after})
		} else {
			result["checkpoint"] = s.checkpoint(d, scope, head)
		}
		return result, nil
	})
}
