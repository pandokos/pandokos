package tenantmove_test

import (
	"context"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/tenant"
	"github.com/pandokos/pandokos/internal/tenantmove"
)

func refusal(t *testing.T, err error) *tenantmove.Refusal {
	t.Helper()
	var r *tenantmove.Refusal
	if !errors.As(err, &r) {
		t.Fatalf("the error is %v, want a refusal (exit 3)", err)
	}
	return r
}

func joined(r *tenantmove.Refusal) string { return strings.Join(r.Reasons, "\n") }

func (c *cell) export(t *testing.T, id tenant.ID, out string) (*tenantmove.ExportReport, error) {
	t.Helper()
	return tenantmove.Export(context.Background(), tenantmove.ExportOptions{Target: c.target("source", tenant.Pin{}),
		Tenant: id, OutDir: out, Version: "test"})
}

// TestExportRefusals is T-1299: the user lacks a right (each one, with the statement that grants it), the
// tenant is active, is being deleted, is closed or does not exist, the output directory exists: each is a
// refusal that writes nothing.
func TestExportRefusals(t *testing.T) {
	c := newCell(t)
	tn := c.tenant(t, "refused")
	out := filepath.Join(t.TempDir(), "bundle")

	noFiles := func(t *testing.T) {
		t.Helper()
		for _, p := range []string{out, out + ".partial"} {
			if _, err := os.Stat(p); err == nil {
				t.Errorf("%s was made by a refused export", p)
			}
		}
	}
	t.Run("the rights of the user", func(t *testing.T) {
		d := c.w.DB
		onlyBypass := d.CreateLogin(t, "bypass", "NOSUPERUSER BYPASSRLS", "pandokos_owner")
		onlyParam := d.CreateLogin(t, "param", "NOSUPERUSER NOBYPASSRLS", "pandokos_owner")
		user := onlyParam.User
		if _, err := d.Super(t).Exec(context.Background(), `GRANT SET ON PARAMETER session_replication_role TO `+quoteIdent(user)); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			_, _ = d.Super(t).Exec(context.Background(), `REVOKE SET ON PARAMETER session_replication_role FROM `+quoteIdent(user))
		})
		for name, tc := range map[string]struct {
			conn  func() tenantmove.Target
			wants []string
		}{
			"no bypass of row security": {func() tenantmove.Target { x := c.target("source", tenant.Pin{}); x.Conn = onlyParam; return x }, []string{"BYPASSRLS"}},
			"no parameter privilege":    {func() tenantmove.Target { x := c.target("source", tenant.Pin{}); x.Conn = onlyBypass; return x }, []string{"GRANT SET ON PARAMETER session_replication_role"}},
		} {
			t.Run(name, func(t *testing.T) {
				_, err := tenantmove.Export(context.Background(), tenantmove.ExportOptions{Target: tc.conn(), Tenant: tn.UUID, OutDir: out, Version: "test"})
				r := refusal(t, err)
				for _, w := range tc.wants {
					if !strings.Contains(joined(r), w) {
						t.Errorf("the refusal %q does not say how to grant the right (%s)", joined(r), w)
					}
				}
				noFiles(t)
			})
		}
		t.Run("a plain member of the owner role has neither", func(t *testing.T) {
			plain := c.target("source", tenant.Pin{})
			plain.Conn = d.CreateLogin(t, "plain", "NOSUPERUSER NOBYPASSRLS", "pandokos_owner")
			_, err := tenantmove.Export(context.Background(), tenantmove.ExportOptions{Target: plain, Tenant: tn.UUID, OutDir: out, Version: "test"})
			r := refusal(t, err)
			if !contains(joined(r), "BYPASSRLS", "GRANT SET ON PARAMETER session_replication_role") {
				t.Errorf("the refusal %q must name both rights", joined(r))
			}
			noFiles(t)
		})
	})

	t.Run("the state of the tenant", func(t *testing.T) {
		d := c.w.DB
		set := func(state string) {
			d.SuperExecReplica(t, "state", "UPDATE pandokos.tenant SET state = $2 WHERE id = $1::uuid", tn.ID, state)
		}
		set("active")
		_, err := c.export(t, tn.UUID, out)
		if r := refusal(t, err); !strings.Contains(joined(r), "suspended") {
			t.Errorf("an active tenant: %q does not say it must be suspended", joined(r))
		}
		noFiles(t)
		set("suspended")
		d.RequestDeletion(t, tn.UUID, time.Now().UTC())
		_, err = c.export(t, tn.UUID, out)
		_ = refusal(t, err)
		noFiles(t)
		unknown, _ := tenant.ParseID("01a24268-d6f1-71d6-a088-33ad3ed67193")
		_, err = c.export(t, unknown, out)
		_ = refusal(t, err)
		noFiles(t)
	})

	t.Run("a closed tenant", func(t *testing.T) {
		other := newCell(t)
		gone := other.tenant(t, "closed")
		other.w.DB.CompleteDeletion(t, gone.UUID)
		_, err := other.export(t, gone.UUID, out)
		_ = refusal(t, err)
		noFiles(t)
	})

	t.Run("the output directory exists", func(t *testing.T) {
		c2 := newCell(t)
		tn2 := c2.tenant(t, "again")
		dir := t.TempDir()
		keep := filepath.Join(dir, "keep")
		if err := os.WriteFile(keep, []byte("mine"), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := c2.export(t, tn2.UUID, dir); err == nil {
			t.Fatal("an export into an existing directory succeeded")
		}
		if b, err := os.ReadFile(keep); err != nil || string(b) != "mine" {
			t.Errorf("the existing directory was changed: %q %v", b, err)
		}
		if _, err := os.Stat(filepath.Join(dir, "manifest.json")); err == nil {
			t.Error("a manifest was written into the existing directory")
		}
	})
}

func quoteIdent(s string) string { return `"` + strings.ReplaceAll(s, `"`, `""`) + `"` }

// TestExportIsOneSnapshot is T-1300: a write that commits while the export runs is in no file; the files, the
// counts of the manifest and the head of the audit chain agree with each other.
func TestExportIsOneSnapshot(t *testing.T) {
	c := newCell(t)
	tn := c.tenant(t, "snap")
	d := c.w.DB
	usageBefore := d.Count(t, `SELECT count(*)::int FROM pandokos.usage_record WHERE tenant_id = $1::uuid`, tn.ID)
	auditBefore := d.Count(t, `SELECT count(*)::int FROM pandokos.audit_event WHERE tenant_id = $1::uuid`, tn.ID)
	_, headBefore := d.VerifyAuditChain(t, "tenant:"+tn.ID)
	fired := 0
	dir := filepath.Join(t.TempDir(), "bundle")
	rep, err := tenantmove.Export(context.Background(), tenantmove.ExportOptions{Target: c.target("source", tenant.Pin{}), Tenant: tn.UUID,
		OutDir: dir, Version: "test", AfterTable: func(string) {
			if fired++; fired == 1 { // after the first table, before the others
				d.SeedUsageRecords(t, tn.UUID, 4)
				d.SealedRow(t, tn.UUID, time.Now().UTC(), "late.row")
			}
		}})
	if err != nil {
		t.Fatalf("export: %v", err)
	}
	if fired == 0 {
		t.Fatal("the hook was never called")
	}
	m, sum, err := tenantmove.ReadManifest(dir)
	if err != nil {
		t.Fatal(err)
	}
	if sum != rep.ManifestSHA256 {
		t.Errorf("the report names the digest %s, the manifest has %s", rep.ManifestSHA256, sum)
	}
	files := bundleText(t, dir)
	rows := map[string]int64{}
	for _, f := range m.Files {
		body, ok := files[f.File]
		if !ok {
			t.Errorf("the manifest names %s, which is not in the bundle", f.File)
			continue
		}
		rows[f.Table] = f.Rows
		if got := sha256Hex(body); got != f.SHA256 {
			t.Errorf("%s: the digest of the file is %s, the manifest says %s", f.Table, got, f.SHA256)
		}
	}
	if int(rows["usage_record"]) != usageBefore {
		t.Errorf("usage_record: %d rows in the bundle, %d before the export: the write committed during it is in", rows["usage_record"], usageBefore)
	}
	if int(rows["audit_event"]) != auditBefore {
		t.Errorf("audit_event: %d rows in the bundle, %d before the export", rows["audit_event"], auditBefore)
	}
	if strings.Contains(files["tables/audit_event.copy"], "late.row") {
		t.Error("an audit row committed during the export is in the bundle")
	}
	if m.AuditHead.Seq != headBefore.Seq || m.AuditHead.Hash != hex.EncodeToString(headBefore.Hash) || m.AuditHead.AnchorSeq != headBefore.AnchorSeq {
		t.Errorf("the head of the manifest %+v is not the head before the export (seq %d): it counts the row written during it", m.AuditHead, headBefore.Seq)
	}
	if _, head := d.VerifyAuditChain(t, "tenant:"+tn.ID); head.Seq != headBefore.Seq+1 {
		t.Errorf("the late row was not written: head %d", head.Seq)
	}
}

// TestExportHoldsOnlyTheTenant is T-1301: no row, identifier or canary of a second tenant is in any file; no
// clear secret of the first tenant is; every file is mode 0600; the platform's audit log has the row of the
// export, and the tenant's own log has none.
func TestExportHoldsOnlyTheTenant(t *testing.T) {
	c := newCell(t)
	tn := c.tenant(t, "alone")
	d := c.w.DB
	other := d.PopulatedTenant(t)
	var name string
	if err := d.Super(t).QueryRow(context.Background(), `SELECT name FROM pandokos.tenant WHERE id = $1::uuid`, other.String()).Scan(&name); err != nil {
		t.Fatal(err)
	}
	var otherKey string
	if err := d.Super(t).QueryRow(context.Background(), `SELECT id FROM pandokos.virtual_key WHERE tenant_id = $1::uuid`, other.String()).Scan(&otherKey); err != nil {
		t.Fatal(err)
	}
	auditOwn := d.Count(t, `SELECT count(*)::int FROM pandokos.audit_event WHERE tenant_id = $1::uuid`, tn.ID)

	dir := c.exportTo(t, tn)
	files := bundleText(t, dir)
	if len(files) < 10 {
		t.Fatalf("the bundle has %d files", len(files))
	}
	for path, body := range files {
		for what, v := range map[string]string{"the other tenant's ID": other.String(), "its name": name, "its key": otherKey} {
			if strings.Contains(body, v) {
				t.Errorf("%s holds %s", path, what)
			}
		}
		for what, v := range map[string]string{"the key": tn.Key, "the provider credential": tn.Credential, "the administrator's key": fixtureRead(tn.Admin)} {
			if v != "" && strings.Contains(body, v) {
				t.Errorf("%s holds the clear %s", path, what)
			}
		}
		info, err := os.Stat(filepath.Join(dir, filepath.FromSlash(path)))
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != 0o600 {
			t.Errorf("%s has mode %v, want 0600", path, info.Mode().Perm())
		}
	}
	c.w.Inst.Canaries.Scan(t, "the bundle", bundleBytes(files)...)

	platform := d.PlatformAuditRows(t)
	found := false
	_, sum, err := tenantmove.ReadManifest(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range platform {
		if r.Action == "tenant.export_for_move" {
			found = true
			if r.ActorType != "host" {
				t.Errorf("the actor of the export row is %q, want host", r.ActorType)
			}
			if !strings.Contains(r.Raw, sum) {
				t.Errorf("the row does not name the manifest digest: %s", r.Raw)
			}
		}
	}
	if !found {
		t.Error("the platform's audit log has no tenant.export_for_move row")
	}
	if n := d.Count(t, `SELECT count(*)::int FROM pandokos.audit_event WHERE tenant_id = $1::uuid`, tn.ID); n != auditOwn {
		t.Errorf("the export wrote %d rows in the tenant's own log: the bundle is its last state", n-auditOwn)
	}
}
