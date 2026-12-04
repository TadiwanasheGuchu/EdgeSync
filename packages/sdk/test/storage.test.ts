import { IDBFactory } from "fake-indexeddb";
import { describe, expect, it } from "vitest";
import { IndexedDBAdapter } from "../src/storage";
import { retryDelay } from "../src/retry";

describe("IndexedDB storage", () => {
  it("persists a frozen operation and cursor across adapter restarts", async () => {
    const factory = new IDBFactory();
    const adapter = new IndexedDBAdapter("one-device", factory);
    await adapter.mutate((state) => {
      state.accessible = true;
      state.canWrite = true;
      state.epoch = "1";
      state.checkpoint = "checkpoint-1";
      state.queue.push({
        operationId: "op-1", recordId: "record-1", kind: "create", document: { title: "Offline" },
        status: "in_flight", baseRevision: null,
      });
    });
    adapter.close();
    const restarted = new IndexedDBAdapter("one-device", factory);
    const secondDevice = new IndexedDBAdapter("another-device", factory);
    expect(await restarted.read()).toMatchObject({
      checkpoint: "checkpoint-1",
      queue: [{ operationId: "op-1", status: "in_flight", document: { title: "Offline" } }],
    });
    expect((await secondDevice.read()).queue).toHaveLength(0);
    restarted.close();
    secondDevice.close();
  });

  it("aborts record and checkpoint writes together", async () => {
    const adapter = new IndexedDBAdapter("interrupted-pull", new IDBFactory());
    await adapter.mutate((state) => { state.checkpoint = "before"; });
    await expect(adapter.mutate((state) => {
      state.records.record = { revision: "2", document: { title: "Never committed" } };
      state.checkpoint = "after";
      throw new Error("interrupted transaction");
    })).rejects.toThrow("interrupted transaction");
    expect(await adapter.read()).toMatchObject({ checkpoint: "before", records: {} });
    adapter.close();
  });

  it("serialises competing tabs before either commits lease metadata", async () => {
    const factory = new IDBFactory();
    const tabs = ["tab-a", "tab-b"].map(() => new IndexedDBAdapter("one-scope", factory));
    const acquired = await Promise.all(tabs.map((tab, index) => tab.mutate((state) => {
      if (state.lease) return false;
      state.lease = { owner: `tab-${index}`, until: 1000 };
      state.fence++;
      return true;
    })));
    expect(acquired.filter(Boolean)).toHaveLength(1);
    expect((await tabs[1].read()).fence).toBe(1);
    tabs.forEach((tab) => tab.close());
  });
});

describe("retry delay", () => {
  it("grows exponentially with full jitter and a 60 second ceiling", () => {
    expect(retryDelay(0, 0, 0.5)).toBe(250);
    expect(retryDelay(3, 0, 0.5)).toBe(2000);
    expect(retryDelay(30, 0, 0.5)).toBe(30000);
  });
  it("honours a server retry delay", () => {
    expect(retryDelay(0, 120000, 0.99)).toBe(120000);
  });
});
