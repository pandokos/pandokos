-- A cell pinned to an organization (sprint 13.4). The two questions run with no tenant and no scope
-- (store.DB.Unscoped); each is a boolean or a number, never a row.

-- name: CellOrganizationHolds :one
SELECT pandokos.cell_organization_holds(@organization::uuid, @tenant::uuid)::boolean AS holds;

-- name: CellOutsideOrganization :one
SELECT pandokos.cell_outside_organization(@organization::uuid)::bigint AS outside;
