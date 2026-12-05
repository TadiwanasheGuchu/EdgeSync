# Self-hosted deployment

Target a single host running Docker Compose with Go API, PostgreSQL on a persistent volume and Next.js console. Provide TLS through a reverse proxy. Expose the API and console through HTTPS and keep PostgreSQL on the private network. Use an optional OpenTelemetry Collector for traces and metrics. Keep CLI execution separate under an operator identity.

## Planned runbook

1. Verify pinned runtime versions, operator OIDC configuration, TLS and volume permissions. Inject secrets through restricted environment or secret files. Keep deployment credentials out of source and logs.
2. Back up the database and run one controlled migration using a separate migration role. Start the services after migration succeeds. Liveness checks process health. Readiness checks schema and database connectivity.
3. Bootstrap the first tenant and admin using a one-time documented operator procedure. Verify tenant scope and create synthetic tasks for a smoke test.
4. Monitor API readiness, database capacity, receipt growth, retention lag, snapshot failures, retries and conflict rates. Alert on failed backups and retention jobs. Use tenant-scoped admin queries for investigation.
5. Practise restoring to an isolated environment. Provisional pilot targets are 24-hour RPO and 4-hour RTO for storage loss. Measure backup age and elapsed time to verified service availability.

After restoring an older database, rotate the checkpoint signing key and require fresh snapshots. Checkpoints signed by the previous key become invalid. Coordinate an explicit client reset as part of the restore procedure. Freeze writes from pre-restore devices pending reconciliation. Database rollback can erase receipts from the lost interval, so old queues need operator/host review before replay. Revoke or rotate possibly restored credentials against trusted operator records. Publish the supported recovery boundary with the pilot.

Ship versioned images and documented schema compatibility. Roll back an image only where the resulting schema supports it. Otherwise use a tested forward fix or restore. The preferred backup and restore tooling and operational ownership need pilot confirmation.

## Developer console

Set the Keycloak issuer and API audience in the API environment, then use `docker compose --profile console up --build --wait`. The console listens on loopback port 3100 by default. Use an HTTPS reverse proxy to expose it to operators. The console accepts a Keycloak access token per session and stores it only in memory. Its server proxies same-origin operator requests to the private API.

## Backup and isolated restore

Run `harness/ops/backup.sh <new-dump-path>` from the Compose project to write a PostgreSQL custom-format dump with owner-only file permissions. Store backups on access-controlled encrypted storage. Run `harness/ops/restore-isolated.sh <dump-path> edgesync_restore_<suffix>` against a Compose PostgreSQL instance with the EdgeSync roles already initialised. The helper creates a new database and fails if the chosen target exists. Check schema readiness, tenant isolation, and application access before considering any cutover. Record the last successful backup age and elapsed time to service verification.

## Telemetry

Set `OTEL_EXPORTER_OTLP_ENDPOINT` to a trusted OTLP/HTTP Collector and restart the API. The standard OTLP environment variables configure TLS and authentication when passed to the API process. Exported metrics include request counts and duration by route/status, push disposition counts, checkpoint resets and scanned sequence lag. Request duration is recorded in seconds. Metric labels carry neither tenant IDs nor device IDs. Push disposition counts include retries that receive duplicate receipts. Console outcome counts represent audited writes and conflicts. Use the telemetry backend for latency and lag views.

### Standalone console archive

Build the console with `npm run build:console`, then run `harness/ops/package-console.sh <new-archive.tar.gz>`. Extract the archive on a matching operating system and architecture using Node 24.22.3. From the extracted directory, run `HOSTNAME=127.0.0.1 PORT=3100 EDGESYNC_API_URL=http://127.0.0.1:8086 node apps/console/server.js`. The archive includes the compiled console and its static assets.
