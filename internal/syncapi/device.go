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

type device struct {
	tenant, id uuid.UUID
	hash       []byte
}

func parseDevice(r *http.Request) (device, error) {
	parts := strings.Split(bearer(r), ".")
	if len(parts) != 3 || !parseSecret(parts[2]) {
		return device{}, unauthenticated
	}
	tenant, err := uuid.Parse(parts[0])
	id, idErr := uuid.Parse(parts[1])
	if err != nil || idErr != nil || !validID(id) || !validID(tenant) {
		return device{}, unauthenticated
	}
	return device{tenant, id, digest(parts[2])}, nil
}

func checkDevice(ctx context.Context, tx pgx.Tx, d device) error {
	var active bool
	err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM edgesync.devices
		WHERE tenant_id=$1 AND device_id=$2 AND credential_hash=$3
		AND revoked_at IS NULL AND credential_expires_at > clock_timestamp())`,
		d.tenant, d.id, d.hash).Scan(&active)
	if err == nil && !active {
		return unauthenticated
	}
	return err
}

type scopeRequest struct {
	Scope uuid.UUID `json:"scopeId"`
	Epoch string    `json:"grantEpoch"`
}

func (scope scopeRequest) valid() bool { return validID(scope.Scope) && positive(scope.Epoch) }

func positive(value string) bool {
	number, err := strconv.ParseInt(value, 10, 64)
	return err == nil && number > 0 && strconv.FormatInt(number, 10) == value
}

func authorizeScope(ctx context.Context, tx pgx.Tx, d device, scope scopeRequest, write bool) error {
	if err := checkDevice(ctx, tx, d); err != nil {
		return err
	}
	var epoch string
	var canRead, canWrite bool
	err := tx.QueryRow(ctx, `SELECT epoch::text,can_read,can_write FROM edgesync.scope_grants
		WHERE tenant_id=$1 AND device_id=$2 AND scope_id=$3`, d.tenant, d.id, scope.Scope).Scan(&epoch, &canRead, &canWrite)
	if errors.Is(err, pgx.ErrNoRows) {
		return forbidden
	}
	if err != nil {
		return err
	}
	if scope.Epoch != epoch {
		return grantChanged
	}
	if !canRead || write && !canWrite {
		return forbidden
	}
	return nil
}

type scopeInfo struct {
	scopeRequest
	Collection string `json:"collection"`
	Partition  string `json:"partition"`
	CanWrite   bool   `json:"canWrite"`
}

func (s *Server) scopes(_ http.ResponseWriter, r *http.Request) (any, error) {
	d, err := parseDevice(r)
	if err != nil {
		return nil, err
	}
	ctx := r.Context()
	return readTx(ctx, s, d.tenant, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) (any, error) {
		if err := checkDevice(ctx, tx, d); err != nil {
			return nil, err
		}
		rows, err := tx.Query(ctx, `SELECT g.scope_id,g.epoch::text,c.collection,c.partition,g.can_write
			FROM edgesync.scope_grants g JOIN edgesync.scopes c USING (tenant_id,scope_id)
			WHERE g.tenant_id=$1 AND g.device_id=$2 AND g.can_read ORDER BY g.scope_id`, d.tenant, d.id)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		scopes := []scopeInfo{}
		for rows.Next() {
			var scope scopeInfo
			if err := rows.Scan(&scope.Scope, &scope.Epoch, &scope.Collection, &scope.Partition, &scope.CanWrite); err != nil {
				return nil, err
			}
			scopes = append(scopes, scope)
		}
		return map[string]any{"scopes": scopes}, rows.Err()
	})
}

type enrollmentRequest struct {
	Token string `json:"token"`
}

func (s *Server) enroll(w http.ResponseWriter, r *http.Request) (any, error) {
	var request enrollmentRequest
	if err := decode(w, r, &request); err != nil {
		return nil, err
	}
	tenantText, rawSecret, found := strings.Cut(request.Token, ".")
	tenant, err := uuid.Parse(tenantText)
	if !found || !parseSecret(rawSecret) || err != nil || !validID(tenant) {
		return nil, unauthenticated
	}
	tokenHash := digest(rawSecret)
	ctx := r.Context()
	return readTx(ctx, s, tenant, pgx.TxOptions{}, func(tx pgx.Tx) (any, error) {
		if err := lockTenant(ctx, tx, tenant); err != nil {
			return nil, err
		}
		var issuer, subject string
		var existing *uuid.UUID
		err := tx.QueryRow(ctx, `UPDATE edgesync.enrollment_tokens SET consumed_at=clock_timestamp()
			WHERE tenant_id=$1 AND token_hash=$2 AND consumed_at IS NULL AND expires_at > clock_timestamp()
			RETURNING issuer,subject,device_id`, tenant, tokenHash).Scan(&issuer, &subject, &existing)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, unauthenticated
		}
		if err != nil {
			return nil, err
		}
		raw := secret()
		var expiry time.Time
		id := uuid.New()
		action := "device.enroll"
		if existing == nil {
			err = tx.QueryRow(ctx, `INSERT INTO edgesync.devices
				(tenant_id,device_id,issuer,subject,credential_hash,credential_expires_at)
				VALUES ($1,$2,$3,$4,$5,clock_timestamp()+interval '30 days')
				RETURNING credential_expires_at`, tenant, id, issuer, subject, digest(raw)).Scan(&expiry)
			if err != nil {
				return nil, err
			}
			_, err = tx.Exec(ctx, `INSERT INTO edgesync.scope_grants (tenant_id,device_id,scope_id,can_read,can_write)
				SELECT tenant_id,$3,scope_id,true,can_write FROM edgesync.enrollment_scopes
				WHERE tenant_id=$1 AND token_hash=$2`, tenant, tokenHash, id)
		} else {
			id = *existing
			action = "device.rotate"
			err = tx.QueryRow(ctx, `UPDATE edgesync.devices SET credential_hash=$3,
				credential_expires_at=clock_timestamp()+interval '30 days'
				WHERE tenant_id=$1 AND device_id=$2 AND revoked_at IS NULL
				RETURNING credential_expires_at`, tenant, id, digest(raw)).Scan(&expiry)
			if errors.Is(err, pgx.ErrNoRows) {
				return nil, unauthenticated
			}
			if err == nil {
				_, err = tx.Exec(ctx, `UPDATE edgesync.enrollment_tokens SET consumed_at=clock_timestamp()
					WHERE tenant_id=$1 AND device_id=$2 AND consumed_at IS NULL`, tenant, id)
			}
		}
		if err != nil {
			return nil, err
		}
		if err := audit(ctx, tx, tenant, issuer+"#"+subject, action, id.String(), "applied", uuid.NewString()); err != nil {
			return nil, err
		}
		return map[string]any{"tenantId": tenant, "deviceId": id, "credential": tenant.String() + "." + id.String() + "." + raw, "expiresAt": expiry}, nil
	})
}
