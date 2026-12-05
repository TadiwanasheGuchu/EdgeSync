# TypeScript browser SDK

Expose device/session configuration, `start`, `stop`, scoped record listing/subscription, `create`, `update`, `delete`, sync status, conflict listing and explicit resolution. The host application owns the offline shell cache and the UI. Use IndexedDB namespaces partitioned by service origin, tenant, device and scope. Activate only the current authenticated namespace.

## Durable operations

A local edit commits the intent and optimistic overlay in one IndexedDB transaction before acknowledging success to the host. Use separate authoritative and optimistic state. Persist base revision and document with the intent. Never replace a pending base on pull. If a local edit depends on an earlier pending edit to the same record, store the dependency and freeze its base using the earlier applied receipt before its first attempt. A predecessor conflict blocks that chain. Independent records still sync.

The queue states are pending, in flight, applied, conflicted, rejected and quarantined. Retry in-flight entries on restart using the frozen request. After receiving an applied receipt, atomically persist the receipt state, establish the dependent base and retain the optimistic projection until authoritative pull confirms or supersedes that revision. Advance authoritative state monotonically and never downgrade it on receipt or replay. If the pull view is already at a later revision, remove the applied projection immediately. A completed replacement snapshot also clears applied projections covered by its watermark, including absent records.

Store authoritative changes, projection reconciliation and checkpoint in one local transaction. A quota or transaction failure is surfaced to the host and cannot advance the cursor. Stage snapshot generations separately and atomically switch the active generation with its checkpoint. On detecting revoked access, stop reads and sync for that scope, purge downloaded body data and quarantine unresolved user intent outside ordinary record reads. See [Security](SECURITY.md) for how quarantine is restricted.

Allow multiple tabs to subscribe. Coordinate a single sync writer per device/scope using an IndexedDB lease and fencing generation. Compare the active generation when applying responses. Server receipts handle delivery overlap after lease expiry. Use startup, online events and timer polling to schedule sync. Browser suspension delays sync until execution resumes.

## Adapter contract

A replaceable adapter supplies durable transactions that span records, queue entries, receipts, conflict state, checkpoint and generation metadata. It must support atomic write batches, scoped enumeration, ordered queue reads, and conditional lease ownership. Run common adapter conformance tests and crash/restart checks. Release v1 ships only the IndexedDB implementation.

## Phase 02 server integration

Pass the opaque `credential` returned by enrollment as the device bearer token. Store the scope's `grantEpoch` from the scope list. Bootstrap using the final snapshot page's `checkpoint`, and use each page's `hasMore` or `nextPageToken` to determine continuation. Pages may be shorter than the requested row count. The SDK uses gzip for push bodies of at least 4,096 JSON characters when compression reduces their byte size. On HTTP 415 it retries the same operation IDs with identity encoding. On an advisory `change` hint, schedule incremental catch-up using the last verified scope when its epoch and capabilities still match local state. The server reauthorises each request. Polling, reconnect and access changes refresh the scope list. On `access_refresh`, refresh scope metadata before applying cached grants. Maintain polling when the socket is unavailable.

## Browser integration

Build `@edgesync/sdk` from the npm workspace. Pass the service origin, the enrolled `DeviceSession` and a selected `scopeId` to `EdgeSyncClient`. Subscribe to the view and call `start()` to load the cached view, then continue in the background. Use `stop()` to pause sync, `retry()` after correcting a permanent request error, and `close()` before replacing the client. Credential rotation can reuse the same tenant, device and scope namespace. A rejected credential hides the namespace until a successful authenticated scope refresh. A detected grant change purges cached documents and preserves metadata for quarantined intents.

The IndexedDB adapter stores a transactional state per scope, including staged snapshot pages and the fenced lease. It serialises the complete scope state on writes. The demo validates correctness under its workload. Phase 04 will measure this representation against the release throughput and dataset budgets. Hosts can provide an alternative adapter implementing the same contract.

To resolve an edit conflict, pass the reviewed server revision and choose `keep_server`, `apply` with a replacement document, `delete`, or `recreate` with a new record ID. A resolution explicitly covers dependent local edits to that record. A changed local server revision requires renewed review.

The SDK ignores the optional `Server-Timing` diagnostic. The release benchmark reads it from browser responses.

Treat both checkpoint formats as opaque and persist the string exactly as received. A rollback to an older server can require an explicit host-side sync reset and fresh snapshot.
