# EdgeSync

EdgeSync is MAVENTRA SYSTEMS' offline-first data synchronisation platform for application developers. A browser SDK stores data and pending writes locally, then exchanges authorised changes with a central service when connectivity returns.

This workspace contains the Phase 00 design, Go sync server and Phase 03 browser SDK and task demo. The first functional release will demonstrate two independent browsers working on synthetic task records in a shared scope. The production design uses Go, PostgreSQL, TypeScript and IndexedDB, with a Next.js admin console, a Go CLI, Docker Compose and OpenTelemetry.

| Start here | Contents |
| --- | --- |
| [Goals](GOALS.md), [PRD](docs/PRD.md) | Scope and release outcomes |
| [Plans](PLANS.md), [Roadmap](docs/ROADMAP.md), [Phase 01](harness/build/phase-01-foundation.md) | Delivery gates and work sequence |
| [Architecture](docs/ARCHITECTURE.md), [ADR 0001](docs/decisions/0001-initial-architecture.md) | Boundaries and architectural decisions |
| [Protocol](docs/SYNC_PROTOCOL.md), [API](docs/API.md), [Database](docs/DATABASE.md) | Sync, HTTP and persistence contracts |
| [SDK](docs/SDK.md), [Conflicts](docs/CONFLICT_RESOLUTION.md) | Browser integration and resolution |
| [Security](docs/SECURITY.md), [Testing](docs/TESTING.md), [Deployment](docs/DEPLOYMENT.md) | Controls, validation and operations |
| [Frontend design](docs/FRONTEND_DESIGN.md), [Commercial model](docs/COMMERCIAL_MODEL.md) | Console and packaging |
| [Build log](harness/build-log.md) | Inspection and verification evidence |

## Run the server locally

Use Docker Compose v2.40.3 or compatible. Copy `.env.example` to `.env` and fill in three distinct local database passwords and a persistent 32-byte hex checkpoint key. Use `openssl rand -hex 32` to generate the key. Start the stack and probe readiness.

```sh
docker compose up --build --wait
curl --fail http://127.0.0.1:8086/health/ready
```

The API exposes device enrollment, scoped snapshots, push, pull and advisory WebSockets alongside its health probes. The API binds to loopback on the host, and PostgreSQL is accessible only inside Compose. Database role passwords are set when the volume is first initialised. Changing the environment file alone does not rotate passwords on an existing volume.

Run host-side Go checks with Go 1.25.5. The PostgreSQL harness uses synthetic rows and rolls them back.

```sh
go test ./...
go vet ./...
docker compose run --rm migrate
docker compose exec -T -u postgres db sh -ec 'PGPASSWORD="$EDGESYNC_RUNTIME_PASSWORD" psql -h 127.0.0.1 -U edgesync_runtime -d edgesync' < harness/test/foundation.sql
```

### Provision a tenant

Configure the Keycloak realm issuer and API audience using `EDGESYNC_OIDC_ISSUER` and `EDGESYNC_OIDC_AUDIENCE`. Configure Keycloak to include the API audience in access tokens. Set `EDGESYNC_ALLOWED_ORIGINS` to a space-separated list of exact browser origins. Admin routes require both OIDC settings. Keep the checkpoint key stable between restarts.

An operator verifies the initial admin's issuer and subject out of band, then supplies a new tenant UUID and scope UUID. Bootstrap refuses an existing tenant and records an audit event. Run the following after the migration succeeds.

```sh
docker compose run --rm --no-deps api /usr/local/bin/edgesync bootstrap \
  "$TENANT_ID" "Synthetic demo" "$SCOPE_ID" tasks demo "$OIDC_ISSUER" "$ADMIN_SUBJECT"
```

Use the tenant admin's access token to issue scoped device enrollments. See the [wire contract](docs/API.md). Run `harness/test/server-sync.sh` on a local Compose stack to exercise the HTTP API against an isolated PostgreSQL test database. The harness creates and drops that database.

### Run the browser demo

The demo is a Vite host for the framework-independent SDK. Install Node 24.22.3 and run:

```sh
npm ci
npm run build
npm run demo
```

Open the demo on port 3000. It proxies API and WebSocket requests to the local Go API on port 8086. Set `EDGESYNC_API_ORIGIN` to use a different server, and add the browser origin to `EDGESYNC_ALLOWED_ORIGINS` in the Go service configuration. The offline shell requires HTTPS or localhost and a production build. Wait for **Offline reload ready** before disconnecting.

Issue two enrollment tokens for the same synthetic task scope and redeem them in separate browser profiles. The demo remembers each device credential in that profile. Use synthetic records and credentials only. The console and production identity storage are separate from this demo.

With the Go Compose stack running locally, verify with `npm test`, `npm run typecheck`, and `npm run test:browser`. Install the pinned Playwright Chromium build with `npx playwright install chromium` or point `PLAYWRIGHT_CHROMIUM_EXECUTABLE` to a compatible installed Chromium. The browser test creates and removes its own synthetic tenant inside the local Compose database. Run the harness against a local development stack with port 3000 free.

For a manual test on that local stack, the same fixture can generate two short-lived enrollment tokens without a live Keycloak provider. The command prints the tokens to the operator's terminal and leaves a synthetic tenant in the local database.

```sh
node --input-type=module -e 'import { fixture } from "./apps/demo/test/fixture.ts"; console.log(fixture().tokens.join("\n"));'
```

## Developer console and operator CLI

Start the Go stack and configure Keycloak as described above. Run `docker compose --profile console up --build --wait` to start the console on loopback port 3100. For a host build, use `npm run build:console` and `npm run console`. Enter a tenant UUID and Keycloak access token to inspect devices, review sync outcomes, issue enrollment or rotation tokens, and review audit metadata.

The CLI reads the API URL and token from `EDGESYNC_API_URL` and `EDGESYNC_ADMIN_TOKEN`.

```sh
edgesync admin "$TENANT_ID" devices
edgesync admin "$TENANT_ID" scopes
edgesync admin "$TENANT_ID" sync 24
edgesync admin "$TENANT_ID" audit "$FROM_RFC3339" "$TO_RFC3339"
edgesync admin "$TENANT_ID" enroll "$APPLICATION_SUBJECT" "$SCOPE_ID"
```

See [Deployment](docs/DEPLOYMENT.md) for telemetry and backup/restore checks.
