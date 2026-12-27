package move

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

const (
	orgSampleID    = "01a24268-d6f1-71d6-a088-33ad3ed67193"
	tenantSampleID = "01a24268-d6f1-71d6-a088-33ad3ed67194"
)

func sampleOrganizationManifest() *Manifest {
	at := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	return &Manifest{
		Format: ManifestFormat, Version: ManifestVersion,
		OrganizationID: orgSampleID, OrganizationName: "acme", CreatedAt: at,
		Source: Source{CellName: "pool", PandokosVersion: "0.9.0",
			Schema: []LedgerRow{{Version: 27, Name: "0027_x", Checksum: strings.Repeat("a", 64)}}},
		Organization: OrganizationFiles{
			Files:     []File{{Table: "organization", Class: ClassRecord, File: "organization/tables/organization.copy", Rows: 1, SHA256: strings.Repeat("b", 64)}},
			AuditHead: AuditHead{Seq: 3, Hash: strings.Repeat("c", 64), AnchorSeq: 1}, EventHead: 9,
		},
		Tenants: []TenantFiles{{
			TenantID: tenantSampleID, TenantName: "acme-eu", State: "suspended",
			Files:     []File{{Table: "tenant", Class: ClassRecord, File: "tenants/" + tenantSampleID + "/tables/tenant.copy", Rows: 1, SHA256: strings.Repeat("d", 64)}},
			AuditHead: AuditHead{Seq: 7, Hash: strings.Repeat("e", 64), AnchorSeq: 1},
			Usage:     UsageRange{FirstMonth: "2026-09", LastMonth: "2026-11"},
		}},
		Keys: Keys{Provider: "local", OrganizationKeys: "installation", KEKVersions: []string{"local-0123456789abcdef"}, KeyVersions: []int32{1, 2}},
	}
}

func orgWrite(t *testing.T, text string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "manifest.json"), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

func orgEdited(t *testing.T, f func(m map[string]any)) string {
	t.Helper()
	b, err := json.Marshal(sampleOrganizationManifest())
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	f(m)
	out, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

// TestOrganizationManifest is T-1594: a manifest of an organization reads back equal with the digest of its file; the
// paths accepted are the organization's and each tenant's; a manifest of pandokos-tenant-move is refused by name.
func TestOrganizationManifest(t *testing.T) {
	if ManifestFormat != "pandokos-organization-move" || ManifestVersion != 1 {
		t.Fatalf("the format is %q version %d, want pandokos-organization-move version 1", ManifestFormat, ManifestVersion)
	}
	t.Run("round trip", func(t *testing.T) {
		dir := t.TempDir()
		want := sampleOrganizationManifest()
		sum, err := WriteManifest(dir, want)
		if err != nil {
			t.Fatalf("WriteManifest: %v", err)
		}
		got, sum2, err := ReadManifest(dir)
		if err != nil {
			t.Fatalf("ReadManifest: %v", err)
		}
		if !reflect.DeepEqual(got, want) || sum != sum2 || len(sum) != 64 {
			t.Errorf("read back %+v (digests %q %q), want %+v", got, sum, sum2, want)
		}
		b, _ := os.ReadFile(filepath.Join(dir, "manifest.json"))
		for _, name := range []string{`"organization_id"`, `"organization_name"`, `"organization"`, `"tenants"`, `"keys"`, `"audit_head"`, `"event_head"`, `"tenant_id"`, `"tenant_name"`, `"organization_keys"`, `"kek_versions"`, `"organization_key_versions"`} {
			if !strings.Contains(string(b), name) {
				t.Errorf("the manifest has no member %s", name)
			}
		}
	})

	t.Run("refuses a manifest of tenant-move by name", func(t *testing.T) {
		_, _, err := ReadManifest(orgWrite(t, orgEdited(t, func(m map[string]any) { m["format"] = "pandokos-tenant-move" })))
		if err == nil || !strings.Contains(err.Error(), "bundle of tenant-move: move the organization with organization-move") {
			t.Errorf("the error is %v, want the pointer to organization-move", err)
		}
	})

	tenantFile := func(m map[string]any) map[string]any {
		return m["tenants"].([]any)[0].(map[string]any)["files"].([]any)[0].(map[string]any)
	}
	orgFile := func(m map[string]any) map[string]any {
		return m["organization"].(map[string]any)["files"].([]any)[0].(map[string]any)
	}
	refused := map[string]func(m map[string]any){
		"another format":                                    func(m map[string]any) { m["format"] = "something-else" },
		"another version":                                   func(m map[string]any) { m["version"] = 2 },
		"an unknown field":                                  func(m map[string]any) { m["extra"] = true },
		"no organization ID":                                func(m map[string]any) { m["organization_id"] = "" },
		"an organization ID that is not":                    func(m map[string]any) { m["organization_id"] = "acme" },
		"no organization name":                              func(m map[string]any) { m["organization_name"] = "" },
		"an organization name with a control character":     func(m map[string]any) { m["organization_name"] = "acme\x1b[2J" },
		"an organization name with a line break at the end": func(m map[string]any) { m["organization_name"] = "acme\n" },
		"an organization name in capitals":                  func(m map[string]any) { m["organization_name"] = "Acme" },
		"an organization name of 64 characters":             func(m map[string]any) { m["organization_name"] = strings.Repeat("a", 64) },
		"no tenant name":                                    func(m map[string]any) { m["tenants"].([]any)[0].(map[string]any)["tenant_name"] = "" },
		"a tenant name with a control character": func(m map[string]any) {
			m["tenants"].([]any)[0].(map[string]any)["tenant_name"] = "acme\u009b31m"
		},
		"a tenant ID that is not one": func(m map[string]any) { m["tenants"].([]any)[0].(map[string]any)["tenant_id"] = "acme" },
		"a short digest":              func(m map[string]any) { orgFile(m)["sha256"] = "abc" },
		"an absolute path":            func(m map[string]any) { orgFile(m)["file"] = "/etc/passwd" },
		"a path out":                  func(m map[string]any) { orgFile(m)["file"] = "organization/tables/../../x.copy" },
		"a tenant's path for the organization": func(m map[string]any) {
			orgFile(m)["file"] = "tables/organization.copy"
		},
		"an organization's path for a tenant": func(m map[string]any) {
			tenantFile(m)["file"] = "organization/tables/tenant.copy"
		},
		"another tenant's directory": func(m map[string]any) {
			tenantFile(m)["file"] = "tenants/" + orgSampleID + "/tables/tenant.copy"
		},
		"a tenant's path with a name that is not an ID": func(m map[string]any) { tenantFile(m)["file"] = "tenants/acme/tables/tenant.copy" },
		"a path off tables":                             func(m map[string]any) { tenantFile(m)["file"] = "tenants/" + tenantSampleID + "/manifest.json" },
		"an unknown class":                              func(m map[string]any) { orgFile(m)["class"] = "other" },
		"a negative count":                              func(m map[string]any) { orgFile(m)["rows"] = -1 },
		"a table twice in the organization": func(m map[string]any) {
			o := m["organization"].(map[string]any)
			f := o["files"].([]any)
			o["files"] = append(f, f[0])
		},
		"a tenant twice": func(m map[string]any) {
			ts := m["tenants"].([]any)
			m["tenants"] = append(ts, ts[0])
		},
		"a month that is not one": func(m map[string]any) {
			m["tenants"].([]any)[0].(map[string]any)["usage"].(map[string]any)["first_month"] = "2026-13"
		},
		"a negative event head":                             func(m map[string]any) { m["organization"].(map[string]any)["event_head"] = -1 },
		"an unknown way of keeping the organization's keys": func(m map[string]any) { m["keys"].(map[string]any)["organization_keys"] = "somewhere" },
	}
	for name, f := range refused {
		t.Run("refuses "+name, func(t *testing.T) {
			if _, _, err := ReadManifest(orgWrite(t, orgEdited(t, f))); err == nil {
				t.Error("the manifest was accepted")
			}
		})
	}
	t.Run("tenants are ordered by ID", func(t *testing.T) {
		m := sampleOrganizationManifest()
		second := m.Tenants[0]
		second.TenantID = "01a24268-d6f1-71d6-a088-33ad3ed67190"
		second.TenantName = "acme-us"
		second.Files = []File{{Table: "tenant", Class: ClassRecord, File: "tenants/" + second.TenantID + "/tables/tenant.copy", Rows: 1, SHA256: strings.Repeat("d", 64)}}
		m.Tenants = append(m.Tenants, second)
		if _, err := WriteManifest(t.TempDir(), m); err == nil {
			t.Error("a manifest whose tenants are not ordered by ID was written")
		}
	})
}
