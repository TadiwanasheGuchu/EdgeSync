# Developer console design

Build the operator interface with Next.js, Tailwind CSS, Radix UI and Lucide. Give devices, sync health and audit events a shared layout built around scanning a table, narrowing the view and inspecting a selected item. Keep the tenant selector and active time window visible while investigating.

## Visual system

| Role | Proposed treatment |
| --- | --- |
| Canvas and surfaces | Parchment `#F4F1E8` canvas and warm white `#FFFCF4` work surfaces. Use squared panel boundaries and fine rules `#D1CCC0` for table separation. |
| Text | Charcoal `#23241E` primary and olive-grey `#585A4F` secondary. Use a stronger `#79786B` boundary where a control depends on its outline. |
| Accent | Burnt umber `#8E3E25` for primary actions, current navigation and keyboard focus. Use a pale umber tint for a selected table row. |
| Status | Use deep green `#285B3A` for healthy, ochre `#735215` for delayed, and brick `#922F32` for failed or revoked. Pair colour with state text and use sparing icon cues. |
| Typography | Barlow for interface text, with 14/20 px body and 22/28 px page headings. IBM Plex Mono at 13/18 px for IDs, revisions, sequences and timestamps. Align numeric columns and use tabular numerals. Self-host the font files with system fallbacks. |

Use 36–40 px desktop data rows and an 8 px spacing grid. Reserve small corner radii for controls. Avoid gradients, glows, glass effects, oversized headings, ornamental icons, full-page card grids and default blue-purple theme tokens. Present measurements with units and a named time window.

## Lucide icons

Use `lucide-react` for interface icons, at 16 px in controls and tables and 18 px in navigation. Keep a consistent 2-unit stroke. Use `Monitor`, `Activity` and `ListChecks` with the Devices, Sync and Audit text labels. Use `Filter`, `Copy` and `ChevronDown` where they identify the action. Give icon-only controls accessible names and visible tooltips. Decorative icons beside equivalent text are hidden from assistive technology. Avoid sparkle and bot iconography, emoji and mixed icon libraries.

## Interaction design

| Route | Primary workflow |
| --- | --- |
| `/devices` | Filter by scope and device state. Select a row to inspect last contact, credential expiry and grants in an adjacent panel. Keep the table position when closing the panel. Enrol, rotate or revoke as permitted. Confirm revocation with the device name and ID visible. |
| `/sync` | Use a shared time selector with aligned views for latency, lag, conflict counts and resets. Show sample timestamps and data gaps. Keep chart values available as text or a table. Preserve the current tenant and time context when following an available link to relevant audit events. |
| `/audit` | Filter tenant-scoped events by actor, action and time. Pin the table header and show the chosen event's actor, action, target, outcome and correlation ID beside the list. Copy IDs and page with opaque server cursors. |
| Demo app | Put pending changes, connection state and conflicts beside the synthetic task list. Show submitted intent and the latest authorised server state side by side with changed fields identified in text. Show the revision under review, handle deletions as an explicit state and keep resolution actions in the same view. |

Keep filter and sorting controls near the table they affect. Preserve non-sensitive filters in the route where supported. Give each row an explicit keyboard-accessible details action. At narrower widths move the inspector to a stacked detail view with a clear return action. Preserve tenant context, filters, row selection and focus. Use labelled horizontal overflow for technical tables. Provide loading, empty, stale, permission-denied and error states. Radix dialogs restore focus, and important status updates are announced once. Keep console credentials out of demo storage.

## Design references

- Use Purrweb's linkage between time-series signals and filtered logs as inspiration for related sync and audit views. [Observability Platform Dashboard UI Design](https://dribbble.com/shots/27684826-Observability-Platform-Dashboard-UI-Design)
- Use Alvin R's pairing of a scrollable log with inspectable details as inspiration for the audit inspector. EdgeSync's inspector exposes only authorised audit metadata. [Developer Platform UI](https://dribbble.com/shots/27447632-Developer-Platform-UI-API-Webhook-Dashboard)

## Review criteria

Review populated, empty and error states at 1440 px and 768 px. Verify that an operator can filter a device list, open and close details, and copy an audit correlation ID using only the keyboard. Confirm that a demo operator can identify the exact conflicting fields and which revision they are resolving. Verify WCAG 2.2 AA text and control contrast, visible focus and accessible icon names. Treat features that require a new API or additional telemetry as separate scope decisions.

## Phase 04 console coverage

The Next.js console implements the device and audit inspectors, per-session connection, enrollment and rotation token dialogs, revocation confirmation, and a time-filtered sync outcome table. The current device contact sample is the last snapshot start. Latency, checkpoint reset counts and scanned sequence lag are exported through OpenTelemetry for the operator's observability backend. The sync view links to the matching audit window.
