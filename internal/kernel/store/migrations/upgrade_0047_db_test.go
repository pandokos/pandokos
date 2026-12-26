package migrations_test

import (
	"context"
	"testing"
	"time"

	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/isolation"
)

// TestUpgrade0047: the destinations of before the migration are kept and claimed, one claim after the other gives them in
// turn, over the tenants, and the file rolls from schema 46: the claim keeps the call a worker of that schema makes.
func TestUpgrade0047(t *testing.T) {
	d := dbtest.New(t)
	d.MigrateTo(t, 46)
	super := d.Super(t)
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()

	dests := map[string]bool{}
	for _, name := range []string{"up47-a", "up47-b", "up47-c"} {
		tn := d.SeedOrganizationTenant(t, dbtest.NewOrganization(t, d), name)
		var id string
		if err := super.QueryRow(ctx, `INSERT INTO pandokos.event_destination (tenant_id, name, url, secret, secret_key_version)
			VALUES ($1::uuid, 'before', 'https://hooks.example.test/in', decode(repeat('ab', 40), 'hex'), 1) RETURNING id::text`, tn.String()).Scan(&id); err != nil {
			t.Fatal(err)
		}
		dests[id] = true
		d.SeedUsageRecords(t, tn, 2)
	}
	d.MigrateTo(t, 47)

	worker := d.Connect(t, "worker")
	claim := func() string {
		t.Helper()
		tx, err := worker.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = tx.Rollback(ctx) }()
		if _, err := tx.Exec(ctx, `SELECT pg_catalog.set_config('app.scope', 'platform', true)`); err != nil {
			t.Fatal(err)
		}
		var id string
		if err := tx.QueryRow(ctx, `SELECT c.destination_id::text FROM pandokos.outbox_relay_claim(pandokos.uuid_v7(), 60, 1) c`).Scan(&id); err != nil {
			t.Fatal(err)
		}
		if err := tx.Commit(ctx); err != nil {
			t.Fatal(err)
		}
		// Settled at once with work left: due again.
		if _, err := super.Exec(ctx, `UPDATE pandokos.event_destination SET lease_token = NULL, lease_until = NULL WHERE id = $1::uuid`, id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	for turn := range 3 {
		seen := map[string]bool{}
		for range dests {
			id := claim()
			if !dests[id] || seen[id] {
				t.Fatalf("turn %d gave %s again, or it is not one of the destinations", turn+1, id)
			}
			seen[id] = true
		}
	}

	var earlier []string
	for _, m := range embeddedMigrations(t) {
		if m.Version == 47 {
			if m.CompatibleFrom != 46 {
				t.Errorf("0047 declares compatible-from %d, want 46", m.CompatibleFrom)
			}
			for _, f := range isolation.LintRollingMigration(m.Version, m.CompatibleFrom, m.SQL, earlier) {
				t.Errorf("%s %s: %s", f.Rule, f.Object, f.Detail)
			}
		}
		earlier = append(earlier, m.SQL)
	}
}
