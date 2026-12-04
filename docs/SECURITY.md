# Security and isolation

Use TLS, bounded parsing, authenticated sessions and least-privilege PostgreSQL roles. Never accept client-selected tenant context as authority. Resolve tenant and device from verified credentials and reference grant state in each transaction. API and database tenancy tests are release gates. At this phase use generated data only.

## Identity lifecycle

A tenant admin with a verified OIDC membership creates a single-use enrollment token bound to an application principal and authorised initial scopes. Expire enrollment after 10 minutes by default. Atomically consume it and issue a random, opaque bearer credential. Store server-side credential digests only. Proposed device credential life is 30 days. Expiry pauses online sync and preserves local operations. An admin can issue a replacement token for the same active identity so receipts survive rotation. Revoked device IDs stay terminal. Every change to device/grant state serialises with push under the tenant lock.

Tenant admins manage their own devices and grants. Auditors read their own audit and health records. Application users interact via scoped devices. Authorise write as a capability requiring read. Recheck socket authorization on reconnect and close or invalidate sessions on credential or grant changes. Socket messages contain no record bodies or target identifiers. CORS permits configured app origins and browser upgrade checks the Origin header.

## Threat model

| Threat | Control and residual exposure |
| --- | --- |
| Cross-tenant ID substitution | Credential-derived context, composite keys, forced RLS, scoped predicates and negative tests. |
| Stolen or replayed credentials | TLS, hashed bearer secrets, short enrollment/ticket expiry, rotation and revocation. A stolen active bearer can act within its grant until invalidated. |
| Duplicate or tampered writes | Durable request digest, dedupe under lock, schema and size validation and compare-and-set. |
| Resource exhaustion | Request, scope, session and rate caps, bounded query time, storage metrics and cleanup. |
| Malicious stored content or origin script | Render documents as data, enforce CSP and narrow allowed origins. Same-origin script compromise can access browser storage and credentials. |
| Lost offline device or revoked scope | Server denies subsequent online access. Offline browser copies remain accessible to whoever controls the browser profile until the client detects the change. |

On reconnect, refresh scope metadata before exposing it as current. On detected revoke, purge the authoritative cache and staging snapshots. Move pending and conflicting user submissions into quarantine, including full replacement bodies where needed to preserve intent. Quarantine is inaccessible through ordinary SDK record APIs. A host can expose it only after reauthorising the owning principal and granting access to the scope again, with explicit review before resubmission. Quarantine can retain data from the previous grant on disk. Device ownership and browser profile controls remain necessary. SDK logout closes sessions and hides local namespaces. Permanent purge is an explicit host policy.

Audit device, grant and accepted/conflicting write actions without documents, secrets or token-bearing URLs. Restrict audit access by tenant and role. Backup encryption, access and restore procedures are in [Deployment](DEPLOYMENT.md).
