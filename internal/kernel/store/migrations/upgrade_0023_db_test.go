package migrations_test

import (
	"context"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/store/migrate"
	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/isolation"
)

// TestUpgrade0023 is the upgrade test of migration 0023 for the rolling rule: on a database at 22 that holds an
// organization with a tenant, the migration keeps what exists, gives the suspension of the tenant an event in the log
// of its organization, declares compatible-from 20, changes nothing on a second run, and the lint of rule L-24 accepts
// the file.
func TestUpgrade0023(t *testing.T) {
	d := dbtest.New(t)
	d.MigrateTo(t, 22)
	super := d.Super(t)
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	scalar := func(q string, args ...any) string {
		t.Helper()
		var s string
		if err := super.QueryRow(ctx, q, args...).Scan(&s); err != nil {
			t.Fatalf("%v\n%s", err, q)
		}
		return s
	}

	org := dbtest.NewOrganization(t, d)
	tn := d.SeedOrganizationTenant(t, org, "up23-tenant")

	res, err := migrate.Apply(ctx, d.Connect(t, "owner"), embeddedMigrations(t)[:23], "v-test")
	if err != nil || len(res.Applied) != 1 || res.Applied[0].Version != 23 {
		t.Fatalf("the upgrade: %+v %v", res, err)
	}

	t.Run("what existed stays and the log starts empty", func(t *testing.T) {
		if got := scalar(`SELECT count(*)::text FROM pandokos.organization_tenant WHERE tenant_id = $1::uuid AND organization_id = $2::uuid`, tn.String(), org.String()); got != "1" {
			t.Errorf("%s links, want 1", got)
		}
		if got := scalar(`SELECT count(*)::text FROM pandokos.organization_outbox_event`); got != "0" {
			t.Errorf("%s events, want none", got)
		}
	})

	t.Run("a suspension is an event of the organization", func(t *testing.T) {
		if _, err := super.Exec(ctx, `UPDATE pandokos.tenant SET state = 'suspended' WHERE id = $1::uuid`, tn.String()); err != nil {
			t.Fatal(err)
		}
		if got := scalar(`SELECT type || ':' || subject FROM pandokos.organization_outbox_event WHERE organization_id = $1::uuid`, org.String()); got != "io.pandokos.organization.tenant_suspended.v1:"+tn.String() {
			t.Errorf("the event is %q", got)
		}
	})

	t.Run("the ledger declares the upgrade as rolling and a second run changes nothing", func(t *testing.T) {
		if got := scalar(`SELECT name || ':' || compatible_from FROM pandokos.schema_migration WHERE version = 23`); got != "organization_events:20" {
			t.Errorf("row 23 is %q, want organization_events:20", got)
		}
		res, err := migrate.Apply(ctx, d.Connect(t, "owner"), embeddedMigrations(t)[:23], "v-test")
		if err != nil || len(res.Applied) != 0 {
			t.Fatalf("a second run: %+v %v, want nothing applied", res, err)
		}
	})

	t.Run("the lint accepts the file (L-24)", func(t *testing.T) {
		var earlier []string
		for _, m := range embeddedMigrations(t) {
			if m.Version == 23 {
				if m.CompatibleFrom != 20 {
					t.Errorf("0023 declares compatible-from %d, want 20", m.CompatibleFrom)
				}
				if fs := isolation.LintRollingMigration(m.Version, m.CompatibleFrom, m.SQL, earlier); len(fs) != 0 {
					t.Errorf("L-24 findings: %+v", fs)
				}
			}
			earlier = append(earlier, m.SQL)
		}
	})
}
