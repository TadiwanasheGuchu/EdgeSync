# Product requirements

EdgeSync serves software vendors, enterprise IT, and developers in healthcare, agriculture, logistics, mining and other environments with intermittent connectivity. It provides sync infrastructure for application-owned records. Task records serve as release fixtures.

## Release scope

| Area | Required behaviour |
| --- | --- |
| Client | TypeScript SDK and IndexedDB adapter persist a scoped local view and operation queue. Expose offline, retry, conflict and catch-up states. Resume automatically while the app is running and on the next launch. |
| Sync | Bidirectional incremental push and pull over REST, WebSocket wake-up hints, persistent checkpoints, bounded retries, replay-safe receipts, record versions, explicit conflicts and deletion tombstones. |
| Access | Register, rotate and revoke device credentials. Enforce tenant isolation and collection/partition grants. Invalidate old scope access when grants change. |
| Administration | Next.js console for tenant operators, devices, sync health and audit events. Go CLI for operational queries and device administration. |
| Operations | Self-host using Docker Compose. Instrument with OpenTelemetry. Keep the SDK storage adapter replaceable subject to the same atomicity contract. |

Defer peer-to-peer, native mobile SDKs, CRDT collaborative editing, Kubernetes, managed billing, legacy database replication and multi-region infrastructure. Arbitrary user-supplied sync queries and cross-record atomic client batches are outside v1.

## Release performance targets

Use a 4-vCPU, 8-GiB reference host, SSD, 10 tenants, 1,000 records per scope, 1 KiB average record, and 20 active browser clients. Measure over at least 10 minutes after warm-up with 20 accepted writes/s split across tenants.

- Go service p95 push and pull latency at most 250 ms per request for batches of up to 50 operations or changes under the reference load, measured server-side.
- On a 256 kbit/s downstream and 128 kbit/s upstream link with 250 ms RTT, p95 time from reconnect to peer visibility at most 5 seconds for up to 10 queued edits with an already seeded client and no backlog beyond those edits. Measure with WebSocket available.
- Incremental catch-up for 10 changes transfers at most 32 KiB of HTTP and WebSocket application bytes in a seeded steady-state exchange. Measure both directions, using representative synthetic payloads with compression enabled.
- No acknowledged operations lost under process crashes or interrupted HTTP while database durability is intact. Restore objectives for storage loss are defined separately.
- Full keyboard operation for core console flows and WCAG 2.2 AA contrast for text and statuses. Release evidence in [Testing](TESTING.md).
