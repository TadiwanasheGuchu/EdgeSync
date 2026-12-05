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

## 2026-12-04 · Phase 04 release preparation

- Added the Next.js operator console, tenant-scoped operator APIs, Go admin CLI, OTLP/HTTP export, and backup and isolated restore helpers.
- PostgreSQL integration tests passed with device scope filtering, auditor read and mutation checks, audit cursor pagination and filter binding, and tenant health aggregation. Go tests, Go vet and the synthetic OTLP receiver checks passed.
- The console production build and Playwright keyboard/axe checks passed with synthetic API responses at 1440 px and 768 px. Live Keycloak verification remains outstanding.
- A local custom-format dump restored into a new database in 2 seconds, including rerunning the migration command and checking tenant isolation with the runtime role. This local drill used the existing Cloud PostgreSQL host.
- Cloud provides 2 vCPUs and 8 GiB of memory. The PRD benchmark specifies a 4-vCPU reference host and a 10-minute shaped-link workload. The performance release gate remains open.
- The Go runtime image built and fresh-volume Compose startup reached readiness. The host-built standalone console served its sign-in page and forwarded a rejected operator credential to that API correctly. The two-browser offline regression passed again against the updated Go container on the local stack.
- The console compiled inside its Docker builder. Packaging the final console image exhausted the Cloud Docker VFS disk despite moving build and dependency caches to temporary storage. The separate console image smoke test and full clean-host release drill remain open.
- The release gate remains open. Changes are local.

### Phase 04 verification retry

- Built the console OCI image and started it with Compose. The container reached healthy status, served the sign-in page, and forwarded an invalid operator credential to the Go API, which returned 401. The standalone archive also ran from an extracted directory.
- Verified Keycloak 26.4.7 in a synthetic development realm. A signed access token authenticated the API and CLI, enrolled a device through the packaged console, and exposed the associated audit event. A request for an unrelated tenant returned 403.
- Added the repeatable reference benchmark and service timing header. Fixed the local Chromium test configuration for loopback WebSockets and verified HTTP 101 followed by a notification frame.
- On the 2-vCPU smoke run, the staged response transfers peaked at 36,896 bytes before gzip uploads. With gzip and scope reuse for socket hints, the rerun measured 2.92 s p95 peer visibility and 33,614 peak application bytes over two shaped trials. The smoke run accepted 44 writes over 10 seconds across two tenants. The 32,768-byte budget remains open, and the 4-vCPU reference benchmark remains outstanding.
- Go tests, Go vet, the PostgreSQL integration harness, Vitest and the TypeScript and demo builds passed. Changes remain local.

### 2026-12-05 · Compact checkpoint verification

- Switched new pull checkpoints to a compact authenticated encoding and retained decoding for existing signed JSON checkpoints. Go tests verify both representations, tenant and device binding, cursor-kind binding and tamper rejection. Removed a duplicate maintenance call from pull.
- Expanded benchmark evidence with per-endpoint byte totals and waited for writer reconciliation before ending the shaped exchange. The stricter two-trial smoke test peaked at 32,015 application bytes against the 32,768-byte target, with 2.87 s p95 peer visibility. The two-tenant ten-second load sample recorded 44 accepted writes and p95 server timings of 27.9 ms push and 19.9 ms pull. The available host had 2 vCPUs. The 4-vCPU reference test remains open.
- Go tests, vet, the two-browser offline regression against the candidate API, and git diff checks passed. Changes remain local.
