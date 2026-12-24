-- The two rows of the audit log that the gateway writes through functions of the module: its role cannot write the
-- log itself.

-- name: RecordRestoration :exec
SELECT pandokos.pseudonymization_record_gateway_restoration(sqlc.arg(tenant_id)::uuid, sqlc.arg(request_id)::text,
       sqlc.arg(account)::text, sqlc.narg(scope_id)::uuid, sqlc.arg(operation)::text, sqlc.arg(tokens)::text[]);

-- name: RecordExemptTraffic :one
SELECT pandokos.pseudonymization_record_exempt_traffic(sqlc.arg(tenant_id)::uuid, sqlc.arg(account)::text,
       sqlc.arg(provider)::text, sqlc.arg(model)::text, sqlc.arg(day)::date)::boolean AS written;
