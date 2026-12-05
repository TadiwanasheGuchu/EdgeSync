import { defineConfig } from "@playwright/test";

const port = Number(process.env.EDGESYNC_DEMO_TEST_PORT ?? "3000");

export default defineConfig({
  testDir: "test",
  workers: 1,
  timeout: 120000,
  expect: { timeout: 12000 },
  reporter: "list",
  webServer: {
    command: `npm run preview -w @edgesync/demo -- --port ${port}`,
    cwd: new URL("../../", import.meta.url).pathname,
    url: `http://127.0.0.1:${port}/`,
    timeout: 15000,
  },
});
