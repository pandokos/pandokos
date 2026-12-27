package move_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/move"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
)

// Release takes the receipt whose digest it is given, which is the one that import reports, and no other; and verify reports
// the digest of the receipt that it writes when there is none.
func TestReleaseTakesTheReceiptOfTheImport(t *testing.T) {
	src, dst := newCell(t), newCell(t)
	dst.w.DB.CompleteUpgrade(t)
	org := src.organization(t, "receipt")
	dir := src.exportOrganization(t, org)
	dst.rewrapTo(t, src, dir)
	imported, err := dst.importOrganization(t, dir, tenant.Pin{})
	if err != nil {
		t.Fatal(err)
	}
	if imported.ReceiptSHA256 != receiptDigest(t, dir) {
		t.Fatalf("import reports the digest %q, and the receipt has %s", imported.ReceiptSHA256, receiptDigest(t, dir))
	}
	release := func(dir, digest string) error {
		_, err := move.Release(context.Background(), move.ReleaseOptions{Parts: moveParts(), Target: src.target("source", tenant.Pin{}), BundleDir: dir,
			ReceiptSHA256: digest, Confirm: org.Name, DiscardPlatformEvents: true})
		return err
	}
	before := src.w.DB.OrganizationDigests(t, org.ID, org.tenantIDs())
	changed := withMember(t, dir, map[string]any{"organization_keys": false, "name": "another-name"})
	if got := joined(refusal(t, release(changed, imported.ReceiptSHA256))); !strings.Contains(got, "the receipt does not have the digest given") {
		t.Errorf("another receipt: %s", got)
	}
	if err := release(dir, ""); err == nil {
		t.Error("a release without a digest was accepted")
	}
	if !equalDigests(before, src.w.DB.OrganizationDigests(t, org.ID, org.tenantIDs())) {
		t.Error("a refused release changed the source")
	}

	lost := copyDir(t, dir)
	if err := os.Remove(filepath.Join(lost, "receipt.json")); err != nil {
		t.Fatal(err)
	}
	rep, err := move.Verify(context.Background(), move.VerifyOptions{Parts: moveParts(), Target: dst.target("destination", tenant.Pin{}), BundleDir: lost, Version: "test"})
	if err != nil || !rep.ReceiptWritten || rep.ReceiptSHA256 != receiptDigest(t, lost) {
		t.Errorf("verify wrote the receipt again and reports %+v %v, want the digest %s", rep, err, receiptDigest(t, lost))
	}

	if err := release(dir, imported.ReceiptSHA256); err != nil {
		t.Errorf("release with the digest that import reports: %v", err)
	}
}

// The way back before the release at the source: release, given the bundle it imported, takes the copy out of the destination
// while the organization is suspended there, and the source stays whole.
func TestReleaseAtTheDestinationGoesBack(t *testing.T) {
	src, dst := newCell(t), newCell(t)
	dst.w.DB.CompleteUpgrade(t)
	org := src.organization(t, "back")
	dir := movedOrganization(t, src, dst, org)
	before := src.w.DB.OrganizationDigests(t, org.ID, org.tenantIDs())
	if _, err := move.Release(context.Background(), move.ReleaseOptions{Parts: moveParts(), Target: dst.target("destination", tenant.Pin{}), BundleDir: dir,
		ReceiptSHA256: receiptDigest(t, dir), Confirm: org.Name}); err != nil {
		t.Fatalf("release at the destination: %v", err)
	}
	for table, id := range map[string]string{"organization": org.ID.String(), "tenant": org.Tenants[0].ID} {
		if n := dst.w.DB.Count(t, `SELECT count(*)::int FROM pandokos.`+table+` WHERE id = $1::uuid`, id); n != 0 {
			t.Errorf("the destination still holds the %s", table)
		}
	}
	if !equalDigests(before, src.w.DB.OrganizationDigests(t, org.ID, org.tenantIDs())) {
		t.Error("the source changed")
	}
}
