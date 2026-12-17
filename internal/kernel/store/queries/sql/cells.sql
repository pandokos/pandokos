-- The pinned cell (sprint 8.3, section 5.2). CellOtherTenants runs with no tenant and no scope
-- (store.DB.Unscoped): the function counts the tenants besides the pinned one, in any state, and returns a number,
-- never a row.

-- name: CellOtherTenants :one
SELECT pandokos.cell_other_tenants(@pinned::uuid)::bigint AS other_tenants;

-- A cell pinned to an organization (sprint 13.4). The three questions run with no tenant and no scope
-- (store.DB.Unscoped); each is an identifier, a boolean or a number, never a row.

-- name: CellOrganizationOf :one
-- The organization of a tenant, for a cell still configured with the tenant of v0.4; NULL when the tenant is not
-- here or has no organization (the empty string, as the statements of the users answer for none).
SELECT COALESCE(pandokos.cell_organization_of(@tenant::uuid)::text, '')::text AS organization_id;

-- name: CellOrganizationHolds :one
SELECT pandokos.cell_organization_holds(@organization::uuid, @tenant::uuid)::boolean AS holds;

-- name: CellOutsideOrganization :one
SELECT pandokos.cell_outside_organization(@organization::uuid)::bigint AS outside;
