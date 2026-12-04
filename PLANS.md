# Delivery plan

Use the [roadmap](docs/ROADMAP.md) as the acceptance checklist. Start Phase 01 with the [foundation harness](harness/build/phase-01-foundation.md) after review. Keep protocol v1 compatible across the server and SDK before piloting. Record breaking decisions in ADRs.

## Working assumptions

- The demo uses synthetic tasks and a stable browser origin. Offline functionality begins after the application shell and initial dataset have been cached.
- A tenant can host multiple immutable collection/partition scopes. The demo shares one task partition across two devices and seeds a second tenant for isolation tests.
- Each write is a whole-document replacement, create or delete. An application owns task validation and presents the user-facing conflict workflow.
- Baseline retention is 30 days for change history and tombstones. The pilot is single-region, self-hosted and uses a single PostgreSQL primary.

## Decisions for review

| Decision | Proposed default | Resolve by |
| --- | --- | --- |
| Repository destination | TadiwanasheGuchu/EdgeSync with local initial branch `main` | Confirmed |
| Toolchain | Go 1.25.5, PostgreSQL 17.7 and Compose 2.40.3 for foundation. Node 24.22.3 and Playwright 1.58.2 pinned for the web workspace | Confirmed |
| Admin identity | Use self-hosted Keycloak as the pilot OIDC provider, mapping exact issuer and subject to tenant membership. Use a one-time operator bootstrap transaction to initialise tenant, sync state and first admin after verifying identity out of band. Implement and audit bootstrap with the identity module | Server sync phase |
| Recovery and retention | Confirm backup objectives, 30-day offline horizon, receipt and key growth budgets, and customer erase policy | Before pilot |
| Payload format and limits | JSON, gzip and the workload budgets in the PRD. Reassess with measured link tests | Before release gate |
| Commercial terms | Evaluate subscription terms, support tiers, licensing and price | Before commercial launch |
