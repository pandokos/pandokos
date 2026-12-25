package pseudonymization

// The kinds of the tenant export that the module contributes: its policies, without their content, and the service
// accounts bound to them; and, only in an export that asks for the vault, its settings, its scopes and its values.

import (
	"context"
	"time"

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

const (
	// scopesPerRequest is how many scopes one request for values names: the most that the operation takes.
	scopesPerRequest = 100
	// valuesIdleLimit is how long the answer of a request for values may stay silent.
	valuesIdleLimit = 2 * time.Minute
)

// writeValues copies the values of the scopes that listScopes gives, a page of them for each request: the server
// ends a request after a time, so no request is for a whole vault. A large one may take longer than a limit that
// the HTTP client sets on one request, which counts the reading of the answer: the values are read with a client
// that has none, and a limit on silence. A client with a limit on silence of its own keeps it, and the shorter of
// the two ends the request.
func writeValues(ctx context.Context, c *adminapi.Client, tenant string, w *tenantexport.File, _ *tenantexport.Manifest, _ tenantexport.Window) error {
	patient := *c
	if c.HTTP != nil {
		h := *c.HTTP
		h.Timeout = 0
		patient.HTTP = &h
	}
	ask := func(names []string) error {
		return tenantexport.CopyStream(ctx, w, "exportVaultValues", valuesIdleLimit,
			func(ctx context.Context) (*adminapi.StreamBody, error) {
				return patient.ExportVaultValues(ctx, adminapi.ExportVaultValuesInput{Tenant: tenant,
					Body: adminapi.VaultValuesRequest{Scopes: names}})
			})
	}
	asked := false
	for in := (adminapi.ListScopesInput{Tenant: tenant, Limit: scopesPerRequest}); ; {
		page, err := c.ListScopes(ctx, in)
		if err != nil {
			return tenantexport.ReadError("listScopes", err)
		}
		var names []string
		for _, x := range page.Items {
			// A scope that was erased whole has no name and holds nothing.
			if x.Name != "" {
				names = append(names, x.Name)
			}
		}
		if len(names) > 0 {
			if err := ask(names); err != nil {
				return err
			}
			asked = true
		}
		if page.NextCursor == "" || page.NextCursor == in.Cursor {
			break
		}
		in.Cursor = page.NextCursor
	}
	if asked {
		return nil
	}
	// No scope has a name: the request for every scope writes nothing, and is where the permission is checked.
	return ask(nil)
}
