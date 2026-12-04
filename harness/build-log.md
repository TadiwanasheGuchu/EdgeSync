# Build log

## 2026-12-04 · Phase 00

- Inspected the Cloud workspace before editing. No checkout or project guidance files were present. The connected GitHub search found no EdgeSync repository. Documentation uses the requested paths under `/workspace`.
- Environment inventory found Git 2.56.1, Node 24.22.3, npm 11.19.1, Docker client and daemon 29.9.2, and Compose 2.40.3. No `psql` on PATH. The `go` executable on PATH is a board game. A Go compiler was not verified.
- The configured output path was unavailable on the Cloud filesystem. Repository destination and version pinning are Phase 01 prerequisites in [PLANS.md](../PLANS.md).
- Reviewed transaction ordering, replay, snapshot and checkpoint invariants, grant invalidation, tombstone retention and release gates across the documents. Verified 20 requested files, relative Markdown links, JSON examples and `git diff --check` using a disposable Git index outside the documentation tree to include new files.
- Execution ended at Phase 00. No application tests were run. No dependencies, system settings, commits, remote pushes or deployments were involved.

### Frontend design refinement

- Added Dribbble references, proposed palette and typography tokens, Lucide conventions, and inspection and comparison flows to the Phase 00 design. Reviewed the flows against the existing admin API and SDK scope.
- Checked specified text and focus colour pairings and ran `git diff --check` against the two modified documents using a disposable Git index.

## 2026-12-04 · Phase 01 foundation

- Started implementation after approval. Initialised the local `main` checkout with the confirmed EdgeSync GitHub origin. The remote was empty at inspection.
- Built the Go API, health CLI and migration runner using Go 1.25.5. PostgreSQL 17.7 ran under Compose 2.40.3. Node 24.22.3 is available. Browser toolchain pinning will accompany the SDK.
- `go test ./...` and `go vet ./...` passed. A fresh Compose volume initialised the database roles, applied the migration and reached healthy API and database status. A second migration invocation succeeded against the same volume.
- The runtime-role SQL harness seeded two synthetic tenants within a rolled-back transaction. It verified tenant-filtered reads, blocked writes and updates, composite foreign-key isolation, denial without tenant context, and lack of migration privileges.
- During a deliberate local database outage the API liveness probe passed and readiness returned HTTP 503. Restarting the database restored readiness. The host readiness endpoint returned HTTP 200.
- Used a smaller Alpine builder and a single cached build step after the initial Docker build exceeded Cloud disk capacity. Supplied the Cloud CA through the optional BuildKit secret so dependency downloads retained TLS verification.
- Selected Keycloak and an operator bootstrap approach for the next phase. The foundation includes structured logs and an OpenTelemetry trace hook for readiness. Identity endpoints, trace export and sync endpoints remain future work.
- `git diff --check` passed. No commit, push or deployment was made.

## 2026-12-04 · Phase 02 server sync

- Implemented tenant bootstrap, Keycloak-backed admin mutations, single-use device enrollment and rotation, terminal revocation, and epoch-bound scope grants.
- Implemented transactional push, stable conflict receipts, scoped pull and signed checkpoints, immutable snapshot paging, and bounded payloads. PostgreSQL serialises writes within a tenant. Retention processing is triggered on active requests. Advisory WebSockets use single-use tickets and send generic hints from committed scoped data.
- `go test ./...`, `go vet ./...` and `git diff --check` passed. The signed-token test used a synthetic issuer and JWKS fixture with valid, wrong-audience and wrong-type tokens. A live Keycloak deployment was outside the local verification.
- The PostgreSQL harness passed against the runtime role in a disposable database. It discarded a committed push response before ten retries, checked one applied receipt for that write, raced competing updates, replayed the conflict, paged a snapshot across a concurrent delete, exercised revoked access and single-use WebSocket tickets, and verified tombstone cleanup retained occupied keys.
- The rebuilt Compose stack passed migrations and reached readiness. Host smoke checks returned 200 for readiness and 401 for unauthenticated scope access.
- The browser SDK and administration read endpoints remain for later phases. No commit, push or deployment was made.

## 2026-12-04 · Phase 03 browser SDK and demo

- Added the TypeScript SDK, IndexedDB adapter, Vite task demo and production offline shell. The adapter commits the scope state atomically and fences concurrent sync writers. Local operations retain their IDs, bases and dependencies through browser restarts.
- `npm ci`, `npm test`, `npm run build` and `npm run typecheck` passed. Vitest verified durable reopen, transaction abort, competing writers and retry timing.
- Playwright 1.58.2 passed with installed Chromium 156.0.8078.79 and the local Go/PostgreSQL Compose stack. Two independent profiles performed offline creates, updates and deletes, closed and reopened offline, then reconnected. A deliberately lost push response replayed the same operation IDs and produced one receipt. Both profiles converged after explicit conflict resolution. After a grant change, the affected profile hid cached data and quarantined its unsent edit. The harness removed its synthetic tenant.
- Verified the demo HTML, service worker and API proxy on the configured Cloud preview port. The preview starts at enrollment.
- The SDK's default adapter writes a full scope state per transaction. Release-scale browser storage and throughput validation remain Phase 04 work. No commit, push or deployment was made.
