-- Tenants $2 to $3 as copies of the tenant $1: only what the claim of the relay walks. Run with the triggers off.
INSERT INTO pandokos.tenant
SELECT (jsonb_populate_record(t, jsonb_build_object('id', md5('claim-' || g)::uuid, 'name', 'claim-' || g))).*
FROM pandokos.tenant t, generate_series($2::bigint, $3::bigint) g
WHERE t.id = $1::uuid
