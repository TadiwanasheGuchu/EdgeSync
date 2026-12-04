\set ON_ERROR_STOP on
BEGIN;
SET LOCAL edgesync.tenant_id = '10000000-0000-4000-8000-000000000001';
INSERT INTO edgesync.tenants VALUES ('10000000-0000-4000-8000-000000000001', 'Synthetic A');
INSERT INTO edgesync.scopes VALUES
    ('10000000-0000-4000-8000-000000000001', '20000000-0000-4000-8000-000000000001', 'tasks', 'demo');
INSERT INTO edgesync.record_keys VALUES
    ('10000000-0000-4000-8000-000000000001', '20000000-0000-4000-8000-000000000001', '30000000-0000-4000-8000-000000000001');
INSERT INTO edgesync.records (tenant_id, scope_id, record_id, revision, latest_sequence, document) VALUES
    ('10000000-0000-4000-8000-000000000001', '20000000-0000-4000-8000-000000000001', '30000000-0000-4000-8000-000000000001', 1, 1, '{"title":"Synthetic task"}');

SET LOCAL edgesync.tenant_id = '10000000-0000-4000-8000-000000000002';
INSERT INTO edgesync.tenants VALUES ('10000000-0000-4000-8000-000000000002', 'Synthetic B');
DO $$
BEGIN
    IF (SELECT count(*) FROM edgesync.tenants) <> 1 OR EXISTS (SELECT FROM edgesync.scopes)
        OR EXISTS (SELECT FROM edgesync.records) THEN
        RAISE EXCEPTION 'Tenant visibility check failed';
    END IF;

    UPDATE edgesync.records SET revision = 2;
    IF FOUND THEN
        RAISE EXCEPTION 'Tenant B can update tenant A records';
    END IF;

    BEGIN
        INSERT INTO edgesync.scopes VALUES
            ('10000000-0000-4000-8000-000000000001', gen_random_uuid(), 'tasks', 'forged');
        RAISE EXCEPTION 'Cross-tenant write unexpectedly succeeded';
    EXCEPTION WHEN insufficient_privilege THEN
        NULL;
    END;

    BEGIN
        INSERT INTO edgesync.record_keys VALUES
            ('10000000-0000-4000-8000-000000000002', '20000000-0000-4000-8000-000000000001', gen_random_uuid());
        RAISE EXCEPTION 'Cross-tenant foreign key unexpectedly succeeded';
    EXCEPTION WHEN foreign_key_violation THEN
        NULL;
    END;
END
$$;

SET LOCAL edgesync.tenant_id = '';
DO $$
BEGIN
    IF EXISTS (SELECT FROM edgesync.tenants) OR EXISTS (SELECT FROM edgesync.records) THEN
        RAISE EXCEPTION 'Missing tenant context exposed rows';
    END IF;
    BEGIN
        INSERT INTO edgesync.tenants VALUES (gen_random_uuid(), 'No tenant context');
        RAISE EXCEPTION 'Missing tenant context allowed a write';
    EXCEPTION WHEN insufficient_privilege THEN
        NULL;
    END;
END
$$;
ROLLBACK;

DO $$
BEGIN
    IF current_user <> 'edgesync_runtime' OR
        EXISTS (SELECT FROM pg_roles WHERE rolname = current_user AND (rolsuper OR rolbypassrls)) OR
        has_table_privilege('edgesync.schema_migrations', 'INSERT') THEN
        RAISE EXCEPTION 'Runtime role has unexpected privileges';
    END IF;
END
$$;
