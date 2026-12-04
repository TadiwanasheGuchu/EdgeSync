CREATE FUNCTION edgesync.current_tenant() RETURNS uuid
LANGUAGE sql STABLE
AS $$ SELECT NULLIF(current_setting('edgesync.tenant_id', true), '')::uuid $$;

CREATE TABLE edgesync.tenants (
    tenant_id uuid PRIMARY KEY,
    name text NOT NULL
);

CREATE TABLE edgesync.tenant_sync_state (
    tenant_id uuid PRIMARY KEY REFERENCES edgesync.tenants,
    head bigint NOT NULL DEFAULT 0 CHECK (head >= 0),
    retention_floor bigint NOT NULL DEFAULT 0 CHECK (retention_floor BETWEEN 0 AND head)
);

CREATE TABLE edgesync.memberships (
    tenant_id uuid REFERENCES edgesync.tenants,
    issuer text NOT NULL,
    subject text NOT NULL,
    role text NOT NULL CHECK (role IN ('tenant_admin', 'auditor', 'application_user')),
    PRIMARY KEY (tenant_id, issuer, subject)
);

CREATE TABLE edgesync.devices (
    tenant_id uuid NOT NULL,
    device_id uuid NOT NULL,
    issuer text NOT NULL,
    subject text NOT NULL,
    credential_hash bytea NOT NULL CHECK (octet_length(credential_hash) = 32),
    credential_expires_at timestamptz NOT NULL,
    revoked_at timestamptz,
    last_seen_at timestamptz,
    PRIMARY KEY (tenant_id, device_id),
    FOREIGN KEY (tenant_id, issuer, subject) REFERENCES edgesync.memberships
);

CREATE TABLE edgesync.enrollment_tokens (
    tenant_id uuid NOT NULL,
    token_hash bytea NOT NULL CHECK (octet_length(token_hash) = 32),
    issuer text NOT NULL,
    subject text NOT NULL,
    device_id uuid,
    expires_at timestamptz NOT NULL,
    consumed_at timestamptz,
    PRIMARY KEY (tenant_id, token_hash),
    FOREIGN KEY (tenant_id, issuer, subject) REFERENCES edgesync.memberships,
    FOREIGN KEY (tenant_id, device_id) REFERENCES edgesync.devices
);

CREATE TABLE edgesync.scopes (
    tenant_id uuid REFERENCES edgesync.tenants,
    scope_id uuid NOT NULL,
    collection text NOT NULL,
    partition text NOT NULL,
    PRIMARY KEY (tenant_id, scope_id),
    UNIQUE (tenant_id, collection, partition)
);

CREATE TABLE edgesync.enrollment_scopes (
    tenant_id uuid NOT NULL,
    token_hash bytea NOT NULL,
    scope_id uuid NOT NULL,
    can_write boolean NOT NULL DEFAULT false,
    PRIMARY KEY (tenant_id, token_hash, scope_id),
    FOREIGN KEY (tenant_id, token_hash) REFERENCES edgesync.enrollment_tokens ON DELETE CASCADE,
    FOREIGN KEY (tenant_id, scope_id) REFERENCES edgesync.scopes
);

CREATE TABLE edgesync.scope_grants (
    tenant_id uuid NOT NULL,
    device_id uuid NOT NULL,
    scope_id uuid NOT NULL,
    epoch bigint NOT NULL DEFAULT 1 CHECK (epoch > 0),
    can_read boolean NOT NULL,
    can_write boolean NOT NULL CHECK (NOT can_write OR can_read),
    PRIMARY KEY (tenant_id, device_id, scope_id),
    FOREIGN KEY (tenant_id, device_id) REFERENCES edgesync.devices,
    FOREIGN KEY (tenant_id, scope_id) REFERENCES edgesync.scopes
);

CREATE TABLE edgesync.record_keys (
    tenant_id uuid NOT NULL,
    scope_id uuid NOT NULL,
    record_id uuid NOT NULL,
    PRIMARY KEY (tenant_id, scope_id, record_id),
    FOREIGN KEY (tenant_id, scope_id) REFERENCES edgesync.scopes
);

CREATE TABLE edgesync.records (
    tenant_id uuid NOT NULL,
    scope_id uuid NOT NULL,
    record_id uuid NOT NULL,
    revision bigint NOT NULL CHECK (revision > 0),
    latest_sequence bigint NOT NULL CHECK (latest_sequence > 0),
    document jsonb CHECK (document IS NULL OR jsonb_typeof(document) = 'object'),
    updated_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    PRIMARY KEY (tenant_id, scope_id, record_id),
    FOREIGN KEY (tenant_id, scope_id, record_id) REFERENCES edgesync.record_keys
);

CREATE TABLE edgesync.changes (
    tenant_id uuid NOT NULL,
    sequence bigint NOT NULL CHECK (sequence > 0),
    scope_id uuid NOT NULL,
    record_id uuid NOT NULL,
    revision bigint NOT NULL CHECK (revision > 0),
    kind text NOT NULL CHECK (kind IN ('upsert', 'delete')),
    document jsonb,
    recorded_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    PRIMARY KEY (tenant_id, sequence),
    FOREIGN KEY (tenant_id, scope_id, record_id) REFERENCES edgesync.record_keys,
    CHECK ((kind = 'delete' AND document IS NULL) OR
           (kind = 'upsert' AND document IS NOT NULL AND jsonb_typeof(document) = 'object'))
);

CREATE INDEX changes_by_scope ON edgesync.changes (tenant_id, scope_id, sequence);

CREATE TABLE edgesync.operation_receipts (
    tenant_id uuid NOT NULL,
    device_id uuid NOT NULL,
    scope_id uuid NOT NULL,
    operation_id uuid NOT NULL,
    request_digest bytea NOT NULL CHECK (octet_length(request_digest) = 32),
    status text NOT NULL CHECK (status IN ('applied', 'conflict')),
    revision bigint CHECK (revision > 0),
    sequence bigint CHECK (sequence > 0),
    conflict_code text,
    PRIMARY KEY (tenant_id, device_id, operation_id),
    FOREIGN KEY (tenant_id, device_id, scope_id) REFERENCES edgesync.scope_grants,
    CHECK ((status = 'applied' AND revision IS NOT NULL AND sequence IS NOT NULL AND conflict_code IS NULL) OR
           (status = 'conflict' AND sequence IS NULL AND conflict_code IS NOT NULL))
);

CREATE TABLE edgesync.snapshot_sessions (
    tenant_id uuid NOT NULL,
    snapshot_id uuid NOT NULL,
    device_id uuid NOT NULL,
    scope_id uuid NOT NULL,
    grant_epoch bigint NOT NULL CHECK (grant_epoch > 0),
    watermark bigint NOT NULL CHECK (watermark >= 0),
    expires_at timestamptz NOT NULL,
    PRIMARY KEY (tenant_id, snapshot_id),
    UNIQUE (tenant_id, snapshot_id, scope_id),
    FOREIGN KEY (tenant_id, device_id, scope_id) REFERENCES edgesync.scope_grants
);

CREATE TABLE edgesync.snapshot_items (
    tenant_id uuid NOT NULL,
    snapshot_id uuid NOT NULL,
    scope_id uuid NOT NULL,
    record_id uuid NOT NULL,
    revision bigint NOT NULL CHECK (revision > 0),
    document jsonb NOT NULL CHECK (jsonb_typeof(document) = 'object'),
    PRIMARY KEY (tenant_id, snapshot_id, record_id),
    FOREIGN KEY (tenant_id, snapshot_id, scope_id) REFERENCES edgesync.snapshot_sessions (tenant_id, snapshot_id, scope_id) ON DELETE CASCADE,
    FOREIGN KEY (tenant_id, scope_id, record_id) REFERENCES edgesync.record_keys
);

CREATE TABLE edgesync.audit_events (
    tenant_id uuid REFERENCES edgesync.tenants,
    event_id uuid NOT NULL,
    actor text NOT NULL,
    action text NOT NULL,
    target text NOT NULL,
    outcome text NOT NULL,
    correlation_id text NOT NULL,
    recorded_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    PRIMARY KEY (tenant_id, event_id)
);

CREATE INDEX audit_by_time ON edgesync.audit_events (tenant_id, recorded_at DESC, event_id);

DO $$
DECLARE
    relation name;
BEGIN
    FOREACH relation IN ARRAY ARRAY[
        'tenants', 'tenant_sync_state', 'memberships', 'devices',
        'enrollment_tokens', 'enrollment_scopes', 'scopes', 'scope_grants',
        'record_keys', 'records', 'changes', 'operation_receipts',
        'snapshot_sessions', 'snapshot_items', 'audit_events'
    ] LOOP
        EXECUTE format('ALTER TABLE edgesync.%I ENABLE ROW LEVEL SECURITY', relation);
        EXECUTE format('ALTER TABLE edgesync.%I FORCE ROW LEVEL SECURITY', relation);
        EXECUTE format('CREATE POLICY tenant_isolation ON edgesync.%I TO edgesync_runtime
            USING (tenant_id = edgesync.current_tenant())
            WITH CHECK (tenant_id = edgesync.current_tenant())', relation);
        EXECUTE format('GRANT SELECT, INSERT ON edgesync.%I TO edgesync_runtime', relation);
    END LOOP;
END
$$;

GRANT UPDATE ON edgesync.tenant_sync_state, edgesync.devices, edgesync.enrollment_tokens,
    edgesync.scope_grants, edgesync.records TO edgesync_runtime;
GRANT DELETE ON edgesync.changes, edgesync.records, edgesync.snapshot_sessions TO edgesync_runtime;
