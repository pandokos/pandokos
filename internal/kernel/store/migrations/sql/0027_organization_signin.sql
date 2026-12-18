-- pandokos:compatible-from 20
-- 0027_organization_signin: the sign-in provider an organization registers for its people (ADR 0096). The
-- provider with its sealed client secret, the identities of the organization's federated users, the
-- organization of a sign-in transaction, and their place in the retirement of a key version and in the
-- erasure of an organization. Additive: a binary built for schema 20 keeps working (ADR 0082); such a binary
-- never sees a row of these tables, because a provider is registered only after the upgrade is complete.
-- Runs in one transaction as pandokos_owner. Every name is schema-qualified.

-- 1. The provider (organization-scoped table, one row per organization). client_secret is sealed under the
--    organization's key version client_secret_key_version (ADR 0090, purpose signin-provider).

CREATE TABLE pandokos.organization_signin_provider (
    organization_id           uuid        NOT NULL,
    issuer                    text        NOT NULL,
    client_id                 text        NOT NULL,
    client_auth               text        NOT NULL DEFAULT 'basic',
    client_secret             bytea       NOT NULL,
    client_secret_key_version integer     NOT NULL,
    client_secret_set_at      timestamptz NOT NULL DEFAULT now(),
    resealed_at               timestamptz,
    scopes                    text[]      NOT NULL DEFAULT ARRAY['openid', 'profile', 'email']::text[],
    algorithms                text[]      NOT NULL DEFAULT ARRAY['RS256', 'ES256']::text[],
    name_claim                text        NOT NULL DEFAULT 'name',
    email_claim               text        NOT NULL DEFAULT 'email',
    groups_claim              text        NOT NULL DEFAULT 'groups',
    group_rules               text[]      NOT NULL DEFAULT '{}'::text[],
    auto_provision            boolean     NOT NULL DEFAULT false,
    display_name              text        NOT NULL DEFAULT '',
    enabled                   boolean     NOT NULL DEFAULT true,
    created_at                timestamptz NOT NULL DEFAULT now(),
    updated_at                timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT organization_signin_provider_pkey PRIMARY KEY (organization_id),
    CONSTRAINT organization_signin_provider_organization_fkey FOREIGN KEY (organization_id) REFERENCES pandokos.organization (id),
    CONSTRAINT organization_signin_provider_key_fkey FOREIGN KEY (organization_id, client_secret_key_version)
        REFERENCES pandokos.organization_kek (organization_id, version),
    CONSTRAINT organization_signin_provider_issuer_format CHECK (
        issuer ~ '^https://[^[:space:][:cntrl:]?#@]+$' AND octet_length(issuer) <= 255),
    CONSTRAINT organization_signin_provider_client_id_format CHECK (
        char_length(client_id) BETWEEN 1 AND 255 AND client_id !~ '[[:space:][:cntrl:]]'),
    CONSTRAINT organization_signin_provider_client_auth_valid CHECK (client_auth IN ('basic', 'post')),
    CONSTRAINT organization_signin_provider_secret_length CHECK (octet_length(client_secret) BETWEEN 34 AND 1100),
    CONSTRAINT organization_signin_provider_scopes_valid CHECK (
        pg_catalog.cardinality(scopes) BETWEEN 1 AND 20 AND 'openid' = ANY (scopes)
        AND octet_length(pg_catalog.array_to_string(scopes, ' ')) <= 512
        AND pg_catalog.array_to_string(scopes, '') !~ '[[:space:][:cntrl:]"\\]'),
    CONSTRAINT organization_signin_provider_algorithms_valid CHECK (
        pg_catalog.cardinality(algorithms) BETWEEN 1 AND 8
        AND algorithms <@ ARRAY['RS256', 'RS384', 'RS512', 'PS256', 'PS384', 'PS512', 'ES256', 'ES384', 'ES512', 'EdDSA']::text[]),
    CONSTRAINT organization_signin_provider_claims_format CHECK (
        name_claim ~ '^[A-Za-z0-9_.:/-]{1,128}$' AND email_claim ~ '^[A-Za-z0-9_.:/-]{1,128}$'
        AND groups_claim ~ '^[A-Za-z0-9_.:/-]{1,128}$'),
    CONSTRAINT organization_signin_provider_rules_valid CHECK (
        pg_catalog.cardinality(group_rules) <= 200
        AND octet_length(pg_catalog.array_to_string(group_rules, E'\n')) <= 65536
        AND pg_catalog.array_to_string(group_rules, '') !~ '[[:cntrl:]]'),
    CONSTRAINT organization_signin_provider_display_name_length CHECK (
        char_length(display_name) <= 100 AND display_name !~ '[[:cntrl:]]')
);

-- The time of the secret follows the secret. When the worker seals the same secret again under another key
-- version it says so with resealed_at, which the administration cannot write: nothing else moves then.
CREATE FUNCTION pandokos.organization_signin_provider_guard() RETURNS trigger
    LANGUAGE plpgsql
    SET search_path = pg_catalog, pg_temp
AS $$
BEGIN
    IF TG_OP = 'INSERT' THEN
        NEW.created_at := pg_catalog.now();
        NEW.updated_at := NEW.created_at;
        NEW.client_secret_set_at := NEW.created_at;
        NEW.resealed_at := NULL;
        RETURN NEW;
    END IF;
    IF NEW.organization_id <> OLD.organization_id THEN
        RAISE EXCEPTION 'organization_id is immutable' USING ERRCODE = 'check_violation';
    END IF;
    NEW.created_at := OLD.created_at;
    IF NEW.resealed_at IS DISTINCT FROM OLD.resealed_at THEN
        NEW.client_secret_set_at := OLD.client_secret_set_at;
        NEW.updated_at := OLD.updated_at;
        RETURN NEW;
    END IF;
    NEW.updated_at := pg_catalog.now();
    IF NEW.client_secret IS DISTINCT FROM OLD.client_secret THEN
        NEW.client_secret_set_at := pg_catalog.now();
    ELSE
        NEW.client_secret_set_at := OLD.client_secret_set_at;
    END IF;
    RETURN NEW;
END
$$;
REVOKE ALL ON FUNCTION pandokos.organization_signin_provider_guard() FROM PUBLIC;
CREATE TRIGGER organization_signin_provider_guard BEFORE INSERT OR UPDATE ON pandokos.organization_signin_provider
    FOR EACH ROW EXECUTE FUNCTION pandokos.organization_signin_provider_guard();

ALTER TABLE pandokos.organization_signin_provider ENABLE ROW LEVEL SECURITY;
ALTER TABLE pandokos.organization_signin_provider FORCE ROW LEVEL SECURITY;
CREATE POLICY organization_signin_provider_owner ON pandokos.organization_signin_provider
    FOR ALL TO pandokos_owner USING (true) WITH CHECK (true);
CREATE POLICY organization_isolation ON pandokos.organization_signin_provider
    FOR ALL TO pandokos_admin, pandokos_worker
    USING ((SELECT pandokos.organization_scope()) AND organization_id = (SELECT pandokos.current_organization_id()))
    WITH CHECK ((SELECT pandokos.organization_scope()) AND organization_id = (SELECT pandokos.current_organization_id()));

-- The administration redeems the code and so reads the sealed secret; the worker seals it again.
GRANT SELECT ON pandokos.organization_signin_provider TO pandokos_admin, pandokos_worker;
GRANT INSERT (organization_id, issuer, client_id, client_auth, client_secret, client_secret_key_version, scopes,
              algorithms, name_claim, email_claim, groups_claim, group_rules, auto_provision, display_name, enabled)
    ON pandokos.organization_signin_provider TO pandokos_admin;
GRANT UPDATE (issuer, client_id, client_auth, client_secret, client_secret_key_version, scopes, algorithms,
              name_claim, email_claim, groups_claim, group_rules, auto_provision, display_name, enabled)
    ON pandokos.organization_signin_provider TO pandokos_admin;
GRANT DELETE ON pandokos.organization_signin_provider TO pandokos_admin;
GRANT UPDATE (client_secret, client_secret_key_version, resealed_at) ON pandokos.organization_signin_provider TO pandokos_worker;

-- The worker records in the organization's log that it sealed the secret again, in the session of the organization.
CREATE POLICY organization_audit_event_reseal_insert ON pandokos.organization_audit_event
    FOR INSERT TO pandokos_worker
    WITH CHECK ((SELECT pandokos.organization_scope()) AND organization_id = (SELECT pandokos.current_organization_id())
                AND action = 'organization_signin_provider.reseal');
GRANT INSERT (organization_id, actor_type, actor_id, actor_name, key_id, action, resource_type, resource_id, outcome, request_id, reason, detail)
    ON pandokos.organization_audit_event TO pandokos_worker;

-- 2. The identities of the organization's federated users (organization-scoped table). The pair of issuer
--    and subject is unique within the organization: the same person in two organizations is two users.

CREATE TABLE pandokos.organization_user_identity (
    organization_id uuid        NOT NULL,
    user_id         uuid        NOT NULL,
    issuer          text        NOT NULL,
    subject         text        NOT NULL,
    created_at      timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT organization_user_identity_pkey PRIMARY KEY (user_id),
    CONSTRAINT organization_user_identity_user_fkey FOREIGN KEY (organization_id, user_id)
        REFERENCES pandokos.organization_user (organization_id, user_id) ON DELETE CASCADE,
    CONSTRAINT organization_user_identity_subject_key UNIQUE (organization_id, issuer, subject),
    CONSTRAINT organization_user_identity_issuer_format CHECK (
        issuer ~ '^https://[^[:space:][:cntrl:]?#@]+$' AND octet_length(issuer) <= 255),
    CONSTRAINT organization_user_identity_subject_format CHECK (
        char_length(subject) BETWEEN 1 AND 255 AND subject !~ '[[:cntrl:]]')
);

ALTER TABLE pandokos.organization_user_identity ENABLE ROW LEVEL SECURITY;
ALTER TABLE pandokos.organization_user_identity FORCE ROW LEVEL SECURITY;
CREATE POLICY organization_user_identity_owner ON pandokos.organization_user_identity
    FOR ALL TO pandokos_owner USING (true) WITH CHECK (true);
CREATE POLICY organization_isolation ON pandokos.organization_user_identity
    FOR SELECT TO pandokos_admin
    USING ((SELECT pandokos.organization_scope()) AND organization_id = (SELECT pandokos.current_organization_id()));
GRANT SELECT ON pandokos.organization_user_identity TO pandokos_admin;

-- 3. A sign-in transaction started for an organization names it; NULL is the platform's provider, the only
--    kind a binary of v0.4 writes. The column has no foreign key (rule L-24 refuses one in a rolling migration):
--    a transaction lives an hour at most and the erasure of the organization removes what names it.
ALTER TABLE pandokos.oidc_login ADD COLUMN organization_id uuid;
GRANT INSERT (organization_id) ON pandokos.oidc_login TO pandokos_admin;

-- The functions below move an identity of the platform's provider; user_identity has no such policy for the owner.
CREATE POLICY user_identity_signin ON pandokos.user_identity FOR ALL TO pandokos_owner USING (true) WITH CHECK (true);
-- The adoption writes its action in the platform's log, as the owner, inside its function.
CREATE POLICY platform_audit_event_signin_insert ON pandokos.platform_audit_event
    FOR INSERT TO pandokos_owner
    WITH CHECK (action = 'identity.federated_adopt');

-- 4. The user of a sign-in, in the session of the organization. It finds the identity, or makes the user when
--    p_provision says so (the caller decided that the rules give a role); it follows the display attributes;
--    with p_reconcile the organization roles become p_roles. One row, or none for an unknown identity that is
--    not provisioned. A user that is not active is returned unchanged. Audit rows are the caller's.
CREATE FUNCTION pandokos.organization_signin_user(p_issuer text, p_subject text, p_display_name text, p_email text,
                                                  p_roles text[], p_provision boolean, p_reconcile boolean)
    RETURNS TABLE (o_user_id uuid, o_state text, o_created boolean, o_previous_roles text[])
    LANGUAGE plpgsql SECURITY DEFINER
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_settings text[] := pandokos.definer_settings_off();
    v_org      uuid := pandokos.current_organization_id();
    v_user     uuid;
    v_state    text;
    v_roles    text[];
BEGIN
    IF NOT pandokos.organization_scope() OR v_org IS NULL THEN
        RAISE EXCEPTION 'organization_signin_user needs an organization session' USING ERRCODE = 'insufficient_privilege';
    END IF;
    PERFORM 1 FROM pandokos.organization o WHERE o.id = v_org AND o.state = 'active' FOR SHARE;
    IF NOT FOUND THEN
        RAISE EXCEPTION 'the organization is not active' USING ERRCODE = 'object_not_in_prerequisite_state',
            CONSTRAINT = 'organization_active';
    END IF;
    IF NOT EXISTS (SELECT 1 FROM pandokos.organization_signin_provider p
                    WHERE p.organization_id = v_org AND p.enabled AND p.issuer = p_issuer) THEN
        RAISE EXCEPTION 'the organization has no enabled provider of this issuer'
            USING ERRCODE = 'object_not_in_prerequisite_state', CONSTRAINT = 'organization_signin_provider_enabled';
    END IF;
    IF COALESCE(p_provision, false) THEN
        PERFORM pg_catalog.pg_advisory_xact_lock(pg_catalog.hashtextextended('pandokos.signin_user:' || v_org::text || p_issuer || p_subject, 0));
    END IF;
    SELECT i.user_id, u.state, ou.roles INTO v_user, v_state, v_roles
      FROM pandokos.organization_user_identity i
      JOIN pandokos.organization_user ou ON ou.organization_id = i.organization_id AND ou.user_id = i.user_id
      JOIN pandokos.app_user u ON u.id = i.user_id
     WHERE i.organization_id = v_org AND i.issuer = p_issuer AND i.subject = p_subject
       FOR UPDATE OF ou;
    IF NOT FOUND THEN
        IF NOT COALESCE(p_provision, false) THEN
            PERFORM pandokos.definer_settings_restore(v_settings);
            RETURN;
        END IF;
        INSERT INTO pandokos.app_user (sign_in, tenant_id, display_name, email)
        VALUES ('oidc', NULL, COALESCE(p_display_name, ''), COALESCE(p_email, '')) RETURNING id INTO v_user;
        INSERT INTO pandokos.organization_user (organization_id, user_id, roles) VALUES (v_org, v_user, COALESCE(p_roles, '{}'));
        INSERT INTO pandokos.organization_user_identity (organization_id, user_id, issuer, subject)
        VALUES (v_org, v_user, p_issuer, p_subject);
        PERFORM pandokos.definer_settings_restore(v_settings);
        RETURN QUERY SELECT v_user, 'active'::text, true, '{}'::text[];
        RETURN;
    END IF;
    IF v_state = 'active' THEN
        UPDATE pandokos.app_user u SET display_name = COALESCE(p_display_name, u.display_name), email = COALESCE(p_email, u.email)
         WHERE u.id = v_user
           AND (u.display_name IS DISTINCT FROM COALESCE(p_display_name, u.display_name)
                OR u.email IS DISTINCT FROM COALESCE(p_email, u.email));
        IF COALESCE(p_reconcile, false) AND NOT (v_roles @> COALESCE(p_roles, '{}') AND v_roles <@ COALESCE(p_roles, '{}')) THEN
            UPDATE pandokos.organization_user ou SET roles = COALESCE(p_roles, '{}')
             WHERE ou.organization_id = v_org AND ou.user_id = v_user;
        END IF;
    END IF;
    PERFORM pandokos.definer_settings_restore(v_settings);
    RETURN QUERY SELECT v_user, v_state, false, v_roles;
END
$$;
REVOKE ALL ON FUNCTION pandokos.organization_signin_user(text, text, text, text, text[], boolean, boolean) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION pandokos.organization_signin_user(text, text, text, text, text[], boolean, boolean) TO pandokos_admin;

-- 5. Federated users of the platform's provider that are, in fact, people of one organization (the legacy
--    reason platform_provider of migration 0022). When the organization's provider has the issuer of their
--    identity, a user that holds no platform role and whose memberships are all in tenants of the organization
--    becomes its user: same app_user, same memberships, the identity moved, the sessions ended. In the
--    organization's session, or in platform scope with p_organization. Returns how many.
CREATE FUNCTION pandokos.organization_signin_adopt_users(p_organization uuid) RETURNS integer
    LANGUAGE plpgsql SECURITY DEFINER
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_settings text[] := pandokos.definer_settings_off();
    v_org      uuid := pandokos.organization_user_scope(p_organization);
    v_issuer   text;
    r          record;
    n          integer := 0;
BEGIN
    SELECT p.issuer INTO v_issuer FROM pandokos.organization_signin_provider p
      JOIN pandokos.organization o ON o.id = p.organization_id
     WHERE p.organization_id = v_org AND p.enabled AND o.state = 'active';
    IF NOT FOUND OR NOT pandokos.upgrade_is_complete() THEN
        PERFORM pandokos.definer_settings_restore(v_settings);
        RETURN 0;
    END IF;
    PERFORM pg_catalog.pg_advisory_xact_lock(pg_catalog.hashtextextended('pandokos.identity_convert', 0));
    FOR r IN
        SELECT u.id, i.subject FROM pandokos.app_user u
          JOIN pandokos.user_identity i ON i.user_id = u.id
         WHERE u.tenant_id IS NULL AND u.sign_in = 'oidc' AND i.issuer = v_issuer
           AND NOT EXISTS (SELECT 1 FROM pandokos.organization_user ou WHERE ou.user_id = u.id)
           AND NOT EXISTS (SELECT 1 FROM pandokos.platform_role_assignment a WHERE a.user_id = u.id)
           AND EXISTS (SELECT 1 FROM pandokos.membership_directory d WHERE d.user_id = u.id)
           AND NOT EXISTS (SELECT 1 FROM pandokos.membership_directory d
                            WHERE d.user_id = u.id
                              AND NOT EXISTS (SELECT 1 FROM pandokos.organization_tenant l
                                               WHERE l.tenant_id = d.tenant_id AND l.organization_id = v_org))
           AND NOT EXISTS (SELECT 1 FROM pandokos.organization_user_identity x
                            WHERE x.organization_id = v_org AND x.issuer = i.issuer AND x.subject = i.subject)
         ORDER BY u.id FOR UPDATE OF u
    LOOP
        INSERT INTO pandokos.organization_user (organization_id, user_id, roles) VALUES (v_org, r.id, '{}');
        INSERT INTO pandokos.organization_user_identity (organization_id, user_id, issuer, subject)
        VALUES (v_org, r.id, v_issuer, r.subject);
        DELETE FROM pandokos.user_identity i WHERE i.user_id = r.id;
        DELETE FROM pandokos.user_session s WHERE s.user_id = r.id;
        INSERT INTO pandokos.organization_audit_event (organization_id, actor_type, actor_name, action, resource_type, resource_id, outcome, detail)
        VALUES (v_org, 'platform', 'upgrade', 'identity.federated_adopt', 'user', r.id::text, 'success', '{}'::jsonb);
        INSERT INTO pandokos.platform_audit_event (actor_type, actor_name, action, resource_type, resource_id, outcome, detail)
        VALUES ('platform', 'upgrade', 'identity.federated_adopt', 'user', r.id::text, 'success',
                pg_catalog.jsonb_build_object('organization_id', v_org));
        n := n + 1;
    END LOOP;
    PERFORM pandokos.definer_settings_restore(v_settings);
    RETURN n;
END
$$;
REVOKE ALL ON FUNCTION pandokos.organization_signin_adopt_users(uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION pandokos.organization_signin_adopt_users(uuid) TO pandokos_admin, pandokos_worker;

-- 6. The listing of an organization's users says how each signs in. The body of migration 0022 with one column.
DROP FUNCTION pandokos.organization_users(uuid, uuid, integer);
CREATE FUNCTION pandokos.organization_users(p_user uuid, p_after uuid, p_limit integer)
    RETURNS TABLE (id uuid, display_name text, email text, state text, state_changed_at timestamptz, roles text[],
                   username text, must_change boolean, password_expires_at timestamptz, split boolean,
                   created_at timestamptz, updated_at timestamptz, sign_in text)
    LANGUAGE plpgsql STABLE SECURITY DEFINER
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_settings text[] := pandokos.definer_settings_off();
    v_org      uuid := pandokos.organization_user_scope(NULL);
BEGIN
    RETURN QUERY
    SELECT u.id, u.display_name, u.email, u.state, u.state_changed_at, ou.roles, a.username, a.must_change,
           a.password_expires_at, ou.split_from IS NOT NULL, u.created_at, GREATEST(u.updated_at, ou.updated_at), u.sign_in
      FROM pandokos.organization_user ou
      JOIN pandokos.app_user u ON u.id = ou.user_id
      LEFT JOIN pandokos.organization_local_account a ON a.user_id = ou.user_id
     WHERE ou.organization_id = v_org AND (p_user IS NULL OR u.id = p_user) AND (p_after IS NULL OR u.id > p_after)
     ORDER BY u.id LIMIT LEAST(GREATEST(COALESCE(p_limit, 50), 1), 200);
    PERFORM pandokos.definer_settings_restore(v_settings);
END
$$;
REVOKE ALL ON FUNCTION pandokos.organization_users(uuid, uuid, integer) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION pandokos.organization_users(uuid, uuid, integer) TO pandokos_admin;

-- 7. Two replaced bodies. The body of migration 0023 of pandokos.organization_kek_retire: a retiring version that
--    still seals the client secret of the organization's provider is not retired either.
CREATE OR REPLACE FUNCTION pandokos.organization_kek_retire(p_organization uuid) RETURNS integer
    LANGUAGE plpgsql SECURITY DEFINER
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_settings text[] := pandokos.definer_settings_off();
    r          record;
    n          integer := 0;
BEGIN
    IF NOT pandokos.platform_scope() THEN
        RAISE EXCEPTION 'organization_kek_retire needs the platform scope' USING ERRCODE = 'insufficient_privilege';
    END IF;
    FOR r IN SELECT k.version FROM pandokos.organization_kek k
              WHERE k.organization_id = p_organization AND k.state = 'retiring' ORDER BY k.version FOR UPDATE LOOP
        IF EXISTS (SELECT 1 FROM pandokos.organization_kek_usage(p_organization) u WHERE u.version = r.version AND u.data_keys > 0) THEN
            CONTINUE;
        END IF;
        IF EXISTS (SELECT 1 FROM pandokos.organization_event_webhook w
                    WHERE w.organization_id = p_organization
                      AND (w.secret_key_version = r.version OR w.previous_secret_key_version = r.version)) THEN
            CONTINUE;
        END IF;
        IF EXISTS (SELECT 1 FROM pandokos.organization_signin_provider p
                    WHERE p.organization_id = p_organization AND p.client_secret_key_version = r.version) THEN
            CONTINUE;
        END IF;
        UPDATE pandokos.organization_kek SET state = 'retired' WHERE organization_id = p_organization AND version = r.version;
        INSERT INTO pandokos.platform_audit_event (actor_type, actor_name, action, resource_type, resource_id, outcome, detail)
        VALUES ('platform', 'rewrap', 'organization_kek.retire', 'organization_kek', p_organization::text, 'success',
                pg_catalog.jsonb_build_object('version', r.version));
        INSERT INTO pandokos.organization_audit_event (organization_id, actor_type, actor_name, action, resource_type, resource_id, outcome, detail)
        VALUES (p_organization, 'platform', 'rewrap', 'organization_kek.retire', 'organization_kek', p_organization::text, 'success',
                pg_catalog.jsonb_build_object('version', r.version));
        n := n + 1;
    END LOOP;
    PERFORM pandokos.definer_settings_restore(v_settings);
    RETURN n;
END
$$;

-- The body of migration 0023 of pandokos.organization_erase: the provider, the sign-in transactions and the
-- identities of the organization go with its webhook, before its keys are destroyed. The owner deletes from
-- oidc_login, which has no policy for it.
CREATE POLICY oidc_login_signin ON pandokos.oidc_login FOR ALL TO pandokos_owner USING (true) WITH CHECK (true);
CREATE OR REPLACE FUNCTION pandokos.organization_erase(p_organization uuid) RETURNS text
    LANGUAGE plpgsql SECURITY DEFINER
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_settings text[] := pandokos.definer_settings_off();
    v_state    text;
    v_versions text[];
    v_keks     integer;
    v_keys     integer;
    v_users    integer;
BEGIN
    IF NOT pandokos.platform_scope() THEN
        RAISE EXCEPTION 'organization_erase needs the platform scope' USING ERRCODE = 'insufficient_privilege';
    END IF;
    SELECT o.state INTO v_state FROM pandokos.organization o WHERE o.id = p_organization FOR UPDATE;
    IF NOT FOUND THEN
        RAISE EXCEPTION 'no such organization' USING ERRCODE = 'no_data_found', CONSTRAINT = 'organization_unknown';
    END IF;
    IF v_state <> 'deleting' THEN
        PERFORM pandokos.definer_settings_restore(v_settings);
        RETURN v_state;
    END IF;
    PERFORM pg_catalog.set_config('pandokos.erasure', 'on', true);
    IF EXISTS (SELECT 1 FROM pandokos.organization_tenant l JOIN pandokos.tenant t ON t.id = l.tenant_id
                WHERE l.organization_id = p_organization AND t.state <> 'deleted') THEN
        PERFORM pg_catalog.set_config('pandokos.erasure', 'off', true);
        PERFORM pandokos.definer_settings_restore(v_settings);
        RETURN 'pending';
    END IF;
    PERFORM pg_catalog.set_config('pandokos.erasure', 'off', true);
    DELETE FROM pandokos.organization_event_webhook WHERE organization_id = p_organization;
    DELETE FROM pandokos.organization_signin_provider WHERE organization_id = p_organization;
    DELETE FROM pandokos.oidc_login WHERE organization_id = p_organization;
    PERFORM pg_catalog.set_config('pandokos.retention', 'on', true);
    DELETE FROM pandokos.organization_outbox_event WHERE organization_id = p_organization;
    PERFORM pg_catalog.set_config('pandokos.retention', 'off', true);
    DELETE FROM pandokos.organization_outbox_stream WHERE organization_id = p_organization;
    SELECT COALESCE(pg_catalog.array_agg(DISTINCT k.kek_version ORDER BY k.kek_version), '{}') INTO v_versions
      FROM pandokos.organization_kek k WHERE k.organization_id = p_organization AND k.kek_version IS NOT NULL;
    UPDATE pandokos.organization_kek SET state = 'retired' WHERE organization_id = p_organization AND state <> 'retired';
    GET DIAGNOSTICS v_keks = ROW_COUNT;
    DELETE FROM pandokos.identity_mapping WHERE organization_id = p_organization;
    DELETE FROM pandokos.organization_issuer WHERE organization_id = p_organization;
    DELETE FROM pandokos.organization_key WHERE organization_id = p_organization;
    GET DIAGNOSTICS v_keys = ROW_COUNT;
    DELETE FROM pandokos.organization_service_account WHERE organization_id = p_organization;
    UPDATE pandokos.app_user u SET state = 'disabled', display_name = '', email = ''
      FROM pandokos.organization_user ou WHERE ou.organization_id = p_organization AND ou.user_id = u.id;
    DELETE FROM pandokos.user_session s USING pandokos.organization_user ou
     WHERE ou.organization_id = p_organization AND ou.user_id = s.user_id;
    DELETE FROM pandokos.organization_user_identity WHERE organization_id = p_organization;
    DELETE FROM pandokos.organization_local_account WHERE organization_id = p_organization;
    GET DIAGNOSTICS v_users = ROW_COUNT;
    INSERT INTO pandokos.organization_audit_event (organization_id, actor_type, actor_name, action, resource_type, resource_id, outcome, detail)
    VALUES (p_organization, 'platform', 'deletion', 'organization.delete_complete', 'organization', p_organization::text, 'success',
            pg_catalog.jsonb_build_object('key_versions_destroyed', v_keks, 'keys_removed', v_keys, 'accounts_removed', v_users,
                                          'kek_versions', pg_catalog.to_jsonb(v_versions)));
    INSERT INTO pandokos.platform_audit_event (actor_type, actor_name, action, resource_type, resource_id, outcome, detail)
    VALUES ('platform', 'deletion', 'organization.delete_complete', 'organization', p_organization::text, 'success',
            pg_catalog.jsonb_build_object('key_versions_destroyed', v_keks, 'keys_removed', v_keys, 'accounts_removed', v_users,
                                          'kek_versions', pg_catalog.to_jsonb(v_versions)));
    UPDATE pandokos.organization SET state = 'deleted' WHERE id = p_organization;
    PERFORM pandokos.definer_settings_restore(v_settings);
    RETURN 'erased';
END
$$;

-- The body of migration 0022 of pandokos.identity_legacy with one condition: a federated user that is a user of an
-- organization (adopted, or provisioned by its provider) is no longer a legacy user of the platform's provider.
CREATE OR REPLACE FUNCTION pandokos.identity_legacy()
    RETURNS TABLE (kind text, issuer_id uuid, issuer_name text, subject text, tenants bigint, organizations bigint, reason text)
    LANGUAGE plpgsql SECURITY DEFINER
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_settings text[] := pandokos.definer_settings_off();
    v_prev     text := COALESCE(pg_catalog.current_setting('app.tenant_id', true), '');
    v_done     boolean := EXISTS (SELECT 1 FROM pandokos.upgrade_completed c WHERE c.schema_version >= 22);
    v_rows     jsonb := '[]'::jsonb;
    p          record;
    t          record;
    r          record;
BEGIN
    IF NOT pandokos.platform_scope() THEN
        RAISE EXCEPTION 'identity_legacy needs the platform scope' USING ERRCODE = 'insufficient_privilege';
    END IF;
    FOR p IN SELECT x.id, x.name,
                    (SELECT pg_catalog.count(*) FROM pandokos.platform_issuer_tenant pt WHERE pt.issuer_id = x.id) AS tenants,
                    (SELECT pg_catalog.count(DISTINCT l.organization_id) FROM pandokos.platform_issuer_tenant pt
                       JOIN pandokos.organization_tenant l ON l.tenant_id = pt.tenant_id WHERE pt.issuer_id = x.id) AS orgs
               FROM pandokos.platform_issuer x
              WHERE EXISTS (SELECT 1 FROM pandokos.platform_issuer_tenant pt WHERE pt.issuer_id = x.id) ORDER BY x.name LOOP
        kind := 'platform_issuer'; issuer_id := p.id; issuer_name := p.name; subject := ''; tenants := p.tenants;
        organizations := p.orgs;
        reason := CASE WHEN EXISTS (SELECT 1 FROM pandokos.platform_issuer_tenant pt JOIN pandokos.tenant_closed x ON x.tenant_id = pt.tenant_id
                                     WHERE pt.issuer_id = p.id) THEN 'tenant_closing'
                       WHEN EXISTS (SELECT 1 FROM pandokos.platform_issuer_tenant pt
                                     WHERE pt.issuer_id = p.id
                                       AND NOT EXISTS (SELECT 1 FROM pandokos.organization_tenant l WHERE l.tenant_id = pt.tenant_id))
                            THEN 'tenant_without_organization'
                       WHEN p.orgs > 1 THEN 'several_organizations'
                       WHEN EXISTS (SELECT 1 FROM pandokos.platform_subject_mapping m WHERE m.issuer_id = p.id) THEN 'has_platform_mappings'
                       ELSE 'pending' END;
        v_rows := '[]'::jsonb;
        FOR t IN SELECT pt.tenant_id FROM pandokos.platform_issuer_tenant pt WHERE pt.issuer_id = p.id LOOP
            PERFORM pg_catalog.set_config('app.tenant_id', t.tenant_id::text, true);
            v_rows := v_rows || COALESCE((SELECT pg_catalog.jsonb_agg(m.subject) FROM pandokos.subject_mapping m
                                           WHERE m.platform_issuer_id = p.id), '[]'::jsonb);
        END LOOP;
        PERFORM pg_catalog.set_config('app.tenant_id', v_prev, true);
        IF reason = 'pending' AND EXISTS (SELECT 1 FROM pg_catalog.jsonb_array_elements_text(v_rows) e GROUP BY e HAVING pg_catalog.count(*) > 1) THEN
            reason := 'identity_in_several_tenants';
        END IF;
        RETURN NEXT;
        FOR subject, tenants IN SELECT e, pg_catalog.count(*) FROM pg_catalog.jsonb_array_elements_text(v_rows) e
                                 GROUP BY e HAVING pg_catalog.count(*) > 1 ORDER BY e LOOP
            kind := 'identity'; reason := 'several_tenants'; organizations := NULL;
            RETURN NEXT;
        END LOOP;
    END LOOP;

    -- Tenant issuers that stay mirrored: the tenant is being deleted, or an issuer or a mapping of v0.4 found its
    -- place taken (mirror_conflict, also before the completion); once it is complete, the others are pending.
    FOR t IN SELECT l.tenant_id, l.organization_id,
                    EXISTS (SELECT 1 FROM pandokos.tenant_closed x WHERE x.tenant_id = l.tenant_id) AS closing
               FROM pandokos.organization_tenant l ORDER BY l.tenant_id LOOP
        PERFORM pg_catalog.set_config('app.tenant_id', t.tenant_id::text, true);
        FOR r IN SELECT s.id, s.name,
                        EXISTS (SELECT 1 FROM pandokos.organization_issuer x
                                 WHERE x.id = s.id AND x.legacy_source = 'tenant' AND x.legacy_tenant_id = t.tenant_id) AS mirrored
                   FROM pandokos.trusted_issuer s WHERE s.tenant_id = t.tenant_id ORDER BY s.name LOOP
            kind := 'tenant_issuer'; issuer_id := r.id; issuer_name := r.name; subject := ''; tenants := 1; organizations := 1;
            reason := CASE WHEN t.closing THEN 'tenant_closing'
                           WHEN NOT r.mirrored OR EXISTS (SELECT 1 FROM pandokos.subject_mapping sm
                                                           WHERE sm.trusted_issuer_id = r.id
                                                             AND NOT EXISTS (SELECT 1 FROM pandokos.identity_mapping m
                                                                              WHERE m.id = sm.id AND m.tenant_id = sm.tenant_id))
                                THEN 'mirror_conflict'
                           WHEN v_done THEN 'pending' END;
            IF reason IS NOT NULL THEN
                RETURN NEXT;
            END IF;
            IF r.mirrored AND NOT t.closing THEN
                FOR subject IN SELECT sm.subject FROM pandokos.subject_mapping sm
                                WHERE sm.trusted_issuer_id = r.id
                                  AND NOT EXISTS (SELECT 1 FROM pandokos.identity_mapping m WHERE m.id = sm.id AND m.tenant_id = sm.tenant_id)
                                ORDER BY sm.subject LOOP
                    kind := 'identity'; reason := 'mirror_conflict';
                    RETURN NEXT;
                END LOOP;
            END IF;
        END LOOP;
    END LOOP;
    PERFORM pg_catalog.set_config('app.tenant_id', v_prev, true);

    -- Users of the platform that the split leaves in an organization which holds their username already.
    FOR r IN SELECT a.username, l.organization_id, pg_catalog.count(*) AS n
               FROM pandokos.app_user au
               JOIN pandokos.local_account a ON a.user_id = au.id
               JOIN pandokos.membership_directory d ON d.user_id = au.id
               JOIN pandokos.organization_tenant l ON l.tenant_id = d.tenant_id
              WHERE au.tenant_id IS NULL AND au.sign_in = 'local'
                AND NOT EXISTS (SELECT 1 FROM pandokos.organization_user ou WHERE ou.user_id = au.id)
                AND NOT EXISTS (SELECT 1 FROM pandokos.tenant_closed x WHERE x.tenant_id = d.tenant_id)
                AND NOT EXISTS (SELECT 1 FROM pandokos.organization_user ou
                                 WHERE ou.organization_id = l.organization_id AND ou.split_from = au.id)
                AND EXISTS (SELECT 1 FROM pandokos.organization_local_account x
                             WHERE x.organization_id = l.organization_id AND x.username = a.username)
              GROUP BY a.username, l.organization_id ORDER BY a.username, l.organization_id LOOP
        kind := 'user'; issuer_id := NULL; issuer_name := ''; subject := r.username; tenants := r.n; organizations := 1;
        reason := 'username_taken';
        RETURN NEXT;
    END LOOP;

    kind := 'federated_users'; issuer_id := NULL; issuer_name := ''; subject := ''; organizations := NULL; reason := 'platform_provider';
    tenants := (SELECT pg_catalog.count(DISTINCT d.user_id) FROM pandokos.membership_directory d
                  JOIN pandokos.app_user au ON au.id = d.user_id
                 WHERE au.sign_in = 'oidc'
                   AND NOT EXISTS (SELECT 1 FROM pandokos.organization_user ou WHERE ou.user_id = au.id));
    IF tenants > 0 THEN
        RETURN NEXT;
    END IF;
    PERFORM pandokos.definer_settings_restore(v_settings);
END
$$;
