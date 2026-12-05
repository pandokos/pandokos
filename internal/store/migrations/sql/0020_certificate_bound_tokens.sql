-- pandokos:compatible-from 20
-- 0020_certificate_bound_tokens: removes the certificate scopes and certificate mappings of migration 0019
-- (ADR 0087 supersedes ADR 0086: a client certificate is never a credential) and gives every registration of a
-- trusted issuer the two members of certificate-bound tokens (RFC 8705): whether a token must be bound, and the
-- certificate authorities its client certificates must chain to. The ledger records whether a token was bound.
-- Runs in one transaction as pandokos_owner. Every name is schema-qualified. Not additive (it drops what 0019
-- created): only binaries that embed it run on it. No released binary was built for schema 18 or 19.

-- 1. The erasure of a tenant without the two tables: the bodies of migration 0017.

CREATE OR REPLACE FUNCTION pandokos.tenant_residue() RETURNS jsonb
    LANGUAGE plpgsql
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    t   uuid := pandokos.current_tenant_id();
    out jsonb := '{}';
    n   bigint;
    tab text;
BEGIN
    FOREACH tab IN ARRAY ARRAY['limit_rule', 'subject_mapping', 'trusted_issuer', 'issuer_directory', 'platform_issuer_tenant',
                               'virtual_key', 'virtual_key_directory', 'role_assignment', 'idempotency_key', 'support_action',
                               'membership_role', 'membership', 'membership_directory', 'app_user', 'service_account',
                               'tenant_role', 'outbox_dead_letter', 'event_destination', 'event_destination_directory',
                               'tenant_data_key', 'provider_credential', 'platform_limit_rule',
                               'model_tenant_grant', 'tenant_model_restriction', 'metadata_key_policy', 'tenant_price_rate',
                               'tenant_price_version', 'limit_event', 'usage_rollup', 'usage_rollup_state',
                               'outbox_event', 'outbox_stream'] LOOP
        EXECUTE pg_catalog.format('SELECT pg_catalog.count(*) FROM pandokos.%I x WHERE x.tenant_id = $1', tab) INTO n USING t;
        IF n > 0 THEN
            out := out || pg_catalog.jsonb_build_object(tab, n);
        END IF;
    END LOOP;
    RETURN out;
END
$$;

CREATE OR REPLACE FUNCTION pandokos.tenant_erasure_access() RETURNS jsonb
    LANGUAGE plpgsql
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    t   uuid := pandokos.current_tenant_id();
    out jsonb := '{}';
    n   bigint;
BEGIN
    DELETE FROM pandokos.limit_rule;                                        GET DIAGNOSTICS n = ROW_COUNT; out := out || pg_catalog.jsonb_build_object('limit_rule', n);
    DELETE FROM pandokos.subject_mapping;                                   GET DIAGNOSTICS n = ROW_COUNT; out := out || pg_catalog.jsonb_build_object('subject_mapping', n);
    DELETE FROM pandokos.trusted_issuer;                                    GET DIAGNOSTICS n = ROW_COUNT; out := out || pg_catalog.jsonb_build_object('trusted_issuer', n);
    DELETE FROM pandokos.issuer_directory d WHERE d.tenant_id = t;
    DELETE FROM pandokos.platform_issuer_tenant p WHERE p.tenant_id = t;    GET DIAGNOSTICS n = ROW_COUNT; out := out || pg_catalog.jsonb_build_object('platform_issuer_tenant', n);
    DELETE FROM pandokos.virtual_key;                                       GET DIAGNOSTICS n = ROW_COUNT; out := out || pg_catalog.jsonb_build_object('virtual_key', n);
    DELETE FROM pandokos.virtual_key_directory d WHERE d.tenant_id = t;
    DELETE FROM pandokos.role_assignment;                                   GET DIAGNOSTICS n = ROW_COUNT; out := out || pg_catalog.jsonb_build_object('role_assignment', n);
    DELETE FROM pandokos.idempotency_key k WHERE k.tenant_id = t;           GET DIAGNOSTICS n = ROW_COUNT; out := out || pg_catalog.jsonb_build_object('idempotency_key', n);
    DELETE FROM pandokos.support_action a WHERE a.tenant_id = t;            GET DIAGNOSTICS n = ROW_COUNT; out := out || pg_catalog.jsonb_build_object('support_action', n);
    DELETE FROM pandokos.membership_role;                                   GET DIAGNOSTICS n = ROW_COUNT; out := out || pg_catalog.jsonb_build_object('membership_role', n);
    DELETE FROM pandokos.membership;                                        GET DIAGNOSTICS n = ROW_COUNT; out := out || pg_catalog.jsonb_build_object('membership', n);
    DELETE FROM pandokos.membership_directory d WHERE d.tenant_id = t;
    DELETE FROM pandokos.user_session s USING pandokos.app_user u WHERE u.id = s.user_id AND u.tenant_id = t;
    DELETE FROM pandokos.local_account a USING pandokos.app_user u WHERE u.id = a.user_id AND u.tenant_id = t;
    DELETE FROM pandokos.user_identity i USING pandokos.app_user u WHERE u.id = i.user_id AND u.tenant_id = t;
    DELETE FROM pandokos.app_user u WHERE u.tenant_id = t;                  GET DIAGNOSTICS n = ROW_COUNT; out := out || pg_catalog.jsonb_build_object('app_user', n);
    DELETE FROM pandokos.service_account;                                   GET DIAGNOSTICS n = ROW_COUNT; out := out || pg_catalog.jsonb_build_object('service_account', n);
    DELETE FROM pandokos.tenant_role;                                       GET DIAGNOSTICS n = ROW_COUNT; out := out || pg_catalog.jsonb_build_object('tenant_role', n);
    DELETE FROM pandokos.outbox_dead_letter;
    DELETE FROM pandokos.event_destination;                                 GET DIAGNOSTICS n = ROW_COUNT; out := out || pg_catalog.jsonb_build_object('event_destination', n);
    DELETE FROM pandokos.event_destination_directory d WHERE d.tenant_id = t;
    RETURN out;
END
$$;

-- 2. The certificate tables and their functions go. Dropping a table drops its policies, triggers, indexes
--    and grants; the mappings go first (they point to the scopes).
DROP TABLE pandokos.certificate_mapping;
DROP TABLE pandokos.certificate_scope;
DROP FUNCTION pandokos.record_certificate_auth_failure(uuid, text, text, text);
DROP FUNCTION pandokos.certificate_scope_lookup(text, text);
DROP FUNCTION pandokos.certificate_mapping_guard();
DROP FUNCTION pandokos.certificate_scope_guard();
DROP FUNCTION pandokos.certificate_pattern_covers(text, text, text);

-- 3. Certificate-bound tokens on both kinds of registration. client_certificate_authorities is a bundle of
--    zero to eight PEM certificates in the form the administration API writes (64-character lines, one
--    line feed after each line, nothing between the blocks); what the certificates are is checked by the
--    API, the shape here. A registration that requires binding names at least one authority.
ALTER TABLE pandokos.trusted_issuer
    ADD COLUMN require_certificate_binding    boolean NOT NULL DEFAULT false,
    ADD COLUMN client_certificate_authorities text    NOT NULL DEFAULT '',
    ADD CONSTRAINT trusted_issuer_client_authorities_format CHECK (
        octet_length(client_certificate_authorities) <= 65536
        AND client_certificate_authorities ~ '^(-----BEGIN CERTIFICATE-----\n([A-Za-z0-9+/=]{1,64}\n)+-----END CERTIFICATE-----\n){0,8}$'),
    ADD CONSTRAINT trusted_issuer_binding_needs_authority CHECK (
        NOT require_certificate_binding OR client_certificate_authorities <> '');
GRANT INSERT (require_certificate_binding, client_certificate_authorities) ON pandokos.trusted_issuer TO pandokos_admin;
GRANT UPDATE (require_certificate_binding, client_certificate_authorities) ON pandokos.trusted_issuer TO pandokos_admin;

ALTER TABLE pandokos.platform_issuer
    ADD COLUMN require_certificate_binding    boolean NOT NULL DEFAULT false,
    ADD COLUMN client_certificate_authorities text    NOT NULL DEFAULT '',
    ADD CONSTRAINT platform_issuer_client_authorities_format CHECK (
        octet_length(client_certificate_authorities) <= 65536
        AND client_certificate_authorities ~ '^(-----BEGIN CERTIFICATE-----\n([A-Za-z0-9+/=]{1,64}\n)+-----END CERTIFICATE-----\n){0,8}$'),
    ADD CONSTRAINT platform_issuer_binding_needs_authority CHECK (
        NOT require_certificate_binding OR client_certificate_authorities <> '');
GRANT INSERT (require_certificate_binding, client_certificate_authorities) ON pandokos.platform_issuer TO pandokos_admin;
GRANT UPDATE (require_certificate_binding, client_certificate_authorities) ON pandokos.platform_issuer TO pandokos_admin;

-- 4. The ledger says whether the token of a request was bound to the client certificate of its connection:
--    true or false for principal_kind 'token', NULL for any other kind and for rows written before this
--    migration.
ALTER TABLE pandokos.usage_record
    ADD COLUMN certificate_bound boolean,
    ADD CONSTRAINT usage_record_certificate_bound_kind CHECK (certificate_bound IS NULL OR principal_kind = 'token');
GRANT INSERT (certificate_bound) ON pandokos.usage_record TO pandokos_gateway;
