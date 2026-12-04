ALTER TABLE edgesync.tenant_sync_state ADD COLUMN last_maintenance_at timestamptz;

CREATE TABLE edgesync.notification_tickets (
    tenant_id uuid NOT NULL,
    device_id uuid NOT NULL,
    ticket_hash bytea NOT NULL CHECK (octet_length(ticket_hash) = 32),
    credential_hash bytea NOT NULL CHECK (octet_length(credential_hash) = 32),
    expires_at timestamptz NOT NULL,
    PRIMARY KEY (tenant_id, ticket_hash),
    FOREIGN KEY (tenant_id, device_id) REFERENCES edgesync.devices
);

ALTER TABLE edgesync.notification_tickets ENABLE ROW LEVEL SECURITY;
ALTER TABLE edgesync.notification_tickets FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON edgesync.notification_tickets TO edgesync_runtime
    USING (tenant_id = edgesync.current_tenant())
    WITH CHECK (tenant_id = edgesync.current_tenant());
GRANT SELECT, INSERT, DELETE ON edgesync.notification_tickets TO edgesync_runtime;
