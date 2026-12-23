package credentialbroker

// The kinds of the tenant export that the module contributes: its connections and the records of its calls.

import "github.com/pandokos/pandokos/internal/kernel/tenantexport"

// exportKinds follow the kernel's, the last of which has the order 160. Both are plain lists: a line of a file is an
// item of the answer of the operation, so it holds what a tenant reads and no secret.
var exportKinds = []tenantexport.Kind{
	{Name: "connection", File: "connections.ndjson", Def: "connection", Order: 170, List: "listConnections"},
	{Name: "connection_call", File: "connection_calls.ndjson", Def: "connection_call", Order: 180, List: "listConnectionCalls"},
}
