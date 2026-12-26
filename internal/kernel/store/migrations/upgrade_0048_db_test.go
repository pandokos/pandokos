package migrations_test

import (
	"context"
	"encoding/pem"
	"testing"
	"time"

	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/isolation"
)

// TestUpgrade0048: the file adds one function that only the worker calls, over the issuers of before the migration
// too, and it rolls from schema 47.
func TestUpgrade0048(t *testing.T) {
	d := dbtest.New(t)
	d.MigrateTo(t, 47)
	super := d.Super(t)
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()

	// A bundle in the form of the column; what its certificates are is not the database's to know.
	bundle := string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: []byte("ABC")}))
	before := d.SeedOrganizationIssuer(t, dbtest.NewOrganization(t, d))
	if _, err := super.Exec(ctx, `UPDATE pandokos.organization_issuer SET client_certificate_authorities = $2 WHERE id = $1::uuid`, before.ID, bundle); err != nil {
		t.Fatal(err)
	}
	d.MigrateTo(t, 48)

	tx, err := d.Connect(t, "worker").Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `SELECT pg_catalog.set_config('app.scope', 'platform', true)`); err != nil {
		t.Fatal(err)
	}
	var n int
	var scope, got string
	if err := tx.QueryRow(ctx, `SELECT count(*), min(b.scope), min(b.bundle) FROM pandokos.issuer_authority_bundles() b`).Scan(&n, &scope, &got); err != nil {
		t.Fatal(err)
	}
	if n != 1 || scope != "organization" || got != bundle {
		t.Errorf("%d rows, scope %q, bundle %q; want the one bundle of before the migration", n, scope, got)
	}

	var earlier []string
	for _, m := range embeddedMigrations(t) {
		if m.Version == 48 {
			if m.CompatibleFrom != 47 {
				t.Errorf("0048 declares compatible-from %d, want 47", m.CompatibleFrom)
			}
			for _, f := range isolation.LintRollingMigration(m.Version, m.CompatibleFrom, m.SQL, earlier) {
				t.Errorf("%s %s: %s", f.Rule, f.Object, f.Detail)
			}
		}
		earlier = append(earlier, m.SQL)
	}
}
