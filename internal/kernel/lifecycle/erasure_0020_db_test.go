package lifecycle_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/testcert"
)

// TestErasureAfter0020 is T-1368: after migration 0020 a tenant that holds registrations with the binding
// members leaves none when its deletion is complete and another tenant's are not touched; the residue check
// counts a left-over registration and names no certificate table; neither erasure function names one either.
func TestErasureAfter0020(t *testing.T) {
	t.Parallel()
	dbtest.Need0020(t)
	d := dbtest.NewMigrated(t)
	gone, kept := d.PopulatedTenant(t), d.PopulatedTenant(t)
	d.SeedPathOfV04At44(t, gone)
	d.SeedPathOfV04At44(t, kept)
	ca, err := testcert.NewCA(24 * time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{gone.String(), kept.String()} {
		if _, err := d.Super(t).Exec(context.Background(), `UPDATE pandokos.trusted_issuer SET require_certificate_binding = true, client_certificate_authorities = $2 WHERE tenant_id = $1::uuid`, id, string(ca.CertPEM())); err != nil {
			t.Fatalf("the registrations of %s: %v", id, err)
		}
	}
	count := func(id string) int {
		return d.Count(t, `SELECT count(*)::int FROM pandokos.trusted_issuer WHERE tenant_id = $1::uuid`, id)
	}
	if count(gone.String()) == 0 || count(kept.String()) == 0 {
		t.Fatal("the fixture has no registration")
	}
	keptBefore := d.TableDigests(t, kept)

	// The residue check, while the registrations are there, counts them and names no certificate table.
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
	if !strings.Contains(residue, `"trusted_issuer"`) {
		t.Errorf("the residue check does not count trusted_issuer: %s", residue)
	}
	for _, name := range []string{"certificate_scope", "certificate_mapping"} {
		if strings.Contains(residue, name) {
			t.Errorf("the residue check still names %s: %s", name, residue)
		}
	}
	for _, fn := range []string{"tenant_residue", "tenant_erasure_access"} {
		var def string
		if err := d.Super(t).QueryRow(ctx, `SELECT pg_get_functiondef(p.oid) FROM pg_catalog.pg_proc p JOIN pg_catalog.pg_namespace n ON n.oid = p.pronamespace WHERE n.nspname = 'pandokos' AND p.proname = $1`, fn).Scan(&def); err != nil {
			t.Fatalf("%s: %v", fn, err)
		}
		for _, name := range []string{"certificate_scope", "certificate_mapping"} {
			if strings.Contains(def, name) {
				t.Errorf("%s still names %s", fn, name)
			}
		}
		if !strings.Contains(def, "trusted_issuer") {
			t.Errorf("%s does not name trusted_issuer", fn)
		}
	}

	d.RequestDeletion(t, gone, time.Now().Add(-time.Minute))
	d.CompleteDeletion(t, gone)
	if n := count(gone.String()); n != 0 {
		t.Errorf("%d registrations remain after the erasure", n)
	}
	if n := count(kept.String()); n == 0 {
		t.Error("the erasure of one tenant removed the registrations of another")
	}
	if n := d.Count(t, `SELECT count(*)::int FROM pandokos.trusted_issuer WHERE tenant_id = $1::uuid AND require_certificate_binding AND client_certificate_authorities <> ''`, kept.String()); n == 0 {
		t.Error("the members of the kept tenant's registration changed")
	}
	for table, dg := range d.TableDigests(t, kept) {
		if keptBefore[table] != dg && table != "tenant_deletion" && table != "platform_audit_event" && table != "platform_audit_chain" && table != "platform_outbox_event" && table != "kek_version" &&
			table != "local_account" && table != "user_session" && table != "user_identity" && table != "tenant" && table != "platform_outbox_stream" {
			t.Errorf("the erasure of another tenant changed %s of the kept one", table)
		}
	}
	if got := d.Count(t, `SELECT count(*)::int FROM pandokos.platform_audit_event WHERE action = 'tenant.delete_complete' AND resource_id = $1 AND (detail -> 'residue') = '0'::jsonb`, gone.String()); got != 1 {
		t.Errorf("the completion record of the deletion shows a residue (%d records with none)", got)
	}
}
