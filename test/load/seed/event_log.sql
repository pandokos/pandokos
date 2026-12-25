-- Events $2 to $3 of the log of the tenant $1; those up to $4 were recorded 48 hours ago. Run with the triggers off.
INSERT INTO pandokos.outbox_event (tenant_id, seq, id, type, subject, occurred_at, recorded_at, data)
SELECT $1::uuid, g, pandokos.uuid_v7(), 'io.pandokos.usage.recorded.v1', md5(g::text), t.at, t.at,
    jsonb_build_object('record_id', pandokos.uuid_v7(), 'request_id', md5(g::text), 'duration_ms', 1, 'provider', 'openai',
        'api_family', 'openai', 'operation', 'chat.completions', 'model', 'model-1', 'outcome', 'ok',
        'usage', jsonb_build_object('input_tokens', 100, 'output_tokens', 50, 'input_source', 'provider', 'output_source', 'provider'))
FROM generate_series($2::bigint, $3::bigint) g,
    LATERAL (SELECT CASE WHEN g <= $4::bigint THEN now() - interval '48 hours' ELSE now() END AS at) t
