-- $3 destinations for each of the tenants $1 to $2, due now, and their rows of the directory. The sealed secret is
-- never read by a claim. Run with the triggers off.
WITH d AS (
    INSERT INTO pandokos.event_destination (tenant_id, id, name, url, secret, secret_key_version, cursor_seq, next_attempt_at)
    SELECT md5('claim-' || g)::uuid, md5('destination-' || g || '-' || k)::uuid, 'claim-' || k, 'https://receiver.invalid/', decode(repeat('00', 32), 'hex'), 1, 0, now()
    FROM generate_series($1::bigint, $2::bigint) g, generate_series(1, $3::bigint) k
    RETURNING id, tenant_id
)
INSERT INTO pandokos.event_destination_directory (destination_id, tenant_id) SELECT id, tenant_id FROM d
