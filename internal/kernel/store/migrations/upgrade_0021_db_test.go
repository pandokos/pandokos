package migrations_test

import (
	"context"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/store/migrate"
	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/isolation"
)

// TestUpgrade0021 is T-1401 in the form that part A of sprint 13.1 needs for the rolling rule: migration 0021 on
// a database at 20 that holds tenants in several states gives each tenant that is not deleted an organization of
// its own (its name, its display name, a maximum of one tenant), one row of the adoption in the organization's
// log at sequence 1 and one row of the platform's log with the count; a deleted tenant has none; the ledger row
// declares compatible-from 20; nothing is recorded as complete; a second run changes nothing; the lint of rule
// L-24 accepts the file.
func TestUpgrade0021(t *testing.T) {
	d := dbtest.New(t)
	d.MigrateTo(t, 20)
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

	active := d.SeedTenantBare(t, "up21-active")
	suspended := d.SeedTenantBare(t, "up21-suspended")
	deleted := d.SeedTenantBare(t, "up21-deleted")
	d.SuperExecReplica(t, "suspend", `UPDATE pandokos.tenant SET state = 'suspended', display_name = 'Suspended one' WHERE id = $1::uuid`, suspended.String())
	d.SuperExecReplica(t, "delete", `UPDATE pandokos.tenant SET state = 'deleted' WHERE id = $1::uuid`, deleted.String())

	res, err := migrate.Apply(ctx, d.Connect(t, "owner"), embeddedMigrations(t)[:21], "v-test")
	if err != nil || len(res.Applied) != 1 || res.Applied[0].Version != 21 {
		t.Fatalf("the upgrade: %+v %v", res, err)
	}

	t.Run("each tenant that is not deleted has an organization of its own", func(t *testing.T) {
		if got := scalar(`SELECT count(*)::text FROM pandokos.organization`); got != "2" {
			t.Errorf("%s organizations, want 2", got)
		}
		for _, c := range []struct{ id, name, display string }{
			{active.String(), "up21-active", ""},
			{suspended.String(), "up21-suspended", "Suspended one"},
		} {
			got := scalar(`SELECT o.name || '|' || o.display_name || '|' || o.max_tenants || '|' || o.state
				FROM pandokos.organization_tenant l JOIN pandokos.organization o ON o.id = l.organization_id WHERE l.tenant_id = $1::uuid`, c.id)
			if want := c.name + "|" + c.display + "|1|active"; got != want {
				t.Errorf("the organization of %s is %q, want %q", c.name, got, want)
			}
		}
		if got := scalar(`SELECT count(*)::text FROM pandokos.organization_tenant WHERE tenant_id = $1::uuid`, deleted.String()); got != "0" {
			t.Errorf("the deleted tenant has %s links, want none", got)
		}
	})

	t.Run("the adoption is in both logs", func(t *testing.T) {
		if got := scalar(`SELECT count(*)::text FROM pandokos.organization_audit_event WHERE action = 'organization.adopt' AND seq = 1 AND actor_type = 'host'`); got != "2" {
			t.Errorf("%s adoption rows at sequence 1, want 2", got)
		}
		if got := scalar(`SELECT count(*)::text FROM pandokos.organization_audit_event`); got != "2" {
			t.Errorf("%s rows in the organizations' logs, want 2", got)
		}
		if got := scalar(`SELECT detail ->> 'organizations' FROM pandokos.platform_audit_event WHERE action = 'organization.adopt'`); got != "2" {
			t.Errorf("the platform's row counts %s organizations, want 2", got)
		}
	})

	t.Run("nothing is complete and the ledger declares the upgrade as rolling", func(t *testing.T) {
		if got := scalar(`SELECT count(*)::text FROM pandokos.upgrade_completed`); got != "0" {
			t.Errorf("%s completed upgrades, want none", got)
		}
		if got := scalar(`SELECT name || ':' || compatible_from FROM pandokos.schema_migration WHERE version = 21`); got != "organizations:20" {
			t.Errorf("row 21 is %q, want organizations:20", got)
		}
	})

	t.Run("a second run changes nothing", func(t *testing.T) {
		res, err := migrate.Apply(ctx, d.Connect(t, "owner"), embeddedMigrations(t)[:21], "v-test")
		if err != nil || len(res.Applied) != 0 {
			t.Fatalf("a second run: %+v %v, want nothing applied", res, err)
		}
		if got := scalar(`SELECT count(*)::text FROM pandokos.organization`); got != "2" {
			t.Errorf("%s organizations after a second run, want 2", got)
		}
	})

	t.Run("the lint accepts the file (L-24)", func(t *testing.T) {
		var earlier []string
		for _, m := range embeddedMigrations(t) {
			if m.Version == 21 {
				if m.CompatibleFrom != 20 {
					t.Errorf("0021 declares compatible-from %d, want 20", m.CompatibleFrom)
				}
				if fs := isolation.LintRollingMigration(m.Version, m.CompatibleFrom, m.SQL, earlier); len(fs) != 0 {
					t.Errorf("L-24 findings: %+v", fs)
				}
			}
			earlier = append(earlier, m.SQL)
		}
	})
}
