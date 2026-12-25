-- Records $2 to $3 of $4 of the ledger of the tenant $1, spread over the 364 days before an hour ago: twenty service
-- accounts, five models, a known cost. Run with the triggers off (session_replication_role = replica): no event.
INSERT INTO pandokos.usage_record (tenant_id, id, started_at, recorded_at, request_id, principal_kind, principal_id, key_id,
    credential_id, provider, api_family, operation, model, model_id, stream, outcome, duration_ms, input_source,
    output_source, input_tokens, output_tokens, cost_status, cost, currency, price_version_id, price_source, limit_state)
SELECT $1::uuid, pandokos.uuid_v7(), t.at, t.at + interval '1 second', md5(g::text), 'service_account',
    md5('account-' || (g % 20))::uuid::text, 'account-' || (g % 20), md5('credential')::uuid, 'openai', 'openai',
    'chat.completions', 'model-' || (g % 5), md5('model-' || (g % 5))::uuid, g % 2 = 0, 'ok', 1, 'provider', 'provider',
    100, 50, 'known', 0.000123, 'USD', md5('price')::uuid, 'catalogue', 'unlimited'
FROM generate_series($2::bigint, $3::bigint) g,
    LATERAL (SELECT now() - interval '1 hour' - g * (interval '364 days' / $4::bigint) AS at) t
