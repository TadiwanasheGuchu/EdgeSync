import { defineConfig } from "@playwright/test";

export default defineConfig({
  testDir: "test",
  workers: 1,
  timeout: 120000,
  expect: { timeout: 12000 },
  reporter: "list",
  webServer: {
    command: "npm run preview -w @edgesync/demo",
    cwd: new URL("../../", import.meta.url).pathname,
    url: "http://127.0.0.1:3000/",
    timeout: 15000,
  },
});
