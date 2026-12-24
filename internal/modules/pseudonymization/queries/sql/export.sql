-- Statements of the export of the text of protected calls: what a tenant wrote, and the destination of its
-- organization. No statement of the administration reads a sealed header.

-- name: GetExport :one
-- What the gateway needs, in one statement: the export of the tenant of the session and the destination of its
-- organization with the record of its headers, so that an address and its headers are of one write. Every column is
-- null when there is no such row.
SELECT s.export_enabled, s.export_endpoint, s.export_headers, s.export_headers_key_version,
       o.id AS organization_record, o.endpoint AS organization_endpoint, o.headers_set AS organization_headers_set,
       coalesce(r.org::text, '')::text AS record_organization, coalesce(r.version::integer, 0)::integer AS record_key_version,
       r.sealed::bytea AS record_sealed
  FROM (SELECT 1) AS one
  LEFT JOIN pandokos.pseudonymization_settings s ON true
  LEFT JOIN pandokos.pseudonymization_organization_export o ON o.organization_id = pandokos.tenant_organization_id()
  LEFT JOIN LATERAL pandokos.tenant_organization_secret(o.id, 'pseudonymization/export-headers') AS r(org, version, sealed) ON true;

-- name: GetExportSettings :one
-- The same for the administration, which says whether there are headers and reads none.
SELECT s.export_enabled, s.export_endpoint, (s.export_headers_key_version IS NOT NULL)::boolean AS headers_set,
       o.endpoint AS organization_endpoint, o.headers_set AS organization_headers_set
  FROM (SELECT 1) AS one
  LEFT JOIN pandokos.pseudonymization_settings s ON true
  LEFT JOIN pandokos.pseudonymization_organization_export o ON o.organization_id = pandokos.tenant_organization_id();

-- name: UpdateExport :exec
-- The sealed headers are not read, so they cannot be carried: one statement leaves them, the other replaces them.
-- name: UpdateExport :exec
UPDATE pandokos.pseudonymization_settings
   SET export_enabled = sqlc.arg(enabled)::boolean, export_endpoint = sqlc.narg(endpoint)::text, updated_at = now();

-- name: UpdateExportAndHeaders :exec
-- Null headers remove them.
UPDATE pandokos.pseudonymization_settings
   SET export_enabled = sqlc.arg(enabled)::boolean, export_endpoint = sqlc.narg(endpoint)::text,
       export_headers = sqlc.narg(headers)::bytea, export_headers_key_version = sqlc.narg(key_version)::integer,
       updated_at = now();

-- name: LockOrganizationExport :one
SELECT e.id, e.endpoint, e.headers_set, e.updated_at FROM pandokos.pseudonymization_organization_export e FOR UPDATE;

-- name: GetOrganizationExport :one
SELECT e.id, e.endpoint, e.headers_set, e.updated_at FROM pandokos.pseudonymization_organization_export e;

-- name: NewOrganizationExportID :one
SELECT pandokos.uuid_v7()::uuid AS id;

-- name: InsertOrganizationExport :one
INSERT INTO pandokos.pseudonymization_organization_export (organization_id, id, endpoint, headers_set)
VALUES (sqlc.arg(organization_id), sqlc.arg(id), sqlc.arg(endpoint)::text, sqlc.arg(headers_set)::boolean)
RETURNING updated_at;

-- name: UpdateOrganizationExport :one
UPDATE pandokos.pseudonymization_organization_export
   SET endpoint = sqlc.arg(endpoint)::text, headers_set = sqlc.arg(headers_set)::boolean, updated_at = now()
RETURNING updated_at;
