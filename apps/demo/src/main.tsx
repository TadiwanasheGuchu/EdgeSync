import { useEffect, useState, type FormEvent } from "react";
import { createRoot } from "react-dom/client";
import { Activity, ArrowRight, CircleAlert, ListChecks, Pencil, Plus, Trash2, Unplug } from "lucide-react";
import { EdgeSyncClient, enroll, listScopes, type DeviceSession, type Scope, type SyncView, type SyncRecord, type Conflict, type Resolution } from "@edgesync/sdk";
import "@fontsource/barlow/latin-400.css";
import "@fontsource/barlow/latin-600.css";
import "@fontsource/barlow/latin-700.css";
import "@fontsource/ibm-plex-mono/latin-400.css";
import "./styles.css";

const service = location.origin;
const settingsKey = "edgesync-demo-device";
const statusNames: Record<SyncView["status"], string> = {
  starting: "Connecting",
  syncing: "Synchronising",
  current: "Up to date",
  offline: "Offline",
  retrying: "Retry scheduled",
  access_required: "Device access required",
  scope_unavailable: "Scope unavailable",
  sync_error: "Sync needs attention",
  storage_error: "Storage error",
  stopped: "Stopped",
};

interface Settings { session: DeviceSession; scope: Scope }

function loadSettings(): Settings | undefined {
  try {
    const value = JSON.parse(localStorage.getItem(settingsKey) ?? "null") as Settings | null;
    if (value?.session?.deviceId && value.session.tenantId && value.session.credential && value.scope?.scopeId) return value;
  } catch { /* An incomplete host session can be re-enrolled. */ }
}

const initialView: SyncView = {
  status: "starting", records: [], conflicts: [], pending: 0, quarantined: 0, ready: false, canWrite: false,
};

function task(document: SyncRecord["document"]) {
  return { title: typeof document.title === "string" ? document.title : "Untitled task", done: document.done === true };
}

function App() {
  const [settings, setSettings] = useState(loadSettings);
  const [client, setClient] = useState<EdgeSyncClient>();
  const [view, setView] = useState(initialView);
  const [error, setError] = useState("");
  const [enrolling, setEnrolling] = useState(false);
  const [scopeChoices, setScopeChoices] = useState<{ session: DeviceSession; scopes: Scope[] }>();
  const [newTitle, setNewTitle] = useState("");
  const [selected, setSelected] = useState<string>();
  const [editing, setEditing] = useState("");
  const [shellReady, setShellReady] = useState(false);

  useEffect(() => {
    if (!("serviceWorker" in navigator) || !import.meta.env.PROD) return;
    let active = true;
    void navigator.serviceWorker.register("/service-worker.js")
      .then(() => navigator.serviceWorker.ready)
      .then(() => { if (active) setShellReady(true); })
      .catch(() => { if (active) setError("Offline reload is unavailable. Check browser storage and try again."); });
    return () => { active = false; };
  }, []);

  useEffect(() => {
    if (!settings) return;
    let instance: EdgeSyncClient;
    try {
      instance = new EdgeSyncClient({ service, session: settings.session, scopeId: settings.scope.scopeId });
    } catch {
      setError("The saved device settings are invalid. Enrol this browser again.");
      return;
    }
    setClient(instance);
    const unsubscribe = instance.subscribe(setView);
    void instance.start().catch(() => setError("The offline store could not be opened."));
    return () => {
      unsubscribe();
      void instance.close().catch(() => {});
    };
  }, [settings]);

  function activate(session: DeviceSession, scope: Scope) {
    const configuration = { session, scope };
    localStorage.setItem(settingsKey, JSON.stringify(configuration));
    setSettings(configuration);
    setScopeChoices(undefined);
  }

  async function connect(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    setError("");
    setEnrolling(true);
    try {
      const token = new FormData(event.currentTarget).get("token");
      const session = await enroll(service, String(token).trim());
      const scopes = await listScopes(service, session);
      if (!scopes.length) throw new Error("This device has no readable task scope");
      if (scopes.length === 1) activate(session, scopes[0]);
      else setScopeChoices({ session, scopes });
    } catch (failure) {
      setError(failure instanceof Error ? failure.message.replaceAll("_", " ") : "Enrollment failed");
    } finally {
      setEnrolling(false);
    }
  }

  async function act(work: () => Promise<unknown>) {
    setError("");
    try { await work(); }
    catch (failure) { setError(failure instanceof Error ? failure.message : "Could not save the local change"); }
  }

  function forget() {
    localStorage.removeItem(settingsKey);
    setSettings(undefined);
    setClient(undefined);
    setView(initialView);
    setError("");
  }

  const conflictIDs = new Set(view.conflicts.map((conflict) => conflict.recordId));
  const records = [...view.records].sort((a, b) => task(a.document).title.localeCompare(task(b.document).title) || a.id.localeCompare(b.id));
  const attention = view.status === "offline" || view.status === "retrying" || view.status === "access_required" || view.status === "storage_error" || view.status === "sync_error";
  return (
    <>
      <header className="top">
        <div className="brand"><ListChecks size={22} /><strong>EdgeSync</strong><span>MAVENTRA SYSTEMS</span></div>
        <div className="environment">Task demo</div>
      </header>
      <main>
        <div className="page-title">
          <div>
            <h1>Tasks</h1>
            {settings && <p className="scope">{settings.scope.collection} / {settings.scope.partition}</p>}
          </div>
          {settings && <button className="secondary" onClick={forget} disabled={view.status === "starting" || view.pending > 0 || view.conflicts.length > 0} title="Resolve local changes before switching devices">Switch device</button>}
        </div>
        {error && <div role="alert" className="error"><CircleAlert size={16} />{error}</div>}
        {!settings ? (
          <section className="enrollment">
            <h2>Enrol this browser</h2>
            {scopeChoices ? (
              <ul className="scope-list">
                {scopeChoices.scopes.map((scope) => <li key={scope.scopeId}>
                  <button className="secondary" onClick={() => activate(scopeChoices.session, scope)}>
                    {scope.collection} / {scope.partition}<ArrowRight size={16} />
                  </button>
                </li>)}
              </ul>
            ) : (
              <form onSubmit={connect}>
                <label htmlFor="token">Device enrollment token</label>
                <input id="token" name="token" type="password" autoComplete="off" spellCheck={false} required />
                <button type="submit" className="primary" disabled={enrolling}>Enrol device<ArrowRight size={16} /></button>
              </form>
            )}
          </section>
        ) : (
          <>
            <section aria-label="Device status" className="connection">
              <div className={attention ? "connection-state attention" : "connection-state"} role="status">
                {view.status === "offline" ? <Unplug size={16} /> : <Activity size={16} />}
                <span>{statusNames[view.status]}</span>
              </div>
              <div className="device"><span>Device</span><code>{settings.session.deviceId}</code></div>
              {view.status === "sync_error" && <button className="secondary" onClick={() => client?.retry()}>Retry sync</button>}
              <div className="offline-shell">{shellReady ? "Offline reload ready" : "Preparing offline reload"}</div>
            </section>
            <div className="work-area">
              <section className="panel" aria-labelledby="task-list">
                <div className="panel-heading"><h2 id="task-list">Task list</h2><span>{records.length} records</span></div>
                <form className="add-form" onSubmit={(event) => {
                  event.preventDefault();
                  if (!client || !newTitle.trim()) return;
                  void act(async () => { await client.create({ title: newTitle.trim(), done: false }); setNewTitle(""); });
                }}>
                  <label className="visually-hidden" htmlFor="new-task">New task</label>
                  <input id="new-task" value={newTitle} onChange={(event) => setNewTitle(event.target.value)}
                    placeholder="New task title" maxLength={160} disabled={!view.canWrite} required />
                  <button className="primary" type="submit" disabled={!view.canWrite}><Plus size={16} />Add task</button>
                </form>
                <div className="table-scroll" role="region" aria-label="Tasks table" tabIndex={0}>
                  <table>
                    <thead><tr><th scope="col">Task</th><th scope="col">State</th><th scope="col">Revision</th><th scope="col">Actions</th></tr></thead>
                    <tbody>
                      {records.map((record) => {
                        const current = task(record.document);
                        const locked = !view.canWrite || conflictIDs.has(record.id);
                        return (
                          <tr key={record.id} data-testid="task-row">
                            <td>
                              {selected === record.id ? (
                                <form className="edit-form" onSubmit={(event) => {
                                  event.preventDefault();
                                  if (!client || !editing.trim()) return;
                                  void act(async () => { await client.update(record.id, { ...record.document, title: editing.trim() }); setSelected(undefined); });
                                }}>
                                  <input aria-label="Task title" value={editing} onChange={(event) => setEditing(event.target.value)} maxLength={160} required />
                                  <button className="secondary" type="submit">Save</button>
                                  <button className="text-button" type="button" onClick={() => setSelected(undefined)}>Cancel</button>
                                </form>
                              ) : <span className="task-name">{current.title}</span>}
                            </td>
                            <td><span className={record.pending ? "state pending" : "state"}>
                              {conflictIDs.has(record.id) ? "Needs review" : record.pending ? "Queued" : current.done ? "Done" : "Open"}
                            </span></td>
                            <td><code>{record.revision ?? "—"}</code></td>
                            <td>
                              <div className="row-actions">
                                <button className="icon-button" title={`Edit ${current.title}`} aria-label={`Edit ${current.title}`} disabled={locked}
                                  onClick={() => { setSelected(record.id); setEditing(current.title); }}><Pencil size={16} /></button>
                                <button className="icon-button destructive" title={`Delete ${current.title}`} aria-label={`Delete ${current.title}`} disabled={locked}
                                  onClick={() => { if (client) void act(() => client.delete(record.id)); }}><Trash2 size={16} /></button>
                              </div>
                            </td>
                          </tr>
                        );
                      })}
                      {!records.length && <tr><td colSpan={4} className="empty">{view.ready ? "No tasks in this scope." : "No task data available yet."}</td></tr>}
                    </tbody>
                  </table>
                </div>
              </section>
              <aside className="panel review" aria-labelledby="queue-heading">
                <div className="panel-heading"><h2 id="queue-heading">Local changes</h2><code>{view.pending}</code></div>
                <div className="review-body">
                  <div className="queue-line"><span>Pending operations</span><strong data-testid="pending-count">{view.pending}</strong></div>
                  <div className="queue-line"><span>Needs review</span><strong>{view.conflicts.length}</strong></div>
                  {view.quarantined > 0 && <div className="queue-line"><span>Quarantined after access change</span><strong>{view.quarantined}</strong></div>}
                </div>
              </aside>
            </div>
            {view.conflicts.length > 0 && <section className="conflicts" aria-labelledby="conflicts">
              <h2 id="conflicts">Changes to review</h2>
              {view.conflicts.map((conflict) => <Review key={conflict.operationId} conflict={conflict} canWrite={view.canWrite}
                resolve={(resolution) => client && void act(() => client.resolve(conflict.operationId, conflict.server?.revision ?? null, resolution))} />)}
            </section>}
          </>
        )}
      </main>
    </>
  );
}

function Review({ conflict, canWrite, resolve }: { conflict: Conflict; canWrite: boolean; resolve: (resolution: Resolution) => void }) {
  const ours = conflict.intent.document;
  const theirs = conflict.server?.document;
  const fields = [...new Set([...Object.keys(ours ?? {}), ...Object.keys(theirs ?? {})])].sort();
  return <article className="panel conflict">
    <div className="panel-heading"><h3>{conflict.status === "rejected" ? "Write rejected" : "Concurrent change"}</h3><code>{conflict.code}</code></div>
    <div className="conflict-inner">
      <p className="scope"><code>{conflict.recordId}</code> · Server revision <code>{conflict.server?.revision ?? "—"}</code></p>
      <div className="table-scroll" role="region" aria-label="Conflict details" tabIndex={0}>
        <table>
          <thead><tr><th scope="col">Field</th><th scope="col">Local intent</th><th scope="col">Server record</th></tr></thead>
          <tbody>
            {(!ours || !theirs) && <tr><th scope="row">Record</th><td>{conflict.intent.kind === "delete" ? "Delete" : "Present"}</td><td>{theirs ? "Present" : "Missing or deleted"}</td></tr>}
            {fields.map((field) => <tr key={field}>
              <th scope="row">{field}{JSON.stringify(ours?.[field]) !== JSON.stringify(theirs?.[field]) && <span className="changed">Changed</span>}</th>
              <td>{JSON.stringify(ours?.[field]) ?? "—"}</td><td>{JSON.stringify(theirs?.[field]) ?? "—"}</td>
            </tr>)}
          </tbody>
        </table>
      </div>
      {conflict.intent.affectedEdits > 1 && <p>This choice resolves all {conflict.intent.affectedEdits} queued edits for this record.</p>}
      <div className="resolve-actions">
        <button className="secondary" onClick={() => resolve({ action: "keep_server" })}>Keep server</button>
        {ours && canWrite && <button className="primary" onClick={() => resolve(theirs ? { action: "apply", document: ours } : { action: "recreate", document: ours })}>
          {theirs ? "Apply local version" : "Create as new task"}
        </button>}
        {conflict.intent.kind === "delete" && theirs && canWrite && <button className="primary" onClick={() => resolve({ action: "delete" })}>Delete current task</button>}
      </div>
    </div>
  </article>;
}

createRoot(document.getElementById("root")!).render(<App />);
