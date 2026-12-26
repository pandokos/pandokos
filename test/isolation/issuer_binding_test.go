package isolation

import (
	"encoding/pem"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/pandokos/pandokos/test/dbtest"
)

// TestIssuerBindingColumns is T-1352: the Spec no longer names the certificate tables and functions of
// migration 0019; the two members of the issuer registrations (require_certificate_binding and
// client_certificate_authorities) have the column grants of the sprint (the admin role writes them, the gateway
// reads them, the worker has nothing); tenant A cannot read or change the members of B's registration, through
// the API or in SQL; the platform's registration is not writable in a tenant's session. The schema lint reports
// nothing.
func TestIssuerBindingColumns(t *testing.T) {
	t.Parallel()
	dbtest.Need0020(t)
	spec := DefaultSpec()

	for _, name := range []string{"certificate_scope", "certificate_mapping"} {
		if _, ok := spec.Global[name]; ok {
			t.Errorf("%s is still a global table of the Spec", name)
		}
		if _, ok := spec.Fixtures[name]; ok {
			t.Errorf("%s still has a fixture", name)
		}
		if _, ok := spec.Grants[name]; ok {
			t.Errorf("%s still has grants in the Spec", name)
		}
	}
	for _, fn := range spec.SecurityDefiner {
		if fn == "certificate_scope_lookup" || fn == "record_certificate_auth_failure" {
			t.Errorf("the function %s is still in the Spec's SECURITY DEFINER list", fn)
		}
	}
	for _, tbl := range []string{"organization_issuer", "platform_issuer"} {
		admin, gateway := spec.Grants[tbl]["pandokos_admin"], spec.Grants[tbl]["pandokos_gateway"]
		for _, verb := range []string{"INSERT(", "UPDATE("} {
			found := false
			for _, g := range admin {
				if strings.HasPrefix(g, verb) {
					found = true
					if !strings.Contains(g, "client_certificate_authorities") || !strings.Contains(g, "require_certificate_binding") {
						t.Errorf("%s: the admin role's %s grant %q misses a binding member", tbl, verb, g)
					}
				}
			}
			if !found {
				t.Errorf("%s: no column %s grant for the admin role", tbl, verb)
			}
		}
		// The gateway reads a platform registration; an organization's it reads through a function only.
		if want := map[string]string{"platform_issuer": "SELECT", "organization_issuer": ""}[tbl]; strings.Join(gateway, ",") != want {
			t.Errorf("%s: the gateway's grants are %v, want %q", tbl, gateway, want)
		}
		if _, ok := spec.Grants[tbl]["pandokos_worker"]; ok {
			t.Errorf("%s: the worker has grants in the Spec", tbl)
		}
	}

	d := dbtest.NewMigrated(t)
	findings, err := Lint(ctx(t), d.Super(t), spec)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range findings {
		t.Errorf("lint %s %s: %s", f.Rule, f.Object, f.Detail)
	}

	dbtest.EachMode(t, func(t *testing.T, d *dbtest.Database) {
		a := d.SeedTenant(t, "tenant-a")
		orgA, orgB := d.OrganizationOf(t, a), dbtest.NewOrganization(t, d)
		super := d.Super(t)
		keyA, keyB := d.SeedOrganizationIssuer(t, orgA).ID, d.SeedOrganizationIssuer(t, orgB).ID
		sessA, platform := sessions(a)[0], sessions(a)[3]
		gw, ad, wk := d.Connect(t, "gateway"), d.Connect(t, "admin"), d.Connect(t, "worker")
		ofA := orgSession(orgA)
		registrationB := func() string {
			return scalar(t, super, `SELECT to_jsonb(i)::text FROM pandokos.organization_issuer i WHERE id = $1::uuid`, keyB)
		}
		before := registrationB()

		// A reads its own row's members, with their defaults, and none of B's.
		rows, _, err := attempt(t, ad, ofA, `SELECT id::text || ' ' || require_certificate_binding::text || ' ' || client_certificate_authorities FROM pandokos.organization_issuer`)
		if err != nil || len(rows) != 1 || rows[0] != keyA+" false " {
			t.Errorf("organization A reads %q (%v), want its own registration with the defaults", rows, err)
		}
		// The gateway and the worker have no privilege on the members of an organization's registration.
		for role, conn := range map[string]*pgx.Conn{"gateway": gw, "worker": wk} {
			if _, _, err := attempt(t, conn, ofA, `SELECT require_certificate_binding FROM pandokos.organization_issuer`); sqlstate(err) != insufficientPrivilege {
				t.Errorf("the %s's SELECT of the binding flag: %v, want %s", role, err, insufficientPrivilege)
			}
		}
		if _, err := query(t, wk, platform, `SELECT client_certificate_authorities FROM pandokos.platform_issuer`); sqlstate(err) != insufficientPrivilege {
			t.Errorf("the worker's SELECT of the authorities of a platform registration: %v, want %s", err, insufficientPrivilege)
		}

		// A changes nothing of B's registration, and the gateway changes nothing at all.
		for _, set := range []string{"require_certificate_binding = false", "client_certificate_authorities = ''"} {
			_, n, err := attempt(t, ad, ofA, `UPDATE pandokos.organization_issuer SET `+set+` WHERE id = $1::uuid`, keyB)
			if err == nil && n != 0 {
				t.Errorf("the admin role changed %d rows of B's registration (%s) from A's session", n, set)
			}
			if err != nil && sqlstate(err) != insufficientPrivilege {
				t.Errorf("UPDATE %s of B's registration: %v", set, err)
			}
			if _, n, err := attempt(t, ad, ofA, `UPDATE pandokos.organization_issuer SET `+set+` WHERE id = $1::uuid`, keyA); err != nil || n != 1 {
				t.Errorf("the admin role cannot write %s on A's own registration: %d rows, %v", set, n, err)
			}
			for _, s := range []session{sessA, platform} {
				if _, err := execIn(t, gw, s, `UPDATE pandokos.organization_issuer SET `+set); sqlstate(err) != insufficientPrivilege {
					t.Errorf("the gateway's UPDATE %s in session %s: %v, want %s", set, s.name, err, insufficientPrivilege)
				}
				if _, err := execIn(t, gw, s, `UPDATE pandokos.platform_issuer SET `+set); sqlstate(err) != insufficientPrivilege {
					t.Errorf("the gateway's UPDATE of a platform registration, %s, in session %s: %v", set, s.name, err)
				}
			}
		}
		if _, _, err := attempt(t, ad, ofA, `INSERT INTO pandokos.organization_issuer (organization_id, name, issuer, audience, require_certificate_binding) VALUES ($1::uuid, 'ins', 'https://ins.example.test', 'aud', false)`, orgB.String()); err == nil {
			t.Error("the admin role made a registration for B in A's session")
		}
		if got := registrationB(); got != before {
			t.Errorf("organization B's registration changed:\nbefore %s\nafter  %s", before, got)
		}

		// The platform's registration is not writable in a tenant's session, in any of the members.
		pid := scalar(t, super, `INSERT INTO pandokos.platform_issuer (name, issuer, audience) VALUES ('p-'||substr(md5(random()::text),1,10), 'https://' || substr(md5(random()::text),1,12) || '.example.test', 'aud') RETURNING id::text`)
		beforeP := scalar(t, super, `SELECT to_jsonb(p)::text FROM pandokos.platform_issuer p WHERE id = $1::uuid`, pid)
		for _, set := range []string{"require_certificate_binding = false", "client_certificate_authorities = ''", "description = 'taken'"} {
			for _, s := range []session{sessA, sessions(a)[1], sessions(a)[2]} {
				n, err := execIn(t, ad, s, `UPDATE pandokos.platform_issuer SET `+set+` WHERE id = $1::uuid`, pid)
				if err == nil && n != 0 {
					t.Errorf("the admin role changed a platform registration (%s) in session %s", set, s.name)
				}
				if err != nil && sqlstate(err) != insufficientPrivilege {
					t.Errorf("UPDATE %s in session %s: %v", set, s.name, err)
				}
			}
			if n, err := execIn(t, ad, platform, `UPDATE pandokos.platform_issuer SET `+set+` WHERE id = $1::uuid`, pid); err != nil || n != 1 {
				t.Errorf("the platform scope cannot write %s: %d rows, %v", set, n, err)
			}
		}
		if _, err := execIn(t, ad, sessA, `INSERT INTO pandokos.platform_issuer (name, issuer, audience, require_certificate_binding) VALUES ('x', 'https://x.example.test', 'aud', false)`); err == nil {
			t.Error("the admin role made a platform registration in a tenant's session")
		}
		afterP := scalar(t, super, `SELECT to_jsonb(p)::text FROM pandokos.platform_issuer p WHERE id = $1::uuid`, pid)
		if afterP != beforeP && !strings.Contains(afterP, "taken") {
			t.Errorf("the platform registration changed in a way the platform scope did not make")
		}
	})
}

// TestIssuerAuthorityBundles: the function that gives the worker the authorities of the issuers returns a scope and a
// bundle, and nothing that says whose they are; the gateway and the admin role cannot call it, the worker can in the
// platform scope only, and the tables of the issuers stay closed to the worker.
func TestIssuerAuthorityBundles(t *testing.T) {
	t.Parallel()
	dbtest.EachMode(t, func(t *testing.T, d *dbtest.Database) {
		a := d.SeedTenant(t, "tenant-a")
		orgA, orgB := d.OrganizationOf(t, a), dbtest.NewOrganization(t, d)
		super := d.Super(t)
		bundle := func(body string) string {
			return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: []byte(body)}))
		}
		set := func(table, id, body string, enabled bool) {
			t.Helper()
			text := ""
			if body != "" {
				text = bundle(body)
			}
			if _, err := super.Exec(ctx(t), `UPDATE pandokos.`+table+` SET client_certificate_authorities = $2, enabled = $3 WHERE id = $1::uuid`, id, text, enabled); err != nil {
				t.Fatal(err)
			}
		}
		set("organization_issuer", d.SeedOrganizationIssuer(t, orgA).ID, "AAA", true)
		set("organization_issuer", d.SeedOrganizationIssuer(t, orgB).ID, "BBB", true)
		set("organization_issuer", d.SeedOrganizationIssuer(t, orgB).ID, "DIS", false) // disabled
		set("organization_issuer", d.SeedOrganizationIssuer(t, orgB).ID, "", true)     // no authority
		set("platform_issuer", d.SeedPlatformIssuer(t, "bundles-on"), "PLA", true)
		set("platform_issuer", d.SeedPlatformIssuer(t, "bundles-off"), "OFF", false)
		set("platform_issuer", d.SeedPlatformIssuer(t, "bundles-none"), "", true)

		var result string
		if err := super.QueryRow(ctx(t), `SELECT pg_catalog.pg_get_function_result('pandokos.issuer_authority_bundles()'::regprocedure)`).Scan(&result); err != nil {
			t.Fatal(err)
		}
		if result != "TABLE(scope text, bundle text)" {
			t.Errorf("the function returns %s, want a scope and a bundle", result)
		}

		const all = `SELECT b.scope || ' ' || b.bundle FROM pandokos.issuer_authority_bundles() b`
		platform := []setting{{"app.scope", "platform"}}
		worker := d.Connect(t, "worker")
		rows, _, err := attempt(t, worker, platform, all)
		if err != nil {
			t.Fatal(err)
		}
		slices.Sort(rows)
		want := []string{"organization " + bundle("AAA"), "organization " + bundle("BBB"), "platform " + bundle("PLA")}
		if !slices.Equal(rows, want) {
			t.Errorf("the worker reads %q, want %q", rows, want)
		}

		for name, settings := range map[string][]setting{
			"no scope": nil, "a tenant": {{"app.tenant_id", a.String()}}, "an organization": orgSession(orgA),
		} {
			if _, _, err := attempt(t, worker, settings, all); sqlstate(err) != insufficientPrivilege {
				t.Errorf("the worker in the session of %s: %v, want %s", name, err, insufficientPrivilege)
			}
		}
		for _, role := range []string{"gateway", "admin"} {
			conn := d.Connect(t, role)
			for name, settings := range map[string][]setting{"the platform": platform, "an organization": orgSession(orgA)} {
				if _, _, err := attempt(t, conn, settings, all); sqlstate(err) != insufficientPrivilege {
					t.Errorf("the %s role in the session of %s: %v, want %s", role, name, err, insufficientPrivilege)
				}
			}
		}
		for _, table := range []string{"organization_issuer", "platform_issuer"} {
			if _, _, err := attempt(t, worker, platform, `SELECT client_certificate_authorities FROM pandokos.`+table); sqlstate(err) != insufficientPrivilege {
				t.Errorf("the worker's SELECT of %s: %v, want %s", table, err, insufficientPrivilege)
			}
		}
	})
}
