# PostgreSQL data model

All tenant-owned primary or candidate keys begin with tenant ID. Foreign keys across tenant-owned tables include tenant ID, and include scope ID where the referenced entity is scoped.

| Entity | Key and constraints |
| --- | --- |
| Tenants, tenant sync state | Tenant UUID. One state row per tenant holds monotonic head and the minimum valid incremental cursor position, called the retention floor. |
| Memberships | Tenant and verified identity-provider subject. Role is tenant admin, auditor or application user. |
| Devices and enrollment tokens | Tenant and server-generated device UUID. Bound to owning principal, lifecycle state and credential hash. Enrollment tokens are hashed, short-lived and single-use. |
| Scopes and grants | Scope UUID per tenant maps to immutable collection and partition. Grant key is tenant, device and scope, with a monotonically increasing epoch and read/write capabilities. Retain grant identity through revoke/regrant. |
| Record keys | Tenant, scope and client-generated UUID. Retain occupied keys for the scope lifetime to prevent ID reuse after deletion. |
| Records | Same key as record keys. Store revision, JSONB document or tombstone, latest sequence and server timestamps. Revision starts at 1 and increments only on accepted writes. |
| Changes | Tenant and tenant-global sequence. Index tenant, scope, sequence. Store immutable event with record ID, revision, kind and corresponding document for upserts. |
| Operation receipts | Tenant, device and operation UUID. Store canonical request digest and immutable result metadata including revision/sequence on success or conflict code and observed revision on conflict. No document bodies. |
| Snapshot sessions and items | Session bound to tenant, device, scope, grant epoch, watermark and expiry. Items keyed by session and record ID, containing immutable materialised record snapshots. |
| Audit events | Tenant and event UUID. Store actor, action, target, outcome, request correlation and server time. Index by tenant and time. Omit payloads and credentials. |

Use RLS with transaction-local tenant context set from authenticated server state and fail closed when absent. Force RLS on tenant-owned tables. Runtime role has no ownership, superuser or bypass privileges. Device credential lookup uses an untrusted tenant/device selector in a tenant-bound transaction and proves possession before any domain access. Use a separate migration role. Schema and RLS complement query-level tenant and scope predicates.

Commit successful mutations and their change, receipt and audit rows together. Conflict dispositions commit receipt and audit without a record mutation. A rejected push with an invalid grant must never expose a prior receipt. See [Protocol](SYNC_PROTOCOL.md) for replay and retention rules.

Keep receipts for the device lifetime, including inactive devices that may resume. Permanently revoked device identities are never reactivated or reused. Retain record keys after tombstone garbage collection. Purge a contiguous prefix of history under the tenant lock and advance the floor in the same transaction. A committed tombstone may be removed only once its delete event is at or below the floor. Use server-recorded retention time and keep at least 30 days of history. Expire snapshot sessions behind the floor.
