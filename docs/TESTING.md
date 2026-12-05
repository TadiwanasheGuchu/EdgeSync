# Verification strategy

Use Go Test for units and real PostgreSQL integration, Vitest for SDK state machines and adapter contracts, and Playwright for the console and two-browser demo. Use deterministic synthetic tasks and isolated tenant fixtures. Report commands, versions, fixture sizes and timings in the build log.

| Scenario | Evidence required |
| --- | --- |
| Durable write and lost response | Drop a response after commit and repeat the same ID. Exactly one receipt, one revision increase, one change and one mutation audit event. Replay conflict and verify its immutable disposition. |
| Commit order | Hold a tenant writer, start a second writer and pull concurrently. No gap or late-committed lower sequence. Rollback leaves no mutation or receipt. |
| Snapshot consistency | Mutate and delete between pages. Pages represent the initial view and pull after H yields each subsequent change. Crash before activation and verify the old generation and cursor remain intact. |
| Feed filtering and retention | Interleave unauthorised partitions, including an empty visible page. Confirm cursor progresses. Expire history, reserve deleted IDs and recover via snapshot without replaying edits with changed bases. |
| Browser restart | Take two contexts offline. Each creates, updates and deletes a record and restarts on the same browser profile. Verify queue and optimistic state, then reconnect and converge. |
| Conflict handling | Race update/update and update/delete. Verify the losing intent remains reviewable, unrelated edits sync, and a reviewed resolution converges in both contexts. |
| Multi-tab interruptions | Expire a lease during in-flight push, issue overlapping retries and interrupt pull before commit. Verify receipt dedupe and checkpoint stability. Test IndexedDB quota failure. |
| Access isolation | Test tampered IDs, foreign checkpoints, revoked or expired device, same-epoch replay after rotation, changed grants and RLS fail-closed. Verify query logs and traces contain no bearer tokens or payloads. |
| Admin and operations | Run keyboard-only enrollment and audit workflows, contrast checks and compose backup/restore drills. Verify metric labels exclude record and device IDs. |

For performance, follow the [PRD workload](PRD.md). Script link shaping in an approved test environment and capture response and peer visibility percentiles, compressed transfer sizes and server resources. Record any missing scenario as a release gate failure. No tests run against customer data.

Run the Phase 02 PostgreSQL integration checks with `harness/test/server-sync.sh` after Compose is healthy. The harness uses a disposable database under the local PostgreSQL container. The HTTP test injects an authenticated test identity for lifecycle checks. A separate signed-token test verifies discovery, JWKS, audience and Keycloak token type with synthetic keys.

Phase 03 uses Vitest with fake IndexedDB for transaction abort, reopen, isolated namespaces and concurrent writes, plus retry timing. The Playwright scenario uses two independent persistent Chromium profiles against the Go API and PostgreSQL. Both profiles close and reopen while offline. One push reply is deliberately dropped after reaching PostgreSQL, and the retry must repeat the durable operation IDs. The test then verifies explicit resolution and both profiles' final record sets.

The Phase 04 console check uses `npm run build:console` and `npm run test:console`. Playwright uses synthetic operator responses to verify enrollment, focus restoration, audit navigation and clipboard actions at desktop and narrow widths, with automated axe checks for the rendered device and audit views. The PostgreSQL integration harness independently verifies tenant and auditor permissions, device scope filtering, audit cursor bounds and sync outcome aggregation. The OTLP/HTTP test verifies trace and metric export to a synthetic collector. Run the deployment backup and isolated restore checks against generated fixtures.

## Reference performance harness

Build the browser SDK and task demo with `npm run build`. Start the local PostgreSQL and Go API stack with the current server binary, and the demo preview against that API. Set `COMPOSE_PROJECT_NAME` and `COMPOSE_ENV_FILES` if the Docker stack uses non-default configuration. Set `EDGESYNC_BENCH_ORIGIN` to the loopback demo URL. Add that URL's origin to the API's `EDGESYNC_ALLOWED_ORIGINS` so browser sockets can connect.

Run `node harness/benchmark/reference.mjs` on the 4-vCPU, 8-GiB SSD reference deployment. It provisions 10 synthetic tenants, seeds 1,000 roughly 1 KiB records per tenant and runs two active browser profiles per tenant. It measures 10 minutes after a 60-second warm-up. It counts applied writes from the audit rows and reads the server timing header from push and pull responses. For the link trial, Chromium shapes each seeded peer to 32,000 bytes/s down and 16,000 bytes/s up with 250 ms latency. Thirty 10-operation offline bursts are timed from reconnect to peer visibility. The byte counter adds browser-reported HTTP headers and compressed body sizes plus observed WebSocket application payloads and upgrade headers. Chromium applies its HTTP network emulation. The advisory socket is required, and its frame transport is not a substitute for a network-level rate limiter. For production sign-off reproduce the scenario with a network-level shaper if that distinction matters to the deployment.

Run the same command with `--smoke` for a two-tenant diagnostic on smaller hosts. Smoke output never certifies the release budgets. Both modes seed and remove their own rows and avoid customer data. The dedicated Chromium process permits loopback WebSockets without an interactive local-network grant. The harness accepts only a loopback origin.

The request-codec tests cover gzip decoding, checksum failures and decoded-size limits.

The live OIDC check is `node harness/test/keycloak-console.mjs`. It requires a local Keycloak development realm named `edgesync-release-check`, a synthetic account in a fixture-only direct-grant client, and an API configured to validate access tokens for its intended audience. Set `EDGESYNC_OIDC_ISSUER`, `EDGESYNC_OIDC_TEST_CLIENT`, `EDGESYNC_OIDC_TEST_USERNAME`, `EDGESYNC_OIDC_TEST_PASSWORD_FILE`, `EDGESYNC_CLI_PATH`, and PostgreSQL runtime connection settings for the CLI. The test exercises the real Keycloak token against Go, CLI and console enrollment and audit. The direct-grant fixture is separate from production identity configuration.

Checkpoint compatibility checks cover both encodings, altered bodies and binding to tenant, device and cursor kind. The shaped-link report breaks the busiest exchange down by endpoint on each peer.
