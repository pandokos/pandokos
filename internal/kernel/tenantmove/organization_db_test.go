//go:build sprint131c7

// The test of the move of a tenant under organization keys (T-1467) needs part C7 of sprint 13.1, which deletes
// the build constraint above and adapts the names it chooses.
package tenantmove_test

import "testing"

// T-1467 is the tenant move with organization keys: export, rewrap, import, adoption and rewrap at the
// destination; a tenant in the v0.4 form moves as before; the import refuses the organization form.
func TestMoveWithOrganizationKeys(t *testing.T) {
	src, dst := newCell(t), newCell(t)
	src.CompleteUpgrade(t)
	tid := src.NewOrganizationTenant(t, "moved")
	dir := src.Export(t, tid)
	if err := dst.Import(t, dir); err == nil {
		t.Fatal("the import accepted the organization form: the rewrap of the export must give the transport form")
	}
	dir = src.ExportRewrapped(t, tid, dst)
	if err := dst.Import(t, dir); err != nil {
		t.Fatalf("import: %v", err)
	}
	if !dst.TenantAdopted(t, tid) {
		t.Error("the moved tenant is not adopted at the destination")
	}
	dst.CompleteUpgrade(t)
	if err := dst.Rewrap(t); err != nil {
		t.Fatal(err)
	}
	if !dst.SecretsOpen(t, tid) {
		t.Error("the secrets of the moved tenant do not open at the destination")
	}
	v04 := src.NewV04Tenant(t, "v04")
	if err := dst.Import(t, src.Export(t, v04)); err != nil {
		t.Fatalf("a tenant in the v0.4 form moves as before: %v", err)
	}
}
