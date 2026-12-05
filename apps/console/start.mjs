import { cp } from "node:fs/promises";

const standalone = new URL("./.next/standalone/apps/console/", import.meta.url);
await cp(new URL("./.next/static/", import.meta.url), new URL(".next/static/", standalone), { recursive: true });
process.env.HOSTNAME = process.env.EDGESYNC_CONSOLE_HOST ?? "0.0.0.0";
process.env.PORT = process.env.PORT ?? "3100";
await import(new URL("server.js", standalone).href);
