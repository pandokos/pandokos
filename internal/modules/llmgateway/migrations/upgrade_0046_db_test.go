package migrations_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/composition"
	"github.com/pandokos/pandokos/internal/kernel/module"
	"github.com/pandokos/pandokos/internal/kernel/store/migrate"
	"github.com/pandokos/pandokos/test/dbtest"
)

// TestUpgrade0046 is T-2104: ceilings that were never converted are converted by the migration; ceilings that were
// converted and then changed are not overwritten by the old copy; a rule keeps naming its identity, and an identity
// that a rule names stays, as before.
func TestUpgrade0046(t *testing.T) {
	ms, err := module.Migrations(composition.Declared())
	if err != nil {
		t.Fatal(err)
	}
	for _, converted := range []bool{false, true} {
		name := "never converted"
		if converted {
			name = "converted and then changed"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			d := dbtest.New(t)
			d.MigrateTo(t, 44)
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
			exec := func(q string, args ...any) {
				t.Helper()
				if _, err := super.Exec(ctx, q, args...); err != nil {
					t.Fatalf("%v\n%s", err, q)
				}
			}
			org := dbtest.NewOrganization(t, d)
			tn := d.SeedOrganizationTenant(t, org, "up46")
			sa := d.SeedServiceAccount(t, tn, "up46")
			issuer := d.SeedOrganizationIssuer(t, org)
			named := d.SeedTenantIdentityMapping(t, org, issuer.ID, tn, sa, "named")
			free := d.SeedTenantIdentityMapping(t, org, issuer.ID, tn, sa, "free")
			d.SeedLimitRule(t, tn, "key", named, "requests_per_day", 100)
			ceiling := scalar(`INSERT INTO pandokos.platform_limit_rule (tenant_id, metric, limit_value, currency, enforce, thresholds)
				VALUES ($1::uuid, 'cost_per_month', 5000000, 'EUR', false, '{50,90}') RETURNING id::text`, tn.String())
			d.CompleteUpgrade(t)
			// The schema of a new database records the conversion: forget it, as on an installation that no worker of
			// the previous release served.
			d.SuperExecReplica(t, "forget the conversion", `UPDATE pandokos.governance_state SET converted_at = NULL`)
			d.SuperExecReplica(t, "forget the converted rows", `DELETE FROM pandokos.platform_organization_limit`)
			if converted {
				exec(`SELECT set_config('app.scope', 'platform', false)`)
				exec(`SELECT pandokos.governance_convert()`)
				exec(`SELECT set_config('app.scope', '', false)`)
				if got := scalar(`SELECT count(*)::text FROM pandokos.governance_state WHERE converted_at IS NOT NULL`); got != "1" {
					t.Fatalf("the conversion is not recorded")
				}
				d.SuperExecReplica(t, "change the ceiling", `UPDATE pandokos.platform_organization_limit SET limit_value = 9000000`)
			}

			res, err := migrate.Apply(ctx, d.Connect(t, "owner"), ms[:46], "v-test")
			if err != nil || len(res.Applied) != 2 {
				t.Fatalf("the upgrade: %+v %v", res, err)
			}
			// The conversion was the only caller of the function of the time zones of organizations.
			if got := scalar(`SELECT count(*)::text FROM pg_catalog.pg_proc WHERE pronamespace = 'pandokos'::regnamespace AND proname = 'organization_time_zones'`); got != "0" {
				t.Errorf("organization_time_zones is still there")
			}
			value := "5000000"
			if converted {
				value = "9000000"
			}
			want := ceiling + " " + org.String() + " " + value + " EUR {50,90} false"
			if got := scalar(`SELECT concat_ws(' ', id::text, organization_id::text, limit_value::text, currency, thresholds::text, enforce::text)
				FROM pandokos.platform_organization_limit`); got != want {
				t.Errorf("the ceiling is %q, want %q", got, want)
			}

			if got := scalar(`SELECT count(*)::text FROM pandokos.limit_rule WHERE subject_mapping_id = $1::uuid`, named); got != "1" {
				t.Errorf("%s rules name the identity, want 1", got)
			}
			foreignKey := func(what string, err error) {
				t.Helper()
				if err == nil || sqlState(err) != "23503" || !strings.Contains(err.Error(), "limit_rule_subject_mapping_fkey") {
					t.Errorf("%s: %v, want 23503 limit_rule_subject_mapping_fkey", what, err)
				}
			}
			_, err = super.Exec(ctx, `DELETE FROM pandokos.identity_mapping WHERE id = $1::uuid`, named)
			foreignKey("the deletion of an identity that a rule names", err)
			_, err = super.Exec(ctx, `UPDATE pandokos.limit_rule SET subject_mapping_id = $1::uuid WHERE subject_mapping_id = $2::uuid`, "0192f0f0-0000-7000-8000-000000000001", named)
			foreignKey("a rule that names no identity", err)
			exec(`DELETE FROM pandokos.identity_mapping WHERE id = $1::uuid`, free)
			exec(`UPDATE pandokos.limit_rule SET limit_value = 101 WHERE subject_mapping_id = $1::uuid`, named)
		})
	}
}
