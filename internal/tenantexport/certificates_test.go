package tenantexport_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/tenantexport"
	"github.com/pandokos/pandokos/test/testutil"
)

// TestCertificateKinds is T-1330: the export has the two members of sprint 8.3 (certificate_scopes.ndjson and
// certificate_mappings.ndjson), each in the manifest with its count and digest, each with an entry of the schema
// that names the members of the API's resource; the version of the format stays 1; and a refusal of either read
// names the permission.
func TestCertificateKinds(t *testing.T) {
	want := map[string]string{"certificate_scope": "certificate_scopes.ndjson", "certificate_mapping": "certificate_mappings.ndjson"}

	t.Run("the kinds", func(t *testing.T) {
		got := map[string]tenantexport.Kind{}
		order := map[string]int{}
		for i, k := range tenantexport.Kinds {
			got[k.Name] = k
			order[k.Name] = i
		}
		for name, file := range want {
			k, ok := got[name]
			if !ok || k.File != file || k.Def != name {
				t.Errorf("the kind %s is %+v, want the file %s and the schema entry %s", name, k, file, name)
			}
		}
		if order["certificate_scope"] >= order["certificate_mapping"] {
			t.Error("the mappings are written before the scopes they name")
		}
		if last := tenantexport.Kinds[len(tenantexport.Kinds)-1].Name; last != "audit_event" {
			t.Errorf("the last kind is %s: the log stays last, so that its head is read after everything else", last)
		}
	})

	t.Run("a file of each, with the pages of the list", func(t *testing.T) {
		f := newFakeAPI(t)
		dir := filepath.Join(t.TempDir(), "export")
		m, err := export(t, f, dir, fixedNow.AddDate(0, 0, -1))
		if err != nil {
			t.Fatal(err)
		}
		if m.Version != 1 || m.Format != "pandokos-tenant-export" {
			t.Errorf("the manifest is %s version %d, want version 1 of the same format (members are added)", m.Format, m.Version)
		}
		for name, file := range want {
			var entry *tenantexport.ManifestFile
			for i := range m.Files {
				if m.Files[i].Name == file {
					entry = &m.Files[i]
				}
			}
			if entry == nil || entry.Kind != name || entry.Records != 5 {
				t.Errorf("the manifest entry of %s is %+v, want 5 records", file, entry)
				continue
			}
			if got, wantLines := lines(t, filepath.Join(dir, file)), f.items[listKinds[name]]; strings.Join(got, "\n") != strings.Join(wantLines, "\n") {
				t.Errorf("%s holds %v, want %v", file, got, wantLines)
			}
		}
		for _, op := range []string{"/certificate-scopes", "/certificate-mappings"} {
			if f.countRequests(op) == 0 {
				t.Errorf("no request to %s", op)
			}
		}
	})

	t.Run("a refusal names the permission and leaves no manifest", func(t *testing.T) {
		for _, c := range []struct{ op, perm string }{{"listTenantCertificateScopes", "certificate_mapping:read"}, {"listCertificateMappings", "certificate_mapping:read"}} {
			f := newFakeAPI(t)
			f.forbid[c.op] = "403"
			dir := filepath.Join(t.TempDir(), "export")
			_, err := export(t, f, dir, fixedNow.AddDate(0, 0, -1))
			if err == nil || !strings.Contains(err.Error(), c.perm) {
				t.Errorf("%s refused: the error is %v, want it to name %s", c.op, err, c.perm)
			}
			if _, statErr := os.Stat(filepath.Join(dir, "manifest.json")); statErr == nil {
				t.Errorf("%s refused: a manifest was written", c.op)
			}
		}
	})

	t.Run("the schema", func(t *testing.T) {
		var schema map[string]any
		if err := json.Unmarshal(tenantexport.Schema, &schema); err != nil {
			t.Fatal(err)
		}
		defs, _ := schema["$defs"].(map[string]any)
		resource := func(name string) map[string]any {
			t.Helper()
			ref, _ := defs[name].(map[string]any)
			if ref == nil {
				t.Fatalf("no $defs entry %s", name)
			}
			if r, ok := ref["$ref"].(string); ok {
				ref, _ = defs[strings.TrimPrefix(r, "#/$defs/")].(map[string]any)
			}
			props, _ := ref["properties"].(map[string]any)
			if props == nil {
				t.Fatalf("%s has no properties: %v", name, ref)
			}
			return props
		}
		for name, members := range map[string][]string{
			"certificate_scope":   {"id", "tenant_id", "kind", "pattern", "description", "enabled", "created_at"},
			"certificate_mapping": {"id", "scope_id", "identity", "service_account_id", "description", "created_at"},
		} {
			props := resource(name)
			for _, m := range members {
				if props[m] == nil {
					t.Errorf("%s has no member %s", name, m)
				}
			}
		}
		if v, _ := schema["properties"].(map[string]any)["version"].(map[string]any); v["const"] != float64(1) {
			t.Errorf("the version member is %v, want the constant 1", v)
		}
		blob, _ := os.ReadFile(filepath.Join(testutil.RepoRoot(t), "docs", "reference", "tenant-export.v1.schema.json"))
		if string(blob) != string(tenantexport.Schema) {
			t.Error("the committed schema and the embedded one differ")
		}
	})
}
