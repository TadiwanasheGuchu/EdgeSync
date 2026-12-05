import type { Document, Kind, RecordVersion } from "./storage.js";

export interface DeviceSession {
  tenantId: string;
  deviceId: string;
  credential: string;
}

export interface Scope {
  scopeId: string;
  grantEpoch: string;
  collection: string;
  partition: string;
  canWrite: boolean;
}

export interface WireOperation {
  operationId: string;
  recordId: string;
  kind: Kind;
  baseRevision: string | null;
  document?: Document;
}

export interface Receipt {
  operationId: string;
  status: "applied" | "conflict" | "rejected";
  revision?: string;
  sequence?: string;
  code?: string;
  observedRevision?: string | null;
}

export interface Change extends RecordVersion {
  recordId: string;
  sequence: string;
  kind: "upsert" | "delete";
}

export class APIError extends Error {
  constructor(readonly status: number, readonly code: string, readonly retryAfter: number) {
    super(code);
  }
}

const uuidPattern = /^[0-9a-f]{8}-(?:[0-9a-f]{4}-){3}[0-9a-f]{12}$/i;

export function isUUID(value: unknown): value is string {
  return typeof value === "string" && uuidPattern.test(value);
}

export function isVersion(value: unknown): value is string {
  return typeof value === "string" && /^[1-9]\d{0,18}$/.test(value) && BigInt(value) <= 9223372036854775807n;
}

function isDocument(value: unknown): value is Document {
  return value !== null && typeof value === "object" && !Array.isArray(value);
}

function isCursor(value: unknown): value is string {
  return typeof value === "string" && value.length > 0 && value.length <= 2048;
}

function ensure(condition: unknown): asserts condition {
  if (!condition) throw new Error("Invalid server response");
}

export class Transport {
  constructor(readonly base: URL, private readonly credential?: string) {}

  async request<T>(path: string, signal?: AbortSignal, body?: unknown): Promise<T> {
    const json = body === undefined ? undefined : JSON.stringify(body);
    let compressed: Blob | undefined;
    if (path === "sync/push" && json && json.length >= 4096 && typeof CompressionStream === "function") {
      const source = new Blob([json], { type: "application/json" });
      const candidate = await new Response(source.stream().pipeThrough(new CompressionStream("gzip"))).blob();
      if (candidate.size < source.size) compressed = candidate;
    }
    const send = (gzip?: Blob) => {
      const timeout = AbortSignal.timeout(10000);
      return fetch(new URL(`v1/${path}`, this.base), {
        method: json === undefined ? "GET" : "POST",
        body: gzip ?? json,
        headers: {
          ...(this.credential ? { Authorization: `Bearer ${this.credential}` } : {}),
          ...(json === undefined ? {} : { "Content-Type": "application/json" }),
          ...(gzip ? { "Content-Encoding": "gzip" } : {}),
        },
        cache: "no-store",
        signal: signal ? AbortSignal.any([signal, timeout]) : timeout,
      });
    };
    let response = await send(compressed);
    // Older servers reject the encoding before processing any operations.
    if (compressed && response.status === 415) {
      await response.body?.cancel();
      response = await send();
    }
    if (!response.ok) {
      const payload: { code?: string } | null = await response.json().catch(() => null);
      const header = response.headers.get("Retry-After");
      const seconds = Number(header);
      const milliseconds = header === null ? 0 : Number.isFinite(seconds) ? seconds * 1000 : Date.parse(header) - Date.now();
      throw new APIError(response.status, payload?.code ?? "request_failed", Math.max(0, milliseconds || 0));
    }
    return (await response.json()) as T;
  }

  async scopes(signal?: AbortSignal): Promise<Scope[]> {
    const { scopes } = await this.request<{ scopes: Scope[] }>("sync/scopes", signal);
    ensure(Array.isArray(scopes) && scopes.every((scope) =>
      scope && isUUID(scope.scopeId) && isVersion(scope.grantEpoch) && typeof scope.canWrite === "boolean" &&
      typeof scope.collection === "string" && typeof scope.partition === "string"));
    return scopes;
  }

  async push(scopeId: string, grantEpoch: string, operations: WireOperation[], signal: AbortSignal): Promise<Receipt[]> {
    const { results } = await this.request<{ results: Receipt[] }>("sync/push", signal, { scopeId, grantEpoch, operations });
    ensure(Array.isArray(results) && results.length === operations.length && results.every((item, index) =>
      item?.operationId === operations[index].operationId &&
      (item.status === "applied" && isVersion(item.revision) && isVersion(item.sequence) ||
       item.status === "conflict" && typeof item.code === "string" && (item.observedRevision === null || isVersion(item.observedRevision)) ||
       item.status === "rejected" && typeof item.code === "string")));
    return results;
  }

  async pull(scopeId: string, grantEpoch: string, checkpoint: string, signal: AbortSignal) {
    const result = await this.request<{ changes: Change[]; checkpoint: string; hasMore: boolean }>(
      "sync/pull", signal, { scopeId, grantEpoch, checkpoint, limit: 50 });
    ensure(isCursor(result.checkpoint) && typeof result.hasMore === "boolean" && Array.isArray(result.changes) &&
      result.changes.length <= 50 && (!result.hasMore || result.changes.length > 0 && result.checkpoint !== checkpoint));
    let sequence = 0n;
    for (const item of result.changes) {
      ensure(item && isUUID(item.recordId) && isVersion(item.sequence) && BigInt(item.sequence) > sequence &&
        isVersion(item.revision) && (item.kind === "delete" || item.kind === "upsert" && isDocument(item.document)));
      sequence = BigInt(item.sequence);
    }
    return result;
  }

  async beginSnapshot(scopeId: string, grantEpoch: string, signal: AbortSignal): Promise<string> {
    const result = await this.request<{ snapshotId: string }>("sync/snapshots", signal, { scopeId, grantEpoch });
    ensure(isUUID(result.snapshotId));
    return result.snapshotId;
  }

  async snapshotPage(id: string, next: string | undefined, signal: AbortSignal) {
    const query = next ? `?pageToken=${encodeURIComponent(next)}` : "";
    const result = await this.request<{ items: (RecordVersion & { recordId: string })[]; nextPageToken?: string; checkpoint?: string }>(
      `sync/snapshots/${id}${query}`, signal);
    ensure(Array.isArray(result.items) && result.items.length <= 50 && result.items.every((item) =>
      item && isUUID(item.recordId) && isVersion(item.revision) && isDocument(item.document)));
    ensure(result.checkpoint === undefined
      ? isCursor(result.nextPageToken) && result.nextPageToken !== next && result.items.length > 0
      : isCursor(result.checkpoint) && result.nextPageToken === undefined);
    return result;
  }
}

export function serviceURL(value: string): URL {
  const base = new URL(value);
  if ((base.protocol !== "http:" && base.protocol !== "https:") || base.username || base.password || base.search || base.hash) {
    throw new Error("Invalid service URL");
  }
  base.pathname = base.pathname.replace(/\/?$/, "/");
  return base;
}

export async function enroll(service: string, token: string): Promise<DeviceSession> {
  const session = await new Transport(serviceURL(service)).request<DeviceSession>("devices/enroll", undefined, { token });
  ensure(isUUID(session.tenantId) && isUUID(session.deviceId) && typeof session.credential === "string" && session.credential.length > 0);
  return session;
}

export async function listScopes(service: string, session: DeviceSession): Promise<Scope[]> {
  return new Transport(serviceURL(service), session.credential).scopes();
}
