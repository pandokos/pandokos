package migrations_test

import (
	"context"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/composition"
	"github.com/pandokos/pandokos/internal/kernel/module"
	"github.com/pandokos/pandokos/internal/kernel/store/migrate"
	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/isolation"
)

// TestUpgrade0025 is the upgrade test of the rolling rule for the governance migration (sprint 13.3): on a database at
// 24 with an organization of two tenants, a grant of a model to one of them and a ceiling of the platform on each, the
// migration mirrors them for the organization (the model, and one ceiling with the identifier of the lowest rule), keeps
// the tables of v0.4, declares compatible-from 20, converts nothing more on a second run, and the lint of rule L-24
// accepts the file.
func TestUpgrade0025(t *testing.T) {
	// The binary's list: the kernel numbers a file above another module's, so the gateway alone has a gap.
	ms, err := module.Migrations(composition.Declared())
	if err != nil {
		t.Fatal(err)
	}
	d := dbtest.New(t)
	d.MigrateTo(t, 23)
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
	if res, err := migrate.Apply(ctx, d.Connect(t, "owner"), ms[:24], "v-test"); err != nil || len(res.Applied) != 1 || res.Applied[0].Version != 24 {
		t.Fatalf("the migration before: %+v %v", res, err)
	}

	org := dbtest.NewOrganization(t, d)
	a, b := d.SeedOrganizationTenant(t, org, "up25-a"), d.SeedOrganizationTenant(t, org, "up25-b")
	d.SeedProvider(t, "up25")
	model := d.SeedModel(t, "up25", "up25-model")
	if _, err := super.Exec(ctx, `INSERT INTO pandokos.model_tenant_grant (model_id, tenant_id) VALUES ($1::uuid, $2::uuid)`, model, a.String()); err != nil {
		t.Fatal(err)
	}
	var lowest string
	for _, tn := range []string{a.String(), b.String()} {
		var id string
		if err := super.QueryRow(ctx, `INSERT INTO pandokos.platform_limit_rule (tenant_id, metric, limit_value) VALUES ($1::uuid, 'requests_per_day', 500) RETURNING id::text`, tn).Scan(&id); err != nil {
			t.Fatal(err)
		}
		if lowest == "" || id < lowest {
			lowest = id
		}
	}

	res, err := migrate.Apply(ctx, d.Connect(t, "owner"), ms[:25], "v-test")
	if err != nil || len(res.Applied) != 1 || res.Applied[0].Version != 25 {
		t.Fatalf("the upgrade: %+v %v", res, err)
	}

	t.Run("the organization holds the model its tenant held", func(t *testing.T) {
		if got := scalar(`SELECT count(*)::text FROM pandokos.model_organization_grant WHERE model_id = $1::uuid AND organization_id = $2::uuid`, model, org.String()); got != "1" {
			t.Errorf("%s grants of the organization, want 1", got)
		}
		if got := scalar(`SELECT count(*)::text FROM pandokos.model_tenant_grant`); got != "1" {
			t.Errorf("%s grants of tenants, the v0.4 row must stay, want 1", got)
		}
	})

	t.Run("the ceiling of the platform is the organization's, with the lowest identifier", func(t *testing.T) {
		if got := scalar(`SELECT id::text || ':' || organization_id::text || ':' || limit_value FROM pandokos.platform_organization_limit`); got != lowest+":"+org.String()+":500" {
			t.Errorf("the ceiling is %q, want %s:%s:500", got, lowest, org)
		}
		if got := scalar(`SELECT count(*)::text FROM pandokos.platform_limit_rule`); got != "2" {
			t.Errorf("%s rules of v0.4, want 2", got)
		}
	})

	t.Run("the conversion is not final before the upgrade is complete", func(t *testing.T) {
		if got := scalar(`SELECT (converted_at IS NULL)::text FROM pandokos.governance_state`); got != "true" {
			t.Errorf("converted_at is set before the upgrade is complete")
		}
	})

	t.Run("the ledger declares the upgrade as rolling and a second run applies nothing", func(t *testing.T) {
		if got := scalar(`SELECT name || ':' || compatible_from FROM pandokos.schema_migration WHERE version = 25`); got != "governance:20" {
			t.Errorf("row 25 is %q, want governance:20", got)
		}
		res, err := migrate.Apply(ctx, d.Connect(t, "owner"), ms[:25], "v-test")
		if err != nil || len(res.Applied) != 0 {
			t.Fatalf("a second run: %+v %v, want nothing applied", res, err)
		}
	})

	t.Run("the lint accepts the file (L-24)", func(t *testing.T) {
		var earlier []string
		for _, m := range ms {
			if m.Version == 25 {
				if m.CompatibleFrom != 20 {
					t.Errorf("0025 declares compatible-from %d, want 20", m.CompatibleFrom)
				}
				if fs := isolation.LintRollingMigration(m.Version, m.CompatibleFrom, m.SQL, earlier); len(fs) != 0 {
					t.Errorf("L-24 findings: %+v", fs)
				}
			}
			earlier = append(earlier, m.SQL)
		}
	})
}
