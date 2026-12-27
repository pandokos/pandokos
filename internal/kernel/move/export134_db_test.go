package move_test

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/move"
	"github.com/pandokos/pandokos/internal/kernel/secret"
	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/fixture"
)

// TestOrganizationExportPreconditions is T-1595: an active organization, a tenant being deleted, a key version that
// retires, a data key of a form of v0.4 and an upgrade that is not complete are each refused with their reason, all
// of them at once when they hold together, and a refusal writes nothing.
func TestOrganizationExportPreconditions(t *testing.T) {
	c := newCell(t)
	org := c.organization(t, "pre-a", "pre-b")
	id := org.ID.String()
	out := filepath.Join(t.TempDir(), "bundle")
	db := c.w.DB

	type fault struct {
		name  string
		want  string
		apply func()
		undo  func()
	}
	faults := []fault{
		{"an organization that is active", "suspended",
			func() {
				db.SuperExecReplica(t, "activate", `UPDATE pandokos.organization SET state = 'active' WHERE id = $1::uuid`, id)
			},
			func() {
				db.SuperExecReplica(t, "suspend", `UPDATE pandokos.organization SET state = 'suspended' WHERE id = $1::uuid`, id)
			}},
		{"a tenant that is being deleted", "deleting",
			func() { db.RequestDeletion(t, org.Tenants[1].UUID, time.Now().UTC().Add(time.Hour)) },
			func() {
				db.SuperExecReplica(t, "undo", `DELETE FROM pandokos.tenant_deletion WHERE tenant_id = $1::uuid`, org.Tenants[1].ID)
				db.SuperExecReplica(t, "undo", `UPDATE pandokos.tenant SET state = 'suspended' WHERE id = $1::uuid`, org.Tenants[1].ID)
			}},
		{"a key version that retires", "retiring",
			func() {
				db.SuperExecReplica(t, "retiring", `UPDATE pandokos.organization_kek SET state = 'retiring' WHERE organization_id = $1::uuid`, id)
			},
			func() {
				db.SuperExecReplica(t, "active", `UPDATE pandokos.organization_kek SET state = 'active' WHERE organization_id = $1::uuid`, id)
			}},
		{"a data key in a form of v0.4", "data key",
			func() {
				db.SuperExecReplica(t, "v0.4 form", `UPDATE pandokos.tenant_data_key SET wrapped_key = set_byte(wrapped_key, 0, 2) WHERE tenant_id = $1::uuid`, org.Tenants[0].ID)
			},
			func() {
				db.SuperExecReplica(t, "organization form", `UPDATE pandokos.tenant_data_key SET wrapped_key = set_byte(wrapped_key, 0, 3) WHERE tenant_id = $1::uuid`, org.Tenants[0].ID)
			}},
	}
	noFiles := func(t *testing.T) {
		t.Helper()
		for _, p := range []string{out, out + ".partial"} {
			if _, err := os.Stat(p); err == nil {
				t.Errorf("%s was made by a refused export", p)
			}
		}
	}
	export := func() error {
		_, err := move.Export(context.Background(), c.exportOptions(org, out))
		return err
	}
	for _, f := range faults {
		t.Run(f.name, func(t *testing.T) {
			f.apply()
			defer f.undo()
			r := refusal(t, export())
			if !strings.Contains(strings.ToLower(joined(r)), f.want) {
				t.Errorf("the refusal %q does not say %q", joined(r), f.want)
			}
			noFiles(t)
		})
	}
	t.Run("every reason at once", func(t *testing.T) {
		for _, f := range faults {
			f.apply()
			defer f.undo()
		}
		r := refusal(t, export())
		for _, f := range faults {
			if !strings.Contains(strings.ToLower(joined(r)), f.want) {
				t.Errorf("the refusal %q lacks %q", joined(r), f.want)
			}
		}
		if len(r.Reasons) < len(faults) {
			t.Errorf("%d reasons, want one for each of the %d faults", len(r.Reasons), len(faults))
		}
		noFiles(t)
	})
	t.Run("a user without the two rights of a move", func(t *testing.T) {
		user, file := dbtest.PlainOwnerMember(t, db)
		o := c.exportOptions(org, out)
		o.Conn.User, o.Conn.Password = user, secret.New(fixture.ReadTrim(file))
		_, err := move.Export(context.Background(), o)
		r := refusal(t, err)
		for _, want := range []string{"cannot bypass row-level security", "cannot set session_replication_role"} {
			if !strings.Contains(joined(r), want) {
				t.Errorf("the refusal %q does not say %q", joined(r), want)
			}
		}
		noFiles(t)
	})
	t.Run("an organization that does not exist", func(t *testing.T) {
		other := *org
		other.ID[0] ^= 0xff
		_, err := move.Export(context.Background(), c.exportOptions(&other, out))
		_ = refusal(t, err)
		noFiles(t)
	})
	t.Run("the upgrade is not complete", func(t *testing.T) {
		db.SuperExecReplica(t, "forget the completion", `DELETE FROM pandokos.upgrade_completed`)
		r := refusal(t, export())
		if !strings.Contains(strings.ToLower(joined(r)), "upgrade") {
			t.Errorf("the refusal %q does not say that the upgrade is not complete", joined(r))
		}
		noFiles(t)
	})
}

// TestOrganizationExport is T-1596: one snapshot (a write committed during the export is not in the bundle), the files
// of the organization and of each of its tenants, their digests, the keys and the platform's audit row.
func TestOrganizationExport(t *testing.T) {
	c := newCell(t)
	org := c.organization(t, "exp-a", "exp-b")
	bystander := c.w.DB.PopulatedTenant(t)
	usage := c.w.DB.Count(t, `SELECT count(*)::int FROM pandokos.usage_record WHERE tenant_id = $1::uuid`, org.Tenants[0].ID)

	dir := filepath.Join(t.TempDir(), "bundle")
	committed := false
	o := c.exportOptions(org, dir)
	o.AfterTable = func(string) {
		if !committed {
			committed = true
			c.w.DB.SeedUsageRecords(t, org.Tenants[0].UUID, 1)
		}
	}
	rep, err := move.Export(context.Background(), o)
	if err != nil {
		t.Fatalf("export: %v", err)
	}
	if !committed {
		t.Fatal("the hook never ran: the write was not made during the export")
	}
	if rep.ManifestSHA256 == "" || len(rep.Tables) == 0 {
		t.Errorf("the report is %+v", rep)
	}

	m, sum, err := move.ReadManifest(dir)
	if err != nil {
		t.Fatal(err)
	}
	if sum != rep.ManifestSHA256 {
		t.Errorf("the report's digest %s is not the manifest's %s", rep.ManifestSHA256, sum)
	}
	if m.OrganizationID != org.ID.String() || m.OrganizationName != org.Name {
		t.Errorf("the manifest names %s %q, want %s %q", m.OrganizationID, m.OrganizationName, org.ID, org.Name)
	}
	if len(m.Tenants) != 2 {
		t.Fatalf("the manifest has %d tenants, want 2", len(m.Tenants))
	}
	if !slices.IsSortedFunc(m.Tenants, func(a, b move.TenantFiles) int { return strings.Compare(a.TenantID, b.TenantID) }) {
		t.Error("the tenants of the manifest are not ordered by ID")
	}
	check := func(f move.File) {
		t.Helper()
		b, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(f.File)))
		if err != nil {
			t.Errorf("%s: %v", f.File, err)
			return
		}
		if got := sha256Hex(string(b)); got != f.SHA256 {
			t.Errorf("%s: the file has the digest %s, the manifest says %s", f.File, got, f.SHA256)
		}
	}
	has := map[string]bool{}
	for _, f := range m.Organization.Files {
		check(f)
		has[f.Table] = true
		if !strings.HasPrefix(f.File, "organization/tables/") {
			t.Errorf("%s is not under organization/tables", f.File)
		}
	}
	for _, want := range []string{"organization", "organization_kek", "organization_tenant", "organization_audit_event", "app_user", "model_organization_grant"} {
		if !has[want] {
			t.Errorf("the organization's files lack %s", want)
		}
	}
	for _, tf := range m.Tenants {
		prefix := "tenants/" + tf.TenantID + "/tables/"
		names := map[string]bool{}
		for _, f := range tf.Files {
			check(f)
			names[f.Table] = true
			if !strings.HasPrefix(f.File, prefix) {
				t.Errorf("%s is not under %s", f.File, prefix)
			}
			if f.Table == "usage_record" && tf.TenantID == org.Tenants[0].ID && int(f.Rows) != usage {
				t.Errorf("the bundle holds %d usage records of the first tenant, the snapshot had %d: the write committed during the export is in it", f.Rows, usage)
			}
		}
		for _, want := range []string{"tenant", "tenant_data_key", "virtual_key", "audit_event", "usage_record"} {
			if !names[want] {
				t.Errorf("the files of tenant %s lack %s", tf.TenantName, want)
			}
		}
		if tf.State != "suspended" || tf.AuditHead.Seq == 0 {
			t.Errorf("tenant %s: state %q, audit head %+v", tf.TenantName, tf.State, tf.AuditHead)
		}
	}
	if m.Organization.AuditHead.Seq == 0 || m.Organization.AuditHead.Hash == "" {
		t.Errorf("the head of the organization's chain is %+v", m.Organization.AuditHead)
	}
	if m.Keys.OrganizationKeys != "installation" || len(m.Keys.KeyVersions) == 0 || len(m.Keys.KEKVersions) == 0 || m.Keys.RewrappedFor != nil {
		t.Errorf("the keys of the manifest: %+v", m.Keys)
	}
	if _, err := os.Stat(dir + ".partial"); err == nil {
		t.Error("the partial directory remains")
	}
	// The bundle holds nothing of another organization's tenant.
	for name := range bundleText(t, dir) {
		if strings.Contains(name, bystander.String()) {
			t.Errorf("the bundle holds a file of another tenant: %s", name)
		}
	}
	var n int
	c.w.DB.QueryRow(t, `SELECT count(*)::int FROM pandokos.platform_audit_event WHERE action = 'organization.export_for_move' AND resource_id = $1 AND detail->>'manifest_sha256' = $2`, &n, org.ID.String(), sum)
	if n != 1 {
		t.Errorf("the platform's audit log has %d rows organization.export_for_move with the digest of the manifest, want 1", n)
	}
}
