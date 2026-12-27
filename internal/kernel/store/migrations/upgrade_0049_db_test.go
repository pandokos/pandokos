package migrations_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/isolation"
)

// functionFacts is what a migration that replaces a function leaves as it was: who runs it, who may call it, its
// settings and its result.
const functionFacts = `SELECT string_agg(proname || ' ' || prosecdef || ' ' || COALESCE(proacl::text, '') || ' ' || proconfig::text || ' ' || pg_get_function_result(oid), E'\n' ORDER BY proname)
	FROM pg_proc WHERE proname = ANY($1::text[]) AND pronamespace = 'pandokos'::regnamespace`

func lintRolls(t *testing.T, version, from int) {
	t.Helper()
	var earlier []string
	for _, m := range embeddedMigrations(t) {
		if m.Version == version {
			if m.CompatibleFrom != from {
				t.Errorf("%s declares compatible-from %d, want %d", m.ID(), m.CompatibleFrom, from)
			}
			for _, f := range isolation.LintRollingMigration(m.Version, m.CompatibleFrom, m.SQL, earlier) {
				t.Errorf("%s %s: %s", f.Rule, f.Object, f.Detail)
			}
		}
		earlier = append(earlier, m.SQL)
	}
}

// TestUpgrade0049: from the migration on, a change of an issuer of an organization or of an identity names the tenant or
// the organization of the session that makes it; a change made in no such session, and one of the platform's issuers,
// names nobody. The function keeps its rights and the file rolls from schema 48.
func TestUpgrade0049(t *testing.T) {
	d := dbtest.New(t)
	d.MigrateTo(t, 48)
	super, listener := d.Super(t), d.Connect(t, "owner")
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	facts := func() (s string) {
		t.Helper()
		if err := super.QueryRow(ctx, functionFacts, []string{"notify_issuers"}).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	org := dbtest.NewOrganization(t, d)
	tn := d.SeedOrganizationTenant(t, org, "up49")
	var tenantAccount string
	if err := super.QueryRow(ctx, `INSERT INTO pandokos.service_account (tenant_id, name) VALUES ($1::uuid, 'bot') RETURNING id::text`, tn.String()).Scan(&tenantAccount); err != nil {
		t.Fatal(err)
	}
	organizationAccount := d.SeedOrganizationServiceAccount(t, org, "ops", "organization-admin")
	if _, err := listener.Exec(ctx, `LISTEN pandokos_cache`); err != nil {
		t.Fatal(err)
	}
	inOrganization := `SELECT set_config('app.scope', 'organization', true), set_config('app.organization_id', '` + org.String() + `', true)`
	inTenant := `SELECT set_config('app.tenant_id', '` + tn.String() + `', true)`
	inPlatform := `SELECT set_config('app.scope', 'platform', true)`
	const issuer, platformIssuer = "0192f0f0-0000-7000-8000-000000000049", "0192f0f0-0000-7000-8000-000000000149"
	mapping := func(subject, column, account string) string {
		tenant := "NULL"
		if column == "service_account_id" {
			tenant = "'" + tn.String() + "'"
		}
		return `INSERT INTO pandokos.identity_mapping (organization_id, issuer_id, subject, tenant_id, ` + column + `)
			VALUES ('` + org.String() + `', '` + issuer + `', '` + subject + `', ` + tenant + `, '` + account + `')`
	}
	ofOrganization, ofTenant, ofAll := []string{"organization:" + org.String()}, []string{"tenant:" + tn.String()}, []string{"issuers"}
	steps := []struct {
		what, session, role, sql string
		want                     []string
	}{
		{"an issuer of the organization", inOrganization, "owner", `INSERT INTO pandokos.organization_issuer (organization_id, id, name, issuer, audience)
			VALUES ('` + org.String() + `', '` + issuer + `', 'idp', 'https://idp.example.test', 'up49')`, ofOrganization},
		{"its change", inOrganization, "admin", `UPDATE pandokos.organization_issuer SET enabled = false`, ofOrganization},
		{"its change back", inOrganization, "admin", `UPDATE pandokos.organization_issuer SET enabled = true`, ofOrganization},
		{"an identity of a tenant", inTenant, "admin", mapping("one", "service_account_id", tenantAccount), ofTenant},
		{"an identity of the organization", inOrganization, "admin", mapping("two", "organization_service_account_id", organizationAccount), ofOrganization},
		{"the end of an identity of a tenant", inTenant, "admin", `DELETE FROM pandokos.identity_mapping WHERE subject = 'one'`, ofTenant},
		{"an issuer of the platform", inPlatform, "owner", `INSERT INTO pandokos.platform_issuer (id, name, issuer, audience)
			VALUES ('` + platformIssuer + `', 'idp', 'https://platform.example.test', 'up49')`, ofAll},
		{"its change", inPlatform, "admin", `UPDATE pandokos.platform_issuer SET enabled = false`, ofAll},
		{"its end", inPlatform, "admin", `DELETE FROM pandokos.platform_issuer`, ofAll},
		{"identities deleted by the owner in the platform's session", inPlatform, "owner", `DELETE FROM pandokos.identity_mapping`, ofAll},
		{"the end of the issuer of the organization", inOrganization, "owner", `DELETE FROM pandokos.organization_issuer`, ofOrganization},
	}
	run := func(after bool) {
		t.Helper()
		for _, s := range steps {
			want := s.want
			if !after {
				want = ofAll
			}
			conn := super // for what the product does with the rights of the owner
			if s.role != "owner" {
				conn = d.Connect(t, s.role)
			}
			tx, err := conn.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			for _, q := range []string{s.session, s.sql, `SELECT pg_notify('pandokos_cache', 'probe:end')`} {
				if _, err := tx.Exec(ctx, q); err != nil {
					t.Fatalf("%s: %v", s.what, err)
				}
			}
			if err := tx.Commit(ctx); err != nil {
				t.Fatal(err)
			}
			var got []string
			for {
				n, err := listener.WaitForNotification(ctx)
				if err != nil {
					t.Fatal(err)
				}
				if n.Payload == "probe:end" {
					break
				}
				got = append(got, n.Payload)
			}
			if !slices.Equal(got, want) {
				t.Errorf("after the migration %v: %s tells %q, want %q", after, s.what, got, want)
			}
		}
	}
	run(false)
	before := facts()
	d.MigrateTo(t, 49)
	if after := facts(); before == "" || after != before {
		t.Errorf("the function was %q and is %q", before, after)
	}
	run(true)
	lintRolls(t, 49, 48)
}
