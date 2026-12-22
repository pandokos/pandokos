-- pandokos:compatible-from 27
-- The name of the built-in role connection-user (sprint 15.1) joins the names a custom role may not have. NOT
-- VALID: a row that already has the name does not fail the upgrade; pandokos upgrade complete refuses until
-- the tenant replaced it. A binary of the previous release reports the refusal as it reports the other names.
ALTER TABLE pandokos.tenant_role
    DROP CONSTRAINT tenant_role_name_not_builtin,
    ADD CONSTRAINT tenant_role_name_not_builtin CHECK (
        name NOT IN ('owner', 'tenant-admin', 'credential-manager', 'usage-viewer', 'auditor', 'developer',
                     'inference', 'read-only', 'platform-admin', 'platform-auditor', 'connection-user')
        AND name !~ '^(platform|pandokos)-') NOT VALID;
