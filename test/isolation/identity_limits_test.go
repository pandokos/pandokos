package isolation

import (
	"errors"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/test/dbtest"
)

// TestLimitRulesNameIdentities is T-1480 and T-1481 continued (the reference of a limit rule moves to the gateway,
// sprint 13.2 §13): the constraint triggers limit_rule_subject_mapping_fkey accept a rule on a mapping of v0.4
// (subject_mapping) or on an identity (identity_mapping) of the tenant. During the roll-out a v0.4 instance makes a
// mapping and a rule on it before the mirror catches up; the rules on a mapping of a tenant issuer and of a platform
// issuer name the identity after the completion, which deletes the rows of v0.4 and converts the platform issuer; a
// rule is made on an identity of an organization issuer; a rule that names nothing is refused; and a mapping or an
// identity that a rule names cannot be deleted while no other row holds it.
func TestLimitRulesNameIdentities(t *testing.T) {
	t.Parallel()
	d := dbtest.NewMigrated(t)
	w := d.SeedLegacyWorld(t)
	worker := d.Open(t, store.RoleWorker)
	convert := func() {
		t.Helper()
		if _, err := worker.ConvertIdentity(ctx(t)); err != nil {
			t.Fatalf("ConvertIdentity: %v", err)
		}
	}
	ad := d.Connect(t, "admin")
	sessA := session{name: "tenant-a1", setting: "app.tenant_id", value: w.A1.String()}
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
	rules := func(mapping string) int {
		return d.Count(t, `SELECT count(*)::int FROM pandokos.limit_rule WHERE subject_mapping_id = $1::uuid`, mapping)
	}
	convert()

	// v0.4 maps a subject and limits it in the same breath: the mirror has not seen the mapping yet.
	fresh := d.SeedLegacyMapping(t, w.TenantIssuer, w.A1, w.SA[w.A1], "fresh")
	if err := rule(w.A1, fresh, "requests_per_minute"); err != nil {
		t.Fatalf("a rule of v0.4 on a mapping not mirrored yet: %v", err)
	}
	var onPlatform string
	d.SuperQueryRow(t, `SELECT id::text FROM pandokos.subject_mapping WHERE platform_issuer_id = $1::uuid`, &onPlatform, w.OneTenant.ID)
	if err := rule(w.A1, onPlatform, "requests_per_minute"); err != nil {
		t.Fatalf("a rule on a mapping of a platform issuer: %v", err)
	}
	if got := sqlstate(rule(w.A1, "0192f0f0-0000-7000-8000-000000000009", "tokens_per_minute")); got != foreignKey {
		t.Errorf("a rule that names no mapping and no identity: SQLSTATE %q", got)
	}
	if got := sqlstate(rule(w.A2, fresh, "tokens_per_minute")); got != foreignKey {
		t.Errorf("a rule of another tenant on the mapping: SQLSTATE %q", got)
	}
	_, err := execIn(t, ad, sessA, `DELETE FROM pandokos.subject_mapping WHERE id = $1::uuid`, fresh)
	refused("v0.4 deletes a mapping a rule names", err)
	convert()

	// The completion deletes the rows of v0.4 and converts the platform issuer: the rules stay, on the identities.
	d.CompleteUpgrade(t)
	convert()
	if n := d.Count(t, `SELECT count(*)::int FROM pandokos.subject_mapping WHERE id = ANY($1::uuid[])`, []string{fresh, onPlatform}); n != 0 {
		t.Fatalf("%d mappings of v0.4 are left after the completion", n)
	}
	for what, m := range map[string]string{"a tenant issuer": fresh, "a platform issuer": onPlatform} {
		if rules(m) != 1 || d.Count(t, `SELECT count(*)::int FROM pandokos.identity_mapping WHERE id = $1::uuid AND tenant_id = $2::uuid AND NOT legacy`, m, w.A1.String()) != 1 {
			t.Errorf("the rule on the mapping of %s does not name an identity of the tenant after the completion", what)
		}
	}
	if n := d.Count(t, `SELECT count(*)::int FROM pandokos.platform_issuer WHERE id = $1::uuid`, w.OneTenant.ID); n != 0 {
		t.Error("the platform issuer whose mapping a rule names was not converted")
	}

	// An identity of an organization issuer, mapped after the completion, takes a rule; it cannot go while the rule
	// is there, and goes once the rule is deleted.
	iss := d.SeedOrganizationIssuer(t, w.OrgA)
	identity := d.SeedTenantIdentityMapping(t, w.OrgA, iss.ID, w.A1, w.SA[w.A1], "after-completion")
	if err := rule(w.A1, identity, "requests_per_minute"); err != nil {
		t.Fatalf("a rule on an identity: %v", err)
	}
	_, err = execIn(t, ad, sessA, `DELETE FROM pandokos.identity_mapping WHERE id = $1::uuid`, identity)
	refused("the tenant deletes an identity a rule names", err)
	_, _, err = attempt(t, ad, []setting{{"app.scope", "organization"}, {"app.organization_id", w.OrgA.String()}},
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
