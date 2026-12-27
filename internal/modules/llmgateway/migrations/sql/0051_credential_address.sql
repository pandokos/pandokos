-- pandokos:compatible-from 48
-- A provider credential belongs to the address it was entered for (ADR 0111): the base URL of the provider's default
-- endpoint and whether that endpoint is private. The gateway sends it to an endpoint with the same pair and to no
-- other. The database writes the pair, whatever binary writes the row: it is today's when a secret is entered or
-- replaced, and it stays when anything else of the row, or the catalogue, changes.

-- '' is no address: the provider had no endpoint when the secret was entered. No endpoint has it, so such a
-- credential is sent nowhere until its secret is replaced.
ALTER TABLE pandokos.provider_credential
    ADD COLUMN base_url text    NOT NULL DEFAULT '',
    ADD COLUMN private  boolean NOT NULL DEFAULT false;

-- The credentials that exist take the address their provider has today. Forced row-level security hides the rows of
-- every tenant from the owner too (ADR 0026), so it is lifted on the tables involved and put back in this transaction;
-- the row triggers are off meanwhile, so that updated_at keeps its value and nothing is notified per row. The two
-- columns are new: no binary of an earlier schema reads them.
ALTER TABLE pandokos.provider_credential NO FORCE ROW LEVEL SECURITY;
ALTER TABLE pandokos.provider_endpoint   NO FORCE ROW LEVEL SECURITY;
ALTER TABLE pandokos.provider            NO FORCE ROW LEVEL SECURITY;
ALTER TABLE pandokos.provider_credential DISABLE TRIGGER USER;
DO $$
BEGIN
    UPDATE pandokos.provider_credential c SET base_url = e.base_url, private = e.private
      FROM pandokos.provider p JOIN pandokos.provider_endpoint e ON e.provider_id = p.id AND e.is_default
     WHERE p.name = c.provider;
END
$$;
ALTER TABLE pandokos.provider_credential ENABLE TRIGGER USER;
ALTER TABLE pandokos.provider            FORCE ROW LEVEL SECURITY;
ALTER TABLE pandokos.provider_endpoint   FORCE ROW LEVEL SECURITY;
ALTER TABLE pandokos.provider_credential FORCE ROW LEVEL SECURITY;

-- As in 0003, and the address: what a statement gives for it is not taken.
CREATE OR REPLACE FUNCTION pandokos.provider_credential_guard() RETURNS trigger
    LANGUAGE plpgsql
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_base_url text;
    v_private  boolean;
BEGIN
    IF TG_OP = 'INSERT' THEN
        IF NEW.state <> 'active' THEN
            RAISE EXCEPTION 'a credential is created in state active' USING ERRCODE = 'check_violation';
        END IF;
        NEW.rotated_at := NULL;
        NEW.state_changed_at := now();
    ELSE
        IF NEW.provider <> OLD.provider THEN
            RAISE EXCEPTION 'the provider of a credential is immutable' USING ERRCODE = 'check_violation';
        END IF;
        NEW.rotated_at := OLD.rotated_at;
        NEW.state_changed_at := OLD.state_changed_at;
        NEW.base_url := OLD.base_url;
        NEW.private := OLD.private;
        IF OLD.state = 'revoked' THEN
            IF NEW.state <> 'revoked' OR NEW.secret IS NOT NULL THEN
                RAISE EXCEPTION 'a revoked credential stays revoked' USING ERRCODE = 'check_violation';
            END IF;
            IF NEW.is_default AND NOT OLD.is_default THEN
                RAISE EXCEPTION 'a revoked credential cannot become the default' USING ERRCODE = 'check_violation';
            END IF;
            RETURN NEW;
        END IF;
        IF NEW.state <> OLD.state THEN
            NEW.state_changed_at := now();
        END IF;
        IF NEW.state = 'revoked' THEN
            NEW.secret := NULL;
            RETURN NEW;
        END IF;
        IF NEW.secret IS NULL THEN
            RAISE EXCEPTION 'only a revocation removes the secret' USING ERRCODE = 'check_violation';
        END IF;
        IF NEW.secret = OLD.secret THEN
            RETURN NEW;
        END IF;
        NEW.rotated_at := now();
        IF NEW.validated_at IS NOT DISTINCT FROM OLD.validated_at THEN
            NEW.validated_at := NULL;
        END IF;
    END IF;
    SELECT e.base_url, e.private INTO v_base_url, v_private
      FROM pandokos.provider p JOIN pandokos.provider_endpoint e ON e.provider_id = p.id AND e.is_default
     WHERE p.name = NEW.provider;
    NEW.base_url := COALESCE(v_base_url, '');
    NEW.private := COALESCE(v_private, false);
    RETURN NEW;
END
$$;

-- Everybody who reads the metadata sees the address; no runtime role may write it.
GRANT SELECT (base_url, private) ON pandokos.provider_credential TO pandokos_admin;
CREATE OR REPLACE VIEW pandokos.provider_credential_metadata
    WITH (security_invoker = true, security_barrier = true) AS
SELECT c.tenant_id, c.id, c.provider, c.label, c.description, c.state, c.is_default, c.key_version, c.fingerprint,
       c.hint, c.expires_at, c.validated_at, c.rotated_at, c.state_changed_at, c.state_changed_by, c.state_reason,
       c.created_at, c.updated_at, c.base_url, c.private
  FROM pandokos.provider_credential c;
