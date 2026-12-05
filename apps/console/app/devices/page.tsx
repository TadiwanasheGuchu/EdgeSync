"use client";

import * as Dialog from "@radix-ui/react-dialog";
import { Copy, Plus, KeyRound, Ban, X } from "lucide-react";
import { useEffect, useRef, useState, type FormEvent } from "react";
import { Feedback, operator, timestamp, useReport, useSession } from "../session";

type Scope = { scopeId: string; collection: string; partition: string };
type Device = {
  deviceId: string; subject: string; state: "active" | "expired" | "revoked"; expiresAt: string; lastSeenAt: string | null;
};
type Grant = Scope & { grantEpoch: string; canRead: boolean; canWrite: boolean };
type Ticket = { token: string; expiresAt: string };
type Action = "enroll" | "rotate" | "revoke";

export default function Devices() {
  const session = useSession();
  const [state, setState] = useState("");
  const [scope, setScope] = useState("");
  const [cursors, setCursors] = useState([""]);
  const [selection, setSelection] = useState("");
  const [generation, refresh] = useState(0);
  const [action, setAction] = useState<Action>();
  const [ticket, setTicket] = useState<Ticket>();
  const [error, setError] = useState("");
  const [working, setWorking] = useState(false);
  const [copied, setCopied] = useState(false);
  const inspectTrigger = useRef<HTMLButtonElement>(null);
  const dialogTrigger = useRef<HTMLButtonElement>(null);
  const heading = useRef<HTMLHeadingElement>(null);
  const query = new URLSearchParams({ state, scopeId: scope, cursor: cursors.at(-1)! });
  const devices = useReport<{ devices: Device[]; nextCursor: string }>(`devices?${query}`, generation);
  const detail = useReport<{ device: Device; grants: Grant[] }>(selection ? `devices/${selection}` : null, generation);
  const scopes = useReport<{ scopes: Scope[]; nextCursor: string }>("scopes");

  useEffect(() => { if (selection) heading.current?.focus(); }, [selection]);

  function closeInspector() {
    setSelection("");
    inspectTrigger.current?.focus();
  }

  function open(next: Action, trigger: HTMLButtonElement) {
    dialogTrigger.current = trigger;
    setTicket(undefined);
    setCopied(false);
    setError("");
    setAction(next);
  }

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const fields = new FormData(event.currentTarget);
    setWorking(true);
    setError("");
    try {
      if (action === "enroll") {
        setTicket(await operator<Ticket>(session, "enrollments", undefined, "POST", {
          subject: String(fields.get("subject")).trim(),
          scopes: [{ scopeId: String(fields.get("scope")), canWrite: fields.get("write") === "on" }],
        }));
      } else if (action === "rotate") {
        setTicket(await operator<Ticket>(session, `devices/${selection}/rotate`, undefined, "POST"));
      } else {
        await operator(session, `devices/${selection}/revoke`, undefined, "POST");
        setAction(undefined);
      }
      refresh((value) => value + 1);
    } catch (failure) {
      setError((failure as Error).message);
    } finally { setWorking(false); }
  }

  return <>
    <div className="page-title"><h1>Devices</h1><button className="primary" onClick={(event) => open("enroll", event.currentTarget)}>
      <Plus size={16} aria-hidden="true" />Enrol device
    </button></div>
    <div className="workbench">
      <section className="panel">
        <form className="toolbar" onSubmit={(event) => {
          event.preventDefault();
          setScope(String(new FormData(event.currentTarget).get("scope")).trim());
          setCursors([""]);
        }}>
          <label>State<select aria-label="Device state" value={state} onChange={(event) => { setState(event.target.value); setCursors([""]); }}>
            <option value="">All states</option><option value="active">Active</option><option value="expired">Expired</option><option value="revoked">Revoked</option>
          </select></label>
          <label>Scope ID<input aria-label="Filter by scope ID" name="scope" list="scopes" defaultValue={scope} pattern="[0-9a-fA-F-]{36}" placeholder="All scopes" /></label>
          <datalist id="scopes">{scopes.data?.scopes?.map((item) => <option key={item.scopeId} value={item.scopeId}>{item.collection} / {item.partition}</option>)}</datalist>
          <button className="secondary">Apply scope filter</button>
        </form>
        <Feedback error={devices.error} loading={devices.loading} />
        {devices.data && <div className="scroll" role="region" aria-label="Device list" tabIndex={0}>
          <table><thead><tr><th>Device / subject</th><th>Status</th><th>Last snapshot</th><th>Action</th></tr></thead>
            <tbody>{(devices.data.devices ?? []).map((item) => <tr key={item.deviceId} data-selected={selection === item.deviceId}>
              <td><strong>{item.subject}</strong><code className="block">{item.deviceId}</code></td>
              <td><span className={`status ${item.state}`}>{item.state}</span></td>
              <td><code className="whitespace-nowrap">{timestamp(item.lastSeenAt)}</code></td>
              <td><button className="secondary" aria-label={`Inspect device ${item.deviceId}`} onClick={(event) => {
                inspectTrigger.current = event.currentTarget; setSelection(item.deviceId);
              }}>Inspect</button></td>
            </tr>)}
              {!devices.data.devices?.length && <tr><td colSpan={4}>No matching devices.</td></tr>}
            </tbody></table>
        </div>}
        <div className="pagination">
          <button className="secondary" disabled={cursors.length === 1} onClick={() => setCursors(cursors.slice(0, -1))}>Previous</button>
          <button className="secondary" disabled={!devices.data?.nextCursor} onClick={() => setCursors([...cursors, devices.data!.nextCursor])}>Next</button>
        </div>
      </section>
      <aside className="panel inspector" aria-label="Device inspector">
        <div className="section-head"><h2 ref={heading} tabIndex={-1}>Device details</h2>
          {selection && <button className="icon-button" aria-label="Close device details" onClick={closeInspector}><X size={16} /></button>}
        </div>
        {!selection && <p className="feedback muted">Select a device to inspect its credential and scope grants.</p>}
        <Feedback error={detail.error} loading={detail.loading} />
        {detail.data && <div className="inspector-body">
          <dl>
            <dt>Subject</dt><dd>{detail.data.device.subject}</dd>
            <dt>Device ID</dt><dd><code>{detail.data.device.deviceId}</code></dd>
            <dt>Credential expires</dt><dd><code>{timestamp(detail.data.device.expiresAt)}</code></dd>
          </dl>
          <h3>Scope grants</h3>
          <ul className="grants">{(detail.data.grants ?? []).map((grant) => <li key={grant.scopeId}>
            <strong>{grant.collection} / {grant.partition}</strong>
            <span>{grant.canWrite ? "Read and write" : grant.canRead ? "Read only" : "Revoked"}</span>
            <code>{grant.scopeId}</code><span>Epoch <code>{grant.grantEpoch}</code></span>
          </li>)}</ul>
          {detail.data.device.state !== "revoked" && <div className="flex flex-wrap gap-2">
            <button className="secondary" onClick={(event) => open("rotate", event.currentTarget)}><KeyRound size={16} />Rotate</button>
            <button className="secondary danger" onClick={(event) => open("revoke", event.currentTarget)}><Ban size={16} />Revoke</button>
          </div>}
        </div>}
      </aside>
    </div>
    <Dialog.Root open={Boolean(action)} onOpenChange={(visible) => { if (!visible && !working) { setAction(undefined); setTicket(undefined); } }}>
      <Dialog.Portal><Dialog.Overlay className="overlay" />
        <Dialog.Content className="dialog panel" onCloseAutoFocus={(event) => {
          event.preventDefault(); dialogTrigger.current?.focus();
        }}>
          <div className="section-head">
            <Dialog.Title>{action === "enroll" ? "Enrol device" : action === "rotate" ? "Rotate device credential" : "Revoke device"}</Dialog.Title>
            <Dialog.Close asChild><button className="icon-button" aria-label="Close dialog" disabled={working}><X size={16} /></button></Dialog.Close>
          </div>
          <div className="inspector-body">
            <Dialog.Description>{ticket ? "Copy the one-time token before closing this dialog." :
              action === "enroll" ? "Issue an enrollment token for an application identity." :
              action === "rotate" ? "Issue a replacement token. The existing credential stays valid until the replacement is consumed." :
              "Revocation is permanent for this device ID."}</Dialog.Description>
            <Feedback error={error} />
            {ticket ? <div className="grid gap-2">
              <label>One-time token<textarea readOnly value={ticket.token} /></label>
              <code>Expires {timestamp(ticket.expiresAt)}</code>
              <button className="secondary justify-self-start" onClick={async () => {
                try { await navigator.clipboard.writeText(ticket.token); setCopied(true); }
                catch { setError("Copy unavailable. Select the token and copy it manually."); }
              }}><Copy size={16} />{copied ? "Copied" : "Copy token"}</button>
            </div> : <form className="grid gap-3" onSubmit={submit}>
              {action === "enroll" ? <>
                <label>Application subject<input name="subject" required maxLength={256} /></label>
                <label>Scope ID<input name="scope" list="scopes" placeholder="Scope UUID" required pattern="[0-9a-fA-F-]{36}" /></label>
                <label className="checkbox"><input type="checkbox" name="write" defaultChecked />Allow writes</label>
              </> : <p><strong>{detail.data?.device.subject}</strong><br /><code>{selection}</code></p>}
              <button className="primary justify-self-start" disabled={working}>
                {working ? "Working…" : action === "revoke" ? "Confirm revocation" : "Issue token"}
              </button>
            </form>}
          </div>
        </Dialog.Content>
      </Dialog.Portal>
    </Dialog.Root>
  </>;
}
