-- Rows $2 to $3 of the audit log of the tenant $1. Run with the triggers on: each row is sealed into the chain.
INSERT INTO pandokos.audit_event (tenant_id, actor_type, actor_name, action, resource_type, resource_id, outcome)
SELECT $1::uuid, 'platform', 'seed', 'tenant.update', 'tenant', $1::text, 'success'
FROM generate_series($2::bigint, $3::bigint) g
