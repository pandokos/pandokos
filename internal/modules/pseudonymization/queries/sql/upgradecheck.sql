-- Statements of the check that is run before an upgrade. They read and change nothing, and use only columns that a
-- database holds both before and after the upgrade.

-- name: UpgradeCheckReadOnly :exec
-- The transaction writes nothing from here on.
SELECT pg_catalog.set_config('transaction_read_only', 'on', true);

-- name: UpgradeCheckPolicies :many
-- The two members that a later schema no longer has are read through the row as JSON: empty where there is no column.
SELECT p.id, p.name, p.kinds,
       coalesce(pg_catalog.to_jsonb(p) ->> 'ordinary_words', '')::text AS ordinary_words,
       coalesce(pg_catalog.to_jsonb(p) ->> 'labels', '')::text AS labels,
       p.patterns, p.terms, p.key_version, p.sealed, p.content_lost
  FROM pandokos.pseudonymization_policy p ORDER BY p.name COLLATE "C";

-- name: UpgradeCheckStoredLabels :many
-- The labels of the tenant's own that values are stored under. The label is not sealed; no value is read.
SELECT e.label, count(DISTINCT e.scope_id)::integer AS scopes, count(*)::integer AS held_values
  FROM pandokos.pseudonymization_entry e WHERE e.kind = 'other'
 GROUP BY e.label ORDER BY e.label COLLATE "C";

-- name: UpgradeCheckHasSettings :one
SELECT EXISTS (SELECT 1 FROM pandokos.pseudonymization_settings)::boolean AS has_settings;
