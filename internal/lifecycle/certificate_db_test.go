package lifecycle_test

import (
	"context"
	"testing"
	"time"

	"github.com/pandokos/pandokos/test/dbtest"
)

// TestErasureRemovesCertificateRows is T-1331: a tenant that holds a certificate scope and a certificate
// mapping leaves none of them when its deletion is complete, and the residue check counts both tables (it
// reports them while they are there). Another tenant's scope and mapping are not touched.
func TestErasureRemovesCertificateRows(t *testing.T) {
	t.Parallel()
	dbtest.Need0019(t)
	d := dbtest.NewMigrated(t)
	gone, kept := d.PopulatedTenant(t), d.PopulatedTenant(t)
	count := func(table string, id string) int {
		return d.Count(t, `SELECT count(*)::int FROM pandokos.`+table+` WHERE tenant_id = $1::uuid`, id)
	}
	for _, table := range []string{"certificate_scope", "certificate_mapping"} {
		if count(table, gone.String()) == 0 || count(table, kept.String()) == 0 {
			t.Fatalf("the fixture has no row in %s", table)
		}
	}
	keptBefore := d.TableDigests(t, kept)

	// The residue check, while the rows are there, counts both tables.
	var residue string
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	tx, err := d.Super(t).Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `SELECT set_config('app.tenant_id', $1, true)`, gone.String()); err != nil {
		t.Fatal(err)
	}
	if err := tx.QueryRow(ctx, `SELECT pandokos.tenant_residue()::text`).Scan(&residue); err != nil {
		t.Fatal(err)
	}
	_ = tx.Rollback(ctx)
	for _, table := range []string{`"certificate_scope"`, `"certificate_mapping"`} {
		if !contains(residue, table) {
			t.Errorf("the residue check does not count %s: %s", table, residue)
		}
	}

	d.RequestDeletion(t, gone, time.Now().Add(-time.Minute))
	d.CompleteDeletion(t, gone)
	for _, table := range []string{"certificate_scope", "certificate_mapping"} {
		if n := count(table, gone.String()); n != 0 {
			t.Errorf("%d rows of %s remain after the erasure", n, table)
		}
		if n := count(table, kept.String()); n == 0 {
			t.Errorf("the erasure of one tenant removed the rows of another in %s", table)
		}
	}
	for table, dg := range d.TableDigests(t, kept) {
		if keptBefore[table] != dg && table != "tenant_deletion" && table != "platform_audit_event" && table != "platform_audit_chain" && table != "platform_outbox_event" && table != "kek_version" &&
			// Tables without a tenant column that hold the deleted tenant's people, the tenant's own row and the
			// platform's event sequence: the erasure changes them (as test/isolation's erasure test exempts them).
			table != "local_account" && table != "user_session" && table != "user_identity" && table != "tenant" && table != "platform_outbox_stream" {
			t.Errorf("the erasure of another tenant changed %s of the kept one", table)
		}
	}
	// The record of the deletion says there was nothing left.
	if got := d.Count(t, `SELECT count(*)::int FROM pandokos.platform_audit_event WHERE action = 'tenant.delete_complete' AND resource_id = $1 AND (detail -> 'residue') = '0'::jsonb`, gone.String()); got != 1 {
		t.Errorf("the completion record of the deletion shows a residue (%d records with none)", got)
	}
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
