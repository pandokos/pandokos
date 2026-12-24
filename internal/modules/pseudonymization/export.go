package pseudonymization

// The kinds of the tenant export that the module contributes: its policies, without their content, and the service
// accounts bound to them; and, only in an export that asks for the vault, its settings, its scopes and its values.

import (
	"context"

	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/internal/kernel/tenantexport"
)

// vaultOption is the option of the export that asks for the vault.
const vaultOption = "vault"

// exportKinds follow the broker's, the last of which has the order 180. The two first are plain lists: a line of a
// file is an item of the answer of the operation, so it holds what a reader of the policies reads and no term,
// expression or value. The three of the vault need the permissions to manage it and, for the values, to export it.
var exportKinds = []tenantexport.Kind{
	{Name: "pseudonymization_policy", File: "pseudonymization_policies.ndjson", Def: "pseudonymization_policy", Order: 190, List: "listPolicies"},
	{Name: "pseudonymization_binding", File: "pseudonymization_bindings.ndjson", Def: "pseudonymization_binding", Order: 200, List: "listPolicyBindings"},
	{Name: "pseudonymization_settings", File: "pseudonymization_settings.json", Def: "pseudonymization_settings", Order: 210,
		Option: vaultOption, Write: writeSettings, Stream: "getPseudonymizationSettings"},
	{Name: "pseudonymization_scope", File: "pseudonymization_scopes.ndjson", Def: "pseudonymization_scope", Order: 220,
		Option: vaultOption, List: "listScopes"},
	{Name: "pseudonymization_value", File: "pseudonymization_values.ndjson", Def: "pseudonymization_value", Order: 230,
		Option: vaultOption, Write: writeValues, Stream: "exportVaultValues"},
}

// writeSettings writes the answer of the read of the settings, one line.
func writeSettings(ctx context.Context, c *adminapi.Client, tenant string, w *tenantexport.File, _ *tenantexport.Manifest, _ tenantexport.Window) error {
	path, err := tenantexport.PathOf("getPseudonymizationSettings", tenant)
	if err != nil {
		return err
	}
	raw, err := c.GetRaw(ctx, path, nil)
	if err != nil {
		return tenantexport.ReadError("getPseudonymizationSettings", err)
	}
	return w.Line(raw)
}

// writeValues copies the stream of the values. A large vault takes longer than the time that a client gives one
// request, which counts the reading of the answer: the values are read with a client that has none. The server ends
// a stream that lasts too long, and the context still ends this one.
func writeValues(ctx context.Context, c *adminapi.Client, tenant string, w *tenantexport.File, _ *tenantexport.Manifest, _ tenantexport.Window) error {
	patient := *c
	if c.HTTP != nil {
		h := *c.HTTP
		h.Timeout = 0
		patient.HTTP = &h
	}
	body, err := patient.ExportVaultValues(ctx, adminapi.ExportVaultValuesInput{Tenant: tenant})
	if err != nil {
		return tenantexport.ReadError("exportVaultValues", err)
	}
	return tenantexport.CopyLines(body, w, "exportVaultValues")
}
