import { chromium, expect, test, type BrowserContext, type Page } from "@playwright/test";
import { mkdtemp, rm } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { cleanFixture, fixture, sql } from "./fixture";

const site = `http://127.0.0.1:${Number(process.env.EDGESYNC_DEMO_TEST_PORT ?? "3000")}/`;
const row = (page: Page, title: string) => page.getByTestId("task-row").filter({ has: page.getByText(title, { exact: true }) });
const pending = (page: Page) => page.getByTestId("pending-count");

async function browser(profile: string, offline = false) {
  const context = await chromium.launchPersistentContext(profile, {
    executablePath: process.env.PLAYWRIGHT_CHROMIUM_EXECUTABLE,
    headless: true,
    viewport: { width: 1440, height: 900 },
  });
  await context.setOffline(offline);
  const page = context.pages()[0] ?? await context.newPage();
  await page.goto(site);
  return { context, page };
}

async function enrol(page: Page, token: string) {
  await page.getByLabel("Device enrollment token").fill(token);
  await page.getByRole("button", { name: "Enrol device" }).click();
  await expect(row(page, "Shared checklist")).toBeVisible();
  await expect(page.getByText("Offline reload ready")).toBeVisible();
}

async function edit(page: Page, oldTitle: string, newTitle: string) {
  await row(page, oldTitle).getByRole("button", { name: `Edit ${oldTitle}` }).click();
  await page.getByLabel("Task title", { exact: true }).fill(newTitle);
  await page.getByRole("button", { name: "Save", exact: true }).click();
  await expect(row(page, newTitle)).toBeVisible();
}

async function add(page: Page, title: string) {
  await page.getByLabel("New task", { exact: true }).fill(title);
  await page.getByRole("button", { name: "Add task" }).click();
  await expect(row(page, title)).toBeVisible();
}

async function remove(page: Page, title: string) {
  await row(page, title).getByRole("button", { name: `Delete ${title}` }).click();
  await expect(row(page, title)).toHaveCount(0);
}

test("two offline browsers restart, retry and converge after explicit conflict resolution", async () => {
  const { tenant, tokens } = fixture();
  const directory = await mkdtemp(join(tmpdir(), "edgesync-playwright-"));
  const profileA = join(directory, "a");
  const profileB = join(directory, "b");
  let a: { context: BrowserContext; page: Page } | undefined;
  let b: typeof a;
  try {
    [a, b] = await Promise.all([browser(profileA), browser(profileB)]);
    await Promise.all([enrol(a.page, tokens[0]), enrol(b.page, tokens[1])]);
    await Promise.all([a.context.setOffline(true), b.context.setOffline(true)]);
    for (const client of [a, b]) await expect(client.page.getByRole("status")).toHaveText("Offline");

    await add(a.page, "Created by A");
    await edit(a.page, "Created by A", "Renamed by A");
    await edit(a.page, "Shared checklist", "A checklist");
    await remove(a.page, "A removal");

    await add(b.page, "Created by B");
    await edit(b.page, "Shared checklist", "B checklist");
    await remove(b.page, "B removal");
    await expect(pending(a.page)).toHaveText("4");
    await expect(pending(b.page)).toHaveText("3");

    await Promise.all([a.context.close(), b.context.close()]);
    [a, b] = await Promise.all([browser(profileA, true), browser(profileB, true)]);
    await expect(row(a.page, "Renamed by A")).toBeVisible();
    await expect(row(b.page, "B checklist")).toBeVisible();
    await expect(pending(a.page)).toHaveText("4");
    await expect(pending(b.page)).toHaveText("3");

    const delivery: string[][] = [];
    await a.page.route("**/v1/sync/push", async (route) => {
      const body = route.request().postDataJSON() as { operations: { operationId: string }[] };
      delivery.push(body.operations.map((item) => item.operationId));
      if (delivery.length === 1) {
        const response = await route.fetch();
        expect(response.status()).toBe(200);
        await route.abort("failed");
      } else await route.continue();
    });
    await a.context.setOffline(false);
    await expect(pending(a.page)).toHaveText("0", { timeout: 45000 });
    expect(delivery.length).toBeGreaterThan(1);
    expect(delivery[1]).toEqual(delivery[0]);
    const firstID = delivery[0][0];
    expect(firstID).toMatch(/^[0-9a-f-]{36}$/i);
    expect(sql(`BEGIN; SET LOCAL edgesync.tenant_id='${tenant}'; SELECT count(*) FROM edgesync.operation_receipts WHERE operation_id='${firstID}'; ROLLBACK;`)).toBe("1");
    await b.context.setOffline(false);
    await expect(b.page.getByRole("heading", { name: "Concurrent change" })).toBeVisible({ timeout: 45000 });
    const comparison = b.page.getByRole("region", { name: "Conflict details" });
    await expect(comparison.getByText('"A checklist"', { exact: true })).toBeVisible();
    await expect(comparison.getByText('"B checklist"', { exact: true })).toBeVisible();
    await b.page.getByRole("button", { name: "Apply local version" }).click();

    for (const { page } of [a, b]) {
      await expect(row(page, "B checklist")).toBeVisible({ timeout: 45000 });
      await expect(row(page, "Renamed by A")).toBeVisible();
      await expect(row(page, "Created by B")).toBeVisible();
      await expect(row(page, "A removal")).toHaveCount(0);
      await expect(row(page, "B removal")).toHaveCount(0);
      await expect(pending(page)).toHaveText("0");
      await expect(page.getByRole("heading", { name: "Concurrent change" })).toHaveCount(0);
    }
    const deviceB = await b.page.locator(".device code").textContent();
    expect(deviceB).toMatch(/^[0-9a-f-]{36}$/i);
    await b.context.setOffline(true);
    await expect(b.page.getByRole("status")).toHaveText("Offline");
    await add(b.page, "Unsynced after access change");
    sql(`BEGIN;
      SET LOCAL edgesync.tenant_id='${tenant}';
      SELECT head FROM edgesync.tenant_sync_state WHERE tenant_id='${tenant}' FOR UPDATE;
      UPDATE edgesync.scope_grants SET can_read=false,can_write=false,epoch=epoch+1
       WHERE tenant_id='${tenant}' AND device_id='${deviceB}';
      COMMIT;`);
    await b.context.setOffline(false);
    await expect(b.page.getByRole("status")).toHaveText("Scope unavailable");
    await expect(b.page.getByTestId("task-row")).toHaveCount(0);
    await expect(b.page.getByText("Quarantined after access change")).toBeVisible();
    await expect(row(a.page, "B checklist")).toBeVisible();
  } finally {
    await Promise.allSettled([a?.context.close(), b?.context.close()]);
    await rm(directory, { recursive: true, force: true });
    cleanFixture(tenant);
  }
});
