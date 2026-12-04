# Phase 01 foundation harness

Start only after Phase 00 approval and confirmation of the repository and branch. Phase 01 is implementation work governed by its approved scope.

1. Confirm and pin Go compiler, Node, PostgreSQL and Compose versions. Record the selected OIDC provider and one-time admin bootstrap plan.
2. Establish the source layout in [Architecture](../../docs/ARCHITECTURE.md). Add Go module entry points and core configuration without adding sync endpoints in this phase.
3. Add baseline migrations for tenant and device identity, scope grants, record/change state, receipts, snapshots and audit. Apply composite constraints and forced tenant RLS. Use a separate migration role and seed synthetic tenants.
4. Wire Compose with API and PostgreSQL, persistent volume and health checks. Configure test logging and OpenTelemetry scaffolding without sending payloads.
5. Verify migration on a fresh volume and idempotent second invocation of the migration runner. Exercise tenant and scope queries and cross-tenant constraint failures using the runtime role. Test missing tenant context and database outage readiness.

Capture evidence in [the build log](../build-log.md). The gate requires passing `go test ./...`, a successful Compose startup, health check behaviour under database outage and recovery, documented migration verification and a clean `git diff --check`. Stop for review when the gate passes.
