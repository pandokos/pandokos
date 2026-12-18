package move_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/move"
	"github.com/pandokos/pandokos/test/fixture"
)

func snapshot(t *testing.T, dir string) map[string]string { t.Helper(); return bundleText(t, dir) }

// TestOrganizationRewrapChecksTheSecrets is part of T-1597: a source configuration that holds another key, and a
// sealed credential whose fingerprint does not match, leave the bundle as it was; no key-encryption key is in the
// bundle or in the report.
func TestOrganizationRewrapChecksTheSecrets(t *testing.T) {
	src, dst := newCell(t), newCell(t)
	src.w.Inst.Canaries.Add(fixture.ReadTrim(dst.w.DB.KEKFile(t)))
	dst.w.Inst.Canaries.Add(fixture.ReadTrim(src.w.DB.KEKFile(t)))
	org := src.organization(t, "rw-secret")

	t.Run("a key held by neither source nor destination changes nothing", func(t *testing.T) {
		dir := src.exportOrganization(t, org)
		before := snapshot(t, dir)
		if _, err := newCell(t).rewrapOrganization(t, dst, dir); err == nil {
			t.Fatal("a re-wrap with the wrong source key succeeded")
		}
		if !reflect.DeepEqual(before, snapshot(t, dir)) {
			t.Error("a refused re-wrap changed the bundle")
		}
	})

	t.Run("a fingerprint that does not match", func(t *testing.T) {
		dir := src.exportOrganization(t, org)
		var fp string
		if err := src.w.DB.Super(t).QueryRow(context.Background(), `SELECT fingerprint FROM pandokos.provider_credential WHERE tenant_id = $1::uuid LIMIT 1`, org.Tenants[0].ID).Scan(&fp); err != nil {
			t.Fatal(err)
		}
		m, _, err := move.ReadManifest(dir)
		if err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(dir, "tenants", org.Tenants[0].ID, "tables", "provider_credential.copy")
		b, _ := os.ReadFile(path)
		if !strings.Contains(string(b), fp) {
			t.Fatalf("the fingerprint %s is not in the file", fp)
		}
		tampered := strings.Replace(string(b), fp, strings.Repeat("0", 32), 1)
		if err := os.WriteFile(path, []byte(tampered), 0o600); err != nil {
			t.Fatal(err)
		}
		// The manifest is made to agree with the file, so that the fingerprint is what is refused.
		for i := range m.Tenants {
			for j := range m.Tenants[i].Files {
				if m.Tenants[i].TenantID == org.Tenants[0].ID && m.Tenants[i].Files[j].Table == "provider_credential" {
					m.Tenants[i].Files[j].SHA256 = sha256Hex(tampered)
				}
			}
		}
		if _, err := move.WriteManifest(dir, m); err != nil {
			t.Fatal(err)
		}
		before := snapshot(t, dir)
		if _, err := dst.rewrapOrganization(t, src, dir); err == nil {
			t.Fatal("a bundle whose secrets do not match their fingerprints was re-wrapped")
		}
		if !reflect.DeepEqual(before, snapshot(t, dir)) {
			t.Error("a refused re-wrap changed the bundle")
		}
	})

	dir := src.exportOrganization(t, org)
	rep, err := dst.rewrapOrganization(t, src, dir)
	if err != nil {
		t.Fatalf("rewrap: %v", err)
	}
	if rep.SecretsChecked == 0 {
		t.Errorf("no sealed secret was opened: %+v", rep)
	}
	out, _ := json.Marshal(rep)
	files := append(bundleBytes(snapshot(t, dir)), out)
	src.w.Inst.Canaries.Scan(t, "the report and the bundle", files...)
	dst.w.Inst.Canaries.Scan(t, "the report and the bundle (destination canaries)", files...)
}
