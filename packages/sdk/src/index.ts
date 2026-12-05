export { IndexedDBAdapter } from "./storage.js";
export type { Document, JSONValue, StorageAdapter, ScopeState } from "./storage.js";
export { APIError, enroll, listScopes } from "./wire.js";
export type { DeviceSession, Scope } from "./wire.js";

import { IndexedDBAdapter, type Document, type Intent, type Kind, type RecordVersion, type ScopeState, type StorageAdapter } from "./storage.js";
import { retryDelay } from "./retry.js";
import { APIError, isUUID, serviceURL, Transport, type DeviceSession, type Receipt, type Scope, type WireOperation } from "./wire.js";

const leaseLifetime = 20000;
const pollInterval = 30000;
const maxDocument = 16 << 10;

type Status = "starting" | "syncing" | "current" | "offline" | "retrying" | "access_required" | "scope_unavailable" | "sync_error" | "storage_error" | "stopped";

export interface SyncRecord { id: string; revision: string | null; document: Document; pending: boolean }
export interface Conflict {
  operationId: string;
  recordId: string;
  code: string;
  status: "conflicted" | "rejected";
  intent: { kind: Kind; document?: Document; affectedEdits: number };
  server: RecordVersion | null;
}
export interface SyncView {
  status: Status;
  records: SyncRecord[];
  conflicts: Conflict[];
  pending: number;
  quarantined: number;
  ready: boolean;
  canWrite: boolean;
}

export interface ClientOptions {
  service: string;
  session: DeviceSession;
  scopeId: string;
  storage?: StorageAdapter;
}

export type Resolution =
  | { action: "keep_server" }
  | { action: "apply"; document: Document }
  | { action: "delete" }
  | { action: "recreate"; document: Document };

class LeaseLost extends Error {}

function isPermanentRequestError(error: APIError): boolean {
  return error.status >= 400 && error.status < 500 && ![403, 408, 409, 429].includes(error.status);
}

function pending(intent: Intent): boolean {
  return intent.status === "pending" || intent.status === "in_flight";
}

function flagged(intent: Intent): intent is Intent & { status: "conflicted" | "rejected" } {
  return intent.status === "conflicted" || intent.status === "rejected";
}

function viewOf(state: ScopeState, status: Status): SyncView {
  if (state.requiresAuthentication) status = "access_required";
  const visible = state.accessible && status !== "access_required";
  const records = new Map<string, SyncRecord>();
  const conflicts: Conflict[] = [];
  if (visible) {
    for (const [id, record] of Object.entries(state.records)) {
      if (record.document !== null) records.set(id, { id, revision: record.revision, document: record.document, pending: false });
    }
    const blocked = new Set<string>();
    for (const operation of state.queue) {
      if (blocked.has(operation.recordId)) continue;
      const current = state.records[operation.recordId];
      if (flagged(operation)) {
        const affected = state.queue.filter((item) => item.recordId === operation.recordId && item.status !== "applied");
        const latest = affected.at(-1) ?? operation;
        conflicts.push({
          operationId: operation.operationId,
          recordId: operation.recordId,
          code: operation.code ?? "unknown_conflict",
          status: operation.status,
          intent: { kind: latest.kind, document: latest.document, affectedEdits: affected.length },
          server: current ?? null,
        });
        blocked.add(operation.recordId);
        continue;
      }
      if (operation.kind === "delete") records.delete(operation.recordId);
      else if (operation.document) records.set(operation.recordId, {
        id: operation.recordId, revision: operation.revision ?? current?.revision ?? null, document: operation.document, pending: true,
      });
    }
  }
  return {
    status, records: Array.from(records.values()), conflicts,
    pending: state.queue.filter(pending).length, quarantined: state.quarantined.length,
    ready: visible && (state.checkpoint !== undefined || Object.keys(state.records).length > 0),
    canWrite: visible && state.canWrite && state.epoch !== undefined,
  };
}

function docCopy(document: Document): Document {
  if (!document || typeof document !== "object" || Array.isArray(document)) throw new Error("A JSON document is required");
  const encoded = JSON.stringify(document, (_key, value: unknown) => {
    if (typeof value === "number" && (!Number.isFinite(value) || Number.isInteger(value) && !Number.isSafeInteger(value))) {
      throw new Error("Unsupported numeric value");
    }
    if (["undefined", "function", "symbol", "bigint"].includes(typeof value)) throw new Error("A JSON document is required");
    return value;
  });
  if (new TextEncoder().encode(encoded).length > maxDocument) throw new Error("Document exceeds 16 KiB");
  return JSON.parse(encoded) as Document;
}

function assertWritable(state: ScopeState): void {
  if (!state.accessible || state.requiresAuthentication || !state.canWrite || !state.epoch) throw new Error("This scope is read-only or unavailable");
}

function clearRevokedScope(state: ScopeState): void {
  state.quarantined.push(...state.queue.filter((intent) => intent.status !== "applied").map(
    ({ operationId, recordId, kind }) => ({ operationId, recordId, kind })));
  state.records = {};
  state.queue = [];
  state.checkpoint = undefined;
  state.staging = undefined;
}

function applyGrant(state: ScopeState, scope?: Scope): void {
  if (!scope || state.epoch !== undefined && state.epoch !== scope.grantEpoch) clearRevokedScope(state);
  state.requiresAuthentication = false;
  state.epoch = scope?.grantEpoch;
  state.accessible = Boolean(scope);
  state.canWrite = scope?.canWrite ?? false;
}

function reconcileApplied(state: ScopeState): void {
  state.queue = state.queue.filter((operation) => {
    if (operation.status !== "applied" || operation.revision === undefined) return true;
    const current = state.records[operation.recordId];
    return !current || BigInt(current.revision) < BigInt(operation.revision);
  });
}

function applyReceipts(state: ScopeState, receipts: Receipt[]): void {
  for (const receipt of receipts) {
    const operation = state.queue.find((item) => item.operationId === receipt.operationId);
    if (!operation || operation.status !== "in_flight") throw new Error("Receipt does not match the durable queue");
    if (receipt.status === "applied") {
      operation.status = "applied";
      operation.revision = receipt.revision;
      for (const dependent of state.queue) {
        if (dependent.predecessor !== operation.operationId) continue;
        dependent.baseRevision = receipt.revision!;
        delete dependent.predecessor;
      }
    } else {
      operation.status = receipt.status === "conflict" ? "conflicted" : "rejected";
      operation.code = receipt.code;
      operation.observedRevision = receipt.observedRevision;
    }
  }
  reconcileApplied(state);
}

export class EdgeSyncClient {
  #scopeId: string;
  #scope?: Scope;
  #hinted = false;
  #storage: StorageAdapter;
  #transport: Transport;
  #owner = crypto.randomUUID();
  #channel: BroadcastChannel;
  #subscribers = new Set<(view: SyncView) => void>();
  #status: Status = "starting";
  #lifetime?: AbortController;
  #timer?: ReturnType<typeof setTimeout>;
  #socket?: WebSocket;
  #busy = false;
  #paused = false;
  #urgent = false;
  #attempts = 0;
  #retryAt = 0;
  #refreshNumber = 0;
  #lease?: number;

  constructor(options: ClientOptions) {
    const service = serviceURL(options.service);
    const { tenantId, deviceId, credential } = options.session;
    if (![tenantId, deviceId, options.scopeId].every(isUUID) || !credential) throw new Error("Invalid device or scope");
    const namespace = JSON.stringify([service.href, tenantId, deviceId, options.scopeId]);
    this.#scopeId = options.scopeId;
    this.#storage = options.storage ?? new IndexedDBAdapter(namespace);
    this.#transport = new Transport(service, credential);
    this.#channel = new BroadcastChannel(`edgesync:${namespace}`);
    this.#channel.onmessage = (event) => {
      void this.#publish();
      if (event.data === "edit") this.#schedule(30);
    };
  }

  subscribe(listener: (view: SyncView) => void): () => void {
    this.#subscribers.add(listener);
    void this.#publish();
    return () => this.#subscribers.delete(listener);
  }

  async read(): Promise<SyncView> {
    return viewOf(await this.#storage.read(), this.#status);
  }

  async start(): Promise<void> {
    if (this.#lifetime) return;
    this.#lifetime = new AbortController();
    this.#scope = undefined;
    this.#hinted = false;
    this.#retryAt = 0;
    this.#attempts = 0;
    this.#paused = false;
    this.#status = navigator.onLine ? "starting" : "offline";
    globalThis.addEventListener("online", this.#online);
    globalThis.addEventListener("offline", this.#offline);
    await this.#publish();
    this.#schedule();
  }

  async stop(): Promise<void> {
    this.#lifetime?.abort();
    this.#lifetime = undefined;
    clearTimeout(this.#timer);
    this.#socket?.close();
    this.#socket = undefined;
    globalThis.removeEventListener("online", this.#online);
    globalThis.removeEventListener("offline", this.#offline);
    const fence = this.#lease;
    if (fence !== undefined) await this.#release(fence);
    this.#status = "stopped";
    await this.#publish();
  }

  async close(): Promise<void> {
    try { await this.stop(); }
    finally {
      this.#channel.close();
      this.#storage.close();
    }
  }

  retry(): void {
    this.#paused = false;
    this.#schedule();
  }

  async create(document: Document): Promise<string> {
    const id = crypto.randomUUID();
    await this.#edit(id, "create", docCopy(document));
    return id;
  }

  async update(id: string, document: Document): Promise<void> {
    await this.#edit(id, "update", docCopy(document));
  }

  async delete(id: string): Promise<void> {
    await this.#edit(id, "delete");
  }

  async resolve(operationId: string, reviewedRevision: string | null, resolution: Resolution): Promise<void> {
    const document = "document" in resolution ? docCopy(resolution.document) : undefined;
    if (this.#status === "access_required") throw new Error("Device access is required");
    await this.#storage.mutate((state) => {
      const intent = state.queue.find((item) => item.operationId === operationId && flagged(item));
      if (!state.accessible || state.requiresAuthentication || !intent) throw new Error("The conflict is no longer available");
      const current = state.records[intent.recordId];
      if ((current?.revision ?? null) !== reviewedRevision) throw new Error("The server version changed. Review the latest details.");
      if (resolution.action !== "keep_server") {
        assertWritable(state);
        const recreate = resolution.action === "recreate";
        if (recreate ? current?.document : !current?.document) throw new Error("The selected action does not match the current record");
        state.queue.push({
          operationId: crypto.randomUUID(),
          recordId: recreate ? crypto.randomUUID() : intent.recordId,
          kind: recreate ? "create" : resolution.action === "delete" ? "delete" : "update",
          baseRevision: recreate ? null : current!.revision,
          status: "pending",
          document,
        });
        const replacement = state.queue.at(-1)!;
        state.queue = state.queue.filter((item) => item === replacement || item.recordId !== intent.recordId || item.status === "applied");
      } else {
        state.queue = state.queue.filter((item) => item.recordId !== intent.recordId || item.status === "applied");
      }
    });
    await this.#changed("edit");
    this.#schedule();
  }

  #online = (): void => {
    this.#scope = undefined;
    this.#hinted = false;
    this.#retryAt = 0;
    this.#attempts = 0;
    this.#schedule();
  };

  #offline = (): void => {
    this.#socket?.close();
    this.#socket = undefined;
    if (!this.#paused) this.#status = "offline";
    void this.#publish();
  };

  async #edit(recordId: string, kind: Kind, document?: Document): Promise<void> {
    if (!isUUID(recordId)) throw new Error("Invalid record ID");
    if (this.#status === "access_required") throw new Error("Device access is required");
    await this.#storage.mutate((state) => {
      assertWritable(state);
      const record = state.records[recordId];
      const previous = state.queue.findLast((item) => item.recordId === recordId);
      if (state.queue.some((item) => item.recordId === recordId && flagged(item))) {
        throw new Error("Resolve this record’s conflict before editing");
      }
      const live = previous ? previous.kind !== "delete" : Boolean(record?.document);
      if (kind !== "create" && !live) throw new Error("Record is no longer available");
      state.queue.push({
        operationId: crypto.randomUUID(), recordId, kind, document,
        baseRevision: kind === "create" ? null : previous?.revision ?? record?.revision ?? null,
        predecessor: previous && pending(previous) ? previous.operationId : undefined,
        status: "pending",
      });
    });
    await this.#changed("edit");
    this.#schedule();
  }

  async #publish(): Promise<void> {
    const number = ++this.#refreshNumber;
    let view: SyncView;
    try { view = await this.read(); }
    catch {
      view = { status: "storage_error", ready: false, canWrite: false, records: [], conflicts: [], pending: 0, quarantined: 0 };
    }
    if (number !== this.#refreshNumber) return;
    for (const subscriber of this.#subscribers) {
      try { subscriber(view); } catch { /* An observer cannot interrupt a durable write. */ }
    }
  }

  async #changed(event = "state"): Promise<void> {
    this.#channel.postMessage(event);
    await this.#publish();
  }

  #schedule(delay = 0): void {
    if (!this.#lifetime || this.#paused) return;
    if (this.#busy) {
      this.#urgent = true;
      return;
    }
    clearTimeout(this.#timer);
    this.#timer = setTimeout(() => void this.#sync(), Math.min(2147483647, Math.max(delay, this.#retryAt - Date.now())));
  }

  async #acquire(): Promise<number | undefined> {
    return this.#storage.mutate((state) => {
      const now = Date.now();
      if (state.lease && state.lease.owner !== this.#owner && state.lease.until > now) return undefined;
      state.lease = { owner: this.#owner, until: now + leaseLifetime };
      return ++state.fence;
    });
  }

  #release(fence: number): Promise<void> {
    return this.#storage.mutate((state) => {
      if (state.lease?.owner === this.#owner && state.fence === fence) delete state.lease;
    });
  }

  #fenced<T>(fence: number, signal: AbortSignal, update: (state: ScopeState) => T): Promise<T> {
    return this.#storage.mutate((state) => {
      if (signal.aborted || state.lease?.owner !== this.#owner || state.fence !== fence || state.lease.until <= Date.now()) {
        throw new LeaseLost();
      }
      state.lease.until = Date.now() + leaseLifetime;
      return update(state);
    });
  }

  async #sync(): Promise<void> {
    const signal = this.#lifetime?.signal;
    if (!signal || this.#busy) return;
    if (!navigator.onLine) {
      this.#status = "offline";
      await this.#publish();
      return;
    }
    this.#busy = true;
    let delay = pollInterval;
    let fence: number | undefined;
    try {
      fence = await this.#acquire();
      if (signal.aborted) return;
      if (fence === undefined) {
        delay = 3000;
        return;
      }
      this.#lease = fence;
      if (this.#status !== "current") this.#status = "syncing";
      await this.#publish();
      const cached = this.#hinted ? this.#scope : undefined;
      this.#hinted = false;
      const state = cached ? await this.#storage.read() : undefined;
      const reusable = cached && state?.accessible && !state.requiresAuthentication &&
        state.epoch === cached.grantEpoch && state.canWrite === cached.canWrite;
      const scope = reusable ? cached : (await this.#transport.scopes(signal)).find((item) => item.scopeId === this.#scopeId);
      if (!reusable) {
        this.#scope = scope;
        await this.#fenced(fence, signal, (state) => applyGrant(state, scope));
      }
      if (!scope) {
        this.#attempts = 0;
        this.#retryAt = 0;
        this.#status = "scope_unavailable";
        await this.#changed();
        return;
      }
      const more = await this.#cycle(fence, signal, scope);
      this.#attempts = 0;
      this.#status = navigator.onLine ? "current" : "offline";
      this.#retryAt = 0;
      await this.#changed();
      if (more) delay = 0;
      else await this.#openSocket(signal);
    } catch (error) {
      this.#scope = undefined;
      this.#hinted = false;
      if (signal.aborted) return;
      if (error instanceof LeaseLost) {
        delay = 100;
      } else if (error instanceof APIError && error.status === 401) {
        this.#status = "access_required";
        if (fence !== undefined) {
          await this.#fenced(fence, signal, (state) => { state.requiresAuthentication = true; }).catch(() => {});
          this.#channel.postMessage("state");
        }
        delay = pollInterval;
      } else {
        const retryAfter = error instanceof APIError ? error.retryAfter : 0;
        const ceiling = Math.min(60000, 500 * 2 ** Math.min(this.#attempts++, 7));
        delay = Math.max(Math.random() * ceiling, retryAfter);
        this.#retryAt = Date.now() + delay;
        this.#status = !navigator.onLine || error instanceof TypeError ? "offline" :
          error instanceof DOMException && (error.name === "QuotaExceededError" || error.name === "UnknownError") ? "storage_error" : "retrying";
      }
      await this.#publish();
    } finally {
      if (fence !== undefined) await this.#release(fence).catch(() => {});
      if (this.#lease === fence) this.#lease = undefined;
      this.#busy = false;
      const urgent = this.#urgent;
      this.#urgent = false;
      this.#schedule(signal.aborted || urgent ? 0 : delay);
    }
  }

  async #cycle(fence: number, signal: AbortSignal, scope: Scope): Promise<boolean> {
    let checkpoint = (await this.#storage.read()).checkpoint;
    if (!checkpoint) {
      checkpoint = await this.#snapshot(fence, signal, scope);
      if (!checkpoint) return true;
    }
    const operations = await this.#fenced(fence, signal, (state) => {
      const batch: WireOperation[] = [];
      if (!scope.canWrite) return batch;
      const seen = new Set<string>();
      for (const intent of state.queue) {
        if (!pending(intent) || intent.predecessor || seen.has(intent.recordId)) continue;
        const { operationId, recordId, kind, baseRevision, document } = intent;
        batch.push({ operationId, recordId, kind, baseRevision, document });
        seen.add(recordId);
        intent.status = "in_flight";
        if (batch.length === 50) break;
      }
      return batch;
    });
    if (operations.length) {
      const results = await this.#transport.push(scope.scopeId, scope.grantEpoch, operations, signal);
      await this.#fenced(fence, signal, (state) => applyReceipts(state, results));
    }

    for (let page = 0; page < 16; page++) {
      await this.#fenced(fence, signal, () => {});
      let response;
      try {
        response = await this.#transport.pull(scope.scopeId, scope.grantEpoch, checkpoint, signal);
      } catch (error) {
        if (!(error instanceof APIError && error.code === "snapshot_required")) throw error;
        await this.#fenced(fence, signal, (state) => { delete state.checkpoint; delete state.staging; });
        return true;
      }
      await this.#fenced(fence, signal, (state) => {
        for (const item of response.changes) {
          const current = state.records[item.recordId];
          if (!current || BigInt(item.revision) > BigInt(current.revision)) {
            state.records[item.recordId] = { revision: item.revision, document: item.kind === "delete" ? null : item.document };
          }
        }
        state.checkpoint = response.checkpoint;
        reconcileApplied(state);
      });
      checkpoint = response.checkpoint;
      if (!response.hasMore) return operations.length > 0 && (await this.#storage.read()).queue.some((item) => pending(item) && !item.predecessor);
    }
    return true;
  }

  async #snapshot(fence: number, signal: AbortSignal, scope: Scope): Promise<string | undefined> {
    let staged = (await this.#storage.read()).staging;
    if (!staged) {
      await this.#fenced(fence, signal, () => {});
      const id = await this.#transport.beginSnapshot(scope.scopeId, scope.grantEpoch, signal);
      staged = { id, records: {} };
      await this.#fenced(fence, signal, (state) => { state.staging = staged; });
    }
    const id = staged.id;
    let next = staged.next;
    for (let page = 0; page < 16; page++) {
      await this.#fenced(fence, signal, () => {});
      let response;
      try { response = await this.#transport.snapshotPage(id, next, signal); }
      catch (error) {
        if (!(error instanceof APIError && error.code === "snapshot_expired")) throw error;
        await this.#fenced(fence, signal, (state) => { delete state.staging; });
        return undefined;
      }
      await this.#fenced(fence, signal, (state) => {
        if (state.staging?.id !== id || state.staging.next !== next) throw new LeaseLost();
        for (const item of response.items) {
          state.staging.records[item.recordId] = { revision: item.revision, document: item.document };
        }
        if (response.checkpoint) {
          state.records = state.staging.records;
          state.checkpoint = response.checkpoint;
          // The snapshot starts after all durable applied receipts and while no push is active.
          state.queue = state.queue.filter((item) => item.status !== "applied");
          delete state.staging;
        } else {
          state.staging.next = response.nextPageToken;
        }
      });
      if (response.checkpoint) return response.checkpoint;
      next = response.nextPageToken;
    }
    return undefined;
  }

  async #openSocket(signal: AbortSignal): Promise<void> {
    if (this.#socket || signal.aborted) return;
    try {
      const { ticket } = await this.#transport.request<{ ticket: string }>("sync/notification-tickets", signal, {});
      if (signal.aborted || typeof ticket !== "string" || ticket.length > 256) return;
      const url = new URL("v1/sync/notifications", this.#transport.base);
      url.protocol = url.protocol === "https:" ? "wss:" : "ws:";
      url.searchParams.set("ticket", ticket);
      const socket = new WebSocket(url);
      this.#socket = socket;
      socket.onmessage = ({ data }) => {
        try {
          const event = JSON.parse(String(data)) as { type?: string };
          if (event.type === "access_refresh") {
            this.#scope = undefined;
            this.#hinted = false;
            this.#schedule(25);
          } else if (event.type === "change") {
            this.#hinted = true;
            this.#schedule(25);
          }
        } catch { /* Notifications are advisory. */ }
      };
      socket.onclose = () => { if (this.#socket === socket) this.#socket = undefined; };
    } catch { /* Polling remains available. */ }
  }
}
