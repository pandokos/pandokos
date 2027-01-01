package pseudonymization_test

// The kinds of the tenant export that the module contributes: T-2076.

import (
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/composition"
	"github.com/pandokos/pandokos/internal/kernel/tenantexport"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization"
)

func TestExportKinds(t *testing.T) {
	t.Parallel()
	type kind struct {
		name, file, def, list, stream, option string
		order                                 int
	}
	of := func(kinds []tenantexport.Kind) (out []kind) {
		for _, k := range kinds {
			// A kind that an operation lists is written by the writer itself; the two others write their lines.
			if (k.Write != nil) != (k.List == "") || (k.Write != nil) != (k.Stream != "") {
				t.Errorf("%s: a list, or a writer with the operation of its line", k.Name)
			}
			out = append(out, kind{k.Name, k.File, k.Def, k.List, k.Stream, k.Option, k.Order})
		}
		return out
	}
	want := []kind{
		{"pseudonymization_policy", "pseudonymization_policies.ndjson", "pseudonymization_policy", "listPolicies", "", "", 190},
		{"pseudonymization_binding", "pseudonymization_bindings.ndjson", "pseudonymization_binding", "listPolicyBindings", "", "", 200},
		// Written only by an export that asks for the vault.
		{"pseudonymization_settings", "pseudonymization_settings.json", "pseudonymization_settings", "", "getPseudonymizationSettings", "vault", 210},
		{"pseudonymization_scope", "pseudonymization_scopes.ndjson", "pseudonymization_scope", "listScopes", "", "vault", 220},
		{"pseudonymization_value", "pseudonymization_values.ndjson", "pseudonymization_value", "", "exportVaultValues", "vault", 230},
	}
	m := pseudonymization.New(pseudonymization.Options{})
	first := m.ExportKinds()
	if got := of(first); !slices.Equal(got, want) {
		t.Fatalf("the kinds are %+v, want %+v", got, want)
	}
	// The list is a copy: a caller that changes it changes nothing of the module.
	first[0].Name = "changed"
	if got := of(m.ExportKinds()); !slices.Equal(got, want) {
		t.Errorf("after a change of the list the kinds are %+v", got)
	}

	all := slices.Clone(tenantexport.Kinds)
	for _, m := range composition.Declared() {
		all = append(all, m.ExportKinds()...)
	}
	orders, names, files := map[int]string{}, map[string]bool{}, map[string]bool{}
	for _, k := range all {
		if other := orders[k.Order]; other != "" {
			t.Errorf("the kinds %s and %s have the order %d", other, k.Name, k.Order)
		}
		if names[k.Name] || files[k.File] {
			t.Errorf("the kind %s or its file %s is there twice", k.Name, k.File)
		}
		orders[k.Order], names[k.Name], files[k.File] = k.Name, true, true
	}

	var schema struct {
		Defs map[string]any `json:"$defs"`
	}
	if err := json.Unmarshal(tenantexport.Schema, &schema); err != nil {
		t.Fatal(err)
	}
	// Every member that a line of an export without the option may hold, written out: none can hold a term, an expression, a value, a token or the
	// name of a scope. A member that is added fails here until somebody says what it holds. The names and the
	// description are of a policy and of a service account, and must hold no personal data.
	members := map[string][]string{
		"pseudonymization_policy": {"allow_count", "analyse", "bound_accounts", "content_lost", "created_at", "default", "description",
			"exempt_models", "kinds", "name", "pattern_count", "scope_required", "term_count", "unreadable", "unusable_reason", "updated_at",
			"usable", "version"},
		"pseudonymization_binding": {"exempt", "name", "policy", "service_account", "updated_at"},
	}
	for def, want := range members {
		if _, ok := schema.Defs[def]; !ok {
			t.Errorf("the schema has no definition %s", def)
			continue
		}
		got := map[string]bool{}
		var walk func(node any, path string, depth int)
		walk = func(node any, path string, depth int) {
			if depth > 20 {
				t.Fatalf("%s: the definition has no end at %s", def, path)
			}
			switch n := node.(type) {
			case []any:
				for _, v := range n {
					walk(v, path, depth+1)
				}
			case map[string]any:
				props, hasProps := n["properties"].(map[string]any)
				// An object that may hold other members than those it names could hold anything.
				if (hasProps || n["type"] == "object") && n["additionalProperties"] != false {
					t.Errorf("%s: the object at %q is not closed", def, path)
				}
				if ref, ok := n["$ref"].(string); ok {
					name := ref[strings.LastIndexByte(ref, '/')+1:]
					if _, ok := schema.Defs[name]; !ok {
						t.Errorf("%s: no definition %s", def, name)
					}
					walk(schema.Defs[name], path, depth+1)
				}
				for member, v := range props {
					got[path+member] = true
					walk(v, path+member+".", depth+1)
				}
				for k, v := range n {
					if k != "properties" && k != "$ref" {
						walk(v, path, depth+1)
					}
				}
			}
		}
		walk(schema.Defs[def], "", 0)
		if keys := slices.Sorted(maps.Keys(got)); !slices.Equal(keys, want) {
			t.Errorf("the members of a line of %s are %v, want %v", def, keys, want)
		}
	}
}
