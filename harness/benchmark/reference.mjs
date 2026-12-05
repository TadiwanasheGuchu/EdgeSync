import { readFile } from "node:fs/promises";
import { availableParallelism, totalmem } from "node:os";
import { chromium } from "playwright";
import { cleanFixture, fixture, sql } from "../../apps/demo/test/fixture.ts";

const smoke = process.argv.includes("--smoke");
const origin = new URL(process.env.EDGESYNC_BENCH_ORIGIN ?? "http://127.0.0.1:3000");
if (!["127.0.0.1", "localhost", "::1", "[::1]"].includes(origin.hostname) || origin.pathname !== "/") {
  throw new Error("Use the local development demo origin and its Compose database");
}
const workload = smoke
  ? { tenants: 2, records: 24, warmup: 3, duration: 10, trials: 2 }
  : { tenants: 10, records: 1000, warmup: 60, duration: 600, trials: 30 };
const pause = (seconds) => new Promise((resolve) => setTimeout(resolve, seconds * 1000));
const fixtures = [];
const assetFiles = new Map(await Promise.all(["index", "storage", "wire", "retry"].map(async (name) => [
  name + ".js", await readFile(new URL(`../../packages/sdk/dist/${name}.js`, import.meta.url), "utf8"),
])));
const browser = await chromium.launch({
  executablePath: process.env.PLAYWRIGHT_CHROMIUM_EXECUTABLE,
  args: [
    "--disable-background-timer-throttling",
    "--disable-renderer-backgrounding",
    "--disable-backgrounding-occluded-windows",
    // Chromium can require an interactive local-network grant for loopback WebSockets.
    "--disable-features=LocalNetworkAccessChecks,LocalNetworkAccessChecksWebSockets",
  ],
});

function p95(samples) {
  if (!samples.length) return null;
  const sorted = [...samples].sort((a, b) => a - b);
  return Math.round(sorted[Math.ceil(sorted.length * 0.95) - 1] * 10) / 10;
}

async function connect(token, scope, expected, observeTraffic = false) {
  const context = await browser.newContext();
  await context.route(`${origin.origin}/_edgesync_bench/**`, async (route) => {
    const name = new URL(route.request().url()).pathname.split("/").at(-1);
    if (name === "index.html") {
      await route.fulfill({ contentType: "text/html", body: "<!doctype html><title>EdgeSync reference workload</title>" });
    } else {
      await route.fulfill({ contentType: "text/javascript", body: assetFiles.get(name) ?? "" });
    }
  });
  const page = await context.newPage();
  let activeSocket;
  let socketReady = false;
  let upgradeStatus = null;
  let ticketStatus = null;
  let socketAttempts = 0;
  page.on("response", (response) => {
    if (new URL(response.url()).pathname === "/v1/sync/notification-tickets") ticketStatus = response.status();
  });
  const session = observeTraffic ? await context.newCDPSession(page) : undefined;
  let traffic;
  if (session) {
    await session.send("Network.enable");
    session.on("Network.webSocketHandshakeResponseReceived", ({ response }) => { upgradeStatus = response.status; });
    traffic = monitorTraffic(page, session);
  }
  page.on("websocket", (socket) => {
    if (!new URL(socket.url()).pathname.endsWith("/sync/notifications")) return;
    socketAttempts++;
    activeSocket = socket;
    socketReady = false;
    socket.on("framereceived", () => { if (activeSocket === socket) socketReady = true; });
    socket.on("close", () => { if (activeSocket === socket) socketReady = false; });
  });
  await page.goto(new URL("/_edgesync_bench/index.html", origin).href);
  await page.evaluate(async ({ token, scope }) => {
    const { EdgeSyncClient, enroll } = await import("/_edgesync_bench/index.js");
    const session = await enroll(location.origin, token);
    window.edgeClient = new EdgeSyncClient({ service: location.origin, session, scopeId: scope });
    window.edgeClient.subscribe((view) => { window.edgeView = view; });
    await window.edgeClient.start();
  }, { token, scope });
  await page.waitForFunction((count) => window.edgeView?.records.length === count && window.edgeView.status === "current", expected,
    { timeout: 120000 });
  return { page, context, session, traffic, hasSocket: () => socketReady, socketDiagnostics: () => ({ ticketStatus, socketAttempts, upgradeStatus }) };
}

function seed() {
  const value = fixture(workload.records);
  fixtures.push(value);
  return value;
}

async function pair(data) {
  return Promise.all(data.tokens.map((token) => connect(token, data.scope, workload.records)));
}

async function drive(active) {
  await Promise.all(active.map(({ page }) => page.evaluate(() => {
    let index = 0;
    let writing = false;
    window.loadErrors = 0;
    const records = window.edgeView.records.map((record) => record.id);
    window.loadInterval = setInterval(async () => {
      if (writing) return;
      writing = true;
      try {
        const id = records[index++ % records.length];
        const record = window.edgeView.records.find((item) => item.id === id);
        await window.edgeClient.update(id, { ...record.document, done: !record.document.done });
      } catch {
        window.loadErrors++;
      } finally {
        writing = false;
      }
    }, 450);
  })));
}

function countAccepted(tenant, from, to) {
  const result = sql(`BEGIN; SET LOCAL edgesync.tenant_id='${tenant}';
    SELECT count(*) FROM edgesync.audit_events WHERE tenant_id='${tenant}'
    AND outcome='applied' AND action='sync.update' AND recorded_at >= '${from}' AND recorded_at < '${to}'; ROLLBACK;`);
  return Number(result);
}

async function referenceLoad() {
  const pairs = [];
  for (let index = 0; index < workload.tenants; index++) {
    const data = seed();
    pairs.push({ data, clients: await pair(data) });
  }
  const clients = pairs.flatMap(({ clients }) => clients);
  const writers = pairs.map(({ clients }) => clients[0]);
  const durations = { push: [], pull: [] };
  const failures = [];
  let measuring = false;
  let missingTiming = 0;
  for (const { page } of clients) {
    page.on("response", (response) => {
      const name = new URL(response.url()).pathname.split("/").at(-1);
      if (!measuring || (name !== "push" && name !== "pull")) return;
      if (!response.ok()) { failures.push(response.status()); return; }
      const match = response.headers()["server-timing"]?.match(/edgesync;dur=([\d.]+)/);
      if (!match) { missingTiming++; return; }
      durations[name].push(Number(match[1]));
    });
  }
  await drive(writers);
  await pause(workload.warmup);
  const started = new Date();
  measuring = true;
  await pause(workload.duration);
  measuring = false;
  const ended = new Date();
  await Promise.all(writers.map(({ page }) => page.evaluate(() => clearInterval(window.loadInterval))));
  const writeErrors = (await Promise.all(writers.map(({ page }) => page.evaluate(() => window.loadErrors)))).reduce((sum, n) => sum + n, 0);
  await Promise.all(clients.map(({ context }) => context.close()));
  const accepted = pairs.reduce((sum, { data }) => sum + countAccepted(data.tenant, started.toISOString(), ended.toISOString()), 0);
  return {
    samples: { push: durations.push.length, pull: durations.pull.length },
    p95PushMs: p95(durations.push), p95PullMs: p95(durations.pull), missingTiming,
    accepted, acceptedPerSecond: accepted / ((ended - started) / 1000), writeErrors, failedHTTP: failures.length,
  };
}

function monitorTraffic(page, session) {
  let total = 0;
  const byEndpoint = new Map();
  function add(endpoint, bytes) {
    total += bytes;
    byEndpoint.set(endpoint, (byEndpoint.get(endpoint) ?? 0) + bytes);
  }
  let missing = 0;
  let reading = false;
  const operations = [];
  page.on("requestfinished", (request) => {
    if (!reading || !new URL(request.url()).pathname.startsWith("/v1/")) return;
    operations.push(request.sizes().then((sizes) => {
      add(new URL(request.url()).pathname, sizes.requestHeadersSize + sizes.requestBodySize + sizes.responseHeadersSize + sizes.responseBodySize);
    }, () => { missing++; }));
  });
  const socketTargets = new Map();
  const headerBytes = (headers) => Object.entries(headers).reduce((size, [key, value]) =>
    size + Buffer.byteLength(key) + Buffer.byteLength(String(value)) + 4, 2);
  session.on("Network.webSocketCreated", ({ requestId, url }) => {
    const path = new URL(url);
    if (path.pathname === "/v1/sync/notifications") socketTargets.set(requestId, path.pathname + path.search);
  });
  session.on("Network.webSocketWillSendHandshakeRequest", ({ requestId, request }) => {
    if (reading && socketTargets.has(requestId)) add("websocket", headerBytes(request.headers) + Buffer.byteLength(`GET ${socketTargets.get(requestId)} HTTP/1.1\r\n`));
  });
  session.on("Network.webSocketHandshakeResponseReceived", ({ requestId, response }) => {
    if (reading && socketTargets.has(requestId)) {
      add("websocket", response.headersText ? Buffer.byteLength(response.headersText) : headerBytes(response.headers) + 34);
    }
  });
  session.on("Network.webSocketClosed", ({ requestId }) => socketTargets.delete(requestId));
  page.on("websocket", (socket) => {
    const frame = ({ payload }) => { if (reading) add("websocket", Buffer.byteLength(payload)); };
    socket.on("framereceived", frame);
    socket.on("framesent", frame);
  });
  return {
    start() { total = 0; byEndpoint.clear(); missing = 0; operations.length = 0; reading = true; },
    async finish() { reading = false; await Promise.all(operations); return { total, missing, byEndpoint: Object.fromEntries(byEndpoint) }; },
  };
}

async function shapedTrials() {
  const data = seed();
  // Attach listeners before navigation so the initial socket is observed.
  const clients = [];
  for (const token of data.tokens) {
    clients.push(await connect(token, data.scope, workload.records, true));
  }
  return runShaped(clients);
}

async function runShaped(clients) {
  const [writer, peer] = clients;
  const sessions = clients.map(({ session }) => session);
  const stats = clients.map(({ traffic }) => traffic);
  for (let count = 0; !clients.every(({ hasSocket }) => hasSocket()); count++) {
    if (count >= 60) {
      throw new Error(`Advisory sockets inactive; upgrade status: ${JSON.stringify(clients.map(({ socketDiagnostics }) => socketDiagnostics()))}`);
    }
    await pause(0.5);
  }
  const network = { latency: 250, downloadThroughput: 32000, uploadThroughput: 16000 };
  await Promise.all(sessions.map((session) => session.send("Network.emulateNetworkConditions", { ...network, offline: false })));
  const records = await writer.page.evaluate(() => window.edgeView.records.slice(0, 10).map(({ id }) => id));
  const sampleMs = [];
  const sampleBytes = [];
  const exchanges = [];
  let missingSizes = 0;
  for (let trial = 0; trial < workload.trials; trial++) {
    await sessions[0].send("Network.emulateNetworkConditions", { ...network, offline: true });
    await writer.page.waitForFunction(() => window.edgeView.status === "offline");
    await writer.page.evaluate(async ({ records, trial }) => {
      for (const id of records) {
        const record = window.edgeView.records.find((item) => item.id === id);
        await window.edgeClient.update(id, { ...record.document, run: trial });
      }
    }, { records, trial });
    stats.forEach((item) => item.start());
    const started = performance.now();
    await sessions[0].send("Network.emulateNetworkConditions", { ...network, offline: false });
    await peer.page.waitForFunction(({ records, trial }) =>
      records.every((id) => window.edgeView.records.find((item) => item.id === id)?.document.run === trial),
    { records, trial }, { timeout: 60000 });
    sampleMs.push(performance.now() - started);
    await writer.page.waitForFunction(({ records, trial }) =>
      window.edgeView.pending === 0 && records.every((id) => {
        const record = window.edgeView.records.find((item) => item.id === id);
        return record?.document.run === trial && !record.pending;
      }), { records, trial }, { timeout: 60000 });
    const sizes = await Promise.all(stats.map((item) => item.finish()));
    sampleBytes.push(sizes.reduce((sum, item) => sum + item.total, 0));
    exchanges.push({ writer: sizes[0].byEndpoint, peer: sizes[1].byEndpoint });
    missingSizes += sizes.reduce((sum, item) => sum + item.missing, 0);
    await pause(1);
  }
  await Promise.all(clients.map(({ context }) => context.close()));
  return { p95PeerMs: p95(sampleMs), peakApplicationBytes: Math.max(...sampleBytes), trials: sampleBytes.length, missingSizes, peakExchange: exchanges[sampleBytes.indexOf(Math.max(...sampleBytes))] };
}

try {
  const cpu = availableParallelism();
  const cpuQuota = await readFile("/sys/fs/cgroup/cpu.max", "utf8").catch(() => "");
  const memoryLimit = await readFile("/sys/fs/cgroup/memory.max", "utf8").catch(() => "");
  const [quota, period] = cpuQuota.trim().split(/\s+/);
  const effectiveCPU = quota && quota !== "max" ? Math.min(cpu, Number(quota) / Number(period)) : cpu;
  const memory = memoryLimit.trim() && memoryLimit.trim() !== "max" ? Number(memoryLimit) : totalmem();
  const host = { effectiveCPU, memory };
  if (!smoke && (effectiveCPU !== 4 || memory < 8 * 1024 ** 3)) {
    throw new Error(`Reference workload requires 4 vCPUs and 8 GiB; detected ${effectiveCPU} vCPUs and ${memory} bytes. Use --smoke for diagnostics.`);
  }
  const load = await referenceLoad();
  let shaped;
  try { shaped = await shapedTrials(); }
  catch (error) { console.error(JSON.stringify({ mode: smoke ? "smoke" : "reference", host, workload, load }, null, 2)); throw error; }
  const latencyEvidence = load.missingTiming === 0 && load.p95PushMs !== null && load.p95PullMs !== null;
  const pass = latencyEvidence && load.p95PushMs <= 250 && load.p95PullMs <= 250 &&
    load.failedHTTP === 0 && load.writeErrors === 0 && load.acceptedPerSecond >= 20 &&
    shaped.missingSizes === 0 && shaped.p95PeerMs <= 5000 && shaped.peakApplicationBytes <= 32768;
  console.log(JSON.stringify({ mode: smoke ? "smoke" : "reference", host, workload, load, shaped, meetsNumericTargets: smoke ? null : pass }, null, 2));
  if (!smoke && !pass || smoke && (!latencyEvidence || load.failedHTTP || load.writeErrors || shaped.missingSizes)) process.exitCode = 1;
} finally {
  try { await browser.close(); }
  finally {
    const errors = [];
    for (const { tenant } of fixtures) {
      try { cleanFixture(tenant); } catch (error) { errors.push(error); }
    }
    if (errors.length) throw new AggregateError(errors, "Failed to clean some benchmark fixtures");
  }
}
