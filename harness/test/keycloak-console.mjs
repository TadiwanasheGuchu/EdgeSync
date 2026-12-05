import { execFileSync } from "node:child_process";
import { randomUUID } from "node:crypto";
import { readFile } from "node:fs/promises";
import assert from "node:assert/strict";
import { chromium } from "playwright";
import { cleanFixture } from "../../apps/demo/test/fixture.ts";

function localOrigin(value) {
  const origin = new URL(value);
  if (!["localhost", "127.0.0.1", "[::1]"].includes(origin.hostname) || origin.username || origin.password) {
    throw new Error("Use loopback endpoints for this synthetic test");
  }
  return origin;
}

const issuer = localOrigin(process.env.EDGESYNC_OIDC_ISSUER);
const api = localOrigin(process.env.EDGESYNC_API_URL ?? "http://127.0.0.1:8080");
const consoleOrigin = localOrigin(process.env.EDGESYNC_CONSOLE_URL ?? "http://127.0.0.1:3110");
const client = process.env.EDGESYNC_OIDC_TEST_CLIENT;
const username = process.env.EDGESYNC_OIDC_TEST_USERNAME;
const binary = process.env.EDGESYNC_CLI_PATH ?? "edgesync";
if (!issuer.pathname.endsWith("/edgesync-release-check") || !client || !username || !process.env.EDGESYNC_OIDC_TEST_PASSWORD_FILE) {
  throw new Error("Use the edgesync-release-check development realm and set the synthetic test account credentials");
}
const password = (await readFile(process.env.EDGESYNC_OIDC_TEST_PASSWORD_FILE, "utf8")).trim();
const tokenEndpoint = new URL(issuer.pathname + "/protocol/openid-connect/token", issuer);
const issued = await fetch(tokenEndpoint, {
  method: "POST",
  body: new URLSearchParams({ grant_type: "password", client_id: client, username, password }),
  redirect: "error",
});
assert.equal(issued.status, 200, "The development realm must issue an access token");
const { access_token: token } = await issued.json();
const subject = JSON.parse(Buffer.from(token.split(".")[1], "base64url")).sub;
assert.ok(typeof subject === "string" && subject.length > 0, "Keycloak must provide a subject");
const tenant = randomUUID();
const scope = randomUUID();

execFileSync(binary, ["bootstrap", tenant, "Synthetic browser fixture", scope, "tasks", "oidc-check", issuer.href, subject], {
  stdio: ["ignore", "ignore", "inherit"],
});
let browser;
try {
  const request = (id) => fetch(new URL(`/v1/admin/tenants/${id}/devices`, api), {
    headers: { Authorization: `Bearer ${token}` }, redirect: "error",
  });
  assert.equal((await request(tenant)).status, 200);
  assert.equal((await request(randomUUID())).status, 403);
  const cli = execFileSync(binary, ["admin", tenant, "devices"], {
    encoding: "utf8", env: { ...process.env, EDGESYNC_API_URL: api.origin, EDGESYNC_ADMIN_TOKEN: token },
  });
  assert.deepEqual(JSON.parse(cli).devices, []);

  browser = await chromium.launch({ executablePath: process.env.PLAYWRIGHT_CHROMIUM_EXECUTABLE });
  const page = await browser.newPage();
  await page.goto(new URL("/devices", consoleOrigin).href);
  await page.getByLabel("Tenant ID").fill(tenant);
  await page.getByLabel("Keycloak access token").fill(token);
  await page.getByRole("button", { name: "Connect" }).click();
  await page.getByText("No matching devices.").waitFor();
  await page.getByRole("button", { name: "Enrol device" }).click();
  const dialog = page.getByRole("dialog");
  await dialog.getByLabel("Application subject").fill("synthetic-app");
  await dialog.getByLabel("Scope ID").fill(scope);
  await dialog.getByRole("button", { name: "Issue token" }).click();
  const enrollment = await dialog.getByLabel("One-time token").inputValue();
  const redeemed = await fetch(new URL("/v1/devices/enroll", api), {
    method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ token: enrollment }),
  });
  assert.equal(redeemed.status, 200);
  await page.keyboard.press("Escape");
  await page.getByRole("link", { name: "Audit" }).click();
  await page.getByText("device.issue_enrollment", { exact: true }).waitFor();
  console.log("Keycloak access token, Go API and CLI, console enrollment, and audit verified.");
} finally {
  await browser?.close();
  cleanFixture(tenant);
}
