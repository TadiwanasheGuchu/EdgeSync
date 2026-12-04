# Roadmap and release gates

Phases are sequential approval and verification gates. The first functional release is the Phase 04 outcome.

| Phase | Deliverable | Acceptance criteria |
| --- | --- | --- |
| 00. Architecture | 20 planning files including the initial ADR | All 20 paths present, relative links resolve, design invariants agree across documents, assumptions and unresolved decisions recorded, and git diff check passes against the documentation additions. Human review before Phase 01. |
| 01. Foundation | Go modular monolith skeleton, Postgres migrations, Compose, health checks and test baseline | Fresh database migrates twice safely, seed fixture provisions two synthetic tenants, tests prove composite FK and RLS rejection of cross-tenant reads/writes, liveness and readiness behave as specified. |
| 02. Server sync | Credential lifecycle, push, pull, snapshots, changes, receipts, audit and advisory socket | Go integration suite proves one mutation after 10 retries, correct change ordering under concurrent commits, snapshot consistency during paging, stale-base conflict and history expiry recovery. |
| 03. Browser SDK and demo | Durable IndexedDB storage, retries, selective sync, conflict UI and two-client demo | Playwright demonstrates both browsers download, create/update/delete offline, restart, auto-sync, retain a concurrent conflict and converge after explicit resolution. Vitest verifies adapter transactions and retry timing. |
| 04. First functional release | Console, CLI, deployment docs, observability and release evidence | Complete test matrix, meet PRD latency/transfer budgets, keyboard and contrast checks pass, and a clean-host Compose install and restore drill meet deployment targets. |
| 05. Commercial pilot | Commercial packaging and operating terms | Approve license, pricing and support terms. Pilot operators complete deployment, backup and incident drills and sign off on retention and access model. |

Native mobile SDKs, peer-to-peer, CRDT-based editing, Kubernetes, managed billing, arbitrary database replication and multi-region deployment remain future scope.
