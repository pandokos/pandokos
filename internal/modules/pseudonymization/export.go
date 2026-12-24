package pseudonymization

// The kinds of the tenant export that the module contributes: its policies, without their content, and the service
// accounts bound to them. Nothing of the vault is exported.

import "github.com/pandokos/pandokos/internal/kernel/tenantexport"

// exportKinds follow the broker's, the last of which has the order 180. Both are plain lists: a line of a file is an
// item of the answer of the operation, so it holds what a reader of the policies reads and no term, expression or
// value.
var exportKinds = []tenantexport.Kind{
	{Name: "pseudonymization_policy", File: "pseudonymization_policies.ndjson", Def: "pseudonymization_policy", Order: 190, List: "listPolicies"},
	{Name: "pseudonymization_binding", File: "pseudonymization_bindings.ndjson", Def: "pseudonymization_binding", Order: 200, List: "listPolicyBindings"},
}
