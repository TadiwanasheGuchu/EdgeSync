"use client";

import { Copy, X } from "lucide-react";
import { useEffect, useRef, useState, type FormEvent } from "react";
import { Feedback, timestamp, useReport } from "../session";

type Event = { eventId: string; actor: string; action: string; target: string; outcome: string; correlationId: string; recordedAt: string };

function dateField(value: string | undefined, fallback: number) {
  const candidate = value ? Date.parse(value) : NaN;
  return new Date(Number.isNaN(candidate) ? fallback : candidate).toISOString().slice(0, 16);
}

export function Audit({ initialFrom, initialTo }: { initialFrom?: string; initialTo?: string }) {
  const [filters, setFilters] = useState(() => {
    const now = Date.now();
    return { from: dateField(initialFrom, now - 86400000), to: dateField(initialTo, now + 60000), actor: "", action: "" };
  });
  const [linkedWindow, setLinkedWindow] = useState(initialFrom && initialTo ? { from: initialFrom, to: initialTo } : undefined);
  const [cursors, setCursors] = useState([""]);
  const [selected, select] = useState<Event>();
  const [message, setMessage] = useState("");
  const heading = useRef<HTMLHeadingElement>(null);
  const trigger = useRef<HTMLButtonElement>(null);
  const query = new URLSearchParams({
    ...filters, from: linkedWindow?.from ?? filters.from + ":00Z", to: linkedWindow?.to ?? filters.to + ":00Z", cursor: cursors.at(-1)!,
  });
  const report = useReport<{ events: Event[]; nextCursor: string }>(`audit?${query}`);
  useEffect(() => { if (selected) heading.current?.focus(); }, [selected]);
  function apply(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const fields = new FormData(event.currentTarget);
    setFilters({ actor: String(fields.get("actor")), action: String(fields.get("action")), from: String(fields.get("from")), to: String(fields.get("to")) });
    setLinkedWindow(undefined);
    setCursors([""]);
    select(undefined);
  }
  return <>
    <div className="page-title"><h1>Audit events</h1></div>
    <div className="workbench">
      <section className="panel">
        <form key={filters.from + filters.to + filters.actor + filters.action} className="toolbar" onSubmit={apply}>
          <label>From (UTC)<input name="from" type="datetime-local" defaultValue={filters.from} required /></label>
          <label>To (UTC)<input name="to" type="datetime-local" defaultValue={filters.to} required /></label>
          <label>Actor<input name="actor" defaultValue={filters.actor} placeholder="Exact actor" /></label>
          <label>Action<input name="action" defaultValue={filters.action} placeholder="e.g. sync.update" /></label>
          <button className="secondary">Apply filters</button>
        </form>
        <Feedback loading={report.loading} error={report.error} />
        {report.data && <div className="scroll" role="region" aria-label="Audit event list" tabIndex={0}>
          <table><thead><tr><th>Time (UTC)</th><th>Action</th><th>Outcome</th><th>Details</th></tr></thead>
            <tbody>{(report.data.events ?? []).map((event) => <tr key={event.eventId} data-selected={event.eventId === selected?.eventId}>
              <td><code className="whitespace-nowrap">{timestamp(event.recordedAt)}</code></td><td><code>{event.action}</code></td>
              <td><span className={`status ${event.outcome}`}>{event.outcome}</span></td>
              <td><button className="secondary" aria-label={`Inspect audit event ${event.eventId}`} onClick={(click) => {
                trigger.current = click.currentTarget; select(event); setMessage("");
              }}>Inspect</button></td>
            </tr>)}
              {!report.data.events?.length && <tr><td colSpan={4}>No audit events match these filters.</td></tr>}
            </tbody>
          </table>
        </div>}
        <div className="pagination">
          <button className="secondary" disabled={cursors.length === 1} onClick={() => setCursors(cursors.slice(0, -1))}>Previous</button>
          <button className="secondary" disabled={!report.data?.nextCursor} onClick={() => setCursors([...cursors, report.data!.nextCursor])}>Next</button>
        </div>
      </section>
      <aside className="panel inspector">
        <div className="section-head"><h2 ref={heading} tabIndex={-1}>Event details</h2>
          {selected && <button className="icon-button" aria-label="Close event details" onClick={() => {
            select(undefined); trigger.current?.focus();
          }}><X size={16} /></button>}
        </div>
        {selected ? <div className="inspector-body">
          <dl><dt>Actor</dt><dd>{selected.actor}</dd><dt>Action</dt><dd><code>{selected.action}</code></dd>
            <dt>Target</dt><dd><code>{selected.target}</code></dd><dt>Outcome</dt><dd>{selected.outcome}</dd>
            <dt>Correlation ID</dt><dd><code>{selected.correlationId}</code></dd>
          </dl>
          <button className="secondary" onClick={async () => {
            try {
              await navigator.clipboard.writeText(selected.correlationId); setMessage("Correlation ID copied.");
            } catch { setMessage("Copy unavailable. Select the ID and copy it manually."); }
          }}><Copy size={16} />Copy correlation ID</button>
          <p role="status">{message}</p>
        </div> : <p className="feedback muted">Select an event to see its actor, target, and correlation ID.</p>}
      </aside>
    </div>
  </>;
}
