package isolation

import (
	"errors"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/test/dbtest"
)

// TestLimitRulesNameIdentities is T-1480 and T-1481 continued (the reference of a limit rule moves to the gateway,
// sprint 13.2 §13): the constraint triggers limit_rule_subject_mapping_fkey accept a rule on an identity
// (identity_mapping) of the tenant only; a rule that names nothing, or an identity of another tenant, is refused; and
// an identity that a rule names cannot be deleted, by the tenant or with the issuer by the organization.
func TestLimitRulesNameIdentities(t *testing.T) {
	t.Parallel()
	d := dbtest.NewMigrated(t)
	org := dbtest.NewOrganization(t, d)
	a1, a2 := d.SeedOrganizationTenant(t, org, "rules-a1"), d.SeedOrganizationTenant(t, org, "rules-a2")
	ad := d.Connect(t, "admin")
	sessA := session{name: "tenant-a1", setting: "app.tenant_id", value: a1.String()}
	rule := func(tid tenant.ID, mapping, metric string) error {
		_, err := execIn(t, ad, session{name: "tenant", setting: "app.tenant_id", value: tid.String()},
			`INSERT INTO pandokos.limit_rule (tenant_id, subject_kind, subject_mapping_id, metric, limit_value) VALUES ($1::uuid, 'key', $2::uuid, $3, 10)`,
			tid.String(), mapping, metric)
		return err
	}
	refused := func(what string, err error) {
		t.Helper()
		var pe *pgconn.PgError
		if !errors.As(err, &pe) || !deleteRefused(pe.Code) || pe.ConstraintName != "limit_rule_subject_mapping_fkey" {
			t.Errorf("%s: %v, want a refusal on limit_rule_subject_mapping_fkey", what, err)
		}
	}

	iss := d.SeedOrganizationIssuer(t, org)
	identity := d.SeedTenantIdentityMapping(t, org, iss.ID, a1, d.SeedServiceAccount(t, a1, "workload"), "limited")
	if err := rule(a1, identity, "requests_per_minute"); err != nil {
		t.Fatalf("a rule on an identity: %v", err)
	}
	if got := sqlstate(rule(a1, "0192f0f0-0000-7000-8000-000000000009", "tokens_per_minute")); got != foreignKey {
		t.Errorf("a rule that names no identity: SQLSTATE %q", got)
	}
	if got := sqlstate(rule(a2, identity, "tokens_per_minute")); got != foreignKey {
		t.Errorf("a rule of another tenant on the identity: SQLSTATE %q", got)
	}
	_, err := execIn(t, ad, sessA, `DELETE FROM pandokos.identity_mapping WHERE id = $1::uuid`, identity)
	refused("the tenant deletes an identity a rule names", err)
	_, _, err = attempt(t, ad, []setting{{"app.scope", "organization"}, {"app.organization_id", org.String()}},
		`DELETE FROM pandokos.organization_issuer WHERE id = $1::uuid`, iss.ID)
	refused("the organization deletes the issuer of an identity a rule names", err)
	if _, err := execIn(t, ad, sessA, `DELETE FROM pandokos.limit_rule WHERE subject_mapping_id = $1::uuid`, identity); err != nil {
		t.Fatal(err)
	}
	if _, err := execIn(t, ad, sessA, `DELETE FROM pandokos.identity_mapping WHERE id = $1::uuid`, identity); err != nil {
		t.Errorf("the identity without its rule: %v", err)
	}
}

// deferrableConstraints are the constraints of the schema that can be deferred, with their tables. The two kernel
// functions that move rows between identity tables, platform_issuer_move and identity_convert (migration 0022), run
// SET CONSTRAINTS ALL DEFERRED ... ALL IMMEDIATE: the pair acts on every deferrable constraint of the transaction
// and leaves it in immediate mode, the kernel being unable to name the module's own. The three INITIALLY DEFERRED
// ones below sit on tables that those functions do not write, and the delete side of limit_rule_subject_mapping_fkey
// is the one the pair is meant for. Another deferrable constraint fails the test: revisit the two functions.
var deferrableConstraints = []string{
	"limit_rule_subject_mapping_fkey on pandokos.identity_mapping",
	"limit_rule_subject_mapping_fkey on pandokos.subject_mapping",
	"tenant_price_rate_shape on pandokos.tenant_price_rate",
	"tenant_price_version_shape on pandokos.tenant_price_version",
	"virtual_key_revoke_guard on pandokos.virtual_key",
}

// TestDeferrableConstraintsAreKnown asserts that the deferrable constraints and constraint triggers of the schema
// are exactly deferrableConstraints.
func TestDeferrableConstraintsAreKnown(t *testing.T) {
	t.Parallel()
	d := dbtest.NewMigrated(t)
	rows, err := d.Super(t).Query(ctx(t), `
SELECT c.conname || ' on ' || c.conrelid::regclass::text
  FROM pg_catalog.pg_constraint c JOIN pg_catalog.pg_namespace n ON n.oid = c.connamespace
 WHERE n.nspname = 'pandokos' AND c.condeferrable
UNION
SELECT g.tgname || ' on ' || g.tgrelid::regclass::text
  FROM pg_catalog.pg_trigger g JOIN pg_catalog.pg_class r ON r.oid = g.tgrelid JOIN pg_catalog.pg_namespace n ON n.oid = r.relnamespace
 WHERE n.nspname = 'pandokos' AND g.tgdeferrable AND NOT g.tgisinternal
 ORDER BY 1`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var got []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatal(err)
		}
		got = append(got, name)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got, deferrableConstraints) {
		t.Errorf("deferrable constraints %v, want %v: platform_issuer_move and identity_convert (migration 0022) use "+
			"SET CONSTRAINTS ALL DEFERRED and ALL IMMEDIATE, which act on every deferrable constraint: revisit them",
			got, deferrableConstraints)
	}
}
