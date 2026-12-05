# Sync protocol v1

All sync requests use an authenticated device and one scope. The wire contract is in [API](API.md). Revisions and sequences are unsigned decimal strings within the signed 64-bit PostgreSQL range. Clients use lossless comparison. Server time is for expiry and diagnostics. Sequence orders tenant changes and revision orders writes to one record.

## Bootstrap

1. Create a bounded snapshot session. In one repeatable-read transaction authorise the device and scope, capture committed tenant head H and materialise the live records from that same view. Bind the session to tenant, device, scope and grant epoch. Reject oversized sessions explicitly.
2. Page immutable items in record UUID order with opaque continuation tokens. Stage records in IndexedDB beside the active view. Each request reauthorises and checks session expiry and retention floor.
3. The final page supplies a checkpoint at H. Atomically publish the staged generation and persist H, retaining any still-authorised pending intents. Pull from H. Expired or invalid sessions restart from page one. A missing record in the new generation removes its previous server image.

Session TTL is 15 minutes, with at most eight concurrent sessions per device. The v1 demo scope cap is 10,000 live records or 32 MiB of normalised document bytes, whichever comes first. Enforce that limit on mutations in the tenant transaction as well as upon materialisation.

## Push

1. Assign each queued mutation a random UUID once. Freeze its scope, grant epoch, record, kind, base revision and document before the first attempt. Include these fields in a SHA-256 digest of RFC 8785 canonical JSON. Reject unsupported numeric encodings and duplicate object keys at validation.
2. One request contains up to 50 independent operations, processed in array order. Per operation, acquire the tenant mutation lock, recheck current device, presented credential and write grant and match the request epoch. Check the receipt before looking at record state. Same ID and digest returns the same terminal result. A different digest yields `operation_id_reused`.
3. For a new create require an unused record key and null base. For update or delete require a live record and an exact base revision. A stale base or occupied key yields a durable conflict. A successful write assigns revision and sequence and commits all related rows before responding.
4. Process a valid batch with per-item outcomes. If a transient error aborts the response after partial commit, retry the same frozen operations and IDs. Invalid items are terminal for that submitted intent and the SDK retains them for inspection. Transient errors never produce terminal receipts. Only applied operations and revision/key conflicts create durable receipts in v1.

## Pull

A checkpoint is a signed opaque token binding protocol version, tenant, device, scope, grant epoch and scanned tenant position. Validate binding, freshness against retention floor and position against the head in the same repeatable-read view as the read. No client-supplied raw sequence is accepted as a checkpoint.

Within the transaction capture head H and query scoped events in (position, H], ordered by sequence, taking up to the limit plus one. If another scoped event exists, return up to the limit and a checkpoint at the last returned sequence, with `hasMore` true. Otherwise return checkpoint H and `hasMore` false, including when no visible events exist. Apply page and checkpoint atomically locally. Applying a page twice produces the same durable state.

If position is below the retention floor, require a fresh snapshot. Keep already-authorised pending edits across history resets and replay with their original bases. A grant epoch change requires purging the old readable cache when detected and quarantining pending intent. A new grant starts with a new snapshot and does not submit quarantined operations automatically.

## Recovery and low-bandwidth behaviour

Drain eligible operations then pull until caught up, with a bounded push budget per cycle to keep pull progressing. Pull never waits for user resolution of a conflict. Persist the push and pull state after every successful local transaction. Retry network failures, 408, 429 and transient 5xx with full jitter from a 500 ms base capped at 60 seconds, respecting Retry-After. Recheck on startup and reconnect. Expired credentials require refresh or re-enrollment through the host. Poll every 30 seconds while active as a fallback. WebSocket events are payload-free hints.

Use gzip responses where negotiated and bounded compact JSON. Push can use gzip when it reduces transfer size. Request decoding enforces independent encoded and decoded byte limits. The service checks whether tenant-scoped cleanup is due on active requests, at most hourly per tenant. Inactive tenants are compacted on the next eligible request. Cap requests and responses as defined in [API](API.md). Resume incremental sync without resending entire records outside the affected changes. Compaction never changes previously assigned sequences.

The optional HTTP `Server-Timing` diagnostic reports server-side work through response preparation. It carries no sync state.

The server can emit compact signed checkpoints and accept existing signed JSON checkpoints. Both formats bind the same claims. A rollback to an older decoder can require a fresh snapshot. The checkpoint format is independent of the REST API version.
