# ADR 0001. Modular monolith and transactional sync

Status is proposed for Phase 00 review.

## Context

Devices can disconnect, repeat requests and write concurrently. A cursor must represent a committed prefix of history. The first release needs a two-browser demonstration with a self-hosted deployment and minimal operational dependencies.

## Decision

Use a Go modular monolith and PostgreSQL. Serialize tenant mutations and grant transitions with a tenant state row lock. Commit receipts, audit and the record change feed in the same transaction as the authoritative mutation. Read tenant/scope-bound incremental checkpoints from the committed feed. Materialise bounded consistent snapshots for first sync and resets. Use IndexedDB for persistent local intent and compare record revisions for explicit conflicts. REST carries data. WebSockets wake clients up.

## Consequences

A busy tenant can contend on its state row. Measure lock wait with the release workload before revisiting ordering. Snapshot materialisation and lifetime receipts consume storage. Measure growth before pilot and configure bounded session expiry. A separately allocated database sequence can commit out of order, violating the cursor invariant without additional coordination. A broker or distributed service boundary adds operational complexity for the expected workload. Wall-clock ordering cannot establish causality for concurrent device changes.
