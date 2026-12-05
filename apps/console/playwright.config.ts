import { defineConfig } from "@playwright/test";
export default defineConfig({
  testDir: "test",
  workers: 1,
  reporter: "list",
  use: {
    baseURL: "http://127.0.0.1:3100",
    launchOptions: { executablePath: process.env.PLAYWRIGHT_CHROMIUM_EXECUTABLE },
  },
  webServer: {
    command: "npm run console",
    cwd: new URL("../../", import.meta.url).pathname,
    url: "http://127.0.0.1:3100/devices",
    timeout: 20000,
  },
});
