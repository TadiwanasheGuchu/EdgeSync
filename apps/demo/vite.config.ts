import { createHash } from "node:crypto";
import react from "@vitejs/plugin-react";
import { defineConfig, type Plugin } from "vite";

function offlineShell(): Plugin {
  return {
    name: "edgesync-offline-shell",
    apply: "build",
    enforce: "post",
    generateBundle(_options, bundle) {
      const assets = ["/", ...Object.keys(bundle).filter((file) => file.startsWith("assets/")).sort().map((file) => `/${file}`)];
      const version = createHash("sha256").update(JSON.stringify(assets)).digest("hex").slice(0, 16);
      this.emitFile({
        type: "asset",
        fileName: "service-worker.js",
        source: `
const cacheName = "edgesync-demo-${version}";
const assets = ${JSON.stringify(assets)};
self.addEventListener("install", (event) => {
  event.waitUntil(caches.open(cacheName).then((cache) => cache.addAll(assets)).then(() => self.skipWaiting()));
});
self.addEventListener("activate", (event) => {
  event.waitUntil(caches.keys().then((keys) => Promise.all(
    keys.filter((key) => key.startsWith("edgesync-demo-") && key !== cacheName).map((key) => caches.delete(key))
  )).then(() => self.clients.claim()));
});
self.addEventListener("fetch", (event) => {
  const url = new URL(event.request.url);
  if (event.request.method !== "GET" || url.origin !== self.location.origin) return;
  if (event.request.mode === "navigate" && url.pathname === "/") {
    event.respondWith(fetch(event.request).catch(() => caches.open(cacheName).then((cache) => cache.match("/", { ignoreVary: true }))));
  } else if (assets.includes(url.pathname)) {
    event.respondWith(caches.open(cacheName).then((cache) => cache.match(url.pathname, { ignoreVary: true })).then((asset) => asset || fetch(event.request)));
  }
});
`,
      });
    },
  };
}

const proxy = {
  "/v1": { target: process.env.EDGESYNC_API_ORIGIN ?? "http://127.0.0.1:8086", ws: true },
};

export default defineConfig({
  plugins: [react(), offlineShell()],
  server: { proxy },
  preview: {
    host: "0.0.0.0",
    port: 3000,
    strictPort: true,
    proxy,
    allowedHosts: process.env.EDGESYNC_DEMO_HOST ? [process.env.EDGESYNC_DEMO_HOST] : [],
  },
});
