-- pandokos:compatible-from 57
-- Release 1.0 reads no pseudonymization data of release 0.x. While the database holds a policy or a stored value,
-- this file stops and changes nothing: it neither converts nor deletes. With none, it takes out of the schema what
-- only 0.x used, so that no such row can be written again.

-- Forced row-level security hides the rows of every tenant from the owner too (ADR 0026): it is lifted on the two
-- tables for the count and put back. A stop rolls back the lifting too.
ALTER TABLE pandokos.pseudonymization_policy NO FORCE ROW LEVEL SECURITY;
ALTER TABLE pandokos.pseudonymization_entry  NO FORCE ROW LEVEL SECURITY;

DO $$
DECLARE
    v_items text[] := ARRAY[]::text[];
    v_n     bigint := 0;
    r       record;
BEGIN
    -- The owner sees no row of pandokos.tenant but inside an erasure: without this setting the loop would find no
    -- tenant and the file would never stop. It is set for the reading alone.
    PERFORM pg_catalog.set_config('pandokos.erasure', 'on', true);
    FOR r IN SELECT t.id, t.name,
                    (SELECT pg_catalog.count(*) FROM pandokos.pseudonymization_policy p WHERE p.tenant_id = t.id) AS policies,
                    (SELECT pg_catalog.count(*) FROM pandokos.pseudonymization_entry e WHERE e.tenant_id = t.id) AS stored
               FROM pandokos.tenant t ORDER BY t.name LOOP
        IF r.policies + r.stored > 0 THEN
            v_n := v_n + 1;
            IF v_n <= 20 THEN
                v_items := v_items || pg_catalog.format('tenant %s (%s): %s policies, %s stored values',
                                                        r.name, r.id, r.policies, r.stored);
            END IF;
        END IF;
    END LOOP;
    PERFORM pg_catalog.set_config('pandokos.erasure', '', true);
    IF v_n > 0 THEN
        RAISE EXCEPTION 'v1.0.0 does not read the pseudonymization data of release 0.x: % tenant(s) hold some', v_n
            USING ERRCODE = 'object_not_in_prerequisite_state', CONSTRAINT = 'pseudonymization_of_0x',
                  DETAIL = pg_catalog.array_to_string(v_items, E'\n'),
                  HINT = 'This step changed nothing, but the schema is past v0.7: restore the backup taken before migrate, start v0.7, remove the policies and the stored values (docs/operations/upgrade.md, "Pseudonymization data of 0.x"), then upgrade again.';
    END IF;
END
$$;

ALTER TABLE pandokos.pseudonymization_entry  FORCE ROW LEVEL SECURITY;
ALTER TABLE pandokos.pseudonymization_policy FORCE ROW LEVEL SECURITY;

ALTER TABLE pandokos.pseudonymization_policy
    DROP CONSTRAINT pseudonymization_policy_kinds_valid,
    ADD CONSTRAINT pseudonymization_policy_kinds_valid CHECK (kinds <@ ARRAY[
        'person', 'address', 'place', 'email', 'phone', 'card', 'bank_account', 'tax_code', 'vat',
        'identity_document', 'id_code', 'date', 'organization', 'account', 'secret', 'network_address', 'url',
        'coordinates', 'vehicle']::text[]),
    DROP COLUMN ordinary_words,
    DROP COLUMN labels;

ALTER TABLE pandokos.pseudonymization_entry
    DROP CONSTRAINT pseudonymization_entry_kind_valid,
    ADD CONSTRAINT pseudonymization_entry_kind_valid CHECK (kind IN (
        'name', 'address', 'place', 'email', 'phone', 'card', 'bank_account', 'tax_code', 'vat',
        'identity_document', 'id_code', 'date', 'organization', 'account', 'secret', 'network_address', 'url',
        'coordinates', 'vehicle', 'text', 'other'));
