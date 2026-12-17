package migrations_test

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/pandokos/pandokos/internal/kernel/store/migrate"
	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/isolation"
)

// TestUpgrade0026 is the upgrade test of migration 0026 for the rolling rule: on a database at 25 that holds an
// organization with a tenant and a tenant without organization, the migration keeps what exists, the three questions of a
// cell pinned to an organization answer to the runtime roles with no scope, the question of v0.4.1 still answers, the record of
// a transit key is written once and never removed, the ledger declares compatible-from 20, a second run changes nothing and
// the lint of rule L-24 accepts the file.
func TestUpgrade0026(t *testing.T) {
	d := dbtest.New(t)
	d.MigrateTo(t, 25)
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
	asRole := func(role, q string, args ...any) (string, error) {
		t.Helper()
		var s string
		err := pgx.BeginFunc(ctx, super, func(tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, `SET LOCAL ROLE `+role); err != nil {
				return err
			}
			return tx.QueryRow(ctx, q, args...).Scan(&s)
		})
		return s, err
	}

	org := dbtest.NewOrganization(t, d)
	other := dbtest.NewOrganization(t, d)
	tn := d.SeedOrganizationTenant(t, org, "up26-tenant")
	loose := d.SeedTenant(t, "up26-loose")
	if _, err := super.Exec(ctx, `DELETE FROM pandokos.organization_tenant WHERE tenant_id = $1::uuid`, loose.String()); err != nil {
		t.Fatal(err)
	}

	res, err := migrate.Apply(ctx, d.Connect(t, "owner"), embeddedMigrations(t)[:26], "v-test")
	if err != nil || len(res.Applied) != 1 || res.Applied[0].Version != 26 {
		t.Fatalf("the upgrade: %+v %v", res, err)
	}

	t.Run("what existed stays", func(t *testing.T) {
		if got := scalar(`SELECT count(*)::text FROM pandokos.organization_tenant WHERE tenant_id = $1::uuid AND organization_id = $2::uuid`, tn.String(), org.String()); got != "1" {
			t.Errorf("%s links, want 1", got)
		}
		if got := scalar(`SELECT count(*)::text FROM pandokos.organization_transit_key`); got != "0" {
			t.Errorf("%s records of transit keys, want none", got)
		}
	})

	t.Run("the questions of a cell pinned to an organization", func(t *testing.T) {
		for _, role := range []string{"pandokos_gateway", "pandokos_admin", "pandokos_worker"} {
			if got, err := asRole(role, `SELECT pandokos.cell_organization_of($1::uuid)::text`, tn.String()); err != nil || got != org.String() {
				t.Errorf("%s: cell_organization_of = %q, %v; want %s", role, got, err, org)
			}
			if got, err := asRole(role, `SELECT coalesce(pandokos.cell_organization_of($1::uuid)::text, 'null')`, loose.String()); err != nil || got != "null" {
				t.Errorf("%s: cell_organization_of of a tenant without organization = %q, %v; want null", role, got, err)
			}
			if got, err := asRole(role, `SELECT pandokos.cell_organization_holds($1::uuid, $2::uuid)::text`, org.String(), tn.String()); err != nil || got != "true" {
				t.Errorf("%s: cell_organization_holds = %q, %v; want true", role, got, err)
			}
			if got, err := asRole(role, `SELECT pandokos.cell_organization_holds($1::uuid, $2::uuid)::text`, other.String(), tn.String()); err != nil || got != "false" {
				t.Errorf("%s: cell_organization_holds of another organization = %q, %v; want false", role, got, err)
			}
			// The other organization, the tenant without organization and the one of the organization: only the first two are outside.
			if got, err := asRole(role, `SELECT pandokos.cell_outside_organization($1::uuid)::text`, org.String()); err != nil || got != "2" {
				t.Errorf("%s: cell_outside_organization = %q, %v; want 2 (the other organization and the loose tenant)", role, got, err)
			}
		}
		if _, err := asRole("pandokos_gateway", `SELECT pandokos.cell_organization_of(NULL)::text`); err == nil {
			t.Error("cell_organization_of(NULL) answered")
		}
	})

	t.Run("the question of v0.4.1 still answers", func(t *testing.T) {
		if got, err := asRole("pandokos_gateway", `SELECT pandokos.cell_other_tenants($1::uuid)::text`, tn.String()); err != nil || got != "1" {
			t.Errorf("cell_other_tenants = %q, %v; want 1 (the loose tenant)", got, err)
		}
	})

	t.Run("the record of a transit key is written once and never removed", func(t *testing.T) {
		d.SeedOrganizationKEK(t, org)
		if _, err := super.Exec(ctx, `INSERT INTO pandokos.organization_transit_key (organization_id, name) VALUES ($1::uuid, 'org-key-1')`, org.String()); err != nil {
			t.Fatal(err)
		}
		if _, err := super.Exec(ctx, `UPDATE pandokos.organization_transit_key SET name = 'org-key-2' WHERE organization_id = $1::uuid`, org.String()); err == nil {
			t.Error("the name of a transit key was changed")
		}
		if _, err := super.Exec(ctx, `DELETE FROM pandokos.organization_transit_key WHERE organization_id = $1::uuid`, org.String()); err == nil {
			t.Error("the record of a transit key was deleted")
		}
		if _, err := super.Exec(ctx, `TRUNCATE pandokos.organization_transit_key`); err == nil {
			t.Error("the records of transit keys were truncated")
		}
		if _, err := super.Exec(ctx, `UPDATE pandokos.organization_transit_key SET destroyed_at = now() WHERE organization_id = $1::uuid`, org.String()); err != nil {
			t.Fatal(err)
		}
		first := scalar(`SELECT destroyed_at::text FROM pandokos.organization_transit_key WHERE organization_id = $1::uuid`, org.String())
		if _, err := super.Exec(ctx, `UPDATE pandokos.organization_transit_key SET destroyed_at = NULL WHERE organization_id = $1::uuid`, org.String()); err != nil {
			t.Fatal(err)
		}
		if got := scalar(`SELECT destroyed_at::text FROM pandokos.organization_transit_key WHERE organization_id = $1::uuid`, org.String()); got != first {
			t.Errorf("destroyed_at went from %s to %s", first, got)
		}
	})

	t.Run("the ledger declares the upgrade as rolling and a second run changes nothing", func(t *testing.T) {
		if got := scalar(`SELECT name || ':' || compatible_from FROM pandokos.schema_migration WHERE version = 26`); got != "organization_cells:20" {
			t.Errorf("row 26 is %q, want organization_cells:20", got)
		}
		res, err := migrate.Apply(ctx, d.Connect(t, "owner"), embeddedMigrations(t)[:26], "v-test")
		if err != nil || len(res.Applied) != 0 {
			t.Fatalf("a second run: %+v %v, want nothing applied", res, err)
		}
	})

	t.Run("the lint accepts the file (L-24)", func(t *testing.T) {
		var earlier []string
		for _, m := range embeddedMigrations(t) {
			if m.Version == 26 {
				if m.CompatibleFrom != 20 {
					t.Errorf("0026 declares compatible-from %d, want 20", m.CompatibleFrom)
				}
				if fs := isolation.LintRollingMigration(m.Version, m.CompatibleFrom, m.SQL, earlier); len(fs) != 0 {
					t.Errorf("L-24 findings: %+v", fs)
				}
			}
			earlier = append(earlier, m.SQL)
		}
	})
}
