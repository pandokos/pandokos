//go:build legacytenantmove

// The test of a tenant-move that part C3 to C6 ports to an organization (the tag is never set until then).

package move_test

import (
	"context"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/move"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/test/fakeprovider"
	"github.com/pandokos/pandokos/test/testutil"
	"github.com/pandokos/pandokos/test/topology"
)

// fileOf is the entry of a table in a manifest.
func fileOf(m *move.Manifest, table string) (move.File, bool) {
	for _, f := range m.Files {
		if f.Table == table {
			return f, true
		}
	}
	return move.File{}, false
}

// firstBytes is the first byte of the wrapped data keys of the tenant in the cell: 3 is the organization form.
func (c *cell) firstBytes(t *testing.T, tn *topology.Tenant) []int {
	t.Helper()
	rs, err := c.w.DB.Super(t).Query(context.Background(), `SELECT get_byte(wrapped_key, 0) FROM pandokos.tenant_data_key WHERE tenant_id = $1::uuid ORDER BY version`, tn.ID)
	if err != nil {
		t.Fatal(err)
	}
	defer rs.Close()
	var out []int
	for rs.Next() {
		var b int
		if err := rs.Scan(&b); err != nil {
			t.Fatal(err)
		}
		out = append(out, b)
	}
	return out
}

// T-1467 is the tenant move with organization keys: export, rewrap, import, adoption at the destination; a
// tenant in the v0.4 form moves as before (every other test of the package); the import refuses the organization
// form.
func TestMoveWithOrganizationKeys(t *testing.T) {
	src, dst := newCell(t), newCell(t)
	src.w.DB.CompleteUpgrade(t) // what the source seals from now on is wrapped by the key of an organization
	tn := src.tenant(t, "moved")
	if got := src.firstBytes(t, tn); len(got) == 0 || got[0] != 3 {
		t.Fatalf("the data keys of the tenant at the source start with %v, want the organization form (3)", got)
	}

	dir := src.exportTo(t, tn)
	m, _, err := move.ReadManifest(dir)
	if err != nil {
		t.Fatal(err)
	}
	if f, ok := fileOf(m, "organization_kek"); m.Version != move.ManifestVersionOrganizations || !ok || f.Rows != 1 {
		t.Fatalf("the manifest of the export: version %d, organization_kek %+v: want version 2 and the row of the organization's key", m.Version, f)
	}

	// The organization form travels nowhere: the import says what to do.
	if _, err := dst.importFrom(t, dir, false); err == nil || !strings.Contains(err.Error(), "tenant-move rewrap") {
		t.Fatalf("the import of the organization form: %v, want a refusal that names tenant-move rewrap", err)
	}
	if n := dst.w.DB.Count(t, `SELECT count(*)::int FROM pandokos.tenant WHERE id = $1::uuid`, tn.ID); n != 0 {
		t.Error("a refused import left the tenant")
	}

	dst.rewrapTo(t, src, dir)
	if _, err := dst.importFrom(t, dir, false); err != nil {
		t.Fatalf("import: %v", err)
	}
	if got := dst.firstBytes(t, tn); len(got) == 0 || got[0] == 3 {
		t.Errorf("the data keys of the tenant at the destination start with %v, want the form of the destination's key", got)
	}
	// The organization rows are not imported, and the destination adopts the tenant into an organization of its own.
	if n := dst.w.DB.Count(t, `SELECT count(*)::int FROM pandokos.organization_kek`); n != 0 {
		t.Errorf("the destination holds %d organization keys after the import", n)
	}
	if n := dst.w.DB.AdoptTenants(t); n != 1 {
		t.Errorf("the destination adopted %d tenants, want the moved one", n)
	}
	if n := dst.w.DB.Count(t, `SELECT count(*)::int FROM pandokos.organization_tenant WHERE tenant_id = $1::uuid`, tn.ID); n != 1 {
		t.Error("the moved tenant is not adopted at the destination")
	}
	if rep, err := move.Verify(context.Background(), move.VerifyOptions{Parts: moveParts(), Target: dst.target("destination", tenant.Pin{}), BundleDir: dir, Version: "test"}); err != nil || len(rep.Differences) != 0 {
		t.Errorf("verify at the destination: %+v %v", rep, err)
	}

	// Complete at the destination and run its worker: the data keys move into the organization form under the key
	// of the organization the tenant was adopted into, and the provider credential opens under it.
	dst.w.DB.CompleteUpgrade(t)
	p := dst.w.Start("admin,worker,gateway")
	dst.w.CLI(dst.w.Inst.PlatformKey, "endpoint", "update", "--base-url", dst.w.Provider.URL(), "--private", "openai", "default") // the catalogue came with the tenant
	dst.w.Provider.Accept(tn.Credential)
	if _, err := dst.w.DB.Super(t).Exec(context.Background(), `DELETE FROM pandokos.tenant_model_restriction WHERE tenant_id = $1::uuid`, tn.ID); err != nil { // the populated row allows no model of the fake provider
		t.Fatal(err)
	}
	dst.w.CLI(dst.w.Inst.PlatformKey, "tenant", "reactivate", "--reason", "T-1467", tn.ID)
	testutil.Eventually(t, 2*time.Minute, "the data keys in the organization form", func() bool {
		got := dst.firstBytes(t, tn)
		return len(got) > 0 && !slices.ContainsFunc(got, func(b int) bool { return b != 3 })
	})
	var wrapped, active int
	dst.w.DB.QueryRow(t, `SELECT COALESCE(max(pandokos.data_key_organization_version(k.wrapped_key)), 0) FROM pandokos.tenant_data_key k WHERE k.tenant_id = $1::uuid`, &wrapped, tn.ID)
	dst.w.DB.QueryRow(t, `SELECT COALESCE(max(e.version), 0) FROM pandokos.organization_kek e JOIN pandokos.organization_tenant l ON l.organization_id = e.organization_id
		WHERE l.tenant_id = $1::uuid AND e.state = 'active'`, &active, tn.ID)
	if wrapped == 0 || wrapped != active {
		t.Errorf("the data keys of the moved tenant are under version %d of its organization's key, want the active %d", wrapped, active)
	}
	if status, body := p.Call(t, tn.Key, fakeprovider.ModelBasic); status != http.StatusOK {
		t.Errorf("the moved tenant's credential does not open at the destination: %d %s", status, body)
	}
	dst.w.Stop(p)

	// The release at the source takes the link with the rows, and keeps the organization.
	var org string
	if err := src.w.DB.Super(t).QueryRow(context.Background(), `SELECT organization_id::text FROM pandokos.organization_tenant WHERE tenant_id = $1::uuid`, tn.ID).Scan(&org); err != nil {
		t.Fatal(err)
	}
	rep, err := src.releaseOf(t, dir, tn.Name)
	if err != nil {
		t.Fatalf("release: %v", err)
	}
	if n := src.w.DB.Count(t, `SELECT count(*)::int FROM pandokos.organization_tenant WHERE tenant_id = $1::uuid`, tn.ID); n != 0 {
		t.Error("the link of the released tenant to its organization remains")
	}
	if n := src.w.DB.Count(t, `SELECT count(*)::int FROM pandokos.organization WHERE id = $1::uuid`, org); n != 1 {
		t.Error("the release deleted the organization: the platform does")
	}
	var linked bool
	for _, c := range rep.Removed {
		linked = linked || c.Table == "organization_tenant" && c.Rows == 1
	}
	if !linked {
		t.Errorf("the report of the release does not count the link: %+v", rep.Removed)
	}
}

// A tenant that has no organization key to carry (the upgrade is not complete) travels as before: version 1, no
// file of organization keys, whatever its organization.
func TestMoveWithoutOrganizationKeysIsVersionOne(t *testing.T) {
	src := newCell(t)
	tn := src.tenant(t, "plain")
	dir := src.exportTo(t, tn)
	m, _, err := move.ReadManifest(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := fileOf(m, "organization_kek"); ok || m.Version != move.ManifestVersion {
		t.Errorf("the manifest: version %d, organization_kek listed %v", m.Version, ok)
	}
	if _, err := os.Stat(tableFile(dir, "organization_kek")); err == nil {
		t.Error("the bundle holds a file of organization keys")
	}
}

// TestReleaseTakesTheLink: a tenant with a link to its organization is released (it was refused until sprint 13.1);
// the other tenants of the organization keep theirs.
func TestReleaseTakesTheLink(t *testing.T) {
	src, dst := newCell(t), newCell(t)
	tn := src.tenant(t, "linked")
	if n := src.w.DB.Count(t, `SELECT count(*)::int FROM pandokos.organization_tenant WHERE tenant_id = $1::uuid`, tn.ID); n != 1 {
		t.Fatalf("the tenant of the cell has %d links, want 1", n)
	}
	others := src.w.DB.Count(t, `SELECT count(*)::int FROM pandokos.organization_tenant WHERE tenant_id <> $1::uuid`, tn.ID)
	dir := moved(t, src, dst, tn)
	src.release(t, dir, tn)
	if n := src.w.DB.Count(t, `SELECT count(*)::int FROM pandokos.organization_tenant WHERE tenant_id = $1::uuid`, tn.ID); n != 0 {
		t.Errorf("%d links of the released tenant remain", n)
	}
	if n := src.w.DB.Count(t, `SELECT count(*)::int FROM pandokos.organization_tenant WHERE tenant_id <> $1::uuid`, tn.ID); n != others {
		t.Errorf("the other links went from %d to %d", others, n)
	}
}
