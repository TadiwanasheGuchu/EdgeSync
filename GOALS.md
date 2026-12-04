# Goals

- Support durable offline work and automatic reconnect in low-bandwidth environments.
- Give application developers an SDK, an explicit conflict model and a self-hostable reference system.
- Demonstrate both browsers downloading the same authorised tasks, independently creating, updating and deleting offline, restarting with their queues intact, reconnecting automatically and converging after resolving a concurrent conflict.
- Prove a lost acknowledgement and repeated retry produce a single authoritative mutation. Prove cross-tenant access fails through both API and database integration tests.
- Meet the release gates in the [roadmap](docs/ROADMAP.md) and the workload budgets in the [PRD](docs/PRD.md).

Phase 00 ends at documentation review. [Plans](PLANS.md) records decisions for that review.
