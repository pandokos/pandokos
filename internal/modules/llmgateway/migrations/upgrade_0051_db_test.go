package migrations_test

import (
	"context"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/composition"
	"github.com/pandokos/pandokos/internal/kernel/module"
	"github.com/pandokos/pandokos/internal/kernel/store/migrate"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/isolation"
)

// The statements with which the binary of v0.7 enters and replaces a credential: they name neither column of the address.
const (
	enterOfV07 = `INSERT INTO pandokos.provider_credential (tenant_id, id, provider, label, description, is_default, key_version,
			secret, fingerprint, hint, expires_at, validated_at)
		VALUES ($1::uuid, pandokos.uuid_v7(), $2::text, $3::text, '',
			NOT EXISTS (SELECT 1 FROM pandokos.provider_credential_metadata m WHERE m.provider = $2::text AND m.is_default),
			1, decode(repeat('ab', 40), 'hex'), repeat('a', 32), '', NULL, NULL)`
	replaceOfV07 = `UPDATE pandokos.provider_credential
		   SET key_version = 1, secret = decode(repeat($2::text, 40), 'hex'), fingerprint = repeat('b', 32), hint = '', expires_at = NULL, validated_at = NULL
		 WHERE label = $1::text AND state <> 'revoked'`
)

// TestMigration0051: on a database at 50 with credentials of two tenants, migration 0051 applies with compatible-from 48
// and a clean rolling lint; each credential has the address of its provider's default endpoint, enabled or not, and no
// other column changes. After it the database writes the address, for the statements of v0.7 too: today's when a secret
// is entered or replaced, the same for every other change, and never the one that a statement gives.
func TestMigration0051(t *testing.T) {
	t.Parallel()
	all, err := module.Migrations(composition.Declared())
	if err != nil {
		t.Fatal(err)
	}
	if len(all) < 51 {
		t.Fatalf("the binary has %d migrations, want 0051", len(all))
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	d := dbtest.New(t)
	d.MigrateTo(t, 50)
	super := d.Super(t)
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := super.Exec(ctx, q, args...); err != nil {
			t.Fatalf("%v\n%s", err, q)
		}
	}
	scalar := func(q string, args ...any) (s string) {
		t.Helper()
		if err := super.QueryRow(ctx, q, args...).Scan(&s); err != nil {
			t.Fatalf("%v\n%s", err, q)
		}
		return s
	}
	org := dbtest.NewOrganization(t, d)
	one, two := d.SeedOrganizationTenant(t, org, "address-one"), d.SeedOrganizationTenant(t, org, "address-two")
	for _, name := range []string{"local", "stopped", "bare"} {
		exec(`INSERT INTO pandokos.provider (name, api_family) VALUES ($1, 'openai')`, name)
	}
	const endpoint = `INSERT INTO pandokos.provider_endpoint (provider_id, name, base_url, private, enabled, is_default)
		SELECT id, $2, $3, $4, $5, $6 FROM pandokos.provider WHERE name = $1`
	exec(endpoint, "local", "default", "http://10.0.0.1:8000/v1", true, true, true)
	exec(endpoint, "local", "second", "https://second.example.test", false, true, false)
	exec(endpoint, "stopped", "default", "https://stopped.example.test", false, false, true)

	admin := d.Connect(t, "admin")
	as := func(tid tenant.ID, q string, args ...any) error {
		t.Helper()
		tx, err := admin.Begin(ctx)
		if err != nil {
			return err
		}
		defer func() { _ = tx.Rollback(ctx) }()
		if _, err := tx.Exec(ctx, `SELECT set_config('app.tenant_id', $1, true)`, tid.String()); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, q, args...); err != nil {
			return err
		}
		return tx.Commit(ctx)
	}
	must := func(tid tenant.ID, q string, args ...any) {
		t.Helper()
		if err := as(tid, q, args...); err != nil {
			t.Fatalf("%v\n%s", err, q)
		}
	}
	must(one, enterOfV07, one.String(), "openai", "public")
	must(two, enterOfV07, two.String(), "openai", "public")
	must(one, enterOfV07, one.String(), "local", "local")
	must(one, enterOfV07, one.String(), "stopped", "stopped")
	must(one, enterOfV07, one.String(), "bare", "bare")
	must(two, enterOfV07, two.String(), "local", "gone")
	must(two, `UPDATE pandokos.provider_credential SET state = 'revoked' WHERE label = 'gone'`)

	const rows = `SELECT string_agg((to_jsonb(c) - 'base_url' - 'private')::text, E'\n' ORDER BY id) FROM pandokos.provider_credential c`
	const facts = `SELECT prosecdef::text || ' ' || proconfig::text || ' ' || pg_get_function_result(oid)
		FROM pg_proc WHERE proname = 'provider_credential_guard' AND pronamespace = 'pandokos'::regnamespace`
	before, function := scalar(rows), scalar(facts)

	res, err := migrate.Apply(ctx, d.Connect(t, "owner"), all[:51], "v-test")
	if err != nil || len(res.Applied) != 1 || res.Applied[0].Version != 51 {
		t.Fatalf("the upgrade: %+v %v", res, err)
	}
	if got := scalar(`SELECT name || ':' || compatible_from FROM pandokos.schema_migration WHERE version = 51`); got != "credential_address:48" {
		t.Errorf("row 51 is %q", got)
	}
	if got := scalar(rows); got != before {
		t.Errorf("the credentials were\n%s\nand are\n%s", before, got)
	}
	if got := scalar(facts); got != function {
		t.Errorf("the function was %q and is %q", function, got)
	}
	if got := scalar(`SELECT count(*)::text FROM pg_class WHERE relname IN ('provider', 'provider_endpoint', 'provider_credential')
		AND relnamespace = 'pandokos'::regnamespace AND relrowsecurity AND relforcerowsecurity`); got != "3" {
		t.Errorf("row-level security is forced on %s of the 3 tables", got)
	}
	if got := scalar(`SELECT count(*)::text FROM pg_trigger WHERE tgrelid = 'pandokos.provider_credential'::regclass AND NOT tgisinternal AND tgenabled <> 'O'`); got != "0" {
		t.Errorf("%s triggers are off", got)
	}
	address := func(tid tenant.ID, label, want string) {
		t.Helper()
		if got := scalar(`SELECT base_url || ' ' || private FROM pandokos.provider_credential WHERE tenant_id = $1::uuid AND label = $2`, tid.String(), label); got != want {
			t.Errorf("the credential %s is for %q, want %q", label, got, want)
		}
	}
	const public, local = "https://api.openai.com false", "http://10.0.0.1:8000/v1 true"
	address(one, "public", public)
	address(two, "public", public)
	address(one, "local", local)
	address(two, "gone", local)
	address(one, "stopped", "https://stopped.example.test false")
	address(one, "bare", " false")

	// The catalogue changes: no credential follows it.
	exec(`UPDATE pandokos.provider_endpoint SET is_default = false WHERE base_url = 'http://10.0.0.1:8000/v1'`)
	exec(`UPDATE pandokos.provider_endpoint SET is_default = true WHERE base_url = 'https://second.example.test'`)
	address(one, "local", local)
	must(one, `UPDATE pandokos.provider_credential SET description = 'changed', state = 'disabled' WHERE label = 'local'`)
	address(one, "local", local)

	// A binary of v0.7 enters one more and replaces one.
	const second = "https://second.example.test false"
	must(two, enterOfV07, two.String(), "local", "late")
	address(two, "late", second)
	must(one, replaceOfV07, "local", "cd")
	address(one, "local", second)
	must(one, replaceOfV07, "bare", "cd")
	address(one, "bare", " false")
	address(one, "public", public)
	must(one, `UPDATE pandokos.provider_credential SET state = 'revoked' WHERE label = 'local'`)
	address(one, "local", second)

	// No runtime role writes the address, and what another writes is not kept.
	for _, q := range []string{`UPDATE pandokos.provider_credential SET base_url = 'https://other.example.test'`, `UPDATE pandokos.provider_credential SET private = true`} {
		wantState(t, q, as(one, q), "42501", "")
	}
	exec(`UPDATE pandokos.provider_credential SET base_url = 'https://other.example.test', private = true WHERE label = 'public'`)
	address(one, "public", public)

	var earlier []string
	for _, e := range all[:50] {
		earlier = append(earlier, e.SQL)
	}
	for _, f := range isolation.LintRollingMigration(51, all[50].CompatibleFrom, all[50].SQL, earlier) {
		t.Errorf("%s %s: %s", f.Rule, f.Object, f.Detail)
	}
}
