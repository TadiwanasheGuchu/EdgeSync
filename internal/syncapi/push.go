package syncapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

	"github.com/cyberphone/json-canonicalization/go/src/webpki.org/jsoncanonicalizer"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
)

type operation struct {
	ID       uuid.UUID       `json:"operationId"`
	Record   uuid.UUID       `json:"recordId"`
	Kind     string          `json:"kind"`
	Base     json.RawMessage `json:"baseRevision"`
	Document json.RawMessage `json:"document,omitempty"`
}

type pushRequest struct {
	scopeRequest
	Operations []operation `json:"operations"`
}

type disposition struct {
	ID       uuid.UUID       `json:"operationId"`
	Status   string          `json:"status"`
	Code     string          `json:"code,omitempty"`
	Revision string          `json:"revision,omitempty"`
	Sequence string          `json:"sequence,omitempty"`
	Observed json.RawMessage `json:"observedRevision,omitempty"`
}

func prepare(scope scopeRequest, op operation) (base int64, document []byte, hash []byte, code string) {
	if op.Kind == "create" {
		if string(op.Base) != "null" {
			return 0, nil, nil, "invalid_base_revision"
		}
	} else {
		var rawBase string
		if json.Unmarshal(op.Base, &rawBase) != nil || !positive(rawBase) {
			return 0, nil, nil, "invalid_base_revision"
		}
		base, _ = strconv.ParseInt(rawBase, 10, 64)
	}
	switch op.Kind {
	case "create", "update":
		if len(op.Document) == 0 || bytes.TrimSpace(op.Document)[0] != '{' {
			return 0, nil, nil, "invalid_document"
		}
		var err error
		document, err = jsoncanonicalizer.Transform(op.Document)
		if err != nil {
			return 0, nil, nil, "invalid_document"
		}
		if len(document) > maxDocument {
			return 0, nil, nil, "document_too_large"
		}
		op.Document = document
	case "delete":
		if len(op.Document) != 0 {
			return 0, nil, nil, "invalid_document"
		}
	default:
		return 0, nil, nil, "invalid_operation_kind"
	}
	payload, err := json.Marshal(struct {
		scopeRequest
		operation
	}{scope, op})
	if err != nil {
		return 0, nil, nil, "invalid_operation"
	}
	canonical, err := jsoncanonicalizer.Transform(payload)
	if err != nil {
		return 0, nil, nil, "invalid_operation"
	}
	return base, document, digest(string(canonical)), ""
}

func (s *Server) push(w http.ResponseWriter, r *http.Request) (any, error) {
	d, err := parseDevice(r)
	if err != nil {
		return nil, err
	}
	var request pushRequest
	if err := decode(w, r, &request); err != nil {
		return nil, err
	}
	if !request.valid() || len(request.Operations) == 0 {
		return nil, badRequest
	}
	if len(request.Operations) > maxPage {
		return nil, tooLarge
	}
	seen := make(map[uuid.UUID]bool, len(request.Operations))
	for _, op := range request.Operations {
		if !validID(op.ID) || !validID(op.Record) || seen[op.ID] {
			return nil, badRequest
		}
		seen[op.ID] = true
	}
	ctx := r.Context()
	results := make([]disposition, 0, len(request.Operations))
	for _, op := range request.Operations {
		result, err := readTx(ctx, s, d.tenant, pgx.TxOptions{}, func(tx pgx.Tx) (disposition, error) {
			if err := lockTenant(ctx, tx, d.tenant); err != nil {
				return disposition{}, err
			}
			if err := authorizeScope(ctx, tx, d, request.scopeRequest, true); err != nil {
				return disposition{}, err
			}
			if err := compact(ctx, tx, d.tenant); err != nil {
				return disposition{}, err
			}
			return applyOperation(ctx, tx, d, request.scopeRequest, op)
		})
		if err != nil {
			return nil, err
		}
		results = append(results, result)
		outcomes.Add(ctx, 1, metric.WithAttributes(attribute.String("outcome", result.Status)))
	}
	return map[string]any{"results": results}, nil
}

func applyOperation(ctx context.Context, tx pgx.Tx, d device, scope scopeRequest, op operation) (disposition, error) {
	base, document, hash, code := prepare(scope, op)
	if code != "" {
		return disposition{ID: op.ID, Status: "rejected", Code: code}, nil
	}

	var storedHash []byte
	var status string
	var revision, sequence *int64
	var conflict *string
	err := tx.QueryRow(ctx, `SELECT request_digest,status,revision,sequence,conflict_code
		FROM edgesync.operation_receipts WHERE tenant_id=$1 AND device_id=$2 AND operation_id=$3`,
		d.tenant, d.id, op.ID).Scan(&storedHash, &status, &revision, &sequence, &conflict)
	if err == nil {
		if !bytes.Equal(hash, storedHash) {
			return disposition{ID: op.ID, Status: "rejected", Code: "operation_id_reused"}, nil
		}
		return resultFor(op.ID, status, revision, sequence, conflict), nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return disposition{}, err
	}

	var current *int64
	var live bool
	err = tx.QueryRow(ctx, `SELECT r.revision,COALESCE(r.document IS NOT NULL,false)
		FROM edgesync.record_keys k LEFT JOIN edgesync.records r USING (tenant_id,scope_id,record_id)
		WHERE k.tenant_id=$1 AND k.scope_id=$2 AND k.record_id=$3`, d.tenant, scope.Scope, op.Record).Scan(&current, &live)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return disposition{}, err
	}
	occupied := err == nil
	switch {
	case op.Kind == "create" && occupied:
		code = "record_id_occupied"
	case op.Kind != "create" && !live:
		code = "record_missing_or_deleted"
	case op.Kind != "create" && *current != base:
		code = "revision_mismatch"
	}
	if code != "" {
		return persistOutcome(ctx, tx, d, scope, op, hash, "conflict", current, nil, &code)
	}
	if document != nil {
		var fits, documentFits bool
		err := tx.QueryRow(ctx, `SELECT count(*) + CASE WHEN $4 THEN 1 ELSE 0 END <= $5 AND
			COALESCE(sum(octet_length(document::text)) FILTER (WHERE record_id <> $3),0) +
			octet_length(($7::jsonb)::text) <= $6,
            octet_length(($7::jsonb)::text) <= $8 FROM edgesync.records
			WHERE tenant_id=$1 AND scope_id=$2 AND document IS NOT NULL`,
			d.tenant, scope.Scope, op.Record, op.Kind == "create", maxScopeRows, maxScopeBytes, document, maxDocument).Scan(&fits, &documentFits)
		if err != nil {
			return disposition{}, err
		}
		if !documentFits {
			return disposition{ID: op.ID, Status: "rejected", Code: "document_too_large"}, nil
		}
		if !fits {
			return disposition{ID: op.ID, Status: "rejected", Code: "scope_capacity"}, nil
		}
	}
	next := base + 1
	if op.Kind == "create" {
		if _, err := tx.Exec(ctx, `INSERT INTO edgesync.record_keys VALUES ($1,$2,$3)`, d.tenant, scope.Scope, op.Record); err != nil {
			return disposition{}, err
		}
	}
	var position int64
	if err := tx.QueryRow(ctx, `UPDATE edgesync.tenant_sync_state SET head=head+1
		WHERE tenant_id=$1 RETURNING head`, d.tenant).Scan(&position); err != nil {
		return disposition{}, err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO edgesync.records
		(tenant_id,scope_id,record_id,revision,latest_sequence,document) VALUES ($1,$2,$3,$4,$5,$6)
		ON CONFLICT (tenant_id,scope_id,record_id) DO UPDATE SET revision=excluded.revision,
		latest_sequence=excluded.latest_sequence,document=excluded.document,updated_at=clock_timestamp()`,
		d.tenant, scope.Scope, op.Record, next, position, document); err != nil {
		return disposition{}, err
	}
	kind := "upsert"
	if op.Kind == "delete" {
		kind = "delete"
	}
	if _, err := tx.Exec(ctx, `INSERT INTO edgesync.changes
		(tenant_id,sequence,scope_id,record_id,revision,kind,document) VALUES ($1,$2,$3,$4,$5,$6,$7)`,
		d.tenant, position, scope.Scope, op.Record, next, kind, document); err != nil {
		return disposition{}, err
	}
	return persistOutcome(ctx, tx, d, scope, op, hash, "applied", &next, &position, nil)
}

func persistOutcome(ctx context.Context, tx pgx.Tx, d device, scope scopeRequest, op operation, hash []byte, status string, revision, sequence *int64, code *string) (disposition, error) {
	_, err := tx.Exec(ctx, `INSERT INTO edgesync.operation_receipts
		(tenant_id,device_id,scope_id,operation_id,request_digest,status,revision,sequence,conflict_code)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)`, d.tenant, d.id, scope.Scope, op.ID, hash, status, revision, sequence, code)
	if err != nil {
		return disposition{}, err
	}
	err = audit(ctx, tx, d.tenant, d.id.String(), "sync."+op.Kind, op.Record.String(), status, op.ID.String())
	return resultFor(op.ID, status, revision, sequence, code), err
}

func resultFor(id uuid.UUID, status string, revision, sequence *int64, code *string) disposition {
	result := disposition{ID: id, Status: status}
	if status == "conflict" {
		result.Code = *code
		result.Observed = json.RawMessage("null")
		if revision != nil {
			result.Observed, _ = json.Marshal(strconv.FormatInt(*revision, 10))
		}
	} else {
		result.Revision = strconv.FormatInt(*revision, 10)
		result.Sequence = strconv.FormatInt(*sequence, 10)
	}
	return result
}
