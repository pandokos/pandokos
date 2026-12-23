package credentialbroker_test

// The two kinds of the tenant export that the module contributes (sprint 15.4, section 5.1): T-1840.

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/composition"
	"github.com/pandokos/pandokos/internal/kernel/tenantexport"
)

func TestExportKinds(t *testing.T) {
	t.Parallel()
	type kind struct {
		name, file, def, list string
		order                 int
	}
	var got []kind
	for _, k := range broker(t).ExportKinds() {
		if k.Write != nil || k.Stream != "" {
			t.Errorf("%s is not a plain list kind", k.Name)
		}
		got = append(got, kind{k.Name, k.File, k.Def, k.List, k.Order})
	}
	want := []kind{
		{"connection", "connections.ndjson", "connection", "listConnections", 170},
		{"connection_call", "connection_calls.ndjson", "connection_call", "listConnectionCalls", 180},
	}
	if !slices.Equal(got, want) {
		t.Fatalf("the kinds are %+v, want %+v", got, want)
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
	// The members a line may have that name a token: metadata of it, and the address it is obtained at.
	metadata := []string{"access_token_expires_at", "token_url"}
	for _, def := range []string{"connection", "connection_call"} {
		d, ok := schema.Defs[def]
		if !ok {
			t.Errorf("the schema has no definition %s", def)
			continue
		}
		seen := map[string]bool{}
		var members int
		var walk func(node any, path string)
		walk = func(node any, path string) {
			switch n := node.(type) {
			case []any:
				for _, v := range n {
					walk(v, path)
				}
			case map[string]any:
				if ref, ok := n["$ref"].(string); ok {
					name := ref[strings.LastIndexByte(ref, '/')+1:]
					if !seen[name] {
						seen[name] = true
						walk(schema.Defs[name], path)
						seen[name] = false
					}
				}
				props, _ := n["properties"].(map[string]any)
				for member, v := range props {
					members++
					lower := strings.ToLower(member)
					for _, bad := range []string{"secret", "sealed", "token", "verifier", "password", "cipher"} {
						if strings.Contains(lower, bad) && !slices.Contains(metadata, member) {
							t.Errorf("%s%s is a member of a line of %s", path, member, def)
						}
					}
					walk(v, path+member+".")
				}
				for k, v := range n {
					if k != "properties" && k != "$ref" {
						walk(v, path)
					}
				}
			}
		}
		walk(d, "")
		if members < 9 {
			t.Errorf("%s has %d members", def, members)
		}
	}
}
