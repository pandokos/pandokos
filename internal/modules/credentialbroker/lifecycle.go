package credentialbroker

import (
	"context"

	"github.com/pandokos/pandokos/internal/kernel/move"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/modules/credentialbroker/queries"
)

// eraseConnections deletes the connections of the tenant of the session; their credentials and access lists go
// with them. The deleter calls it in every step after the deletion has begun, so the sealed credentials are gone
// before the tenant's data key is.
func eraseConnections(ctx context.Context, tx store.Tx, _ int) (int64, error) {
	_, err := queries.New(tx).EraseTenantConnections(ctx)
	return 0, err
}

// movedTables are the tables of a tenant that the move carries, in the order of their import: after the data key
// and the service accounts, which they name. The rows travel as they are: a sealed credential opens at the
// destination because the data key travels too.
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
}

// movePart is the module's part of the move of an organization between cells.
func movePart() move.Part {
	return move.Part{Owner: Name, Tables: append([]move.Table(nil), movedTables...)}
}
