import AxeBuilder from "@axe-core/playwright";
import { expect, test } from "@playwright/test";

const tenant = "75fdf34b-b546-4ccf-a523-271a070a9152";
const deviceId = "4cb785aa-dd2a-40a0-b479-7ab96e24ef3a";
const scopeId = "c4050675-2117-4b81-a8cf-c4aa2f0ccf39";
const eventId = "94c30f5e-51aa-4d31-ac67-aa53015cf521";
const sampledAt = "2026-12-04T09:00:00Z";

test("operates enrollment, device details and audit using a keyboard", async ({ page, context }) => {
  await context.grantPermissions(["clipboard-read", "clipboard-write"]);
  const calls: string[] = [];
  await page.route("**/operator/**", async (route) => {
    const path = new URL(route.request().url()).pathname.split("/").slice(4).join("/");
    calls.push(path);
    expect(route.request().headers().authorization).toBe("Bearer synthetic-ui-access-token");
    const device = { deviceId, subject: "Synthetic tablet", state: "active", expiresAt: sampledAt, lastSeenAt: null };
    const scope = { scopeId, collection: "tasks", partition: "demo" };
    const responses: Record<string, unknown> = {
      devices: { devices: [device], nextCursor: "" },
      [`devices/${deviceId}`]: { device, grants: [{ ...scope, grantEpoch: "1", canRead: true, canWrite: true }] },
      scopes: { scopes: [scope], nextCursor: "" },
      enrollments: { token: "synthetic-one-time-token", expiresAt: sampledAt },
      "sync-health": { sampledAt, hours: 24, head: "6", retentionFloor: "0", buckets: [{ at: sampledAt, applied: 5, conflicts: 1 }] },
      audit: { events: [{ eventId, recordedAt: sampledAt, actor: "synthetic-actor", action: "sync.update",
        outcome: "applied", target: deviceId, correlationId: "synthetic-correlation" }], nextCursor: "" },
    };
    if (path === "enrollments") {
      expect(route.request().postDataJSON()).toEqual({ subject: "operator-fixture", scopes: [{ scopeId, canWrite: true }] });
    }
    await route.fulfill({ json: responses[path] ?? {} });
  });

  await page.setViewportSize({ width: 1440, height: 900 });
  await page.goto("/devices");
  await page.getByLabel("Tenant ID").fill(tenant);
  await page.getByLabel("Keycloak access token").fill("synthetic-ui-access-token");
  await page.getByRole("button", { name: "Connect" }).press("Enter");
  const inspect = page.getByRole("button", { name: `Inspect device ${deviceId}` });
  await expect(inspect).toBeVisible();
  await inspect.press("Enter");
  await expect(page.getByRole("heading", { name: "Device details" })).toBeFocused();
  await expect(page.getByLabel("Device inspector").getByText("tasks / demo", { exact: true })).toBeVisible();
  await page.getByRole("button", { name: "Close device details" }).press("Enter");
  await expect(inspect).toBeFocused();

  const enroll = page.getByRole("button", { name: "Enrol device" });
  await enroll.press("Enter");
  const dialog = page.getByRole("dialog");
  await dialog.getByLabel("Application subject").fill("operator-fixture");
  await dialog.getByLabel("Scope ID").fill(scopeId);
  await dialog.getByRole("button", { name: "Issue token" }).press("Enter");
  await dialog.getByRole("button", { name: "Copy token" }).press("Enter");
  await expect.poll(() => page.evaluate(() => navigator.clipboard.readText())).toBe("synthetic-one-time-token");
  await page.keyboard.press("Escape");
  await expect(enroll).toBeFocused();
  const wide = await new AxeBuilder({ page }).withTags(["wcag2a", "wcag2aa", "wcag22aa"]).analyze();
  expect(wide.violations.map(({ id }) => id)).toEqual([]);

  await page.getByRole("link", { name: "Sync" }).press("Enter");
  await expect(page.getByRole("heading", { name: "Sync health" })).toBeVisible();
  await expect(page.getByText("Committed head")).toBeVisible();
  await page.getByRole("link", { name: "View audit window" }).press("Enter");
  await page.getByRole("button", { name: `Inspect audit event ${eventId}` }).press("Enter");
  await expect(page.getByRole("heading", { name: "Event details" })).toBeFocused();
  await page.getByRole("button", { name: "Copy correlation ID" }).press("Enter");
  await expect.poll(() => page.evaluate(() => navigator.clipboard.readText())).toBe("synthetic-correlation");
  await page.setViewportSize({ width: 768, height: 900 });
  const narrow = await new AxeBuilder({ page }).withTags(["wcag2a", "wcag2aa", "wcag22aa"]).analyze();
  expect(narrow.violations.map(({ id }) => id)).toEqual([]);
  expect(calls).toContain("audit");
});
