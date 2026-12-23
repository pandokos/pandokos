package credentialbroker

import (
	"context"
	"math"

	"github.com/pandokos/pandokos/internal/kernel/move"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/modules/credentialbroker/queries"
)

// erase deletes the connections of the tenant of the session, whose credentials, grants, started consents and access
// lists go with them, the queued revocations, unsent, and one batch of the records of its calls; it returns how many records are left, at most batch. The deleter
// calls it in every step after the deletion has begun, so the sealed values are gone before the tenant's data key is.
func erase(ctx context.Context, tx store.Tx, batch int) (int64, error) {
	q := queries.New(tx)
	if _, err := q.EraseTenantConnections(ctx); err != nil {
		return 0, err
	}
	if _, err := q.EraseTenantConnectionRevocations(ctx); err != nil {
		return 0, err
	}
	size := int32(min(batch, math.MaxInt32)) //nolint:gosec // bounded above; the deleter's batch is positive
	if _, err := q.EraseTenantConnectionCalls(ctx, size); err != nil {
		return 0, err
	}
	return q.CountConnectionCallsUpTo(ctx, size)
}

// movedTables are the tables of a tenant that the move carries, in the order of their import: after the data key
// and the service accounts, which they name. The rows travel as they are: a sealed credential opens at the
// destination because the data key travels too. A started consent and a queued revocation stay: the first returns to
// the address of the cell it was started in, the second is told to the service from there or not at all.
var movedTables = []move.Table{
	{Name: "connection", Class: move.ClassRecord,
		Export: "COPY (SELECT * FROM pandokos.connection WHERE " + move.ByTenant + " ORDER BY tenant_id, id) TO STDOUT",
		Import: "COPY pandokos.connection FROM STDIN",
		Delete: "DELETE FROM pandokos.connection WHERE " + move.ByTenant,
		Count:  "SELECT count(*) FROM pandokos.connection WHERE " + move.ByTenant,
		Order:  62},
	{Name: "connection_credential", Class: move.ClassRecord,
		Export: "COPY (SELECT * FROM pandokos.connection_credential WHERE " + move.ByTenant + " ORDER BY tenant_id, id) TO STDOUT",
		Import: "COPY pandokos.connection_credential FROM STDIN",
		Delete: "DELETE FROM pandokos.connection_credential WHERE " + move.ByTenant,
		Count:  "SELECT count(*) FROM pandokos.connection_credential WHERE " + move.ByTenant,
		Order:  64},
	{Name: "connection_service_account", Class: move.ClassRecord,
		Export: "COPY (SELECT * FROM pandokos.connection_service_account WHERE " + move.ByTenant + " ORDER BY tenant_id, connection_id, service_account_id) TO STDOUT",
		Import: "COPY pandokos.connection_service_account FROM STDIN",
		Delete: "DELETE FROM pandokos.connection_service_account WHERE " + move.ByTenant,
		Count:  "SELECT count(*) FROM pandokos.connection_service_account WHERE " + move.ByTenant,
		Order:  66},
	{Name: "connection_grant", Class: move.ClassRecord,
		Export: "COPY (SELECT * FROM pandokos.connection_grant WHERE " + move.ByTenant + " ORDER BY tenant_id, connection_id) TO STDOUT",
		Import: "COPY pandokos.connection_grant FROM STDIN",
		Delete: "DELETE FROM pandokos.connection_grant WHERE " + move.ByTenant,
		Count:  "SELECT count(*) FROM pandokos.connection_grant WHERE " + move.ByTenant,
		Order:  67},
	{Name: "connection_call", Class: move.ClassRecord,
		Export: "COPY (SELECT * FROM pandokos.connection_call WHERE " + move.ByTenant + " ORDER BY tenant_id, id) TO STDOUT",
		Import: "COPY pandokos.connection_call FROM STDIN",
		Delete: "DELETE FROM pandokos.connection_call WHERE " + move.ByTenant,
		Count:  "SELECT count(*) FROM pandokos.connection_call WHERE " + move.ByTenant,
		Order:  68},
	{Name: "connection_consent", Class: move.ClassExcluded,
		Delete: "DELETE FROM pandokos.connection_consent WHERE " + move.ByTenant,
		Count:  "SELECT count(*) FROM pandokos.connection_consent WHERE " + move.ByTenant,
		Order:  65},
	{Name: "connection_revocation", Class: move.ClassExcluded,
		Delete: "DELETE FROM pandokos.connection_revocation WHERE " + move.ByTenant,
		Count:  "SELECT count(*) FROM pandokos.connection_revocation WHERE " + move.ByTenant,
		Order:  69},
}

// movedOrganizationTables are the tables of an organization that the move carries: after the records of its secrets,
// which the applications name, and before the connections that name the applications. The secret itself is the
// kernel's and is wrapped for the destination by it.
var movedOrganizationTables = []move.Table{
	{Name: "organization_oauth_application", Class: move.ClassRecord,
		Export: "COPY (SELECT * FROM pandokos.organization_oauth_application WHERE " + move.ByOrganization + " ORDER BY organization_id, id) TO STDOUT",
		Import: "COPY pandokos.organization_oauth_application FROM STDIN",
		Delete: "DELETE FROM pandokos.organization_oauth_application WHERE " + move.ByOrganization,
		Count:  "SELECT count(*) FROM pandokos.organization_oauth_application WHERE " + move.ByOrganization,
		Order:  840},
}

// movePart is the module's part of the move of an organization between cells.
func movePart() move.Part {
	return move.Part{Owner: Name, Tables: append([]move.Table(nil), movedTables...),
		OrganizationTables: append([]move.Table(nil), movedOrganizationTables...),
		Columns:            map[string][]string{"connection_credential": columnsCredential, "connection_grant": columnsGrant},
		CheckSecrets:       checkSecrets}
}
