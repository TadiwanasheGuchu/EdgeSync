import { createHash, randomBytes, randomUUID } from "node:crypto";
import { execFileSync } from "node:child_process";
import { fileURLToPath } from "node:url";

const root = fileURLToPath(new URL("../../../", import.meta.url));
const sha = (text: string) => createHash("sha256").update(text).digest("hex");

export function sql(query: string): string {
  return execFileSync("docker", [
    "compose", "--project-directory", root, "exec", "-T", "-u", "postgres", "db", "sh", "-ec",
    'PGPASSWORD="$EDGESYNC_RUNTIME_PASSWORD" psql -XqAt -v ON_ERROR_STOP=1 -h 127.0.0.1 -U edgesync_runtime -d edgesync',
  ], { input: query, encoding: "utf8" }).trim();
}

export function fixture(records?: number) {
  if (records !== undefined && (!Number.isInteger(records) || records < 1 || records > 1000)) {
    throw new Error("Fixture record count must be between 1 and 1000");
  }
  const tenant = randomUUID();
  const scope = randomUUID();
  const credentials = [randomBytes(32).toString("base64url"), randomBytes(32).toString("base64url")];
  const titles = records === undefined ? ["Shared checklist", "A removal", "B removal"] :
    Array.from({ length: records }, (_, index) => `Synthetic task ${index + 1}`);
  const setup = [`
    BEGIN;
    SET LOCAL edgesync.tenant_id='${tenant}';
    INSERT INTO edgesync.tenants VALUES ('${tenant}', 'Synthetic browser fixture');
    INSERT INTO edgesync.tenant_sync_state (tenant_id, head) VALUES ('${tenant}', ${titles.length});
    INSERT INTO edgesync.memberships VALUES ('${tenant}', 'https://issuer.example.test', 'browser-fixture', 'application_user');
    INSERT INTO edgesync.scopes VALUES ('${tenant}', '${scope}', 'tasks', 'demo');
  `];
  for (const credential of credentials) {
    const hash = sha(credential);
    setup.push(`
      INSERT INTO edgesync.enrollment_tokens
        (tenant_id, token_hash, issuer, subject, expires_at)
        VALUES ('${tenant}', decode('${hash}','hex'), 'https://issuer.example.test', 'browser-fixture', clock_timestamp()+interval '10 minutes');
      INSERT INTO edgesync.enrollment_scopes VALUES ('${tenant}', decode('${hash}','hex'), '${scope}', true);
    `);
  }
  for (const [index, title] of titles.entries()) {
    const id = randomUUID();
    const revision = index + 1;
    const document = JSON.stringify({ title, done: false, ...(records ? { payload: randomBytes(720).toString("base64url") } : {}) });
    setup.push(`
      INSERT INTO edgesync.record_keys VALUES ('${tenant}', '${scope}', '${id}');
      INSERT INTO edgesync.records (tenant_id,scope_id,record_id,revision,latest_sequence,document)
        VALUES ('${tenant}', '${scope}', '${id}', 1, ${revision}, '${document}');
      INSERT INTO edgesync.changes (tenant_id,sequence,scope_id,record_id,revision,kind,document)
        VALUES ('${tenant}', ${revision}, '${scope}', '${id}', 1, 'upsert', '${document}');
    `);
  }
  sql(setup.join("\n") + "\nCOMMIT;");
  return { tenant, scope, tokens: credentials.map((credential) => `${tenant}.${credential}`) };
}

export function cleanFixture(tenant: string): void {
  if (!/^[0-9a-f]{8}-(?:[0-9a-f]{4}-){3}[0-9a-f]{12}$/.test(tenant)) throw new Error("Invalid fixture tenant");
  const relations = [
    "notification_tickets", "operation_receipts", "snapshot_sessions", "enrollment_tokens",
    "scope_grants", "devices", "changes", "records", "record_keys", "scopes",
    "audit_events", "memberships", "tenant_sync_state", "tenants",
  ];
  execFileSync("docker", [
    "compose", "--project-directory", root, "exec", "-T", "-u", "postgres", "db",
    "psql", "-XqAt", "-v", "ON_ERROR_STOP=1", "-U", "postgres", "-d", "edgesync",
  ], { encoding: "utf8", input: `
    BEGIN;
    DO $fixture$
    BEGIN
      IF EXISTS (SELECT 1 FROM edgesync.tenants WHERE tenant_id='${tenant}' AND name='Synthetic browser fixture') THEN
        ${relations.map((table) => `DELETE FROM edgesync.${table} WHERE tenant_id='${tenant}';`).join("\n")}
      END IF;
    END
    $fixture$;
    COMMIT;
  ` });
}
