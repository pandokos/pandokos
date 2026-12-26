-- pandokos:compatible-from 46
-- The claim of the event relay gives the destinations in turn: the one that was claimed longest ago first, over all
-- the tenants, where it walked the tenants at random. A destination that always has work, behind a slow receiver,
-- cannot come back before the others that wait. The function keeps its signature, so a worker of the previous schema
-- calls it as before.

-- When the destination was last claimed; NULL: never. It is written by the claim alone.
ALTER TABLE pandokos.event_destination_directory ADD COLUMN claimed_at timestamptz;

-- In platform scope: gives the caller, for p_lease_seconds, up to p_limit destinations that are
-- not leased and either have a test request waiting, or are enabled, due, and have an event
-- after their cursor or a dead letter to replay.
-- It answers identifiers only. A lease that is not settled expires by itself: another worker
-- then delivers the same events again (at least once). Workers never wait for each other
-- (SKIP LOCKED).
-- It walks the destinations in turn until it has found p_limit; when little is due it walks them all. A destination can
-- be read in the session of its tenant only, and the sessions are what costs. So the first destination of a tenant that
-- the walk meets reads which destinations of that tenant have work, and the others are looked up in that answer: a
-- session for each tenant, and one for each destination that is claimed. Most tenants have nothing to send: two reads as
-- small as they can be find that out, before the one with the whole condition.
CREATE OR REPLACE FUNCTION pandokos.outbox_relay_claim(p_token uuid, p_lease_seconds integer, p_limit integer)
    RETURNS TABLE (tenant_id uuid, destination_id uuid)
    LANGUAGE plpgsql SECURITY DEFINER
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_settings text[] := pandokos.definer_settings_off();
    v_prev     text := pg_catalog.current_setting('app.tenant_id', true);
    v_left     integer := p_limit;
    v_work     text[]; -- by the number of the tenant: those of its destinations that have work; NULL: not read yet
    v_cursor   bigint;
    v_test     boolean;
    v_found    text;
    r          record;
BEGIN
    IF NOT pandokos.platform_scope() THEN
        RAISE EXCEPTION 'outbox_relay_claim needs the platform scope' USING ERRCODE = 'insufficient_privilege';
    END IF;
    IF p_token IS NULL OR p_lease_seconds IS NULL OR p_lease_seconds NOT BETWEEN 10 AND 600
       OR p_limit IS NULL OR p_limit NOT BETWEEN 1 AND 1000 THEN
        RAISE EXCEPTION 'invalid claim' USING ERRCODE = 'check_violation';
    END IF;
    FOR r IN SELECT d.tenant_id AS tenant, d.destination_id AS id, t.number
               FROM pandokos.event_destination_directory d
               JOIN (SELECT x.tenant_id, pg_catalog.row_number() OVER () AS number
                       FROM pandokos.event_destination_directory x GROUP BY x.tenant_id) t ON t.tenant_id = d.tenant_id
              ORDER BY d.claimed_at NULLS FIRST, d.destination_id LOOP
        IF v_work[r.number] IS NULL THEN
            v_work[r.number] := '';
            PERFORM pg_catalog.set_config('app.tenant_id', r.tenant::text, true);
            SELECT pg_catalog.min(y.cursor_seq),
                   pg_catalog.bool_or(y.test_requested_at IS NOT NULL
                                      AND (y.test_completed_at IS NULL OR y.test_completed_at < y.test_requested_at))
              INTO v_cursor, v_test
              FROM pandokos.event_destination y
             WHERE y.tenant_id = r.tenant
               AND (y.lease_until IS NULL OR y.lease_until <= pg_catalog.now())
               AND (y.test_requested_at IS NOT NULL OR (y.enabled AND y.next_attempt_at <= pg_catalog.now()));
            CONTINUE WHEN v_cursor IS NULL;
            IF NOT v_test THEN
                CONTINUE WHEN NOT (
                    SELECT COALESCE((SELECT s.last_seq FROM pandokos.outbox_stream s WHERE s.tenant_id = r.tenant), 0) > v_cursor
                           OR EXISTS (SELECT 1 FROM pandokos.outbox_dead_letter l
                                       WHERE l.tenant_id = r.tenant AND l.state = 'replay'));
            END IF;
            SELECT COALESCE(pg_catalog.string_agg(y.id::text, ' '), '')
              INTO v_found
              FROM pandokos.event_destination y
             WHERE y.tenant_id = r.tenant
               AND (y.lease_until IS NULL OR y.lease_until <= pg_catalog.now())
               AND ((y.test_requested_at IS NOT NULL
                     AND (y.test_completed_at IS NULL OR y.test_completed_at < y.test_requested_at))
                    OR (y.enabled AND y.next_attempt_at <= pg_catalog.now()
                        AND (y.cursor_seq < COALESCE((SELECT s.last_seq FROM pandokos.outbox_stream s WHERE s.tenant_id = r.tenant), 0)
                             OR EXISTS (SELECT 1 FROM pandokos.outbox_dead_letter l
                                         WHERE l.tenant_id = r.tenant AND l.destination_id = y.id AND l.state = 'replay'))));
            v_work[r.number] := v_found;
        END IF;
        CONTINUE WHEN pg_catalog.strpos(v_work[r.number], r.id::text) = 0;
        PERFORM pg_catalog.set_config('app.tenant_id', r.tenant::text, true);
        -- The whole condition again, on the row that is locked: another worker may have claimed or settled it since.
        PERFORM 1
           FROM pandokos.event_destination y
          WHERE y.tenant_id = r.tenant AND y.id = r.id
            AND (y.lease_until IS NULL OR y.lease_until <= pg_catalog.now())
            AND ((y.test_requested_at IS NOT NULL
                  AND (y.test_completed_at IS NULL OR y.test_completed_at < y.test_requested_at))
                 OR (y.enabled AND y.next_attempt_at <= pg_catalog.now()
                     AND (y.cursor_seq < COALESCE((SELECT s.last_seq FROM pandokos.outbox_stream s WHERE s.tenant_id = r.tenant), 0)
                          OR EXISTS (SELECT 1 FROM pandokos.outbox_dead_letter l
                                      WHERE l.tenant_id = r.tenant AND l.destination_id = y.id AND l.state = 'replay'))))
            FOR UPDATE SKIP LOCKED;
        CONTINUE WHEN NOT FOUND;
        UPDATE pandokos.event_destination u
           SET lease_token = p_token, lease_until = pg_catalog.now() + pg_catalog.make_interval(secs => p_lease_seconds)
         WHERE u.tenant_id = r.tenant AND u.id = r.id;
        UPDATE pandokos.event_destination_directory d SET claimed_at = pg_catalog.now() WHERE d.destination_id = r.id;
        tenant_id := r.tenant;
        destination_id := r.id;
        RETURN NEXT;
        v_left := v_left - 1;
        EXIT WHEN v_left <= 0;
    END LOOP;
    PERFORM pg_catalog.set_config('app.tenant_id', COALESCE(v_prev, ''), true);
    PERFORM pandokos.definer_settings_restore(v_settings);
END
$$;
