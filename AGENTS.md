# EdgeSync contributor instructions

EdgeSync is MAVENTRA SYSTEMS developer infrastructure. Read [GOALS.md](GOALS.md), [PLANS.md](PLANS.md), and the [protocol](docs/SYNC_PROTOCOL.md) before changing sync behavior. Phase 00 authorises documentation only. Phase 01 begins after human approval. Commit, push and deploy only with approval.

- Keep the Go service a modular monolith. Keep PostgreSQL authoritative for access control, record revisions and sync order. Treat network inputs and saved client metadata as untrusted.
- Include tenant identity in data access, constraints and integration tests. Use synthetic fixtures only, with no real patient or financial data.
- Preserve atomicity across record writes, changes, audit events and durable operation receipts. Preserve conflict intent and test replay after a lost response.
- Follow the SDK's IndexedDB transaction and cursor rules. Update the protocol, API, SDK and test plan together when changing wire behaviour.
- Follow the phase harness, capture evidence in the build log, and run `git diff --check` before handoff.
