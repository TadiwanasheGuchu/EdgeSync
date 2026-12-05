package syncapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type localAPI struct {
	t   *testing.T
	url string
}

func (api localAPI) request(method, path, token string, body any, status int) map[string]any {
	api.t.Helper()
	var requestBody io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			api.t.Fatal(err)
		}
		requestBody = bytes.NewReader(data)
	}
	r, err := http.NewRequest(method, api.url+path, requestBody)
	if err != nil {
		api.t.Fatal(err)
	}
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := (&http.Client{Timeout: 20 * time.Second}).Do(r)
	if err != nil {
		api.t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusOK && (path == "/v1/sync/push" || path == "/v1/sync/pull") &&
		!strings.HasPrefix(resp.Header.Get("Server-Timing"), "edgesync;dur=") {
		api.t.Fatalf("%s did not report server timing", path)
	}
	var result map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		api.t.Fatalf("%s HTTP %d: %v", path, resp.StatusCode, err)
	}
	if resp.StatusCode != status {
		api.t.Fatalf("%s HTTP %d, want %d: %v", path, resp.StatusCode, status, result)
	}
	return result
}

func TestServerSync(t *testing.T) {
	if os.Getenv("EDGESYNC_INTEGRATION") != "1" {
		t.Skip("PostgreSQL integration disabled")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	pool, err := pgxpool.New(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	admin := Identity{Issuer: "https://identity.example.test", Subject: "synthetic-admin"}
	tenant, scope, hidden := uuid.New(), uuid.New(), uuid.New()
	foreignTenant, foreignScope := uuid.New(), uuid.New()
	config := BootstrapConfig{Tenant: tenant, Scope: scope, Name: "Synthetic Integration", Collection: "tasks", Partition: "main", Admin: admin}
	if err := Bootstrap(ctx, pool, config); err != nil {
		t.Fatal(err)
	}
	config.Tenant, config.Scope = foreignTenant, foreignScope
	config.Admin.Subject = "other-admin"
	if err := Bootstrap(ctx, pool, config); err != nil {
		t.Fatal(err)
	}
	server := New(pool, bytes.Repeat([]byte{31}, 32), func(_ context.Context, token string) (Identity, error) {
		if token == "test-auditor" {
			return Identity{Issuer: admin.Issuer, Subject: "synthetic-auditor"}, nil
		}
		if token != "test-oidc" {
			return Identity{}, errors.New("unverified test identity")
		}
		return admin, nil
	}, []string{"https://app.example.test"}, slog.New(slog.NewTextHandler(os.Stderr, nil)))
	_, err = readTx(ctx, server, tenant, pgx.TxOptions{}, func(tx pgx.Tx) (struct{}, error) {
		if _, err := tx.Exec(ctx, "INSERT INTO edgesync.scopes VALUES ($1,$2,'tasks','other')", tenant, hidden); err != nil {
			return struct{}{}, err
		}
		_, err := tx.Exec(ctx, "INSERT INTO edgesync.memberships VALUES ($1,$2,'synthetic-auditor','auditor')", tenant, admin.Issuer)
		return struct{}{}, err
	})
	if err != nil {
		t.Fatal(err)
	}
	handler := server.Handler()
	host := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Fixture-Drop-Reply") == "" {
			handler.ServeHTTP(w, r)
			return
		}
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, r)
		if recorder.Code != http.StatusOK {
			w.WriteHeader(recorder.Code)
			_, _ = w.Write(recorder.Body.Bytes())
			return
		}
		connection, _, err := w.(http.Hijacker).Hijack()
		if err == nil {
			_ = connection.Close()
		}
	}))
	defer host.Close()
	api := localAPI{t, host.URL}
	adminBase := "/v1/admin/tenants/" + tenant.String()
	enrollment := func(scopes ...uuid.UUID) map[string]any {
		list := []enrollmentScope{}
		for _, id := range scopes {
			list = append(list, enrollmentScope{ID: id, CanWrite: true})
		}
		return api.request("POST", adminBase+"/enrollments", "test-oidc", issueRequest{Subject: "synthetic-app", Scopes: list}, 200)
	}
	consume := func(token any, status int) map[string]any {
		return api.request("POST", "/v1/devices/enroll", "", map[string]any{"token": token}, status)
	}
	token := enrollment(scope, hidden)["token"]
	deviceA := consume(token, 200)
	consume(token, 401)
	deviceB := consume(enrollment(scope)["token"], 200)
	credA, credB := deviceA["credential"].(string), deviceB["credential"].(string)
	api.request("POST", "/v1/admin/tenants/"+foreignTenant.String()+"/enrollments", "test-oidc",
		issueRequest{Subject: "synthetic-app", Scopes: []enrollmentScope{{ID: foreignScope}}}, 403)
	api.request("POST", "/v1/sync/snapshots", credB, scopeRequest{Scope: hidden, Epoch: "1"}, 403)

	startSnapshot := func(credential string) string {
		return api.request("POST", "/v1/sync/snapshots", credential, scopeRequest{Scope: scope, Epoch: "1"}, 200)["snapshotId"].(string)
	}
	page := func(credential, id, pageToken string, status int) map[string]any {
		path := "/v1/sync/snapshots/" + id
		if pageToken != "" {
			path += "?pageToken=" + pageToken
		}
		return api.request("GET", path, credential, nil, status)
	}
	snapshotID := startSnapshot(credB)
	checkpoint := page(credB, snapshotID, "", 200)["checkpoint"].(string)
	page(credA, snapshotID, "", 410)
	pull := func(credential, position string, limit int, status int) map[string]any {
		return api.request("POST", "/v1/sync/pull", credential, pullRequest{scopeRequest{scope, "1"}, position, &limit}, status)
	}
	pull(credA, checkpoint, 10, 400)
	push := func(credential string, target uuid.UUID, operations ...operation) []any {
		return api.request("POST", "/v1/sync/push", credential, pushRequest{scopeRequest{target, "1"}, operations}, 200)["results"].([]any)
	}

	makeOp := func(kind string, id uuid.UUID, base, doc string) operation {
		return operation{ID: uuid.New(), Record: id, Kind: kind, Base: json.RawMessage(base), Document: json.RawMessage(doc)}
	}
	record := uuid.New()
	create := makeOp("create", record, "null", `{"title":"original","done":false}`)
	payload, err := json.Marshal(pushRequest{scopeRequest{scope, "1"}, []operation{create}})
	if err != nil {
		t.Fatal(err)
	}
	dropped, err := http.NewRequestWithContext(ctx, "POST", host.URL+"/v1/sync/push", bytes.NewReader(payload))
	if err != nil {
		t.Fatal(err)
	}
	dropped.Header.Set("Authorization", "Bearer "+credA)
	dropped.Header.Set("X-Fixture-Drop-Reply", "1")
	if response, err := http.DefaultClient.Do(dropped); err == nil {
		response.Body.Close()
		t.Fatal("expected the first push response to be lost")
	}
	reencoded := create
	reencoded.Document = json.RawMessage(`{"done":false,"title":"original"}`)
	for range 10 {
		result := push(credA, scope, reencoded)[0].(map[string]any)
		if result["sequence"] != "1" || result["revision"] != "1" {
			t.Fatalf("replay: %v", result)
		}
	}
	reencoded.Document = json.RawMessage(`{"title":"changed request"}`)
	if result := push(credA, scope, reencoded)[0].(map[string]any); result["code"] != "operation_id_reused" {
		t.Fatalf("tampered replay: %v", result)
	}

	type attempt struct {
		credential string
		operation  operation
		response   *http.Response
		err        error
	}
	completed := make(chan attempt, 2)
	for _, credential := range []string{credA, credB} {
		op := makeOp("update", record, `"1"`, `{"title":"competing edit"}`)
		payload, err := json.Marshal(pushRequest{scopeRequest{scope, "1"}, []operation{op}})
		if err != nil {
			t.Fatal(err)
		}
		request, err := http.NewRequestWithContext(ctx, "POST", host.URL+"/v1/sync/push", bytes.NewReader(payload))
		if err != nil {
			t.Fatal(err)
		}
		request.Header.Set("Authorization", "Bearer "+credential)
		go func() {
			response, err := http.DefaultClient.Do(request)
			completed <- attempt{credential, op, response, err}
		}()
	}
	statuses := map[string]int{}
	for range 2 {
		result := <-completed
		if result.err != nil {
			t.Fatal(result.err)
		}
		var body struct{ Results []disposition }
		err := json.NewDecoder(result.response.Body).Decode(&body)
		result.response.Body.Close()
		if err != nil || result.response.StatusCode != 200 || len(body.Results) != 1 {
			t.Fatalf("concurrent push: HTTP %d %+v %v", result.response.StatusCode, body, err)
		}
		item := body.Results[0]
		statuses[item.Status]++
		if item.Status == "conflict" {
			replay := push(result.credential, scope, result.operation)[0].(map[string]any)
			if replay["code"] != "revision_mismatch" || replay["observedRevision"] != "2" {
				t.Fatalf("conflict replay: %v", replay)
			}
		}
	}
	if statuses["conflict"] != 1 || statuses["applied"] != 1 {
		t.Fatalf("concurrent outcomes: %v", statuses)
	}
	initial := pull(credB, checkpoint, 1, 200)
	if !initial["hasMore"].(bool) || initial["changes"].([]any)[0].(map[string]any)["sequence"] != "1" {
		t.Fatalf("page: %v", initial)
	}
	second := pull(credB, initial["checkpoint"].(string), 50, 200)
	if changes := second["changes"].([]any); len(changes) != 1 || changes[0].(map[string]any)["sequence"] != "2" {
		t.Fatalf("ordered feed: %v", second)
	}
	metadata, err := readTx(ctx, server, tenant, pgx.TxOptions{}, func(tx pgx.Tx) ([3]int, error) {
		var counts [3]int
		err := tx.QueryRow(ctx, `SELECT
			(SELECT count(*) FROM edgesync.operation_receipts WHERE status='applied'),
			(SELECT count(*) FROM edgesync.operation_receipts WHERE status='conflict'),
			(SELECT count(*) FROM edgesync.audit_events WHERE action LIKE 'sync.%')`).Scan(&counts[0], &counts[1], &counts[2])
		return counts, err
	})
	if err != nil || metadata != [3]int{2, 1, 3} {
		t.Fatalf("metadata: %v %v", metadata, err)
	}

	push(credA, hidden, makeOp("create", uuid.New(), "null", `{"private":true}`))
	empty := pull(credB, second["checkpoint"].(string), 50, 200)
	if len(empty["changes"].([]any)) != 0 || empty["checkpoint"] == second["checkpoint"] {
		t.Fatalf("selective feed: %v", empty)
	}

	batch := make([]operation, 50)
	for i := range batch {
		batch[i] = makeOp("create", uuid.New(), "null", `{"title":"synthetic"}`)
	}
	for _, item := range push(credA, scope, batch...) {
		if item.(map[string]any)["status"] != "applied" {
			t.Fatalf("batch item: %v", item)
		}
	}
	snapshotID = startSnapshot(credB)
	first := page(credB, snapshotID, "", 200)
	if len(first["items"].([]any)) != 50 {
		t.Fatal("snapshot did not paginate")
	}
	seen := map[string]bool{}
	for _, value := range first["items"].([]any) {
		seen[value.(map[string]any)["recordId"].(string)] = true
	}
	target, base := record, `"2"`
	if seen[record.String()] {
		for _, candidate := range batch {
			if !seen[candidate.Record.String()] {
				target, base = candidate.Record, `"1"`
				break
			}
		}
	}
	deleted := push(credA, scope, makeOp("delete", target, base, ""))[0].(map[string]any)
	if deleted["status"] != "applied" {
		t.Fatalf("delete: %v", deleted)
	}
	last := page(credB, snapshotID, first["nextPageToken"].(string), 200)
	items := last["items"].([]any)
	if len(items) != 1 || items[0].(map[string]any)["recordId"] != target.String() {
		t.Fatalf("snapshot was not immutable: %v, deleted %v", last, target)
	}
	since := pull(credB, last["checkpoint"].(string), 50, 200)
	if events := since["changes"].([]any); len(events) != 1 || events[0].(map[string]any)["kind"] != "delete" {
		t.Fatalf("snapshot handoff: %v", since)
	}

	devices := api.request("GET", adminBase+"/devices?state=active&scopeId="+hidden.String(), "test-auditor", nil, 200)
	if items := devices["devices"].([]any); len(items) != 1 || items[0].(map[string]any)["deviceId"] != deviceA["deviceId"] {
		t.Fatalf("scoped device list: %v", devices)
	}
	api.request("GET", "/v1/admin/tenants/"+foreignTenant.String()+"/devices", "test-auditor", nil, 403)
	api.request("GET", adminBase+"/devices", credA, nil, 401)
	api.request("POST", adminBase+"/devices/"+deviceA["deviceId"].(string)+"/revoke", "test-auditor", nil, 403)
	view := api.request("GET", adminBase+"/devices/"+deviceA["deviceId"].(string), "test-oidc", nil, 200)
	if len(view["grants"].([]any)) != 2 {
		t.Fatalf("device grants: %v", view)
	}
	scopes := api.request("GET", adminBase+"/scopes", "test-oidc", nil, 200)
	if len(scopes["scopes"].([]any)) != 2 {
		t.Fatalf("operator scopes: %v", scopes)
	}
	window := url.Values{
		"from":   {time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)},
		"to":     {time.Now().Add(time.Hour).UTC().Format(time.RFC3339)},
		"action": {"sync.create"},
	}
	auditPage := api.request("GET", adminBase+"/audit?"+window.Encode(), "test-auditor", nil, 200)
	events := auditPage["events"].([]any)
	if len(events) != 50 || auditPage["nextCursor"] == "" {
		t.Fatalf("audit pagination: %d", len(events))
	}
	window.Set("cursor", auditPage["nextCursor"].(string))
	auditEnd := api.request("GET", adminBase+"/audit?"+window.Encode(), "test-auditor", nil, 200)
	if len(auditEnd["events"].([]any)) != 2 || auditEnd["nextCursor"] != "" {
		t.Fatalf("final audit page: %v", auditEnd)
	}
	window.Set("action", "sync.delete")
	api.request("GET", adminBase+"/audit?"+window.Encode(), "test-auditor", nil, 400)
	health := api.request("GET", adminBase+"/sync-health?hours=24", "test-oidc", nil, 200)
	if len(health["buckets"].([]any)) == 0 || health["head"] == "0" {
		t.Fatalf("health report: %v", health)
	}

	ticket := api.request("POST", "/v1/sync/notification-tickets", credB, nil, 200)["ticket"].(string)
	ws, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(host.URL, "http")+"/v1/sync/notifications?ticket="+ticket, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ws.CloseNow()
	_, data, err := ws.Read(ctx)
	if err != nil || string(data) != `{"type":"change"}` {
		t.Fatalf("notification: %q %v", data, err)
	}
	push(credA, scope, makeOp("create", uuid.New(), "null", `{"title":"notify"}`))
	_, data, err = ws.Read(ctx)
	if err != nil || string(data) != `{"type":"change"}` {
		t.Fatalf("notification after commit: %q %v", data, err)
	}
	_, used, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(host.URL, "http")+"/v1/sync/notifications?ticket="+ticket, nil)
	if err == nil || used == nil || used.StatusCode != 401 {
		t.Fatalf("ticket replay: %v %v", used, err)
	}
	ws.CloseNow()

	// Synthetic fixture forces the expiry path without waiting for retention.
	_, err = readTx(ctx, server, tenant, pgx.TxOptions{}, func(tx pgx.Tx) (struct{}, error) {
		_, err := tx.Exec(ctx, "UPDATE edgesync.tenant_sync_state SET retention_floor=head WHERE tenant_id=$1", tenant)
		return struct{}{}, err
	})
	if err != nil {
		t.Fatal(err)
	}
	if result := pull(credB, checkpoint, 50, 409); result["code"] != "snapshot_required" {
		t.Fatalf("expired checkpoint: %v", result)
	}

	path := adminBase + "/devices/" + deviceB["deviceId"].(string)
	rotation := api.request("POST", path+"/rotate", "test-oidc", nil, 200)
	newDevice := consume(rotation["token"], 200)
	if newDevice["deviceId"] != deviceB["deviceId"] {
		t.Fatal("rotation changed device ID")
	}
	api.request("GET", "/v1/sync/scopes", credB, nil, 401)
	credB = newDevice["credential"].(string)
	grant := api.request("PUT", path+"/grants/"+scope.String(), "test-oidc", map[string]bool{"canRead": false, "canWrite": false}, 200)
	if grant["grantEpoch"] != "2" {
		t.Fatalf("grant did not advance: %v", grant)
	}
	api.request("POST", "/v1/sync/snapshots", credB, scopeRequest{Scope: scope, Epoch: "1"}, 409)
	api.request("POST", path+"/revoke", "test-oidc", nil, 200)
	api.request("GET", "/v1/sync/scopes", credB, nil, 401)
}

func TestRetentionPreservesOccupiedRecordKeys(t *testing.T) {
	if os.Getenv("EDGESYNC_INTEGRATION") != "1" {
		t.Skip("PostgreSQL integration disabled")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	pool, err := pgxpool.New(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	config := BootstrapConfig{
		Tenant: uuid.New(), Scope: uuid.New(), Name: "Synthetic Retention",
		Collection: "tasks", Partition: "retention",
		Admin: Identity{Issuer: "https://identity.example.test", Subject: "synthetic-admin"},
	}
	if err := Bootstrap(ctx, pool, config); err != nil {
		t.Fatal(err)
	}
	server := &Server{pool: pool}
	record := uuid.New()
	_, err = readTx(ctx, server, config.Tenant, pgx.TxOptions{}, func(tx pgx.Tx) (struct{}, error) {
		if _, err := tx.Exec(ctx, `UPDATE edgesync.tenant_sync_state SET head=2 WHERE tenant_id=$1`, config.Tenant); err != nil {
			return struct{}{}, err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO edgesync.record_keys VALUES ($1,$2,$3)`, config.Tenant, config.Scope, record); err != nil {
			return struct{}{}, err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO edgesync.records
			(tenant_id,scope_id,record_id,revision,latest_sequence) VALUES ($1,$2,$3,2,2)`, config.Tenant, config.Scope, record); err != nil {
			return struct{}{}, err
		}
		_, err := tx.Exec(ctx, `INSERT INTO edgesync.changes
			(tenant_id,sequence,scope_id,record_id,revision,kind,document,recorded_at) VALUES
			($1,1,$2,$3,1,'upsert','{}',clock_timestamp()-interval '32 days'),
			($1,2,$2,$3,2,'delete',NULL,clock_timestamp()-interval '31 days')`, config.Tenant, config.Scope, record)
		if err != nil {
			return struct{}{}, err
		}
		return struct{}{}, compact(ctx, tx, config.Tenant)
	})
	if err != nil {
		t.Fatal(err)
	}
	result, err := readTx(ctx, server, config.Tenant, pgx.TxOptions{}, func(tx pgx.Tx) ([4]int, error) {
		var result [4]int
		err := tx.QueryRow(ctx, `SELECT retention_floor,(SELECT count(*) FROM edgesync.record_keys),
			(SELECT count(*) FROM edgesync.records),(SELECT count(*) FROM edgesync.changes)
			FROM edgesync.tenant_sync_state WHERE tenant_id=$1`, config.Tenant).
			Scan(&result[0], &result[1], &result[2], &result[3])
		return result, err
	})
	if err != nil || result != [4]int{2, 1, 0, 0} {
		t.Fatalf("floor, keys, records and changes after retention: %v, %v", result, err)
	}
}
