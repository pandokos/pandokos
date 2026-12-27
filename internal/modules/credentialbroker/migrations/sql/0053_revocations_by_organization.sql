-- pandokos:compatible-from 48
-- The take of a queued revocation looks at the organizations and not at their tenants: one that has two revocations in
-- flight is passed over, so that a service that does not answer leaves the senders to the others. The function keeps its
-- signature and what it answers, so a gateway of the previous schema calls it as before.

-- One due row of an active tenant, leased for longer than the longest request. The end of the lease is returned:
-- only the sender that holds it counts or finishes the attempt. The organizations are visited in random order, and
-- the tenants of each too, so that none keeps the others waiting. A row under a lease is one in flight, of any gateway:
-- an organization with two gives no other. They are counted without a lock, so gateways that take at the same moment
-- can pass the two by one each.
CREATE OR REPLACE FUNCTION pandokos.connection_revocation_take()
    RETURNS TABLE (tenant_id uuid, id uuid, lease_until timestamptz)
    LANGUAGE plpgsql SECURITY DEFINER
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_settings text[] := pandokos.definer_settings_off();
    v_prev     text := pg_catalog.current_setting('app.tenant_id', true);
    v_tenants  uuid[];
    v_due      uuid[]; -- the tenants of the organization with a due row
    v_flying   bigint; -- the rows of the organization under a lease
    v_held     bigint;
    v_waits    boolean;
    v_active   boolean;
    v_id       uuid;
    v_lease    timestamptz;
    t          uuid;
BEGIN
    <<organizations>>
    FOR v_tenants IN
        SELECT pg_catalog.array_agg(l.tenant_id ORDER BY pg_catalog.random())
          FROM (SELECT DISTINCT a.organization_id FROM pandokos.organization_oauth_application a) o
         CROSS JOIN LATERAL pandokos.organization_tenant_links(o.organization_id) l
         GROUP BY o.organization_id ORDER BY pg_catalog.random()
    LOOP
        v_due := '{}';
        v_flying := 0;
        FOREACH t IN ARRAY v_tenants LOOP
            PERFORM pg_catalog.set_config('app.tenant_id', t::text, true);
            SELECT pg_catalog.count(*) FILTER (WHERE r.lease_until > pg_catalog.now()),
                   COALESCE(pg_catalog.bool_or(r.next_at <= pg_catalog.now()
                                               AND (r.lease_until IS NULL OR r.lease_until <= pg_catalog.now())), false)
              INTO v_held, v_waits FROM pandokos.connection_revocation r;
            v_flying := v_flying + v_held;
            CONTINUE organizations WHEN v_flying >= 2;
            IF v_waits THEN
                v_due := v_due || t;
            END IF;
        END LOOP;
        FOREACH t IN ARRAY v_due LOOP
            PERFORM pg_catalog.set_config('pandokos.erasure', 'on', true);
            v_active := EXISTS (SELECT 1 FROM pandokos.tenant x WHERE x.id = t AND x.state = 'active');
            PERFORM pg_catalog.set_config('pandokos.erasure', 'off', true);
            CONTINUE WHEN NOT v_active;
            PERFORM pg_catalog.set_config('app.tenant_id', t::text, true);
            UPDATE pandokos.connection_revocation u SET lease_until = pg_catalog.now() + interval '90 seconds'
             WHERE u.id = (SELECT r.id FROM pandokos.connection_revocation r
                            WHERE r.next_at <= pg_catalog.now()
                              AND (r.lease_until IS NULL OR r.lease_until <= pg_catalog.now())
                            ORDER BY r.next_at LIMIT 1 FOR UPDATE SKIP LOCKED)
            RETURNING u.id, u.lease_until INTO v_id, v_lease;
            IF v_id IS NOT NULL THEN
                tenant_id := t;
                id := v_id;
                lease_until := v_lease;
                RETURN NEXT;
                EXIT organizations;
            END IF;
        END LOOP;
    END LOOP;
    PERFORM pg_catalog.set_config('app.tenant_id', COALESCE(v_prev, ''), true);
    PERFORM pandokos.definer_settings_restore(v_settings);
END
$$;
