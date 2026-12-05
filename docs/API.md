# REST and WebSocket API

Base path `/v1`. Require TLS in deployed environments. Device endpoints use bearer device credentials except enrollment. Admin mutation routes use verified Keycloak OIDC access tokens and explicit tenant-admin membership. Requests and responses use JSON. UUID examples below are illustrative identifiers represented with valid UUID syntax.

| Method and path | Contract |
| --- | --- |
| POST /devices/enroll | Consume a single-use enrollment token and return tenant ID, device ID, bearer credential and expiry once. |
| GET /sync/scopes | List current readable scopes, capabilities and grant epochs for the device. |
| POST /sync/snapshots | Accept scopeId and grantEpoch, return snapshotId and expiry. |
| GET /sync/snapshots/{id} | Page immutable items by pageToken, with final checkpoint. |
| POST /sync/push | Submit offline mutations and return per-item dispositions. |
| POST /sync/pull | Read ordered scoped changes from a checkpoint. |
| GET /sync/notifications | WebSocket upgrade. Authenticate via a short-lived single-use ticket issued by POST /sync/notification-tickets. Send only a generic change or access-refresh hint. |
| GET /admin/tenants/{tenantId}/devices | List devices. Optional `state`, `scopeId` and `cursor` filters. |
| GET /admin/tenants/{tenantId}/devices/{id} | Read device status, expiry, last recorded contact and scope grants. |
| GET /admin/tenants/{tenantId}/scopes | List configured collection/partition scopes using `cursor`. |
| POST /admin/tenants/{tenantId}/enrollments | Mint enrollment for an application principal and approved scopes. |
| POST /admin/tenants/{tenantId}/devices/{id}/revoke | Revoke device terminally. |
| POST /admin/tenants/{tenantId}/devices/{id}/rotate | Issue a single-use replacement token for the same active identity, invalidating the old credential when consumed. |
| PUT /admin/tenants/{tenantId}/devices/{id}/grants/{scopeId} | Set capabilities and increment epoch on change. |
| GET /admin/tenants/{tenantId}/audit | Page audit metadata over an explicit `from` and `to` UTC-compatible RFC 3339 range of up to 31 days. Optional exact `actor` and `action` filters. |
| GET /admin/tenants/{tenantId}/sync-health | Return sampled head, retention floor and hourly counts for applied writes and conflicts. Set `hours` from 1 to 168. |

Admin read routes require a tenant-admin or auditor membership. Mutations require tenant-admin membership. List responses include `nextCursor` when another page is available. Cursors are bound to the current identity, tenant, route and query filters. The audit window includes `from` and excludes `to`. The sync health counts come from durable audit events and omit hours with no observed outcomes. Last contact currently reflects recorded snapshot starts.

## Device and scope requests

- Issue enrollment with `{"subject":"application-subject","scopes":[{"scopeId":"<uuid>","canWrite":true}]}`. The verified admin issuer supplies the principal issuer. A missing application membership is created in that tenant.
- Enrollment and rotation token responses contain `token` and `expiresAt`. Enroll or apply a replacement using `{"token":"<enrollment-or-rotation-token>"}`. The response contains `tenantId`, `deviceId`, `credential` and `expiresAt`. Send the credential as an opaque bearer token.
- Grant updates take `{"canRead":true,"canWrite":true}` and return `grantEpoch`. The scopes endpoint lists currently readable scopes, including `scopeId`, `collection`, `partition`, `grantEpoch` and `canWrite`.
- The notification ticket endpoint returns `ticket` and `expiresAt`. Use the one-time ticket in the upgrade query. Frames are `{"type":"change"}` or `{"type":"access_refresh"}`. The initial hint allows catch-up after reconnect. Keep polling as a fallback.

## Push example

```json
{
  "scopeId": "30000000-0000-4000-8000-000000000001",
  "grantEpoch": "1",
  "operations": [{
    "operationId": "20000000-0000-4000-8000-000000000001",
    "recordId": "10000000-0000-4000-8000-000000000001",
    "kind": "update",
    "baseRevision": "4",
    "document": {"title": "Check stock", "done": true}
  }]
}
```

```json
{"results":[{"operationId":"20000000-0000-4000-8000-000000000001","status":"applied","revision":"5","sequence":"83"}]}
```

Kinds are `create`, `update`, and `delete`. Create supplies null base and a document. Update supplies a base and document. Delete supplies a base and omits document. Per-item statuses are `applied`, `conflict` and `rejected`. Conflict includes `code` and nullable `observedRevision`. Rejection includes `code`. A replay returns the original disposition fields. Duplicate operation IDs within a request invalidate the envelope before processing.

## Pull example

```json
{"scopeId":"30000000-0000-4000-8000-000000000001","grantEpoch":"1","checkpoint":"opaque-token","limit":50}
```

```json
{
  "changes":[
    {"sequence":"83","recordId":"10000000-0000-4000-8000-000000000001","revision":"5","kind":"upsert","document":{"title":"Check stock","done":true}},
    {"sequence":"84","recordId":"10000000-0000-4000-8000-000000000002","revision":"3","kind":"delete"}
  ],
  "checkpoint":"next-opaque-token",
  "hasMore":false
}
```

Snapshots return `items` with recordId, revision and document, plus nextPageToken or final checkpoint. Errors use `code`, `message` and `requestId`. Use 400 for malformed envelopes or cursor tokens, 401 for invalid credentials, 403 for insufficient grants, 409 for an old grant epoch or a valid checkpoint requiring a fresh snapshot, 410 for expired snapshot sessions, 413 for byte/count limits, and 429 for throttling. Return stable codes so the SDK can distinguish `grant_changed` from `snapshot_required`. Cross-tenant admin resource IDs return 404 after tenant access is established.

Server limits are 50 operations or rows per page, 16 KiB per record in both canonical JSON and PostgreSQL JSONB text and 1 MiB per decoded request or response. The server supports gzip responses and accepts identity or gzip-encoded JSON requests. The 1 MiB request limit applies to both encoded and decoded bytes. An unsupported request encoding returns 415. Pages can stop before the requested limit to stay within the byte budget. Paginate admin lists with opaque authorisation-bound cursors. For browser WebSockets use the ticket in the upgrade URL and exclude query strings from access logging.

Successful sync HTTP responses include the diagnostic `Server-Timing` metric `edgesync;dur=<milliseconds>`. It measures service time through response preparation. Clients can ignore it.

Checkpoints remain opaque strings. The server emits a compact signed format and continues to accept existing signed JSON checkpoints. After a rollback to a build that predates the compact format, use a fresh snapshot to recover the cursor while retaining pending edits.
