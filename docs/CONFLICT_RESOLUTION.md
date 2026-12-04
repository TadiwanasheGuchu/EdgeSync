# Conflict resolution

The client submits a compare-and-set operation against a known revision. PostgreSQL accepts the first eligible transaction in server order. A competing intent created from the same revision is stored locally with a durable server conflict disposition. Store the attempted operation, original base metadata and observed server revision. Pull exposes the latest authorised state, which may have advanced since the conflict. Render the local intent and current server state together.

| Case | Behaviour |
| --- | --- |
| Concurrent updates | First accepted write creates a revision. Stale updates require a user decision. |
| Update versus delete | Stale intent conflicts in either order. Deleted records cannot be updated. |
| Duplicate create or update of missing ID | Conflict. Occupied IDs stay reserved after tombstone purge. |
| Response lost | Retry the original operation ID. An applied or conflict receipt remains stable. |

Offer keep server, apply intended changes, or application-supplied manual merge. Keep server records an explicit local resolution. Apply and merge create a new operation tied to the reviewed server revision, with a fresh UUID. If it races again, surface another conflict. Recreating content after a delete requires an explicit create with a new record ID. Dependent queued edits remain blocked until explicitly reviewed, superseded or discarded. The demo resolves through the SDK UI and records explicit choices in local conflict history.
