-- Statements of the connections' lifecycle: the records of calls, the stop from outside the tenant and the
-- connections that use an application.

-- name: ListConnectionCalls :many
-- The records of the session's tenant, newest first, from the position after (before_started_at, before_id).
SELECT c.id, c.started_at, c.request_id, c.connection_id, c.connection_name, c.actor_id, c.actor_name, c.key_id, c.method
  FROM pandokos.connection_call c
 WHERE c.tenant_id = pandokos.current_tenant_id()
   AND (sqlc.narg(from_at)::timestamptz IS NULL OR c.started_at >= sqlc.narg(from_at)::timestamptz)
   AND (sqlc.narg(to_at)::timestamptz IS NULL OR c.started_at < sqlc.narg(to_at)::timestamptz)
   AND (sqlc.narg(connection_name)::text IS NULL OR c.connection_name = sqlc.narg(connection_name)::text)
   AND (sqlc.narg(actor_id)::text IS NULL OR c.actor_id = sqlc.narg(actor_id)::text)
   AND (sqlc.narg(request_id)::text IS NULL OR c.request_id = sqlc.narg(request_id)::text)
   AND (sqlc.narg(before_id)::uuid IS NULL
        OR (c.started_at, c.id) < (sqlc.narg(before_started_at)::timestamptz, sqlc.narg(before_id)::uuid))
 ORDER BY c.started_at DESC, c.id DESC
 LIMIT sqlc.arg(page_size)::integer;

-- name: DeleteConnectionCallsBefore :execrows
-- One batch of the records of the session's tenant older than the retention, by the database's clock.
DELETE FROM pandokos.connection_call
 WHERE (tenant_id, id) IN (SELECT d.tenant_id, d.id FROM pandokos.connection_call d
                            WHERE d.started_at < now() - make_interval(hours => sqlc.arg(hours)::integer)
                            ORDER BY d.started_at LIMIT sqlc.arg(batch)::integer);

-- name: StopConnection :one
-- A stop by the platform or by the organization. No row means that the connection is already stopped from outside.
UPDATE pandokos.connection
   SET enabled = false, stopped_by = sqlc.arg(stopped_by)::text, stopped_reason = sqlc.arg(stopped_reason)::text,
       stopped_at = now()
 WHERE id = sqlc.arg(id)::uuid AND stopped_by IS NULL
RETURNING *;

-- name: ListOrganizationOAuthApplicationConnections :many
-- In a session of the organization: the connections of its tenants that use the application.
SELECT f.tenant_id::uuid AS tenant_id, f.connection_id::uuid AS connection_id, f.connection_name::text AS connection_name,
       f.enabled::boolean AS enabled, f.consented::boolean AS consented
  FROM pandokos.organization_oauth_application_connections(sqlc.arg(application_id)::uuid,
       sqlc.narg(after_tenant)::uuid, sqlc.narg(after_connection)::uuid, sqlc.arg(page_size)::integer) f;
