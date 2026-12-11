-- The pinned cell (sprint 8.3, section 5.2). CellOtherTenants runs with no tenant and no scope
-- (store.DB.Unscoped): the function counts the tenants besides the pinned one, in any state, and returns a number,
-- never a row.

-- name: CellOtherTenants :one
SELECT pandokos.cell_other_tenants(@pinned::uuid)::bigint AS other_tenants;
