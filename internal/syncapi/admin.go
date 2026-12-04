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
	"github.com/jackc/pgx/v5/pgxpool"
)

type adminWork func(context.Context, pgx.Tx, uuid.UUID, Identity) (any, error)

func (s *Server) asAdmin(r *http.Request, work adminWork) (any, error) {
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
	return readTx(ctx, s, tenant, pgx.TxOptions{}, func(tx pgx.Tx) (any, error) {
		var allowed bool
		err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM edgesync.memberships
			WHERE tenant_id=$1 AND issuer=$2 AND subject=$3 AND role='tenant_admin')`, tenant, identity.Issuer, identity.Subject).Scan(&allowed)
		if err != nil {
			return nil, err
		}
		if !allowed {
			return nil, forbidden
		}
		if err := lockTenant(ctx, tx, tenant); err != nil {
			return nil, err
		}
		return work(ctx, tx, tenant, identity)
	})
}

type enrollmentScope struct {
	ID       uuid.UUID `json:"scopeId"`
	CanWrite bool      `json:"canWrite"`
}
type issueRequest struct {
	Subject string            `json:"subject"`
	Scopes  []enrollmentScope `json:"scopes"`
}

func (s *Server) issueEnrollment(w http.ResponseWriter, r *http.Request) (any, error) {
	var request issueRequest
	if err := decode(w, r, &request); err != nil {
		return nil, err
	}
	if !validLabel(request.Subject) || len(request.Scopes) < 1 {
		return nil, badRequest
	}
	if len(request.Scopes) > maxPage {
		return nil, tooLarge
	}
	return s.asAdmin(r, func(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, identity Identity) (any, error) {
		seen := map[uuid.UUID]bool{}
		for _, scope := range request.Scopes {
			if !validID(scope.ID) || seen[scope.ID] {
				return nil, badRequest
			}
			seen[scope.ID] = true
			var exists bool
			err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM edgesync.scopes WHERE tenant_id=$1 AND scope_id=$2)`, tenant, scope.ID).Scan(&exists)
			if err != nil {
				return nil, err
			}
			if !exists {
				return nil, notFound
			}
		}
		if _, err := tx.Exec(ctx, `INSERT INTO edgesync.memberships (tenant_id,issuer,subject,role)
			VALUES ($1,$2,$3,'application_user') ON CONFLICT DO NOTHING`, tenant, identity.Issuer, request.Subject); err != nil {
			return nil, err
		}
		token, err := issue(ctx, tx, tenant, Identity{identity.Issuer, request.Subject}, nil, request.Scopes)
		if err != nil {
			return nil, err
		}
		err = audit(ctx, tx, tenant, actor(identity), "device.issue_enrollment", request.Subject, "applied", uuid.NewString())
		return token, err
	})
}

func issue(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, principal Identity, id *uuid.UUID, scopes []enrollmentScope) (any, error) {
	raw := secret()
	hash := digest(raw)
	var expiry time.Time
	err := tx.QueryRow(ctx, `INSERT INTO edgesync.enrollment_tokens
		(tenant_id,token_hash,issuer,subject,device_id,expires_at) VALUES ($1,$2,$3,$4,$5,clock_timestamp()+interval '10 minutes')
		RETURNING expires_at`, tenant, hash, principal.Issuer, principal.Subject, id).Scan(&expiry)
	if err != nil {
		return nil, err
	}
	for _, scope := range scopes {
		if _, err := tx.Exec(ctx, `INSERT INTO edgesync.enrollment_scopes VALUES ($1,$2,$3,$4)`, tenant, hash, scope.ID, scope.CanWrite); err != nil {
			return nil, err
		}
	}
	return map[string]any{"token": tenant.String() + "." + raw, "expiresAt": expiry}, nil
}

func (s *Server) rotate(_ http.ResponseWriter, r *http.Request) (any, error) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil || !validID(id) {
		return nil, badRequest
	}
	return s.asAdmin(r, func(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, admin Identity) (any, error) {
		var principal Identity
		err := tx.QueryRow(ctx, `SELECT issuer,subject FROM edgesync.devices
			WHERE tenant_id=$1 AND device_id=$2 AND revoked_at IS NULL`, tenant, id).Scan(&principal.Issuer, &principal.Subject)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, notFound
		}
		if err != nil {
			return nil, err
		}
		token, err := issue(ctx, tx, tenant, principal, &id, nil)
		if err != nil {
			return nil, err
		}
		err = audit(ctx, tx, tenant, actor(admin), "device.issue_rotation", id.String(), "applied", uuid.NewString())
		return token, err
	})
}

func (s *Server) revoke(_ http.ResponseWriter, r *http.Request) (any, error) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil || !validID(id) {
		return nil, badRequest
	}
	return s.asAdmin(r, func(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, admin Identity) (any, error) {
		tag, err := tx.Exec(ctx, `UPDATE edgesync.devices SET revoked_at=clock_timestamp()
			WHERE tenant_id=$1 AND device_id=$2 AND revoked_at IS NULL`, tenant, id)
		if err != nil {
			return nil, err
		}
		if tag.RowsAffected() == 0 {
			return nil, notFound
		}
		err = audit(ctx, tx, tenant, actor(admin), "device.revoke", id.String(), "applied", uuid.NewString())
		return map[string]bool{"revoked": true}, err
	})
}

type grantRequest struct {
	Read  *bool `json:"canRead"`
	Write *bool `json:"canWrite"`
}

func (s *Server) setGrant(w http.ResponseWriter, r *http.Request) (any, error) {
	id, err := uuid.Parse(r.PathValue("id"))
	scope, scopeErr := uuid.Parse(r.PathValue("scopeId"))
	if err != nil || scopeErr != nil || !validID(id) || !validID(scope) {
		return nil, badRequest
	}
	var request grantRequest
	if err := decode(w, r, &request); err != nil {
		return nil, err
	}
	if request.Read == nil || request.Write == nil || *request.Write && !*request.Read {
		return nil, badRequest
	}
	return s.asAdmin(r, func(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, admin Identity) (any, error) {
		var exists bool
		err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM edgesync.scopes WHERE tenant_id=$1 AND scope_id=$2)
			AND EXISTS (SELECT 1 FROM edgesync.devices WHERE tenant_id=$1 AND device_id=$3 AND revoked_at IS NULL)`, tenant, scope, id).Scan(&exists)
		if err != nil {
			return nil, err
		}
		if !exists {
			return nil, notFound
		}
		var epoch int64
		err = tx.QueryRow(ctx, `INSERT INTO edgesync.scope_grants (tenant_id,device_id,scope_id,can_read,can_write)
			VALUES ($1,$2,$3,$4,$5) ON CONFLICT (tenant_id,device_id,scope_id)
			DO UPDATE SET epoch=edgesync.scope_grants.epoch+CASE
				WHEN (edgesync.scope_grants.can_read,edgesync.scope_grants.can_write) IS DISTINCT FROM
				(excluded.can_read,excluded.can_write) THEN 1 ELSE 0 END,
				can_read=excluded.can_read,can_write=excluded.can_write RETURNING epoch`, tenant, id, scope, request.Read, request.Write).Scan(&epoch)
		if err != nil {
			return nil, err
		}
		err = audit(ctx, tx, tenant, actor(admin), "device.set_grant", id.String()+"/"+scope.String(), "applied", uuid.NewString())
		return map[string]string{"grantEpoch": strconv.FormatInt(epoch, 10)}, err
	})
}

func actor(identity Identity) string { return identity.Issuer + "#" + identity.Subject }
func validLabel(value string) bool {
	return strings.TrimSpace(value) != "" && len(value) <= 256 && !strings.ContainsRune(value, 0)
}

type BootstrapConfig struct {
	Tenant, Scope               uuid.UUID
	Name, Collection, Partition string
	Admin                       Identity
}

func Bootstrap(ctx context.Context, pool *pgxpool.Pool, config BootstrapConfig) error {
	if !validID(config.Tenant) || !validID(config.Scope) || !validLabel(config.Name) ||
		!validLabel(config.Collection) || !validLabel(config.Partition) ||
		!validLabel(config.Admin.Issuer) || !validLabel(config.Admin.Subject) {
		return badRequest
	}
	server := &Server{pool: pool}
	_, err := readTx(ctx, server, config.Tenant, pgx.TxOptions{}, func(tx pgx.Tx) (struct{}, error) {
		steps := []struct {
			sql  string
			args []any
		}{
			{`INSERT INTO edgesync.tenants VALUES ($1,$2)`, []any{config.Tenant, config.Name}},
			{`INSERT INTO edgesync.tenant_sync_state (tenant_id) VALUES ($1)`, []any{config.Tenant}},
			{`INSERT INTO edgesync.memberships (tenant_id,issuer,subject,role) VALUES ($1,$2,$3,'tenant_admin')`,
				[]any{config.Tenant, config.Admin.Issuer, config.Admin.Subject}},
			{`INSERT INTO edgesync.scopes VALUES ($1,$2,$3,$4)`, []any{config.Tenant, config.Scope, config.Collection, config.Partition}},
		}
		for _, step := range steps {
			if _, err := tx.Exec(ctx, step.sql, step.args...); err != nil {
				return struct{}{}, err
			}
		}
		return struct{}{}, audit(ctx, tx, config.Tenant, "operator", "tenant.bootstrap", config.Tenant.String(), "applied", uuid.NewString())
	})
	return err
}
