import { afterEach, expect, it, vi } from "vitest";
import { Transport } from "../src/wire";

afterEach(() => vi.unstubAllGlobals());

it("retries unsupported gzip with identical operation IDs and JSON", async () => {
  const body = {
    operations: [{ operationId: "durable-operation", document: { text: "compressible ".repeat(600) } }],
  };
  const fetcher = vi.fn()
    .mockResolvedValueOnce(new Response(null, { status: 415 }))
    .mockResolvedValueOnce(Response.json({ results: [] }));
  vi.stubGlobal("fetch", fetcher);
  const client = new Transport(new URL("http://localhost/"), "fixture");
  await client.request("sync/push", undefined, body);

  const [, first] = fetcher.mock.calls[0];
  const [, second] = fetcher.mock.calls[1];
  expect(first.headers["Content-Encoding"]).toBe("gzip");
  expect(second.headers["Content-Encoding"]).toBeUndefined();
  const decoded = await new Response(first.body.stream().pipeThrough(new DecompressionStream("gzip"))).text();
  expect(decoded).toEqual(second.body);
  expect(JSON.parse(decoded)).toEqual(body);
});
