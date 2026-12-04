export type JSONValue = null | boolean | number | string | JSONValue[] | { [key: string]: JSONValue };
export type Document = { [key: string]: JSONValue };
export type Kind = "create" | "update" | "delete";

export interface RecordVersion {
  revision: string;
  document: Document | null;
}

export interface Intent {
  operationId: string;
  recordId: string;
  kind: Kind;
  document?: Document;
  baseRevision: string | null;
  predecessor?: string;
  status: "pending" | "in_flight" | "applied" | "conflicted" | "rejected";
  revision?: string;
  code?: string;
  observedRevision?: string | null;
}

export interface ScopeState {
  epoch?: string;
  canWrite: boolean;
  accessible: boolean;
  requiresAuthentication?: boolean;
  checkpoint?: string;
  records: Record<string, RecordVersion>;
  queue: Intent[];
  quarantined: Array<Pick<Intent, "operationId" | "recordId" | "kind">>;
  staging?: { id: string; next?: string; records: Record<string, RecordVersion> };
  fence: number;
  lease?: { owner: string; until: number };
}

export interface StorageAdapter {
  read(): Promise<ScopeState>;
  /** Run a synchronous, side-effect-free callback inside one durable write transaction. */
  mutate<T>(update: (state: ScopeState) => T): Promise<T>;
  close(): void;
}

function emptyScope(): ScopeState {
  return { accessible: false, canWrite: false, records: {}, queue: [], quarantined: [], fence: 0 };
}

export class IndexedDBAdapter implements StorageAdapter {
  #database: Promise<IDBDatabase>;

  constructor(namespace: string, factory: IDBFactory = indexedDB) {
    this.#database = new Promise((resolve, reject) => {
      const open = factory.open(`edgesync:${namespace}`, 1);
      open.onupgradeneeded = () => open.result.createObjectStore("scope");
      open.onsuccess = () => resolve(open.result);
      open.onerror = () => reject(open.error);
    });
  }

  async read(): Promise<ScopeState> {
    const database = await this.#database;
    return new Promise((resolve, reject) => {
      const transaction = database.transaction("scope", "readonly");
      const request = transaction.objectStore("scope").get("state");
      transaction.oncomplete = () => resolve((request.result as ScopeState | undefined) ?? emptyScope());
      transaction.onabort = () => reject(transaction.error);
    });
  }

  async mutate<T>(update: (state: ScopeState) => T): Promise<T> {
    const database = await this.#database;
    return new Promise((resolve, reject) => {
      const transaction = database.transaction("scope", "readwrite", { durability: "strict" });
      const store = transaction.objectStore("scope");
      const request = store.get("state");
      let result: T;
      let failure: unknown;
      transaction.oncomplete = () => resolve(result);
      transaction.onabort = () => reject(failure ?? transaction.error);
      request.onsuccess = () => {
        try {
          const state = (request.result as ScopeState | undefined) ?? emptyScope();
          result = update(state);
          store.put(state, "state");
        } catch (error) {
          failure = error;
          transaction.abort();
        }
      };
    });
  }

  close(): void {
    void this.#database.then((database) => database.close(), () => {});
  }
}
