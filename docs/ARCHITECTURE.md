# Architecture

## Boundaries

| Component | Responsibility |
| --- | --- |
| Host web app | Cache its application shell, define domain rules and render SDK-provided sync and conflict state. The demo uses generated task data. |
| TypeScript SDK | IndexedDB persistence, optimistic overlay, local operation lifecycle, snapshots, checkpoints, retries and WebSocket hints. |
| Go HTTP edge | Request validation, authentication, limits, error mapping, REST and WebSocket handling. |
| Device and access modules | Device lifecycle, memberships and server-authoritative scope grants. |
| Sync module | Idempotency, compare-and-set record writes, durable change feed, snapshot materialisation and checkpoint validation. All authoritative record mutations go through this module. |
| Audit and administration modules | Transactional audit events, bounded operator queries and administrative transitions. |
| PostgreSQL | Authority for device and scope state, records, revisions, changes, receipts and audit events. |
| Next.js console and Go CLI | Consume the admin API. Database access stays inside the service. |
| OpenTelemetry | Scrubbed traces and metrics for API timing, retries, conflict rate, watermark lag and checkpoint resets. |

## Critical paths

Push uses one transaction per operation. Serialise mutations and access changes for the tenant using a counter row lock. Assign the next change sequence only while holding the lock, in the same transaction as the record, change, receipt and audit writes. A rollback rolls back sequence allocation. A reader sees a committed prefix and cannot skip a lower sequence that commits late.

Pull and snapshot creation use a PostgreSQL repeatable-read view. The HTTP handler verifies current grants for each request. Access changes invalidate affected grant epochs and any checkpoints or snapshot sessions bound to them. An in-flight authorised read may complete with its earlier transactional view. Exposure of offline copies is described in [Security](SECURITY.md).

After commit, the service can send an advisory WebSocket hint. Clients also poll while active, so missed hints and API restarts affect latency only. Avoid a separate broker and distributed workers in v1. The Go service checks whether retention cleanup is due on active requests and uses the tenant mutation lock to serialize compaction. The socket handler checks committed scoped changes in PostgreSQL and sends a payload-free hint.

## Planned source layout

A single Go module will contain service and CLI entry points under `cmd/`, plus implementation modules under `internal/`. Keep migrations in `migrations/`, the SDK under `packages/sdk/`, and reference web apps under `apps/`. Phase 00 creates documentation only.
