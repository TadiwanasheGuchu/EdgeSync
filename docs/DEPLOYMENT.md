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
