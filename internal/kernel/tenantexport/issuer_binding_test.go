package tenantexport_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/tenantexport"
	"github.com/pandokos/pandokos/test/testutil"
)

// TestIssuerBindingMembers is T-1355: the members of sprint 8.4 are in the export: the two members of the
// token issuer in token_issuers.ndjson, the flag (and only the flag) of the tenant's view of a platform-level
// registration in platform_issuers.ndjson, certificate_bound in usage_records.ndjson. The schema holds them and
// no member of a certificate credential; the files of the kinds of sprint 8.3 are no longer written; the version
// of the format stays 1.
func TestIssuerBindingMembers(t *testing.T) {
	t.Run("no kind of the certificate credential", func(t *testing.T) {
		for _, k := range allKinds() {
			if strings.Contains(k.Name, "certificate") || strings.Contains(k.File, "certificate") || strings.Contains(k.Def, "ertificate") {
				t.Errorf("the kind %+v of the certificate credential is still exported", k)
			}
		}
	})

	t.Run("the records carry the members", func(t *testing.T) {
		f := newFakeAPI(t)
		const authorities = "----" + "-BEGIN CERTIFICATE-----\\nMIIBfake\\n-----END CERTIFICATE-----\\n"
		f.items["listTokenIssuers"] = []string{
			`{"id":"ti-1","name":"a","require_certificate_binding":true,"client_certificate_authorities":"` + authorities + `","client_certificate_authority_info":[{"subject":"CN=ca","sha256":"` + strings.Repeat("ab", 32) + `"}]}`,
			`{"id":"ti-2","name":"b","require_certificate_binding":false,"client_certificate_authorities":"","client_certificate_authority_info":[]}`,
		}
		f.items["listTenantPlatformIssuers"] = []string{
			`{"id":"pi-1","name":"shared","require_certificate_binding":true}`,
			`{"id":"pi-2","name":"other","require_certificate_binding":false}`,
		}
		dir := filepath.Join(t.TempDir(), "export")
		m, err := export(t, f, dir, fixedNow.AddDate(0, 0, -1))
		if err != nil {
			t.Fatal(err)
		}
		if m.Version != 1 || m.Format != "pandokos-tenant-export" {
			t.Errorf("the manifest is %s version %d, want version 1", m.Format, m.Version)
		}
		for _, file := range []string{"certificate_scopes.ndjson", "certificate_mappings.ndjson"} {
			if _, err := os.Stat(filepath.Join(dir, file)); err == nil {
				t.Errorf("%s is still written", file)
			}
			for _, e := range m.Files {
				if e.Name == file {
					t.Errorf("the manifest lists %s", file)
				}
			}
		}
		decode := func(file string) []map[string]any {
			t.Helper()
			var out []map[string]any
			for _, l := range lines(t, filepath.Join(dir, file)) {
				var r map[string]any
				if err := json.Unmarshal([]byte(l), &r); err != nil {
					t.Fatalf("%s: %v", file, err)
				}
				out = append(out, r)
			}
			return out
		}
		ti := decode("token_issuers.ndjson")
		if len(ti) != 2 || ti[0]["require_certificate_binding"] != true || ti[1]["require_certificate_binding"] != false ||
			!strings.Contains(ti[0]["client_certificate_authorities"].(string), "BEGIN CERTIFICATE") || ti[1]["client_certificate_authorities"] != "" {
			t.Errorf("token_issuers.ndjson: %v", ti)
		}
		if info, _ := ti[0]["client_certificate_authority_info"].([]any); len(info) != 1 {
			t.Errorf("the description of the bundle is not in the export: %v", ti[0])
		}
		pi := decode("platform_issuers.ndjson")
		if len(pi) != 2 || pi[0]["require_certificate_binding"] != true || pi[1]["require_certificate_binding"] != false {
			t.Errorf("platform_issuers.ndjson: %v", pi)
		}
		for _, r := range pi {
			if _, has := r["client_certificate_authorities"]; has {
				t.Errorf("the tenant's view of a platform registration exports the authorities: %v", r)
			}
		}
	})

	t.Run("the schema", func(t *testing.T) {
		var schema map[string]any
		if err := json.Unmarshal(tenantexport.Schema, &schema); err != nil {
			t.Fatal(err)
		}
		defs, _ := schema["$defs"].(map[string]any)
		props := func(name string) map[string]any {
			t.Helper()
			def, _ := defs[name].(map[string]any)
			if def == nil {
				t.Fatalf("no $defs entry %s", name)
			}
			p, _ := def["properties"].(map[string]any)
			if p == nil {
				t.Fatalf("%s has no properties", name)
			}
			return p
		}
		for name, members := range map[string][]string{
			"TokenIssuer":          {"require_certificate_binding"}, // the tenant sees the metadata of its organization's issuer (sprint 13.2)
			"TenantPlatformIssuer": {"require_certificate_binding"},
			"UsageRecord":          {"certificate_bound"},
		} {
			p := props(name)
			for _, m := range members {
				if p[m] == nil {
					t.Errorf("%s has no member %s", name, m)
				}
			}
		}
		if p := props("TokenIssuer"); p["client_certificate_authorities"] != nil {
			t.Error("the tenant's view of an issuer of its organization has the authorities in the schema")
		}
		if p := props("TenantPlatformIssuer"); p["client_certificate_authorities"] != nil {
			t.Error("the tenant's view of a platform registration has the authorities in the schema")
		}
		for name := range defs {
			if strings.HasPrefix(name, "Certificate") && name != "CertificateAuthorityInfo" {
				t.Errorf("the schema still defines %s", name)
			}
		}
		if blob, _ := json.Marshal(schema); strings.Contains(string(blob), "certificate_scope") || strings.Contains(string(blob), "certificate_mapping") {
			t.Error("the schema still names a scope or a mapping")
		}
		if v, _ := schema["properties"].(map[string]any)["version"].(map[string]any); v["const"] != float64(1) {
			t.Errorf("the version member is %v, want the constant 1", v)
		}
		committed, err := os.ReadFile(filepath.Join(testutil.RepoRoot(t), "docs", "reference", "tenant-export.v1.schema.json"))
		if err != nil || string(committed) != string(tenantexport.Schema) {
			t.Errorf("the committed schema and the embedded one differ (%v)", err)
		}
	})
}
